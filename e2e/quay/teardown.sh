#!/usr/bin/env bash
set -euo pipefail
docker compose -f e2e/quay/compose.yaml down -v --remove-orphans
