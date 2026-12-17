#!/usr/bin/env pwsh
<#
.SYNOPSIS
    One-time bootstrap script for the limited consent policy and custom role.
    Run this AFTER 'tofu apply' in this directory (needs the GHA SP object ID from outputs).

.DESCRIPTION
    Creates:
    1. A permission grant policy that constrains consent to GroupMember.Read.All
       and Application.ReadWrite.OwnedBy
    2. A custom directory role that allows the GHA SP to grant consent under
       that policy
    3. Assigns the custom role to the GHA SP

    This enables the GHA SP to grant only those two Graph application
    permissions when provisioning the per-run e2e "Quay OIDC app" stand-in,
    without being a tenant admin.

.PARAMETER GhaSpObjectId
    The object ID of the GitHub Actions service principal. Get from: tofu output -raw github_actions_object_id

.EXAMPLE
    ./bootstrap.ps1 -GhaSpObjectId "$(tofu output -raw github_actions_object_id)"
#>

param(
	[Parameter(Mandatory = $true)]
	[string]$GhaSpObjectId,

	[Parameter(Mandatory = $false)]
	[string]$GitHubRepository = "dronenb/azure-quay-role-assigner"
)

$ErrorActionPreference = "Stop"

$policyId = "azure-quay-role-assigner-e2e-consent"
$roleName = "E2E Consent Operator (azure-quay-role-assigner)"

# Connect to Microsoft Graph
Write-Host "Connecting to Microsoft Graph..."
Connect-MgGraph -Scopes "Policy.ReadWrite.PermissionGrant", "RoleManagement.ReadWrite.Directory", "Application.Read.All" -ErrorAction Stop

# Resolve Microsoft Graph service principal and app role IDs
Write-Host "Resolving Graph app role IDs..."
$graphSp = Get-MgServicePrincipal -Filter "displayName eq 'Microsoft Graph'" -ErrorAction Stop | Select-Object -First 1

$groupMemberReadAll = $graphSp.AppRoles | Where-Object { $_.Value -eq "GroupMember.Read.All" } | Select-Object -First 1
$appRwOwnedBy = $graphSp.AppRoles | Where-Object { $_.Value -eq "Application.ReadWrite.OwnedBy" } | Select-Object -First 1

if (-not $groupMemberReadAll -or -not $appRwOwnedBy) {
	throw "Could not resolve required Graph app role IDs."
}

Write-Host "  GroupMember.Read.All ID: $($groupMemberReadAll.Id)"
Write-Host "  Application.ReadWrite.OwnedBy ID: $($appRwOwnedBy.Id)"

# Create permission grant policy (idempotent)
Write-Host "Creating permission grant policy '$policyId'..."
$existingPolicy = Get-MgPolicyPermissionGrantPolicy -PermissionGrantPolicyId $policyId -ErrorAction SilentlyContinue
if ($existingPolicy) {
	Write-Host "  Policy already exists, ensuring description is current."
	Update-MgPolicyPermissionGrantPolicy `
		-PermissionGrantPolicyId $policyId `
		-Description "Allows GHA SP to grant only GroupMember.Read.All and Application.ReadWrite.OwnedBy for azure-quay-role-assigner e2e tests."
} else {
	New-MgPolicyPermissionGrantPolicy `
		-Id $policyId `
		-DisplayName $policyId `
		-Description "Allows GHA SP to grant only GroupMember.Read.All and Application.ReadWrite.OwnedBy for azure-quay-role-assigner e2e tests."

	Write-Host "  Policy created."
}

# Ensure include for application permissions exists (idempotent)
$expectedAppPermissions = @($groupMemberReadAll.Id, $appRwOwnedBy.Id) | Sort-Object
$existingAppInclude = @(Get-MgPolicyPermissionGrantPolicyInclude -PermissionGrantPolicyId $policyId -ErrorAction SilentlyContinue) | Where-Object {
	$_.PermissionType -eq "application" -and
	$_.ResourceApplication -eq $graphSp.AppId -and
	-not (Compare-Object -ReferenceObject $expectedAppPermissions -DifferenceObject @($_.Permissions | Sort-Object))
} | Select-Object -First 1

if ($existingAppInclude) {
	Write-Host "  Application include already exists, skipping."
} else {
	New-MgPolicyPermissionGrantPolicyInclude `
		-PermissionGrantPolicyId $policyId `
		-PermissionType "application" `
		-ResourceApplication $graphSp.AppId `
		-Permissions @($groupMemberReadAll.Id, $appRwOwnedBy.Id) `
		-ClientApplicationIds @("all") | Out-Null
	Write-Host "  Application include created."
}

# Remove stale application includes so the policy only allows the expected set.
# This runs after the expected include exists because Graph rejects removing
# the last include of a policy.
$staleAppIncludes = @(Get-MgPolicyPermissionGrantPolicyInclude -PermissionGrantPolicyId $policyId -ErrorAction SilentlyContinue) | Where-Object {
	$_.PermissionType -eq "application" -and
	$_.ResourceApplication -eq $graphSp.AppId -and
	(Compare-Object -ReferenceObject $expectedAppPermissions -DifferenceObject @($_.Permissions | Sort-Object))
}
foreach ($stale in $staleAppIncludes) {
	Remove-MgPolicyPermissionGrantPolicyInclude -PermissionGrantPolicyId $policyId -PermissionGrantConditionSetId $stale.Id
	Write-Host "  Removed stale application include $($stale.Id) (permissions: $($stale.Permissions -join ', '))."
}

# Create custom directory role (idempotent)
Write-Host "Creating custom directory role '$roleName'..."
$existingRole = Get-MgRoleManagementDirectoryRoleDefinition -Filter "displayName eq '$roleName'" -ErrorAction SilentlyContinue | Select-Object -First 1
$requiredAllowedResourceActions = @(
	"microsoft.directory/servicePrincipals/managePermissionGrantsForAll.$policyId",
	"microsoft.directory/servicePrincipals/managePermissionGrantsForSelf.$policyId"
)

if ($existingRole) {
	$existingAllowedResourceActions = @(
		$existingRole.RolePermissions |
		ForEach-Object { $_.AllowedResourceActions } |
		Where-Object { $_ }
	)
	$mergedAllowedResourceActions = @($existingAllowedResourceActions + $requiredAllowedResourceActions | Select-Object -Unique)

	$missingAllowedResourceActions = @(
		$requiredAllowedResourceActions |
		Where-Object { $_ -notin $existingAllowedResourceActions }
	)

	if ($missingAllowedResourceActions.Count -gt 0) {
		Write-Host "  Role exists (ID: $($existingRole.Id)) but is missing required actions. Updating role definition..."
		Update-MgRoleManagementDirectoryRoleDefinition -UnifiedRoleDefinitionId $existingRole.Id -BodyParameter @{
			description     = $existingRole.Description
			displayName     = $existingRole.DisplayName
			isEnabled       = $existingRole.IsEnabled
			rolePermissions = @(
				@{
					allowedResourceActions = $mergedAllowedResourceActions
				}
			)
		} | Out-Null
		Write-Host "  Role updated with required allowedResourceActions."
		$role = Get-MgRoleManagementDirectoryRoleDefinition -UnifiedRoleDefinitionId $existingRole.Id -ErrorAction Stop
	} else {
		Write-Host "  Role already exists (ID: $($existingRole.Id)) with required actions, skipping update."
		$role = $existingRole
	}

} else {
	$role = New-MgRoleManagementDirectoryRoleDefinition -BodyParameter @{
		displayName     = $roleName
		description     = "Allows GHA SP to grant policy-constrained admin consent for azure-quay-role-assigner e2e."
		isEnabled       = $true
		rolePermissions = @(
			@{
				allowedResourceActions = $requiredAllowedResourceActions
			}
		)
	}
	Write-Host "  Role created (ID: $($role.Id))."
}

# Assign custom role to GHA SP (idempotent)
Write-Host "Assigning role to GHA SP (Object ID: $GhaSpObjectId)..."
$existingAssignment = Get-MgRoleManagementDirectoryRoleAssignment -Filter "principalId eq '$GhaSpObjectId' and roleDefinitionId eq '$($role.Id)'" -ErrorAction SilentlyContinue | Select-Object -First 1
if ($existingAssignment) {
	Write-Host "  Role assignment already exists, skipping."
} else {
	New-MgRoleManagementDirectoryRoleAssignment -BodyParameter @{
		roleDefinitionId = $role.Id
		principalId      = $GhaSpObjectId
		directoryScopeId = "/"
	}
	Write-Host "  Role assigned."
}

Write-Host ""
Write-Host "Bootstrap complete. The GHA SP can now grant GroupMember.Read.All + Application.ReadWrite.OwnedBy via the limited consent policy."
Write-Host ""

# --- Set GitHub Repository Variables from tofu outputs ---
Write-Host "Setting GitHub repository variables for '$GitHubRepository'..."

$vars = @{
	"AZURE_CLIENT_ID"        = (tofu output -raw github_actions_client_id)
	"AZURE_TENANT_ID"        = (tofu output -raw tenant_id)
	"AZURE_SUBSCRIPTION_ID"  = (tofu output -raw subscription_id)
	"TEST_GROUP_PRIMARY_ID"   = (tofu output -raw test_group_primary_id)
	"TEST_GROUP_SECONDARY_ID" = (tofu output -raw test_group_secondary_id)
}

foreach ($kv in $vars.GetEnumerator()) {
	Write-Host "  $($kv.Key) = $($kv.Value)"
	gh variable set $kv.Key --repo $GitHubRepository --body $kv.Value
}

Write-Host ""
Write-Host "Done. GitHub repository variables are configured."
