#!/usr/bin/env bash
set -euo pipefail
# Firewall for Server 1 (Web Application)
ufw default deny incoming
ufw default allow outgoing
ufw allow OpenSSH
ufw allow 80/tcp
ufw allow 443/tcp
ufw --force enable
ufw status verbose

