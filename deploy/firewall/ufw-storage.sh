#!/usr/bin/env bash
set -euo pipefail
# Firewall for Servers 4, 5, 6 (Storage Nodes) - NEVER expose 8090 publicly
: "${API_SERVER_IP:?Set API_SERVER_IP to the Central API VPS IP}"

ufw default deny incoming
ufw default allow outgoing
ufw allow OpenSSH
ufw allow from "${API_SERVER_IP}" to any port 8090 proto tcp
ufw --force enable
ufw status verbose

