#!/usr/bin/env bash
set -euo pipefail

QUAY_URL="${QUAY_URL:-http://localhost:8080}"
QUAY_ORG="${QUAY_ORG:-e2e-org}"
QUAY_TOKEN_FILE="${QUAY_TOKEN_FILE:-.e2e/quay-token}"
PRIMARY_GROUP_ID="${TEST_GROUP_PRIMARY_ID:?TEST_GROUP_PRIMARY_ID is required}"
SECONDARY_GROUP_ID="${TEST_GROUP_SECONDARY_ID:?TEST_GROUP_SECONDARY_ID is required}"
TOKEN=$(cat "$QUAY_TOKEN_FILE")

quay_api() {
  curl -fsS -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' "$@"
}

create_team() {
  local team="$1"
  quay_api -X PUT "$QUAY_URL/api/v1/organization/$QUAY_ORG/team/$team" \
    -d '{"role":"member","description":"azure-quay-role-assigner e2e"}' \
    >/dev/null || {
      # PUT is idempotent for an existing team; a rerun may return a conflict
      # depending on the Quay version.
      quay_api "$QUAY_URL/api/v1/organization/$QUAY_ORG/team/$team" >/dev/null
    }
}

create_team "$PRIMARY_GROUP_ID"
create_team "$SECONDARY_GROUP_ID"
create_team "not-an-entra-group"
# UUID-shaped but intentionally absent from the test tenant.
create_team "00000000-0000-0000-0000-000000000000"
