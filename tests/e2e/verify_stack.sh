#!/usr/bin/env bash
set -euo pipefail
# End-to-end verification of Test Cases 1-4 against the live 6-container Docker Compose stack.

WEB_URL="${WEB_URL:-http://localhost:3000}"

echo "=== VaultSync Live 6-Container E2E Verification ==="

# Wait for Web & API health
for i in $(seq 1 30); do
  if curl -fsS "${WEB_URL}/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

curl -fsS "${WEB_URL}/healthz" >/dev/null
echo "[OK] Web proxy & Central API healthy at ${WEB_URL}"

# Login via Web Nginx proxy (/api/auth/login)
LOGIN_JSON=$(curl -fsS -X POST "${WEB_URL}/api/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"identifier":"admin@example.com","password":"password"}')

TOKEN=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])' <<< "${LOGIN_JSON}")
echo "[OK] Authenticated as admin@example.com"

# Test Case 1: Create "Private folder"
FOLDER_NAME="Private folder $(date +%s)"
FOLDER_JSON=$(curl -fsS -X POST "${WEB_URL}/api/folders" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"name\":\"${FOLDER_NAME}\"}")
FOLDER_ID=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["folder"]["id"])' <<< "${FOLDER_JSON}")

docker compose exec -T storage-primary test -f "/srv/distributed-storage/metadata/folders/${FOLDER_ID}.json"
docker compose exec -T storage-secondary test -f "/srv/distributed-storage/metadata/folders/${FOLDER_ID}.json"
docker compose exec -T storage-archive test -f "/srv/distributed-storage/metadata/folders/${FOLDER_ID}.json"
echo "[PASS] Test Case 1: Folder '${FOLDER_NAME}' (${FOLDER_ID}) exists on Primary, Secondary, and Archive"

# Test Case 2: Upload file and verify replication across Primary, Secondary, Archive
TMP_FILE=$(mktemp)
trap 'rm -f "${TMP_FILE}"' EXIT
echo "VaultSync E2E Test Payload $(date -Iseconds)" > "${TMP_FILE}"

UPLOAD_JSON=$(curl -fsS -X POST "${WEB_URL}/api/files/upload?folder_id=${FOLDER_ID}" \
  -H "Authorization: Bearer ${TOKEN}" \
  -F "file=@${TMP_FILE};filename=e2e-demo.txt")
FILE_ID=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["file"]["id"])' <<< "${UPLOAD_JSON}")
STORAGE_KEY=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["file"]["storage_key"])' <<< "${UPLOAD_JSON}")

# Wait for async worker replication
for i in $(seq 1 20); do
  FILE_STATE=$(curl -fsS -H "Authorization: Bearer ${TOKEN}" "${WEB_URL}/api/files/${FILE_ID}")
  REP=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["file"]["replication_status"])' <<< "${FILE_STATE}")
  ARC=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["file"]["archive_status"])' <<< "${FILE_STATE}")
  if [ "${REP}" = "replicated" ] && [ "${ARC}" = "archived" ]; then
    break
  fi
  sleep 0.5
done

[ "${REP}" = "replicated" ] && [ "${ARC}" = "archived" ]
docker compose exec -T storage-primary test -f "/srv/distributed-storage/files/${STORAGE_KEY}"
docker compose exec -T storage-secondary test -f "/srv/distributed-storage/files/${STORAGE_KEY}"
VERSIONS_JSON=$(curl -fsS -H "Authorization: Bearer ${TOKEN}" "${WEB_URL}/api/files/${FILE_ID}/versions")
VER_ID=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["versions"][0]["id"])' <<< "${VERSIONS_JSON}")
docker compose exec -T storage-archive test -f "/srv/distributed-storage/archive/${FILE_ID}/${VER_ID}"
echo "[PASS] Test Case 2: File uploaded, replicated to Secondary, and archived on Archive"

# Test Case 4 (before delete): Corrupt Secondary copy and run Sync
docker compose exec -T storage-secondary sh -c "echo 'corrupt' > /srv/distributed-storage/files/${STORAGE_KEY}"
SYNC_JSON=$(curl -fsS -X POST "${WEB_URL}/api/sync" -H "Authorization: Bearer ${TOKEN}")
REPAIRED=$(python3 -c 'import sys,json; print(json.load(sys.stdin)["run"]["repaired_items"])' <<< "${SYNC_JSON}")
[ "${REPAIRED}" -ge 1 ]
DIFF_CHECK=$(diff -u <(docker compose exec -T storage-primary cat "/srv/distributed-storage/files/${STORAGE_KEY}") <(docker compose exec -T storage-secondary cat "/srv/distributed-storage/files/${STORAGE_KEY}"))
echo "[PASS] Test Case 4: Sync repaired Secondary drift and converged SHA-256 with Primary"

# Test Case 3: Delete file -> removed from Primary & Secondary, preserved in Archive
curl -fsS -X DELETE -H "Authorization: Bearer ${TOKEN}" "${WEB_URL}/api/files/${FILE_ID}" >/dev/null
if docker compose exec -T storage-primary test -f "/srv/distributed-storage/files/${STORAGE_KEY}"; then
  echo "FAIL: file still on primary after delete" >&2
  exit 1
fi
if docker compose exec -T storage-secondary test -f "/srv/distributed-storage/files/${STORAGE_KEY}"; then
  echo "FAIL: file still on secondary after delete" >&2
  exit 1
fi
docker compose exec -T storage-archive test -f "/srv/distributed-storage/archive/${FILE_ID}/${VER_ID}"
echo "[PASS] Test Case 3: Live copies deleted on Primary & Secondary; Archive historical copy preserved"

echo "=== ALL E2E CHECKS PASSED ==="

