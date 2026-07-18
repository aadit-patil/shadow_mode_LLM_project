#!/usr/bin/env bash
# Deploy shadow-gateway to a DigitalOcean Droplet via doctl + DO Container Registry.
#
# Prerequisites:
#   doctl auth init          # once
#   docker installed locally
#   A Container Registry in DO (created once)
#   A Droplet with Docker installed
#
# Required env (or export before run):
#   DO_REGISTRY_NAME   e.g. my-registry
#   DROPLET_ID         numeric id from: doctl compute droplet list
# Optional:
#   IMAGE_TAG          default: git short sha or "latest"
#   APP_NAME           default: shadow-gateway
#   HOST_PORT          default: 8080
#   CONFIG_HOST_PATH   default: /opt/shadow-gateway/config.yaml
#   ENV_HOST_PATH      default: /opt/shadow-gateway/.env

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

APP_NAME="${APP_NAME:-shadow-gateway}"
HOST_PORT="${HOST_PORT:-8080}"
CONFIG_HOST_PATH="${CONFIG_HOST_PATH:-/opt/shadow-gateway/config.yaml}"
ENV_HOST_PATH="${ENV_HOST_PATH:-/opt/shadow-gateway/.env}"

if [[ -z "${DO_REGISTRY_NAME:-}" ]]; then
  echo "Set DO_REGISTRY_NAME (doctl registry get → Name)"
  exit 1
fi
if [[ -z "${DROPLET_ID:-}" ]]; then
  echo "Set DROPLET_ID (doctl compute droplet list)"
  exit 1
fi

if ! doctl account get >/dev/null 2>&1; then
  echo "doctl is not authenticated. Run: doctl auth init"
  exit 1
fi

if [[ -z "${IMAGE_TAG:-}" ]]; then
  if git rev-parse --short HEAD >/dev/null 2>&1; then
    IMAGE_TAG="$(git rev-parse --short HEAD)"
  else
    IMAGE_TAG="latest"
  fi
fi

IMAGE="registry.digitalocean.com/${DO_REGISTRY_NAME}/${APP_NAME}:${IMAGE_TAG}"
IMAGE_LATEST="registry.digitalocean.com/${DO_REGISTRY_NAME}/${APP_NAME}:latest"

echo "==> Registry login (local)"
doctl registry login

echo "==> Build ${IMAGE}"
docker build -t "${IMAGE}" -t "${IMAGE_LATEST}" .

echo "==> Push"
docker push "${IMAGE}"
docker push "${IMAGE_LATEST}"

if [[ -z "${DIGITALOCEAN_ACCESS_TOKEN:-}" ]]; then
  echo "Set DIGITALOCEAN_ACCESS_TOKEN (same API token used with doctl) so the Droplet can pull from DOCR."
  echo "Example: export DIGITALOCEAN_ACCESS_TOKEN=\$(grep -A1 access-token ~/.config/doctl/config.yaml | tail -1 | awk '{print \$2}')"
  echo "Or paste the token from: DigitalOcean → API → Tokens"
  exit 1
fi

echo "==> Deploy on droplet ${DROPLET_ID}"
# Expects /opt/shadow-gateway/{config.yaml,.env} already on the droplet.
doctl compute ssh "${DROPLET_ID}" --ssh-command "bash -s" <<EOF
set -euo pipefail
echo "${DIGITALOCEAN_ACCESS_TOKEN}" | docker login registry.digitalocean.com -u "${DIGITALOCEAN_ACCESS_TOKEN}" --password-stdin
docker pull ${IMAGE}
docker rm -f ${APP_NAME} 2>/dev/null || true
if [[ ! -f ${ENV_HOST_PATH} ]]; then
  echo "Missing ${ENV_HOST_PATH} on droplet (PRIMARY/CANDIDATE keys)."
  exit 1
fi
if [[ ! -f ${CONFIG_HOST_PATH} ]]; then
  echo "Missing ${CONFIG_HOST_PATH} on droplet."
  exit 1
fi
docker run -d \\
  --name ${APP_NAME} \\
  --restart unless-stopped \\
  -p ${HOST_PORT}:8080 \\
  --env-file ${ENV_HOST_PATH} \\
  -v ${CONFIG_HOST_PATH}:/app/configs/config.yaml:ro \\
  ${IMAGE}
docker ps --filter name=${APP_NAME}
curl -sf "http://127.0.0.1:${HOST_PORT}/healthz" || true
echo
echo "Deployed ${IMAGE}"
EOF

echo "==> Done"
echo "Health: curl http://<DROPLET_IP>:${HOST_PORT}/healthz"
