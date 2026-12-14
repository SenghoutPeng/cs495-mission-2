#!/usr/bin/env bash
set -euo pipefail
# Cross-compile Go binaries, build React bundle, and deploy via SSH to DigitalOcean VPS nodes.
# Required environment variables:
#   WEB_HOST, API_HOST, PRIMARY_HOST, SECONDARY_HOST, ARCHIVE_HOST
# Optional:
#   SSH_USER (default root), VITE_API_BASE_URL (default https://api.vaultsync.example.com)

: "${WEB_HOST:?Set WEB_HOST}"
: "${API_HOST:?Set API_HOST}"
: "${PRIMARY_HOST:?Set PRIMARY_HOST}"
: "${SECONDARY_HOST:?Set SECONDARY_HOST}"
: "${ARCHIVE_HOST:?Set ARCHIVE_HOST}"

SSH_USER="${SSH_USER:-root}"
VITE_API_BASE_URL="${VITE_API_BASE_URL:-https://api.vaultsync.example.com}"

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BUILD_DIR="${ROOT_DIR}/bin/release"
mkdir -p "${BUILD_DIR}"

echo "[1/5] Cross-compiling Go binaries for linux/amd64..."
(cd "${ROOT_DIR}/storage-service" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "${BUILD_DIR}/storage-service" ./cmd/storage)
(cd "${ROOT_DIR}/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "${BUILD_DIR}/vaultsync-api" ./cmd/api)
(cd "${ROOT_DIR}/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "${BUILD_DIR}/vaultsync-migrate" ./cmd/migrate)

echo "[2/5] Building frontend static bundle..."
(cd "${ROOT_DIR}/frontend" && VITE_API_BASE_URL="${VITE_API_BASE_URL}" npm ci && VITE_API_BASE_URL="${VITE_API_BASE_URL}" npm run build)

deploy_storage() {
  local host="$1"
  echo "[3/5] Deploying storage-service to ${host}..."
  scp "${BUILD_DIR}/storage-service" "${SSH_USER}@${host}:/usr/local/bin/storage-service.new"
  scp "${ROOT_DIR}/deploy/systemd/vaultsync-storage.service" "${SSH_USER}@${host}:/etc/systemd/system/vaultsync-storage.service"
  scp "${ROOT_DIR}/deploy/scripts/provision-storage.sh" "${SSH_USER}@${host}:/tmp/provision-storage.sh"
  ssh "${SSH_USER}@${host}" "mv /usr/local/bin/storage-service.new /usr/local/bin/storage-service && chmod 755 /usr/local/bin/storage-service && bash /tmp/provision-storage.sh"
}

deploy_storage "${PRIMARY_HOST}"
deploy_storage "${SECONDARY_HOST}"
deploy_storage "${ARCHIVE_HOST}"

echo "[4/5] Deploying Central API to ${API_HOST}..."
scp "${BUILD_DIR}/vaultsync-api" "${SSH_USER}@${API_HOST}:/usr/local/bin/vaultsync-api.new"
scp "${BUILD_DIR}/vaultsync-migrate" "${SSH_USER}@${API_HOST}:/usr/local/bin/vaultsync-migrate.new"
scp -r "${ROOT_DIR}/migrations" "${ROOT_DIR}/docs" "${SSH_USER}@${API_HOST}:/opt/vaultsync/"
scp "${ROOT_DIR}/deploy/systemd/vaultsync-api.service" "${SSH_USER}@${API_HOST}:/etc/systemd/system/vaultsync-api.service"
scp "${ROOT_DIR}/deploy/scripts/provision-api.sh" "${SSH_USER}@${API_HOST}:/tmp/provision-api.sh"
ssh "${SSH_USER}@${API_HOST}" "mv /usr/local/bin/vaultsync-api.new /usr/local/bin/vaultsync-api && mv /usr/local/bin/vaultsync-migrate.new /usr/local/bin/vaultsync-migrate && chmod 755 /usr/local/bin/vaultsync-* && bash /tmp/provision-api.sh"

echo "[5/5] Deploying Web frontend to ${WEB_HOST}..."
rsync -avz --delete "${ROOT_DIR}/frontend/dist/" "${SSH_USER}@${WEB_HOST}:/var/www/vaultsync/"
scp "${ROOT_DIR}/deploy/scripts/provision-web.sh" "${SSH_USER}@${WEB_HOST}:/tmp/provision-web.sh"
ssh "${SSH_USER}@${WEB_HOST}" "bash /tmp/provision-web.sh"

echo "Deployment complete!"

