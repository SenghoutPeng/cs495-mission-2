#!/usr/bin/env bash
set -euo pipefail
# Firewall for Server 3 (PostgreSQL Database) - NEVER expose 5432 publicly
: "${API_SERVER_IP:?Set API_SERVER_IP to the Central API VPS IP}"

ufw default deny incoming
ufw default allow outgoing
ufw allow OpenSSH
ufw allow from "${API_SERVER_IP}" to any port 5432 proto tcp
ufw --force enable
ufw status verbose

