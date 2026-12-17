#!/usr/bin/env bash
set -euo pipefail

QUAY_API_URL="${QUAY_API_URL:-http://localhost:8080/api/v1}"
QUAY_TOKEN_FILE="${QUAY_TOKEN_FILE:-.e2e/quay-token}"
QUAY_ORG="${QUAY_ORG:-e2e-org}"
ROBOT_NAME="${QUAY_ROBOT_NAME:-controller}"
OIDC_ISSUER_URL="${OIDC_ISSUER_URL:?OIDC_ISSUER_URL is required}"
OIDC_SUBJECT="${OIDC_SUBJECT:-system:serviceaccount:azure-quay-role-assigner:azure-quay-role-assigner}"
TOKEN="$(cat "$QUAY_TOKEN_FILE")"

curl -fsS -X PUT \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  "$QUAY_API_URL/organization/$QUAY_ORG/robots/$ROBOT_NAME" \
  -d '{}' >/dev/null || true

curl -fsS -X PUT \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  "$QUAY_API_URL/organization/$QUAY_ORG/robots/$ROBOT_NAME/federation" \
  -d "$(jq -cn --arg issuer "$OIDC_ISSUER_URL" --arg subject "$OIDC_SUBJECT" \
    '[{issuer:$issuer,subject:$subject,audiences:["api://AzureADTokenExchange"],api_scopes:"super:user"}]')" >/dev/null
