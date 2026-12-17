# Static CI Infrastructure (`tofu/`)

This directory contains the **one-time provisioned** Azure/Entra infrastructure
used by GitHub Actions CI and local e2e testing. It must be applied by a
tenant admin before CI workflows or local e2e tests will function.

This is deliberately much smaller than the equivalent directory in
[azure-k8s-role-assigner](https://github.com/dronenb/azure-k8s-role-assigner):
this controller never talks to Kubernetes, so there's no OIDC issuer, JWKS,
signing key, or simulated human test user to provision. The controller only
ever needs Microsoft Graph credentials and a couple of Entra groups to
reference as Quay team names.

## What it provisions

- Azure subscription (`*-ci`) and resource group: dedicated, isolated billing
  and blast radius for all CI resources.
- State backend storage account + container: remote OpenTofu state.
- GitHub Actions app registration + service principal: OIDC federated
  credentials for CI, no stored secrets. Federated for both `pull_request`
  and `refs/heads/main` subjects.
- Graph API role assignments for the GHA SP: `Application.ReadWrite.OwnedBy`
  (the e2e suite creates and owns a throwaway "Quay OIDC app" stand-in per
  run, and needs this to manage app role assignments on it — the same
  permission documented as a controller prerequisite in the README) and
  `GroupMember.Read.All` (to confirm test groups exist).
- Two static Entra security groups, whose Object IDs the e2e suite uses as
  Quay team names.

## Prerequisites

- Azure CLI authenticated (`az login`)
- OpenTofu >= 1.6.0
- `gh` CLI authenticated (for setting repository variables)
- Permissions:
  - Microsoft Entra ID: create app registrations, grant admin consent,
    create groups
  - Azure: create resource groups and storage accounts in the target
    subscription

## Usage

```bash
task tofu:init
task tofu:apply -- \
  -var="billing_scope_id=<your-billing-scope-id>" \
  -var="subscription_id=$(az account show --query id -o tsv)"
```

On first apply, a dedicated subscription is created and all resources are
provisioned within it. GitHub repository variables are set by the bootstrap
script after apply, not by Terraform itself.

### Variables

- `billing_scope_id` (required, no default): billing scope for subscription
  creation (see [Finding billing_scope_id](#finding-billing_scope_id)).
- `subscription_id` (required, no default): any existing subscription for
  initial provider auth (replaced by the new subscription after first
  apply).
- `github_repository` (optional, default `dronenb/azure-quay-role-assigner`):
  GitHub repo for federated credentials and `gh variable set`.
- `github_owner_id` (optional, default `13852784`) and
  `github_repository_id` (optional, default `1500936716`): immutable numeric
  GitHub IDs used in OIDC subjects. GitHub repositories created after July 15,
  2026 use these immutable subject claims; obtain the values with
  `gh api repos/OWNER/REPO --jq '{ownerId: .owner.id, repositoryId: .id}'`.
- `location` (optional, default `eastus`): Azure region.
- `resource_prefix` (optional, default `azure-quay-role-assigner`): prefix
  for all resource display names.

### Finding `billing_scope_id`

In the Azure Portal:

1. Go to **Cost Management + Billing**
2. Select your billing account
3. Go to **Properties** (or **Billing scopes**)
4. Copy the **Billing scope ID** / **Resource ID**

It looks like:

```text
/providers/Microsoft.Billing/billingAccounts/<id>/billingProfiles/<id>/invoiceSections/<id>
```

### Bootstrap workflow

The first apply uses any existing subscription for provider auth, creates
the dedicated subscription, then subsequent applies use the new one:

```bash
BILLING_ACCOUNT=$(az billing account list --query '[0].name' -o tsv) && \
BILLING_PROFILE=$(az billing profile list --account-name "$BILLING_ACCOUNT" --query '[0].name' -o tsv) && \
BILLING_SCOPE=$(az billing invoice section list --account-name "$BILLING_ACCOUNT" --profile-name "$BILLING_PROFILE" --query '[0].id' -o tsv) && \
cat > terraform.tfvars <<EOF
billing_scope_id = "$BILLING_SCOPE"
EOF
task tofu:init && \
  TENANT_ID=$(az account show --query tenantId -o tsv) && \
  tofu apply -target=azurerm_subscription.ci \
    -var="subscription_id=$(az account show --query id -o tsv)" && \
  az logout && az login --tenant "$TENANT_ID" && \
  task tofu:apply -- -var="subscription_id=$(tofu output -raw subscription_id)" && \
  echo "subscription_id = \"$(tofu output -raw subscription_id)\"" >> terraform.tfvars
```

### Outputs

- `github_actions_client_id`: client ID for GitHub Actions OIDC login.
- `github_actions_object_id`: object ID of the GHA SP (used by the bootstrap
  script).
- `tenant_id`: Microsoft Entra tenant ID.
- `subscription_id`: Azure subscription ID.
- `test_group_primary_id` / `test_group_secondary_id`: Object IDs of the two
  static e2e test groups.
- `tfstate_storage_account_name` / `tfstate_container_name` /
  `tfstate_resource_group_name`: remote state backend details.

## Bootstrap: Limited Consent Policy

After `tofu apply`, run the PowerShell bootstrap script to create a limited
consent policy. This allows the GHA SP to grant **only**
`GroupMember.Read.All` and `Application.ReadWrite.OwnedBy` for the per-run
e2e provisioning it does — without requiring full tenant admin:

```powershell
./bootstrap.ps1 -GhaSpObjectId "$(tofu output -raw github_actions_object_id)"
```

The script is safe to re-run. It creates:

1. A permission grant policy scoped to only those two Graph app roles
2. A custom directory role that allows granting consent under that policy
3. An assignment of that role to the GHA SP

It also sets the GitHub repository variables CI needs
(`AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID`,
`TEST_GROUP_PRIMARY_ID`, `TEST_GROUP_SECONDARY_ID`).

## Running e2e locally

Once this is applied, `az login` as a user with permission to create app
registrations (or reuse the GHA SP's credentials locally — it has no stored
secret, so this means `az login --service-principal` with a federated
credential of your own, or simply using your own interactive `az login`
session with equivalent Entra permissions). `azidentity.DefaultAzureCredential`
falls back to the Azure CLI's logged-in identity, so no extra environment
variables are required for Graph auth once `az login` has succeeded — only
`AZURE_SERVICE_PRINCIPALS`/`AZURE_APP_ROLE_ID` (which the e2e suite sets up
itself against a throwaway app registration) and the Quay-related
`QUAY_API_URL`/`QUAY_API_TOKEN` need to be provided.

## Why no Kubernetes-specific infrastructure?

Unlike `azure-k8s-role-assigner`, this controller has no Kubernetes
dependency: it never validates a Kubernetes service account token, so there
is no need for a stable OIDC issuer, JWKS endpoint, or signing key. It also
never performs a user login flow (ROPC or otherwise) — it only reads Quay
team names and Microsoft Graph group/app role state directly — so no
simulated human test user, conditional access policy, or GitHub Actions
runner IP allowlisting is needed either.

## File layout

```text
tofu/
├── main.tf            # All resources (providers, app reg, groups, outputs)
└── bootstrap.ps1       # One-time limited consent policy (PowerShell + Microsoft Graph SDK)
```
