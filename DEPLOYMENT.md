# VaultSync — AWS Lightsail Deployment Guide (6 Servers, Ubuntu 24.04 LTS, Pure SSH)

This guide deploys **VaultSync** across **6 AWS Lightsail Ubuntu 24.04 LTS instances** where **Server #5 (Central Go API) communicates with Servers #2, #3, and #4 strictly over SSH (port 22)** and **automatically detects each server's region from its IP**.

No storage daemon (`storage-service`) or storage auth tokens are needed on Servers #2, #3, or #4 — just plain Ubuntu 24.04 with SSH!

---

## 1. Create Your 6 Lightsail Instances (Ubuntu 24.04 LTS)

Create 6 **OS Only → Ubuntu 24.04 LTS** instances in AWS Lightsail and attach a **Static IP** to each one:

| Server | Role | Lightsail Firewall (Networking Tab) |
|---|---|---|
| **Server #1** | Web App (React + Nginx) | Allow `22`, `80` (Public) |
| **Server #2** | Primary Storage (Ubuntu + `/srv/distributed-storage`) | **Allow `22` (SSH) from Server #5 IP only** *(plus your laptop IP while setting up)* |
| **Server #3** | Secondary Storage (Ubuntu + `/srv/distributed-storage`) | **Allow `22` (SSH) from Server #5 IP only** *(plus your laptop IP while setting up)* |
| **Server #4** | Archive Storage (Ubuntu + `/srv/distributed-storage`) | **Allow `22` (SSH) from Server #5 IP only** *(plus your laptop IP while setting up)* |
| **Server #5** | Central Go API (`vaultsync-api`) | Allow `22`, `8080` (Public for Web App API calls) |
| **Server #6** | PostgreSQL Database | **Allow `5432` from Server #5 IP only**, `22` |

---

## 2. Generate Your Secrets (Run Once on Your Laptop)

```bash
openssl rand -hex 32   # JWT_SECRET
openssl rand -hex 16   # DB_PASSWORD
```

---

## 3. Set Up the 6 Servers

### A. Server #6 — PostgreSQL Database
SSH into Server #6 (`ssh -i ~/Downloads/LightsailKey.pem ubuntu@<SERVER6_IP>`) and run:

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

### B. Server #5 — Central Go API (Generate One-Way SSH Key)
SSH into Server #5 (`ssh -i ~/Downloads/LightsailKey.pem ubuntu@<SERVER5_IP>`):

1. Create the `vaultsync` user and generate a **dedicated SSH keypair** on Server #5 so **only Server #5** holds the private key (one-way communication: `API → Storage`):
   ```bash
   sudo useradd --system --no-create-home --shell /usr/sbin/nologin vaultsync || true
   sudo mkdir -p /etc/vaultsync /opt/vaultsync/migrations /opt/vaultsync/docs /var/lib/vaultsync/tmp
   sudo chown -R vaultsync:vaultsync /opt/vaultsync /var/lib/vaultsync

   sudo ssh-keygen -t ed25519 -N "" -f /etc/vaultsync/id_ed25519 -C "vaultsync-api"
   sudo chown root:vaultsync /etc/vaultsync/id_ed25519 /etc/vaultsync/id_ed25519.pub
   sudo chmod 640 /etc/vaultsync/id_ed25519
   sudo chmod 644 /etc/vaultsync/id_ed25519.pub

   # Print the public key — copy this line for Servers #2, #3, and #4:
   sudo cat /etc/vaultsync/id_ed25519.pub
   ```

2. Create `/etc/vaultsync/api.env` (no storage tokens or regions needed!):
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

   sudo ufw allow OpenSSH
   sudo ufw allow 8080/tcp
   sudo ufw --force enable
   ```

---

### C. Servers #2, #3, #4 — Storage Nodes (Public Key Only, One-Way SSH)
On **each** of Servers #2, #3, and #4, create `/srv/distributed-storage` and add **only Server #5's public key** (`id_ed25519.pub`) to `~/.ssh/authorized_keys`. Because these servers have **no private keys**, they cannot SSH into Server #5 or into each other:

```bash
sudo mkdir -p /srv/distributed-storage
sudo chown -R ubuntu:ubuntu /srv/distributed-storage

mkdir -p ~/.ssh && chmod 700 ~/.ssh
echo "<PASTE_SERVER5_ID_ED25519_PUB_HERE>" >> ~/.ssh/authorized_keys
chmod 600 ~/.ssh/authorized_keys

# Allow SSH from Server #5 (plus OpenSSH if you also manage from your laptop)
sudo ufw allow from <SERVER5_IP> to any port 22 proto tcp
sudo ufw allow OpenSSH
sudo ufw --force enable
```

---

### D. Server #1 — Web App (Nginx)
SSH into Server #1 (`ssh -i ~/Downloads/LightsailKey.pem ubuntu@<SERVER1_IP>`):

```bash
sudo apt-get update -y && sudo apt-get install -y nginx
sudo mkdir -p /var/www/vaultsync
sudo chown -R ubuntu:www-data /var/www/vaultsync

sudo tee /etc/nginx/sites-available/vaultsync.conf >/dev/null <<'EOF'
server {
    listen 80 default_server;
    root /var/www/vaultsync;
    index index.html;
    client_max_body_size 512M;

    location / {
        try_files $uri $uri/ /index.html;
    }
}
EOF
sudo ln -sf /etc/nginx/sites-available/vaultsync.conf /etc/nginx/sites-enabled/default
sudo nginx -t && sudo systemctl enable --now nginx && sudo systemctl reload nginx

sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw --force enable
```

---

## 4. Build & Upload Code from Your Laptop

```bash
KEY=~/Downloads/LightsailKey.pem

# 1. Cross-compile Central API & Migrate binaries for Ubuntu 24.04 (linux/amd64)
mkdir -p bin/release
(cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ../bin/release/vaultsync-api ./cmd/api)
(cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ../bin/release/vaultsync-migrate ./cmd/migrate)

# 2. Build React frontend pointing to Server #5
(cd frontend && VITE_API_BASE_URL="http://<SERVER5_IP>:8080" npm ci && VITE_API_BASE_URL="http://<SERVER5_IP>:8080" npm run build)

# 3. Upload, migrate & start Central API (Server #5)
scp -i "$KEY" bin/release/vaultsync-api bin/release/vaultsync-migrate ubuntu@<SERVER5_IP>:/tmp/
scp -i "$KEY" -r migrations docs ubuntu@<SERVER5_IP>:/tmp/
scp -i "$KEY" deploy/systemd/vaultsync-api.service ubuntu@<SERVER5_IP>:/tmp/vaultsync-api.service
ssh -i "$KEY" ubuntu@<SERVER5_IP> "
  sudo mv /tmp/vaultsync-api /tmp/vaultsync-migrate /usr/local/bin/ &&
  sudo chmod 755 /usr/local/bin/vaultsync-* &&
  sudo cp -r /tmp/migrations /tmp/docs /opt/vaultsync/ &&
  sudo mv /tmp/vaultsync-api.service /etc/systemd/system/ &&
  set -a && source /etc/vaultsync/api.env && set +a &&
  sudo -E /usr/local/bin/vaultsync-migrate --migrations-dir /opt/vaultsync/migrations --seed=true --env=development &&
  sudo systemctl daemon-reload && sudo systemctl enable --now vaultsync-api
"

# 4. Upload Web App to Server #1
rsync -avz --delete -e "ssh -i $KEY" frontend/dist/ ubuntu@<SERVER1_IP>:/var/www/vaultsync/
```

---

## 5. Onboard Storage Nodes (Auto-Detects Region from IP!)

Just like Mission 1, register Servers #2, #3, and #4 by IP — VaultSync automatically detects each server's **City & Country** using `ip-api.com`:

**Option A — Via CLI on Server #5:**
```bash
ssh -i ~/Downloads/LightsailKey.pem ubuntu@<SERVER5_IP> "
  set -a && source /etc/vaultsync/api.env && set +a
  sudo -E /usr/local/bin/vaultsync-api on_board addnode ip=<SERVER2_IP> role=primary
  sudo -E /usr/local/bin/vaultsync-api on_board addnode ip=<SERVER3_IP> role=secondary
  sudo -E /usr/local/bin/vaultsync-api on_board addnode ip=<SERVER4_IP> role=archive
"
```

**Option B — Directly in the Web App UI (Auto-copies the SSH public key!):**
1. Open `http://<SERVER1_IP>` and sign in (`admin@example.com` / `password`).
2. Go to **Storage** → **+ Add / set SSH node**.
3. Pick the role (`Primary`, `Secondary`, or `Archive`), enter the server IP, and (if you haven't pasted `id_ed25519.pub` manually) enter a **one-time SSH password** or paste your **Lightsail `.pem` key** in the optional bootstrap section.
4. Click **Onboard node** — Server #5 automatically copies its public key to `~/.ssh/authorized_keys` on the storage server, creates `/srv/distributed-storage`, auto-detects the region from the IP, and verifies one-way SSH connectivity (without saving your bootstrap password or `.pem`).

---

## 6. Verify Everything Works

```bash
curl -fsS http://<SERVER5_IP>:8080/healthz
```
Then open `http://<SERVER1_IP>` in your browser!
