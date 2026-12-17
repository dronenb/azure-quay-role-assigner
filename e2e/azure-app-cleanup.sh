#!/usr/bin/env bash
set -euo pipefail
ENV_FILE="${E2E_AZURE_ENV_FILE:-.e2e/azure.env}"
if [[ -f "$ENV_FILE" ]]; then
  # shellcheck disable=SC1090
  source "$ENV_FILE"
  if [[ -n "${E2E_APP_OBJECT_ID:-}" ]]; then
    az rest --method DELETE --url "https://graph.microsoft.com/v1.0/applications/$E2E_APP_OBJECT_ID" >/dev/null || true
  fi
fi
