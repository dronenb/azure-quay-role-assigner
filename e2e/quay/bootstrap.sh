#!/usr/bin/env bash
set -euo pipefail

QUAY_URL="${QUAY_URL:-http://localhost:8080}"
QUAY_USERNAME="${QUAY_USERNAME:-admin}"
QUAY_PASSWORD="${QUAY_PASSWORD:-admin-password}"
QUAY_EMAIL="${QUAY_EMAIL:-admin@example.com}"
QUAY_ORG="${QUAY_ORG:-e2e-org}"
QUAY_TOKEN_FILE="${QUAY_TOKEN_FILE:-.e2e/quay-token}"

mkdir -p "$(dirname "$QUAY_TOKEN_FILE")"
rm -f "$QUAY_TOKEN_FILE" .e2e/quay-cookies

for attempt in $(seq 1 60); do
  if curl -fsS "$QUAY_URL/health/instance" >/dev/null; then
    break
  fi
  if [[ "$attempt" == 60 ]]; then
    echo "Quay did not become healthy" >&2
    docker compose -f e2e/quay/compose.yaml logs quay >&2 || true
    exit 1
  fi
  sleep 5
done

# API v1's user creation endpoint is marked internal because it is intended
# for the UI, but it is the supported local-development bootstrap path. It
# returns an authenticated session cookie for the newly-created user.
curl -fsS -c .e2e/quay-cookies -b .e2e/quay-cookies \
  -H 'Content-Type: application/json' \
  -H 'X-Requested-With: XMLHttpRequest' \
  -X POST "$QUAY_URL/api/v1/user/" \
  -d "$(jq -cn --arg username "$QUAY_USERNAME" --arg password "$QUAY_PASSWORD" --arg email "$QUAY_EMAIL" \
    '{username:$username,password:$password,email:$email}')" >/tmp/quay-user.json || {
  # A rerun is allowed when the named user already exists; continue to the
  # sign-in path below in that case.
  true
}

# Establish a fresh authenticated session. Quay's signin endpoint expects a
# form post and returns the session cookie used by subsequent API requests.
curl -fsS -c .e2e/quay-cookies -b .e2e/quay-cookies \
  -H 'Content-Type: application/json' \
  -H 'X-Requested-With: XMLHttpRequest' \
  -X POST "$QUAY_URL/api/v1/signin" \
  -d "$(jq -cn --arg username "$QUAY_USERNAME" --arg password "$QUAY_PASSWORD" \
    '{username:$username,password:$password}')" >/tmp/quay-signin.json

# Mint a Quay application token for the controller. The token is written only
# to the runner workspace and is consumed by the e2e process.
TOKEN_JSON=$(curl -fsS -c .e2e/quay-cookies -b .e2e/quay-cookies \
  -H 'Content-Type: application/json' \
  -H 'X-Requested-With: XMLHttpRequest' \
  -X POST "$QUAY_URL/api/v1/user/apptoken" \
  -d '{"title":"azure-quay-role-assigner-e2e"}')
echo "$TOKEN_JSON" | jq -er '.token.token_code' >"$QUAY_TOKEN_FILE"

# Create the test organization (idempotently tolerate an existing org).
curl -fsS -c .e2e/quay-cookies -b .e2e/quay-cookies \
  -H 'Content-Type: application/json' \
  -H 'X-Requested-With: XMLHttpRequest' \
  -X POST "$QUAY_URL/api/v1/organization/" \
  -d "$(jq -cn --arg name "$QUAY_ORG" --arg email "$QUAY_EMAIL" '{name:$name,email:$email}')" \
  >/tmp/quay-org.json || true

# The caller creates teams after it knows which Entra group IDs to use. Export
# the session cookie for the helper script and avoid returning credentials in
# normal command output.
cp .e2e/quay-cookies .e2e/quay-cookies.export
