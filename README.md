# VaultSync — Distributed File Storage and Synchronization System

VaultSync is a full-stack, six-server distributed file storage, replication, versioning, and synchronization platform built with **React + TypeScript + Vite + Tailwind CSS**, **Go (REST API, replication worker, sync engine, and filesystem storage nodes)**, and **PostgreSQL**.

---

## 1. Architecture Overview

VaultSync is designed for six independent DigitalOcean Ubuntu LTS servers (or five servers when colocating the Go API and PostgreSQL without any code changes).

```mermaid
flowchart TB
    Browser["User Browser"] -->|HTTPS| Web["Server 1: Web App\n(React + Vite + Nginx)"]
    Web -->|HTTPS /api/*| API["Server 2: Central API & Orchestrator\n(Go REST + Worker + Sync Engine)"]
    API -->|SQL / pgxpool| DB["Server 3: PostgreSQL\n(Metadata, ACLs, Checksums, Tasks, Audit)"]
    API -->|Bearer + Stream| Primary["Server 4: Primary Storage\n(Region: nyc3 — Active Files)"]
    API -->|Bearer + Stream| Secondary["Server 5: Secondary Storage\n(Region: sfo3 — Live Replica)"]
    API -->|Bearer + Stream| Archive["Server 6: Archive Storage\n(Region: fra1 — Immutable History)"]
```

### Server Responsibilities

| Server | Technology | Responsibilities |
|---|---|---|
| **Server 1: Web Application** | React, TypeScript, Vite, Tailwind CSS | Login UI, folder/file browser, drag-and-drop streaming upload progress, version history & restore, manual Sync button, storage health, permissions, users, audit logs. Never holds DB or storage credentials. |
| **Server 2: Central API & Orchestrator** | Go (`chi`, `pgx`, `slog`) | Authentication (Argon2id + HttpOnly JWT + CSRF), RBAC & folder ACL enforcement, streaming uploads/downloads, SHA-256 verification, durable replication worker, storage health monitor, manual synchronization engine. |
| **Server 3: Database Server** | PostgreSQL 16 | Users, roles, departments, folder tree, folder permissions, file metadata, SHA-256 checksums, immutable version records, durable replication queue, sync runs/items, tombstones, audit logs. Stores **zero** file binary content. |
| **Server 4: Primary Storage** | Go `storage-service` | Authoritative live file & folder store (`/srv/distributed-storage/files`). Atomic temp-write + `fsync` + `rename`, SHA-256 validation, disk stats. |
| **Server 5: Secondary Storage** | Go `storage-service` | Live replica converging to Primary state via durable async replication and manual Sync reconciliation. |
| **Server 6: Archive Storage** | Go `storage-service` | Immutable historical store (`/srv/distributed-storage/archive/<file_id>/<version_id>`). Rejects deletions (`403`) and mismatched overwrites (`409`). |

> **Alternative 5-Server Deployment (Colocated API + PostgreSQL):** Set `DATABASE_URL=postgres://vaultsync:<password>@127.0.0.1:5432/vaultsync?sslmode=disable` on Server 2 and run PostgreSQL bound to `127.0.0.1`. No code changes are needed.

---

## 2. Synchronization & Replication Workflows

### Upload, Replication, and Archival Sequence

```mermaid
sequenceDiagram
    actor User
    participant Web as Web App
    participant API as Central Go API
    participant DB as PostgreSQL
    participant Pri as Primary Storage
    participant Sec as Secondary Storage
    participant Arc as Archive Storage

    User->>Web: Drag & drop file into folder
    Web->>API: POST /api/files/upload (multipart stream + CSRF)
    API->>API: Stream to temp file & compute SHA-256
    alt Replacing existing file
        API->>Arc: Ensure previous version archived & verified
    end
    API->>Pri: PUT /internal/v1/objects/{key} (X-Expected-SHA256)
    Pri-->>API: 201 Created (atomic commit verified)
    API->>DB: TX: upsert files, insert file_versions, enqueue replicate_file & archive_file
    API-->>Web: 201 Created (upload=uploaded, replication=pending)
    API->>Sec: Async Worker: stream Primary -> Secondary + verify SHA-256
    Sec-->>API: Verified
    API->>Arc: Async Worker: stream Primary -> Archive + verify SHA-256
    Arc-->>API: Verified
    API->>DB: Mark replication_status=replicated, archive_status=archived
```

### Delete & Tombstone Preservation

1. Backend verifies `can_delete` permission on the file's folder.
2. Backend verifies the current version exists on **Archive Storage** (streaming it to Archive first if missing; refusing deletion with `503` if Archive is unreachable).
3. In PostgreSQL: marks `files.is_deleted = TRUE`, cancels any pending `replicate_file` tasks, inserts a `file_tombstones` record, and enqueues `delete_file` for Secondary.
4. Deletes the live blob from **Primary** and propagates deletion to **Secondary**.
5. **Archive** historical versions remain downloadable and restorable (restoring creates a brand-new current version without modifying past records).

### Manual Synchronization (`Sync` Button)

When an administrator clicks **Sync**:
1. Creates a `synchronization_runs` record.
2. Enforces all `file_tombstones` on Primary and Secondary so deleted files never reappear.
3. Reconciles active folders across Primary, Secondary, and Archive; removes orphan folders from Primary/Secondary.
4. Verifies SHA-256 checksums of all active files on Primary and Secondary:
   - Missing/corrupted Secondary replicas are repaired by streaming from Primary.
   - Missing/corrupted Primary copies self-heal from verified Secondary or Archive snapshots.
   - Orphan live objects on Primary/Secondary are purged.
5. Ensures current file versions exist on Archive without ever deleting or overwriting historical archive records.
6. Records detailed `synchronization_items` and returns the final report.

---

## 3. Repository Structure

```text
.
├── migrations/              # PostgreSQL schema & rollback SQL
├── storage-service/         # Server 4, 5, 6 Go binary & Dockerfile
├── backend/                 # Server 2 Central Go API, worker, sync engine & Dockerfile
├── frontend/                # Server 1 React + TypeScript + Vite SPA & Nginx Dockerfile
├── docs/                    # OpenAPI spec, architecture, schema, DO deployment & demo guide
├── deploy/                  # Env templates, systemd units, Nginx/Caddy configs, UFW & scripts
├── tests/                   # Go distributed integration suite & live Docker e2e script
├── docker-compose.yml       # Full 6-container local development environment
└── Makefile
```

---

## 4. Prerequisites

- **Local Development:** Docker + Docker Compose v2, Go `1.24+`, Node.js `22+` / `npm`
- **Production (DigitalOcean):** 5 or 6 Ubuntu 22.04/24.04 LTS Droplets, SSH access, domain DNS records for `app.*` and `api.*`, Nginx or Caddy with Let's Encrypt TLS.

---

## 5. Local Development & Quick Start

Start all six containers (PostgreSQL, Primary, Secondary, Archive, Central API, Web UI):

```bash
make dev
```

Or directly:

```bash
mkdir -p data/primary data/secondary data/archive
docker compose up -d --build
```

Access the application:
- **Web App (and proxied `/api/*`):** `http://localhost:3000`
- **Central API Health (direct):** `http://localhost:8081/healthz`
- **Interactive API Docs (Swagger UI):** `http://localhost:3000/api/docs` (or `http://localhost:8081/api/docs`)
- **PostgreSQL (host port):** `localhost:5433`

### Development-Only Seeded Accounts
Seeded **only** when `APP_ENV=development` and `SEED_DEV_DATA=true` (blocked in production):
- **Administrator:** `admin@example.com` / `password`
- **Normal User:** `user@example.com` / `password` (has access to `Shared Documents`)

---

## 6. Environment Variables

See `deploy/env/*.env.example` for full templates:

- **Central API (`api.env.example`):** `APP_ENV`, `API_LISTEN_ADDR`, `DATABASE_URL`, `JWT_SECRET` (min 32 chars), `COOKIE_SECURE`, `CORS_ALLOWED_ORIGINS`, `MAX_UPLOAD_SIZE_BYTES`, `PRIMARY_STORAGE_{NAME,REGION,URL,TOKEN}`, `SECONDARY_STORAGE_{NAME,REGION,URL,TOKEN}`, `ARCHIVE_STORAGE_{NAME,REGION,URL,TOKEN}`, `WORKER_POLL_INTERVAL_MS`, `WORKER_BACKOFF_BASE_MS`, `HEALTH_CHECK_INTERVAL_S`, `LOGIN_RATE_LIMIT_PER_MIN`.
- **Storage Nodes (`storage-*.env.example`):** `STORAGE_NODE_NAME`, `STORAGE_ROLE` (`primary`|`secondary`|`archive`), `STORAGE_REGION`, `STORAGE_ROOT`, `STORAGE_LISTEN_ADDR`, `STORAGE_AUTH_TOKEN` (min 16 chars), `MAX_FILE_SIZE_BYTES`.
- **Frontend (`frontend.env.example`):** `VITE_API_BASE_URL`.

---

## 7. Production Deployment (DigitalOcean)

See [docs/deployment-digitalocean.md](docs/deployment-digitalocean.md) for full step-by-step instructions covering:
- SSH key setup and Droplet provisioning across regions (`nyc3`, `sfo3`, `fra1`)
- UFW firewalls (`deploy/firewall/ufw-*.sh`) isolating PostgreSQL (`5432`) and Storage Nodes (`8090`) to the Central API IP only
- systemd hardening (`deploy/systemd/vaultsync-*.service`)
- Nginx & Caddy TLS reverse-proxy configs (`deploy/nginx/`, `deploy/caddy/`)
- Automated deployment (`deploy/scripts/deploy-all.sh`) and DB/storage backup & restore (`deploy/scripts/backup-db.sh`, `restore-db.sh`)

---

## 8. Testing & Verification

```bash
# 1. Unit tests & static checks (Storage, Backend, Frontend)
make test-unit
make lint

# 2. Distributed integration tests (real PostgreSQL + 3 HTTP storage nodes + backend API)
# Requires PostgreSQL running (e.g., via `make dev`)
make test-integration

# 3. End-to-end verification of Test Cases 1-4 against the live 6-container stack
make e2e
```

For step-by-step manual UI demonstration of Test Cases 1–4, see [docs/demo-guide.md](docs/demo-guide.md).

---

## 9. Security Considerations

- Passwords hashed with **Argon2id** (`m=64MiB, t=3, p=2`); never stored or logged in plaintext.
- Browser sessions use **HttpOnly + SameSite=Lax** cookies (`Secure=true` in production) with **CSRF double-submit** validation (`X-CSRF-Token`) and sliding-window **login rate limiting**.
- Storage nodes validate keys against `^[a-zA-Z0-9_-]{1,128}$` and enforce `filepath.Rel` root containment (`safepath.ResolveUnder`), preventing path traversal.
- Storage nodes require constant-time Bearer authentication and should never be exposed publicly.
- Archive storage enforces immutability at the storage-node layer (`403` on delete, `409` on hash mismatch overwrite).

---

## 10. Troubleshooting

- **Upload fails with 413 Request Entity Too Large:** Check both `MAX_UPLOAD_SIZE_BYTES` on the API/storage nodes and `client_max_body_size` in Nginx (`512M` by default).
- **Replication stays `pending` or `failed`:** Inspect **Storage Servers** page to confirm Secondary/Archive nodes are healthy, then click **Retry Failed Tasks** or **Run Full Sync** in **Synchronization Center**.
- **PostgreSQL connection refused:** Verify `DATABASE_URL` host/port and that `ufw-db.sh` permits the Central API server IP on port `5432`.

