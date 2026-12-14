#!/usr/bin/env bash
set -euo pipefail
# Restore PostgreSQL metadata from a pg_dump custom archive

: "${DATABASE_URL:?Set DATABASE_URL}"
: "${BACKUP_FILE:?Set BACKUP_FILE path to vaultsync.dump}"

echo "Restoring ${BACKUP_FILE} into ${DATABASE_URL}..."
pg_restore --clean --if-exists --no-owner --dbname="${DATABASE_URL}" "${BACKUP_FILE}"
echo "Restore complete."

