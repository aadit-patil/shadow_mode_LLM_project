#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ -f .env ]]; then
  set -a
  # shellcheck disable=SC1091
  source .env
  set +a
fi

if [[ -z "${PRIMARY_MODEL_ACCESS_KEY:-}" || -z "${CANDIDATE_MODEL_ACCESS_KEY:-}" ]]; then
  echo "Missing tokens. Create .env with:"
  echo "  PRIMARY_MODEL_ACCESS_KEY=doo_v1_..."
  echo "  CANDIDATE_MODEL_ACCESS_KEY=doo_v1_..."
  exit 1
fi

CONFIG="${1:-configs/config.local.yaml}"
echo "Starting shadow-gateway with ${CONFIG}"
exec go run ./cmd/shadow-gateway -config "${CONFIG}"
