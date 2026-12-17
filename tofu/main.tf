terraform {
  required_version = ">= 1.6.0"

  required_providers {
    # Check latest: curl -s https://registry.terraform.io/v1/providers/hashicorp/azuread | jq -r .version
    azuread = {
      source  = "hashicorp/azuread"
      version = "~> 3.8"
    }
    # Check latest: curl -s https://registry.terraform.io/v1/providers/hashicorp/azurerm | jq -r .version
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.0"
    }
  }

  backend "azurerm" {
    resource_group_name  = "azure-quay-role-assigner-ci"
    storage_account_name = "quayroleasstfstate"
    container_name       = "tfstate"
    key                  = "tofu.tfstate"
    use_oidc             = false
    # State access uses Azure AD RBAC; shared-key auth is disabled below.
    use_azuread_auth = true
  }
}

provider "azuread" {}

provider "azurerm" {
  features {}
  subscription_id = var.subscription_id
}

data "azuread_client_config" "current" {}
data "azurerm_client_config" "current" {}

# --- Variables ---

variable "github_repository" {
  description = "GitHub repository in org/repo format for federated credential subject"
  type        = string
  default     = "dronenb/azure-quay-role-assigner"
}

variable "github_owner_id" {
  description = "Immutable numeric GitHub owner ID used by GitHub OIDC subject claims"
  type        = string
  default     = "13852784"
}

variable "github_repository_id" {
  description = "Immutable numeric GitHub repository ID used by GitHub OIDC subject claims"
  type        = string
  default     = "1500936716"
}

variable "subscription_id" {
  description = "Azure subscription ID (set to the new subscription after first apply)"
  type        = string
}

variable "billing_scope_id" {
  description = "Billing scope for subscription creation (find in Azure Portal: Cost Management + Billing > Properties)"
  type        = string
}

variable "location" {
  description = "Azure region for resources"
  type        = string
  default     = "eastus"
}

variable "resource_prefix" {
  description = "Prefix for resource names"
  type        = string
  default     = "azure-quay-role-assigner"
}

locals {
  github_repository_parts = split("/", var.github_repository)
  github_oidc_repository  = "${local.github_repository_parts[0]}@${var.github_owner_id}/${local.github_repository_parts[1]}@${var.github_repository_id}"
}

# --- Subscription ---

resource "azurerm_subscription" "ci" {
  subscription_name = "${var.resource_prefix}-ci"
  billing_scope_id  = var.billing_scope_id
}

# --- Resource Group ---

resource "azurerm_resource_group" "ci" {
  name     = "${var.resource_prefix}-ci"
  location = var.location
}

# --- OpenTofu State Backend ---

resource "azurerm_storage_account" "tfstate" {
  name                     = "quayroleasstfstate"
  resource_group_name      = azurerm_resource_group.ci.name
  location                 = azurerm_resource_group.ci.location
  account_tier             = "Standard"
  account_replication_type = "LRS"
  min_tls_version          = "TLS1_2"

  # Require Azure AD RBAC instead of broad bearer storage-account keys.
  shared_access_key_enabled = false

  lifecycle {
    prevent_destroy = true
  }
}

# The identity applying this configuration needs explicit data-plane access
# because management-plane roles do not grant blob read/write permissions.
resource "azurerm_role_assignment" "tfstate_current_user_blob_data_contributor" {
  scope                = azurerm_storage_account.tfstate.id
  role_definition_name = "Storage Blob Data Contributor"
  principal_id         = data.azurerm_client_config.current.object_id
}

resource "azurerm_storage_container" "tfstate" {
  name               = "tfstate"
  storage_account_id = azurerm_storage_account.tfstate.id

  lifecycle {
    prevent_destroy = true
  }
}

# --- GitHub Actions Service Principal (OIDC federated credentials, no stored secrets) ---

resource "azuread_application" "github_actions" {
  display_name     = "${var.resource_prefix}-github-actions"
  sign_in_audience = "AzureADMyOrg"
  owners           = [data.azuread_client_config.current.object_id]
}

resource "azuread_service_principal" "github_actions" {
  client_id = azuread_application.github_actions.client_id
  owners    = [data.azuread_client_config.current.object_id]
}

# Federated credential for pull requests
resource "azuread_application_federated_identity_credential" "github_pr" {
  application_id = azuread_application.github_actions.id
  display_name   = "github-pr"
  audiences      = ["api://AzureADTokenExchange"]
  issuer         = "https://token.actions.githubusercontent.com"
  subject        = "repo:${local.github_oidc_repository}:pull_request"
}

# Federated credential for the main branch (releases)
resource "azuread_application_federated_identity_credential" "github_main" {
  application_id = azuread_application.github_actions.id
  display_name   = "github-main"
  audiences      = ["api://AzureADTokenExchange"]
  issuer         = "https://token.actions.githubusercontent.com"
  subject        = "repo:${local.github_oidc_repository}:ref:refs/heads/main"
}

# GHA SP: Graph Application.ReadWrite.OwnedBy. The e2e suite creates and owns
# a throwaway "Quay OIDC app" registration per run (standing in for the real
# Quay OIDC app registration described in the README), with an app role, and
# uses this permission to create/remove app role assignments on it. This is
# the same owner + Application.ReadWrite.OwnedBy pattern documented as a
# prerequisite for the controller itself (see README), just exercised here
# by the e2e-provisioning identity instead.
data "azuread_service_principal" "microsoft_graph" {
  client_id = "00000003-0000-0000-c000-000000000000"
}

resource "azuread_app_role_assignment" "gha_app_rw_ownedby" {
  app_role_id         = one([for r in data.azuread_service_principal.microsoft_graph.app_roles : r.id if r.value == "Application.ReadWrite.OwnedBy"])
  principal_object_id = azuread_service_principal.github_actions.object_id
  resource_object_id  = data.azuread_service_principal.microsoft_graph.object_id
}

# GHA SP: Graph GroupMember.Read.All (confirm test groups exist via GetGroup,
# same permission documented as a prerequisite for the controller itself).
resource "azuread_app_role_assignment" "gha_group_member_read_all" {
  app_role_id         = one([for r in data.azuread_service_principal.microsoft_graph.app_roles : r.id if r.value == "GroupMember.Read.All"])
  principal_object_id = azuread_service_principal.github_actions.object_id
  resource_object_id  = data.azuread_service_principal.microsoft_graph.object_id
}

# --- Test Groups (static, persist across runs) ---
#
# The e2e suite creates Quay teams named after these Object IDs to exercise
# the "valid, existing Entra group" path, and uses a non-UUID team name and
# a UUID that doesn't match any of these groups to exercise the "ignored"
# and "doesn't exist" paths. No group membership is used anywhere; this
# controller never reads or syncs it.

resource "azuread_group" "test_primary" {
  display_name     = "${var.resource_prefix}-e2e-primary"
  security_enabled = true
  owners           = [data.azuread_client_config.current.object_id]
}

resource "azuread_group" "test_secondary" {
  display_name     = "${var.resource_prefix}-e2e-secondary"
  security_enabled = true
  owners           = [data.azuread_client_config.current.object_id]
}

# --- Outputs ---

output "github_actions_client_id" {
  description = "Client ID for GitHub Actions OIDC login"
  value       = azuread_application.github_actions.client_id
}

output "github_actions_object_id" {
  description = "Object ID of the GHA service principal (for bootstrap script)"
  value       = azuread_service_principal.github_actions.object_id
}

output "tenant_id" {
  description = "Microsoft Entra tenant ID"
  value       = data.azuread_client_config.current.tenant_id
}

output "subscription_id" {
  description = "Azure subscription ID (from the managed subscription)"
  value       = azurerm_subscription.ci.subscription_id
}

output "test_group_primary_id" {
  description = "Object ID of the primary e2e test group"
  value       = azuread_group.test_primary.object_id
}

output "test_group_secondary_id" {
  description = "Object ID of the secondary e2e test group"
  value       = azuread_group.test_secondary.object_id
}

output "tfstate_storage_account_name" {
  description = "Storage account name for remote state backend"
  value       = azurerm_storage_account.tfstate.name
}

output "tfstate_container_name" {
  description = "Container name for remote state backend"
  value       = azurerm_storage_container.tfstate.name
}

output "tfstate_resource_group_name" {
  description = "Resource group for remote state backend"
  value       = azurerm_resource_group.ci.name
}
