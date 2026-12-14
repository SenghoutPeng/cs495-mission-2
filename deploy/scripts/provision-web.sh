#!/usr/bin/env bash
set -euo pipefail
# Idempotent provisioning for Web Application Server (Server 1)

apt-get update -y
DEBIAN_FRONTEND=noninteractive apt-get install -y nginx

mkdir -p /var/www/vaultsync
chown -R www-data:www-data /var/www/vaultsync

nginx -t
systemctl enable --now nginx
systemctl reload nginx
echo "Web server provisioned successfully."

