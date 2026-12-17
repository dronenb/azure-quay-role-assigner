# azure-quay-role-assigner

This controller polls [Quay](https://github.com/quay/quay) (Project Quay / Red Hat Quay) teams and assigns the Microsoft Entra ID groups they represent to one or more Entra service principals, so Entra can emit only the Quay-relevant group claims in tokens.

## Why This Exists

Microsoft Entra (formerly Azure AD) implements distributed claims, but not correctly according to the OIDC specification. If a user is in more than 200 groups, Microsoft Entra will not return all groups in the JWT token; instead it returns `_claim_names`/`_claim_sources` references pointing at a Microsoft Graph API endpoint for resolution. Quay never resolves these: it does a flat lookup of its configured group claim name directly on the decoded token (see `oauth/login_utils.py` in [quay/quay](https://github.com/quay/quay)), so an overage simply looks like "no groups" to Quay, silently, with no error. The standard mitigation (used in [dronenb/azure-k8s-role-assigner](https://github.com/dronenb/azure-k8s-role-assigner) for the equivalent Kubernetes problem) is to have Entra include only the application-relevant groups in the token, which keeps the per-user count under 200. This controller exists to keep that curated group list in sync with Quay.

## How This Works

Quay represents access at the team level: an organization's team either has members directly, or (with `FEATURE_TEAM_SYNCING`) its membership is synced from an OIDC/LDAP group. Either way, in this deployment model, **a Quay team's name is the Microsoft Entra ID group Object ID (a UUID) that the team corresponds to.** This controller does not sync or care about individual team members at all — membership is entirely Quay's concern (via its own OIDC/LDAP team-sync feature, or managed manually). This controller's only job is to keep Entra's group claim limited to the groups Quay actually has a team for.

The reconciliation loop, on a polling interval (Quay has no push/webhook mechanism for this, and no GraphQL API — only a documented REST API, see `endpoints/api/` in [quay/quay](https://github.com/quay/quay)):

1. **List organizations**: `GET /api/v1/superuser/organizations`, using a Quay token with global read-only superuser access, to discover every organization on the instance
2. **List teams per organization**: `GET /api/v1/organization/{orgname}` and read its `teams` map
3. **Filter to valid group references**: keep only team names that are UUID-shaped (regex match), and optionally confirm each is a real, existing Microsoft Entra ID group via a Graph API lookup. Non-UUID team names are ignored.
4. **Assign to Service Principals**: for each validated group Object ID, create an app role assignment between that group and the configured Entra service principal(s)
5. **Remove stale assignments**: app role assignments that no longer correspond to any current Quay team are removed, so a deleted or renamed Quay team stops being reflected in the Entra group claim
6. **Result**: Entra knows which groups are relevant to Quay's OIDC app and includes only those groups in the JWT token

There is no membership polling, user lookups, or team-sync configuration read by this controller. Quay team membership itself is entirely out of scope; this controller only cares whether a given team (identified by its Entra group Object ID) currently exists.

## Prerequisites

- A Project Quay / Red Hat Quay deployment with Microsoft Entra ID as its OIDC identity provider
- A convention (enforced by whoever provisions Quay teams) that team names are the Microsoft Entra ID group Object ID they represent
- A Quay robot account or OAuth token with **global read-only superuser** access (`GLOBAL_READONLY_SUPER_USERS` in Quay's `config.yaml`), so the controller can enumerate every organization without being a member of each org's admin team
- Microsoft Entra ID tenant with appropriate permissions
- Microsoft Entra ID app registration(s) used for Quay OIDC authentication
- App registration for the controller with:
  - **Owner** of the Quay OIDC app registration(s)
  - `Application.ReadWrite.OwnedBy` permission (to manage applications it owns)
  - `GroupMember.Read.All` permission (to confirm referenced groups exist)

## Configuration

The controller is configured primarily through environment variables, following the same conventions as [azure-k8s-role-assigner](https://github.com/dronenb/azure-k8s-role-assigner):

- **`QUAY_API_URL`** (required): Base URL of the Quay instance's API, e.g. `https://quay.example.com/api/v1`
- **`QUAY_API_TOKEN`** (required): OAuth 2 access token or robot token with global read-only superuser scope
- **`QUAY_POLL_INTERVAL`** (optional): Interval between full reconciliation passes (default: `10m`)
- **`AZURE_SERVICE_PRINCIPALS`** (required): Comma-separated list of Object IDs (not client IDs) of the service principal(s) used for Quay OIDC authentication
- **`AZURE_APP_ROLE_ID`** (required): App role ID on the Quay OIDC app to assign groups to
- **`AZURE_TENANT_ID`** (required): Microsoft Entra tenant ID
- **`AZURE_CLIENT_ID`** / **`AZURE_CLIENT_SECRET`** / **`AZURE_FEDERATED_TOKEN_FILE`**: Credentials for the controller's own app registration (Workload Identity, federated credentials, or client secret, depending on deployment environment)

Exact configuration surface (CLI flags, Helm chart values, additional filtering options for which organizations/teams to reconcile) is still being finalized as implementation proceeds.

## Development Status

This project is in the design stage. The architecture above (REST polling against Quay's documented API, validating UUID-shaped team names as Entra group Object IDs, and reconciling those into Entra app role assignments) is settled; implementation, Helm chart, and tests have not yet landed.

## License

See [LICENSE](LICENSE) file for details.

## Contributing

Contributions are welcome! Please open an issue or pull request.
