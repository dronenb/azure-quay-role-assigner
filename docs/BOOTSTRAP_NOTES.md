# Bootstrap Notes

Running log of how the real Azure/Entra CI infrastructure for this project
was provisioned, kept for anyone who needs to reproduce, debug, or tear down
what was actually done in the tenant (as opposed to what `tofu/` merely
*describes*). Append to this file rather than editing past entries.

## Tenant / subscription context

- Tenant: `benjamindronengmail.onmicrosoft.com` (tenant ID
  `d56a3b3a-f480-4f7c-ae4b-19a0784de9eb`)
- This is the same tenant already used for `azure-k8s-role-assigner`'s CI
  (subscription `azure-k8s-role-assigner-ci`,
  `5d5d98c4-3aad-4fd4-99d9-9403fd7e1635`), confirming the billing/subscription
  creation pattern in `tofu/main.tf` already works in this tenant.
- Billing account: `559cf702-3b7e-5065-f824-d409f89a97f8:11d8e1ad-3d3b-45c6-abce-ec5dc3762da3_2019-05-31`
  ("Ben Dronen", Microsoft Customer Agreement, Direct)
- Billing profile: `BNDM-Z2GS-BG7-PGB`
- Billing scope used for `-var billing_scope_id`:
  `/providers/Microsoft.Billing/billingAccounts/559cf702-3b7e-5065-f824-d409f89a97f8:11d8e1ad-3d3b-45c6-abce-ec5dc3762da3_2019-05-31/billingProfiles/BNDM-Z2GS-BG7-PGB/invoiceSections/RVYR-PJYB-PJA-PGB`

## Repo checkout note

The working copy at
`/Users/dronenb/Projects/workspaces/dronenb/azure-quay-role-assigner` was
originally `git init`'d locally with the SHA-256 object format before any
commits existed upstream, which is incompatible with GitHub (SHA-1) and could
never fetch. It was discarded and re-cloned fresh once real commits existed.
If you ever see `fatal: mismatched algorithms: client sha256; server sha1`,
that's this — just re-clone.

## PR #3 (`feat/azure-ci-infra`) bootstrap, step by step

Working directory: `tofu/`, branch `feat/azure-ci-infra` checked out.

1. `az login` as `benjamin.dronen@gmail.com` (already authenticated; same
   account used for `azure-k8s-role-assigner`).
2. `task tofu:init` (first run initializes the remote `azurerm` backend;
   note the backend storage account/container don't exist yet on a truly
   first-ever apply in a tenant — see the chicken-and-egg note below).

### Chicken-and-egg: remote state backend doesn't exist yet

`main.tf`'s `backend "azurerm"` block points at a storage account
(`quayroleasstfstate`) that this same config creates
(`azurerm_storage_account.tfstate`). A fresh `tofu init` against that backend
fails because the storage account doesn't exist yet. Resolution used (same
pattern as `azure-k8s-role-assigner`, per its tofu README mentioning "Remote
OpenTofu state storage (for migration from local state)"):

1. Temporarily commented out the `backend "azurerm" { ... }` block (kept the
   commented-out block in place with an explanatory comment, for clarity on
   future re-bootstraps), leaving local state active.
2. `tofu init` (local backend).
3. Created `terraform.tfvars` with `billing_scope_id` (see above) —
   gitignored, not committed.
4. First apply, targeted at just the subscription, using an existing
   subscription for provider auth:

   ```bash
   tofu apply -auto-approve -target=azurerm_subscription.ci \
     -var="subscription_id=$(az account show --query id -o tsv)"
   ```

   Took ~2m18s. Result: new subscription `azure-quay-role-assigner-ci`,
   ID `8e442275-d713-4d6c-950a-3b4fafef2c78`.
5. The new subscription doesn't show up in `az account list` immediately
   under the normal login. Had to re-login with
   `az login --tenant d56a3b3a-f480-4f7c-ae4b-19a0784de9eb --allow-no-subscriptions`
   (interactive browser login), then `az account list --refresh` picked it
   up. `az account set --subscription 8e442275-d713-4d6c-950a-3b4fafef2c78`.
6. Full apply against the new subscription:

   ```bash
   tofu apply -auto-approve \
     -var="subscription_id=8e442275-d713-4d6c-950a-3b4fafef2c78"
   ```

   First attempt failed:

   ```text
   Error: creating Storage Account ...: unexpected status 409 (409 Conflict)
   with error: MissingSubscriptionRegistration: The subscription is not
   registered to use namespace 'Microsoft.Storage'.
   ```

   This is expected on a brand-new subscription — resource providers aren't
   pre-registered. Fixed with:

   ```bash
   az provider register --namespace Microsoft.Storage \
     --subscription 8e442275-d713-4d6c-950a-3b4fafef2c78
   # poll until registered:
   az provider show --namespace Microsoft.Storage \
     --subscription 8e442275-d713-4d6c-950a-3b4fafef2c78 \
     --query registrationState -o tsv
   ```

   Took ~70s to go from `Registering` to `Registered`. Re-ran the full
   apply; succeeded, 2 resources added (the tfstate storage account +
   container) — the other 9 resources (resource group, GHA app
   registration/SP, federated credentials, 2 Graph app role assignments, 2
   test groups) had already been created during the first (pre-409) attempt
   and were just refreshed from state.
7. Restored the real `backend "azurerm" { ... }` block (un-commented) and
   ran:

   ```bash
   tofu init -migrate-state -force-copy
   ```

   to copy local state into the now-existing remote backend.
8. Verified with `tofu plan` against the remote backend: **No changes.**
   Deleted the local `terraform.tfstate`/`terraform.tfstate.backup` files
   (they're gitignored anyway, but removed to avoid confusion about which
   state is authoritative — the remote one is, from this point forward).

### Resulting resource identifiers (this tenant, this apply)

- Subscription `azure-quay-role-assigner-ci`:
  `8e442275-d713-4d6c-950a-3b4fafef2c78`
- Resource group: `azure-quay-role-assigner-ci`
- Tfstate storage account: `quayroleasstfstate`, container `tfstate`
- GHA app registration client ID: `d7f68c27-73c7-4fe7-be51-3bb9114152d3`
- GHA service principal object ID: `2b123868-92c1-45bb-a47c-c3d1c612c04f`
- Test group (primary): `ab2942e1-b572-43ac-bd19-cfbaed071121`
- Test group (secondary): `a9057141-ad59-4c9e-9ba8-9e579a8dd4ef`

### Bootstrap script (limited-consent policy)

```bash
pwsh -Command "./bootstrap.ps1 -GhaSpObjectId '$(tofu output -raw github_actions_object_id)'"
```

Ran cleanly on the first try (PowerShell + Microsoft Graph SDK modules were
already installed locally from the `azure-k8s-role-assigner` bootstrap).
Created:

- Permission grant policy `azure-quay-role-assigner-e2e-consent`
  (`GroupMember.Read.All` + `Application.ReadWrite.OwnedBy` only)
- Custom directory role `E2E Consent Operator (azure-quay-role-assigner)`,
  ID `e0deee12-fe37-470b-bb01-cf1bc719c9ad`, assigned to the GHA SP

Also set these GitHub repository variables on `dronenb/azure-quay-role-assigner`
(confirmed via `gh variable list`):

```text
AZURE_CLIENT_ID          d7f68c27-73c7-4fe7-be51-3bb9114152d3
AZURE_SUBSCRIPTION_ID    8e442275-d713-4d6c-950a-3b4fafef2c78
AZURE_TENANT_ID          d56a3b3a-f480-4f7c-ae4b-19a0784de9eb
TEST_GROUP_PRIMARY_ID    ab2942e1-b572-43ac-bd19-cfbaed071121
TEST_GROUP_SECONDARY_ID  a9057141-ad59-4c9e-9ba8-9e579a8dd4ef
```

## Status after this session

- The Azure/Entra side of PR #3 (`feat/azure-ci-infra`) is fully applied and
  live in this tenant. Remote state is authoritative in
  `quayroleasstfstate/tfstate/tofu.tfstate`.
- GitHub Actions can now authenticate to Azure via OIDC (no stored secrets)
  once a CI job actually calls `azure/login` with these variables — no
  workflow does yet (follow-up work, same as noted in PR #3's description).
- Still outstanding before e2e can run end-to-end: the Quay container
  bootstrap, the Go e2e suite, and wiring an `e2e` job into
  `.github/workflows/tests.yml`.

## Tfstate hardening follow-up

After verifying that the state account was private but still had
`sharedKeyAccess: true`, we chose Azure AD RBAC only without IP allowlisting.

1. Granted the current user (`3fac9e2f-0384-4981-b7e4-257fc3f18b07`) the
   `Storage Blob Data Contributor` role on the storage account. This was done
   before disabling key auth to avoid locking out the local OpenTofu client.
2. Updated `tofu/main.tf` to set:
   - `shared_access_key_enabled = false`
   - backend `use_azuread_auth = true`
   - an explicit `azurerm_role_assignment` for the applying identity
3. Ran `tofu init -reconfigure`; the first attempt returned a 403 while RBAC
   propagated, and the second attempt succeeded.
4. Imported the manually-created role assignment into OpenTofu state.
5. Planned and applied. The apply changed only the storage account's shared
   key setting. A subsequent `tofu plan` reported **No changes**.

Verified account state after apply:

```json
{
  "allowBlobPublicAccess": false,
  "minimumTlsVersion": "TLS1_2",
  "publicNetworkAccess": "Enabled",
  "sharedKeyAccess": false
}
```

Public network access remains enabled intentionally; authentication is now
Azure AD RBAC only, with no IP allowlist. The equivalent hardening request was
filed against the sibling repository as
https://github.com/dronenb/azure-k8s-role-assigner/issues/142.
