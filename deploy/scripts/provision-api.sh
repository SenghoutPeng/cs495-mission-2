#!/usr/bin/env bash
set -euo pipefail
# Idempotent provisioning for Central Go API Server (Server 2)

if ! id -u vaultsync >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin vaultsync
fi

mkdir -p /etc/vaultsync /opt/vaultsync/migrations /opt/vaultsync/docs /var/lib/vaultsync/tmp
chown -R vaultsync:vaultsync /opt/vaultsync /var/lib/vaultsync
chmod 750 /var/lib/vaultsync /var/lib/vaultsync/tmp

if [ ! -f /etc/vaultsync/api.env ]; then
  echo "ERROR: /etc/vaultsync/api.env is missing. Copy deploy/env/api.env.example first." >&2
  exit 1
fi
chown root:vaultsync /etc/vaultsync/api.env
chmod 640 /etc/vaultsync/api.env

set -a
source /etc/vaultsync/api.env
set +a

/usr/local/bin/vaultsync-migrate --migrations-dir /opt/vaultsync/migrations

systemctl daemon-reload
systemctl enable --now vaultsync-api
systemctl status vaultsync-api --no-pager

