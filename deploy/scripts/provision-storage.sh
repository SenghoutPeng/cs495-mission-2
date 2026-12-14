#!/usr/bin/env bash
set -euo pipefail
# Idempotent provisioning for Primary, Secondary, or Archive Storage Node

if ! id -u vaultsync >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin vaultsync
fi

mkdir -p /etc/vaultsync /srv/distributed-storage
chown -R vaultsync:vaultsync /srv/distributed-storage
chmod 750 /srv/distributed-storage

if [ ! -f /etc/vaultsync/storage.env ]; then
  echo "ERROR: /etc/vaultsync/storage.env is missing. Copy an example from deploy/env/ first." >&2
  exit 1
fi
chown root:vaultsync /etc/vaultsync/storage.env
chmod 640 /etc/vaultsync/storage.env

if [ ! -f /usr/local/bin/storage-service ]; then
  echo "ERROR: /usr/local/bin/storage-service binary not found. Copy the compiled binary first." >&2
  exit 1
fi
chmod 755 /usr/local/bin/storage-service

systemctl daemon-reload
systemctl enable --now vaultsync-storage
systemctl status vaultsync-storage --no-pager

