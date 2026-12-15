# VaultSync — AWS Lightsail Deployment Guide (6 Servers, Ubuntu 24.04 LTS, Pure SSH)

This guide deploys **VaultSync** across **6 AWS Lightsail Ubuntu 24.04 LTS instances** by **SSHing directly into each server** (via Lightsail's browser SSH terminal or your own terminal) and setting everything up directly on each machine.

**Server #5 (Central Go API)** communicates with **Servers #2, #3, and #4** strictly **one-way over SSH (port 22)** and automatically detects each server's region from its IP. No storage daemon or auth tokens are needed on Servers #2, #3, or #4.

---

## 1. Create Your 6 Lightsail Instances (Ubuntu 24.04 LTS)

Create 6 **OS Only → Ubuntu 24.04 LTS** instances in AWS Lightsail and attach a **Static IP** to each one:

| Server | Role | Lightsail Firewall (Networking Tab) |
|---|---|---|
| **Server #1** | Web App (React + Nginx) | Allow `22`, `80` (Public) |
| **Server #2** | Primary Storage (`Main Storage`) | Allow `22` (SSH) from Server #5 IP *(and your IP while setting up)* |
| **Server #3** | Secondary Storage (`Standby Backup #1`) | Allow `22` (SSH) from Server #5 IP *(and your IP while setting up)* |
| **Server #4** | Archive Storage (`Archived Backup #2`) | Allow `22` (SSH) from Server #5 IP *(and your IP while setting up)* |
| **Server #5** | Central Go API (`Services`) | Allow `22`, `8080` (Public for Web App API calls) |
| **Server #6** | PostgreSQL Database (`User Permission & Metadata`) | Allow `5432` from Server #5 IP only, `22` |

---

## 2. Generate Your Secrets (Run on Any Server)

Run these two commands once and save the output somewhere safe — you will paste `<DB_PASSWORD>` into Server #6 & Server #5, and `<JWT_SECRET>` into Server #5:

```bash
openssl rand -hex 32   # Copy as <JWT_SECRET>
openssl rand -hex 16   # Copy as <DB_PASSWORD>
```

---

## 3. Set Up Server #6 — PostgreSQL Database

SSH into **Server #6** and run (replace `<DB_PASSWORD>` and `<SERVER5_IP>`):

```bash
sudo apt-get update -y && sudo apt-get install -y postgresql postgresql-contrib
sudo systemctl enable --now postgresql

sudo -u postgres psql -c "CREATE ROLE vaultsync WITH LOGIN PASSWORD '<DB_PASSWORD>';"
sudo -u postgres createdb -O vaultsync vaultsync

PG_VER=$(ls /etc/postgresql)
sudo sed -i "s/^#*listen_addresses.*/listen_addresses = '*'/" /etc/postgresql/${PG_VER}/main/postgresql.conf
echo "host vaultsync vaultsync <SERVER5_IP>/32 scram-sha-256" | sudo tee -a /etc/postgresql/${PG_VER}/main/pg_hba.conf
sudo systemctl restart postgresql

sudo ufw allow OpenSSH
sudo ufw allow from <SERVER5_IP> to any port 5432 proto tcp
sudo ufw --force enable
```

---

## 4. Set Up Server #5 — Central Go API (`Services`)

SSH into **Server #5** and run the steps below.

### 4.1 Install Git & Go 1.24
```bash
sudo apt-get update -y && sudo apt-get install -y git curl
curl -fsSLO https://go.dev/dl/go1.24.2.linux-amd64.tar.gz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.24.2.linux-amd64.tar.gz
rm -f go1.24.2.linux-amd64.tar.gz
export PATH=$PATH:/usr/local/go/bin
go version
```

### 4.2 Create the `vaultsync` User & One-Way SSH Keypair
Only Server #5 holds the private key so communication is strictly one-way (`Server #5 → Servers #2, #3, #4`):

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin vaultsync || true
sudo mkdir -p /etc/vaultsync /opt/vaultsync/migrations /opt/vaultsync/docs /var/lib/vaultsync/tmp
sudo chown -R vaultsync:vaultsync /opt/vaultsync /var/lib/vaultsync

sudo ssh-keygen -t ed25519 -N "" -f /etc/vaultsync/id_ed25519 -C "vaultsync-api"
sudo chown root:vaultsync /etc/vaultsync/id_ed25519 /etc/vaultsync/id_ed25519.pub
sudo chmod 640 /etc/vaultsync/id_ed25519
sudo chmod 644 /etc/vaultsync/id_ed25519.pub

# Print the public key — COPY this entire line for Servers #2, #3, and #4:
sudo cat /etc/vaultsync/id_ed25519.pub
```

### 4.3 Create `/etc/vaultsync/api.env`
Replace `<DB_PASSWORD>`, `<SERVER6_IP>`, `<JWT_SECRET>`, and `<SERVER1_IP>`:

```bash
sudo tee /etc/vaultsync/api.env >/dev/null <<'EOF'
APP_ENV=production
AUTO_MIGRATE=false
SEED_DEV_DATA=false
API_LISTEN_ADDR=0.0.0.0:8080

DATABASE_URL=postgres://vaultsync:<DB_PASSWORD>@<SERVER6_IP>:5432/vaultsync?sslmode=disable

JWT_SECRET=<JWT_SECRET>
JWT_EXPIRY_HOURS=24
COOKIE_SECURE=false
CORS_ALLOWED_ORIGINS=http://<SERVER1_IP>

MAX_UPLOAD_SIZE_BYTES=536870912
UPLOAD_TEMP_DIR=/var/lib/vaultsync/tmp
MIGRATIONS_DIR=/opt/vaultsync/migrations
OPENAPI_SPEC_PATH=/opt/vaultsync/docs/openapi.yaml

SSH_PRIVATE_KEY_PATH=/etc/vaultsync/id_ed25519
SSH_USER=ubuntu
SSH_REMOTE_DIR=/srv/distributed-storage

WORKER_POLL_INTERVAL_MS=1000
WORKER_BACKOFF_BASE_MS=2000
HEALTH_CHECK_INTERVAL_S=15
LOGIN_RATE_LIMIT_PER_MIN=10
EOF
sudo chmod 640 /etc/vaultsync/api.env && sudo chown root:vaultsync /etc/vaultsync/api.env
```

### 4.4 Clone Repo, Build, Migrate & Start the API Service
```bash
git clone https://github.com/SenghoutPeng/cs495-mission-2.git ~/vaultsync
cd ~/vaultsync

(cd backend && /usr/local/go/bin/go build -o /tmp/vaultsync-api ./cmd/api)
(cd backend && /usr/local/go/bin/go build -o /tmp/vaultsync-migrate ./cmd/migrate)

sudo mv /tmp/vaultsync-api /tmp/vaultsync-migrate /usr/local/bin/
sudo chmod 755 /usr/local/bin/vaultsync-*
sudo cp -r migrations docs /opt/vaultsync/
sudo cp deploy/systemd/vaultsync-api.service /etc/systemd/system/

# Run database migrations & seed default accounts (admin@example.com / password)
sudo bash -c 'set -a && source /etc/vaultsync/api.env && set +a && /usr/local/bin/vaultsync-migrate --migrations-dir /opt/vaultsync/migrations --seed=true --env=development'

# Start the API service and open port 8080
sudo systemctl daemon-reload
sudo systemctl enable --now vaultsync-api
sudo systemctl status vaultsync-api --no-pager

sudo ufw allow OpenSSH
sudo ufw allow 8080/tcp
sudo ufw --force enable
```

Test locally on Server #5:
```bash
curl -fsS http://127.0.0.1:8080/healthz
```

---

## 5. Set Up Servers #2, #3, and #4 — Storage Nodes

SSH into **Server #2 (Primary)**, **Server #3 (Secondary)**, and **Server #4 (Archive)** one by one, and run the exact same commands on each (replace `<PASTE_SERVER5_ID_ED25519_PUB_HERE>` with the public key you copied from Server #5, and `<SERVER5_IP>`):

```bash
sudo mkdir -p /srv/distributed-storage
sudo chown -R ubuntu:ubuntu /srv/distributed-storage

mkdir -p ~/.ssh && chmod 700 ~/.ssh
echo "<PASTE_SERVER5_ID_ED25519_PUB_HERE>" >> ~/.ssh/authorized_keys
chmod 600 ~/.ssh/authorized_keys

sudo ufw allow from <SERVER5_IP> to any port 22 proto tcp
sudo ufw allow OpenSSH
sudo ufw --force enable
```

> Because these 3 servers have **no private keys**, they can never SSH into Server #5 or into each other.

---

## 6. Set Up Server #1 — Web App (React + Nginx)

SSH into **Server #1** and run (replace `<SERVER5_IP>` with Server #5's Static IP):

```bash
# 1. Install Nginx, Git, and Node.js 22
sudo apt-get update -y && sudo apt-get install -y nginx git curl
curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -
sudo apt-get install -y nodejs

# 2. Clone repo and build the frontend (uses same-origin /api proxy via Nginx)
git clone https://github.com/SenghoutPeng/cs495-mission-2.git ~/vaultsync
cd ~/vaultsync/frontend
npm ci
VITE_API_BASE_URL="" npm run build

# 3. Deploy built files to Nginx
sudo mkdir -p /var/www/vaultsync
sudo rm -rf /var/www/vaultsync/*
sudo cp -r dist/* /var/www/vaultsync/
sudo chown -R www-data:www-data /var/www/vaultsync

# 4. Configure Nginx (proxies /api/ and /healthz to Server #5 so auth cookies stay same-origin)
sudo tee /etc/nginx/sites-available/vaultsync.conf >/dev/null <<'EOF'
server {
    listen 80 default_server;
    root /var/www/vaultsync;
    index index.html;
    client_max_body_size 512M;

    location /api/ {
        proxy_pass http://<SERVER5_IP>:8080/api/;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_request_buffering off;
        proxy_read_timeout 600s;
        proxy_send_timeout 600s;
    }

    location /healthz {
        proxy_pass http://<SERVER5_IP>:8080/healthz;
        proxy_http_version 1.1;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
EOF
sudo ln -sf /etc/nginx/sites-available/vaultsync.conf /etc/nginx/sites-enabled/default
sudo nginx -t && sudo systemctl enable --now nginx && sudo systemctl reload nginx

# 5. Firewall
sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw --force enable
```

---

## 7. Onboard Storage Nodes (Assign Primary, Secondary & Archive)

Register Servers #2, #3, and #4 by IP — VaultSync automatically detects each server's **City & Country** from its IP.

### Option A — Run Directly on Server #5 (CLI)
SSH into **Server #5** and run:
```bash
sudo bash -c '
  set -a && source /etc/vaultsync/api.env && set +a
  /usr/local/bin/vaultsync-api on_board addnode ip=<SERVER2_IP> role=primary
  /usr/local/bin/vaultsync-api on_board addnode ip=<SERVER3_IP> role=secondary
  /usr/local/bin/vaultsync-api on_board addnode ip=<SERVER4_IP> role=archive
'
```

### Option B — Directly in the Web App UI
1. Open `http://<SERVER1_IP>` in your browser and sign in:
   - **Email:** `admin@example.com`
   - **Password:** `password`
2. Go to **Storage** → **+ Add / set SSH node**.
3. Add each of the 3 servers by selecting its role (`Primary`, `Secondary`, or `Archive`) and entering its IP address, then click **Onboard node**.
   *(If you skipped Step 5's `authorized_keys` command, you can paste a one-time SSH password or `.pem` key in the optional bootstrap section so Server #5 installs its own public key automatically.)*

---

## 8. Verify & Test Your Deployment

1. **Open the Web App:** Go to `http://<SERVER1_IP>` and log in (`admin@example.com` / `password`).
2. **Check Storage Health:** Open **Storage** in the sidebar — Primary (#2), Secondary (#3), and Archive (#4) should all show **Healthy** with auto-detected regions.
3. **Test Case 1 — Folder Creation:** Create a folder in **My Files**, then check via SSH on Servers #2, #3, and #4:
   ```bash
   ls -la /srv/distributed-storage/metadata/folders
   ```
4. **Test Case 2 — Upload, Background Sync & Archive:** Upload a file and wait for the badges to show `Uploaded` → `Replicated` → `Archived`. Check via SSH:
   - Server #2 (Primary) & Server #3 (Secondary): `ls -la /srv/distributed-storage/files`
   - Server #4 (Archive): `ls -la /srv/distributed-storage/archive`
5. **Test Case 4 — Drift Repair (`Sync` Button):** SSH into **Server #3 (Secondary)** and delete the replicated file:
   ```bash
   rm -f /srv/distributed-storage/files/*
   ```
   Click **Sync** in the Web UI — Server #3 should automatically be repaired from Primary.
6. **Test Case 3 — Delete & Archive Recovery:** Delete the file in the Web UI. Confirm it is removed from `/srv/distributed-storage/files` on Servers #2 and #3, still preserved in `/srv/distributed-storage/archive` on Server #4, and can be restored via **Version History** (or **Show deleted files**).
