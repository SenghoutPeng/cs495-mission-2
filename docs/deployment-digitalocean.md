# DigitalOcean Production Deployment Guide

This guide covers deploying VaultSync on **six DigitalOcean Ubuntu 24.04 LTS Droplets** (with storage servers in three separate regions) as well as the **five-Droplet colocated API + PostgreSQL option**.

## 1. Server Inventory Example

| Logical Server | Droplet Name | Region | Public Access |
|---|---|---|---|
| Server 1: Web App | `vaultsync-web` | `nyc3` | TCP 80, 443 (HTTPS) |
| Server 2: Central API | `vaultsync-api` | `nyc3` | TCP 80, 443 (HTTPS) |
| Server 3: PostgreSQL | `vaultsync-db` | `nyc3` | **Private VPC only** (TCP 5432 from API IP) |
| Server 4: Primary Storage | `vaultsync-storage-primary` | `nyc3` | **Private/Firewall only** (TCP 8090 from API IP) |
| Server 5: Secondary Storage | `vaultsync-storage-secondary` | `sfo3` | **Private/Firewall only** (TCP 8090 from API IP) |
| Server 6: Archive Storage | `vaultsync-storage-archive` | `fra1` | **Private/Firewall only** (TCP 8090 from API IP) |

> **Alternative 5-Server Deployment (Colocated API + DB)**: Provision `vaultsync-api` with PostgreSQL installed locally, run `deploy/scripts/provision-db.sh` on `vaultsync-api` listening on `127.0.0.1`, and set `DATABASE_URL=postgres://vaultsync:<password>@127.0.0.1:5432/vaultsync?sslmode=disable` in `/etc/vaultsync/api.env`. No code changes are required.

## 2. Step-by-Step Provisioning

1. **Generate Strong Secrets (never reuse dev defaults)**:
   ```bash
   openssl rand -hex 32   # JWT_SECRET
   openssl rand -hex 24   # PRIMARY_STORAGE_TOKEN
   openssl rand -hex 24   # SECONDARY_STORAGE_TOKEN
   openssl rand -hex 24   # ARCHIVE_STORAGE_TOKEN
   openssl rand -base64 24 # PostgreSQL vaultsync user password
   ```
2. **Database Server (`vaultsync-db`)**:
   - Copy `deploy/scripts/provision-db.sh` and `deploy/firewall/ufw-db.sh`.
   - Run `API_SERVER_IP=<API_IP> DB_PASSWORD=<SECRET> bash provision-db.sh`.
   - Apply firewall: `API_SERVER_IP=<API_IP> bash ufw-db.sh`.
3. **Storage Servers (`primary` in `nyc3`, `secondary` in `sfo3`, `archive` in `fra1`)**:
   - Build `storage-service` binary (`GOOS=linux GOARCH=amd64 go build -o storage-service ./cmd/storage`).
   - Copy `deploy/env/storage-<role>.env.example` to `/etc/vaultsync/storage.env` and populate `STORAGE_AUTH_TOKEN` and `STORAGE_REGION`.
   - Run `bash deploy/scripts/provision-storage.sh` and `API_SERVER_IP=<API_IP> bash deploy/firewall/ufw-storage.sh`.
   - For cross-region storage nodes (`sfo3`, `fra1`), enable TLS via Caddy/Nginx reverse proxy or WireGuard/VPC tunnel between `vaultsync-api` and storage nodes so Bearer tokens never traverse the internet in plaintext.
4. **Central API Server (`vaultsync-api`)**:
   - Build `vaultsync-api` and `vaultsync-migrate`.
   - Copy `deploy/env/api.env.example` to `/etc/vaultsync/api.env`, setting `APP_ENV=production`, `SEED_DEV_DATA=false`, `COOKIE_SECURE=true`, `DATABASE_URL`, `JWT_SECRET`, and the three storage URLs + tokens.
   - Run `vaultsync-migrate --migrations-dir /opt/vaultsync/migrations` and create your first production admin user via `POST` or SQL/CLI before disabling initial setup.
   - Run `bash deploy/scripts/provision-api.sh`, configure `deploy/nginx/vaultsync-api.conf` (or `deploy/caddy/Caddyfile`), obtain Let's Encrypt TLS certificates (`certbot --nginx -d api.yourdomain.com`), and run `bash deploy/firewall/ufw-api.sh`.
5. **Web Application Server (`vaultsync-web`)**:
   - Build frontend with `VITE_API_BASE_URL=https://api.yourdomain.com` (`npm run build`).
   - Run `bash deploy/scripts/provision-web.sh`, configure `deploy/nginx/vaultsync-web.conf`, issue Let's Encrypt TLS (`certbot --nginx -d app.yourdomain.com`), and run `bash deploy/firewall/ufw-web.sh`.

