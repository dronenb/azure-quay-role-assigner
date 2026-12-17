# End-to-end test

The e2e test uses Docker Compose for Quay, PostgreSQL, and Redis. It uses the
Azure CLI identity from `az login` locally, or GitHub Actions OIDC in CI.

```sh
docker compose -f e2e/quay/compose.yaml up -d
e2e/quay/bootstrap.sh
e2e/quay/create-teams.sh
e2e/azure-app.sh

export QUAY_API_URL=http://localhost:8080/api/v1
export QUAY_API_TOKEN="$(cat .e2e/quay-token)"
export RUN_E2E=true
set -a
. .e2e/azure.env
set +a
go test ./e2e -run '^TestControllerAgainstQuayAndAzure$' -count=1 -v
```

The scripts create an `e2e-org` organization, valid teams named after the
configured test group IDs, and ignored invalid/nonexistent group names.
`azure-app-cleanup.sh` and `quay/teardown.sh` remove the temporary resources.
