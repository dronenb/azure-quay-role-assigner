#!/usr/bin/env bash
set -euo pipefail

APP_NAME="${E2E_APP_NAME:-azure-quay-role-assigner-e2e-${GITHUB_RUN_ID:-local}}"
ENV_FILE="${E2E_AZURE_ENV_FILE:-.e2e/azure.env}"
mkdir -p "$(dirname "$ENV_FILE")"

APP_ROLE_ID="$(uuidgen | tr '[:upper:]' '[:lower:]')"
APP_JSON=$(mktemp)
trap 'rm -f "$APP_JSON"' EXIT
jq -n \
  --arg name "$APP_NAME" \
  --arg role "$APP_ROLE_ID" \
  '{displayName:$name,signInAudience:"AzureADMyOrg",appRoles:[{allowedMemberTypes:["User","Group"],description:"Quay OIDC group claim assignment",displayName:"Quay access",id:$role,isEnabled:true,value:"Quay.Access"}]}' \
  >"$APP_JSON"

APP=$(az rest --method POST --url 'https://graph.microsoft.com/v1.0/applications' \
  --headers Content-Type=application/json --body "@$APP_JSON")
APP_ID=$(jq -er '.appId' <<<"$APP")
APP_OBJECT_ID=$(jq -er '.id' <<<"$APP")

az ad sp create --id "$APP_ID" >/dev/null
SP_OBJECT_ID=$(az ad sp show --id "$APP_ID" --query id -o tsv)

{
  echo "E2E_APP_ID=$APP_ID"
  echo "E2E_APP_OBJECT_ID=$APP_OBJECT_ID"
  echo "E2E_SERVICE_PRINCIPAL_ID=$SP_OBJECT_ID"
  echo "AZURE_SERVICE_PRINCIPALS=$SP_OBJECT_ID"
  echo "AZURE_APP_ROLE_ID=$APP_ROLE_ID"
} >"$ENV_FILE"

cat "$ENV_FILE"
