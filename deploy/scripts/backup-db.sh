#!/usr/bin/env bash
set -euo pipefail
# Backup PostgreSQL metadata and storage node data directories

: "${DATABASE_URL:?Set DATABASE_URL}"
BACKUP_DIR="${BACKUP_DIR:-./backups/$(date +%Y%m%d_%H%M%S)}"
mkdir -p "${BACKUP_DIR}"

echo "Backing up PostgreSQL database to ${BACKUP_DIR}/vaultsync.dump..."
pg_dump --format=custom --no-owner --file="${BACKUP_DIR}/vaultsync.dump" "${DATABASE_URL}"

if [ -d /srv/distributed-storage ]; then
  echo "Archiving local storage root..."
  tar -czf "${BACKUP_DIR}/storage-root.tar.gz" -C /srv distributed-storage
fi

echo "Backup completed: ${BACKUP_DIR}"

