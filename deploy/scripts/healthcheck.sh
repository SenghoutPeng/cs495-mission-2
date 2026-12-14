#!/usr/bin/env bash
set -euo pipefail
# Quick health check across Central API and Storage Nodes

API_URL="${API_URL:-http://127.0.0.1:8080}"
echo "Checking Central API: ${API_URL}/healthz"
curl -fsS "${API_URL}/healthz"
echo ""

if [ -n "${PRIMARY_STORAGE_URL:-}" ] && [ -n "${PRIMARY_STORAGE_TOKEN:-}" ]; then
  echo "Checking Primary Storage..."
  curl -fsS -H "Authorization: Bearer ${PRIMARY_STORAGE_TOKEN}" "${PRIMARY_STORAGE_URL}/internal/v1/health"
  echo ""
fi
if [ -n "${SECONDARY_STORAGE_URL:-}" ] && [ -n "${SECONDARY_STORAGE_TOKEN:-}" ]; then
  echo "Checking Secondary Storage..."
  curl -fsS -H "Authorization: Bearer ${SECONDARY_STORAGE_TOKEN}" "${SECONDARY_STORAGE_URL}/internal/v1/health"
  echo ""
fi
if [ -n "${ARCHIVE_STORAGE_URL:-}" ] && [ -n "${ARCHIVE_STORAGE_TOKEN:-}" ]; then
  echo "Checking Archive Storage..."
  curl -fsS -H "Authorization: Bearer ${ARCHIVE_STORAGE_TOKEN}" "${ARCHIVE_STORAGE_URL}/internal/v1/health"
  echo ""
fi

