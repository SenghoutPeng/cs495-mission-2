# VaultSync System Architecture

## 1. Six-Logical-Server Topology

VaultSync separates concerns across six logical servers that can run on six dedicated DigitalOcean Droplets (or with API + PostgreSQL colocated on one Droplet without any code changes):

1. **Server 1 — Web Application (`web`)**: React + TypeScript + Vite SPA served by Nginx (or Caddy). Communicates exclusively with the Central API over HTTPS; never holds database or storage node credentials.
2. **Server 2 — Central API & Orchestration Service (`api`)**: Go REST API, RBAC & folder ACL enforcer, streaming upload/download coordinator, durable replication worker, health monitor, and reconciliation sync engine.
3. **Server 3 — Database Server (`postgres`)**: PostgreSQL storing users, roles, departments, logical folders, folder permissions, file metadata, SHA-256 checksums, immutable version metadata, durable replication tasks, sync runs, tombstones, and audit logs. **Never stores file bytes.**
4. **Server 4 — Primary Storage (`storage-primary`)**: Go storage node storing current active files (`files/`) and active folder structures (`files/folders/`) in Region 1 (e.g., `nyc3`).
5. **Server 5 — Secondary Storage (`storage-secondary`)**: Go storage node maintaining a live replica of Primary storage in Region 2 (e.g., `sfo3`). Automatically converged via asynchronous replication tasks and the manual Sync engine.
6. **Server 6 — Archive Storage (`storage-archive`)**: Go storage node in Region 3 (e.g., `fra1`) enforcing immutability (`403 Forbidden` on archive delete, `409 Conflict` on mismatched overwrite). Preserves historical file versions and deleted snapshots (`archive/<file_id>/<version_id>`).

## 2. Colocated Alternative (5-Server Deployment)

Per the project specification, Server 2 (Go API) and Server 3 (PostgreSQL) can be colocated on the same Linux VPS with **zero code changes**:
- Point `DATABASE_URL` in `api.env` to `postgres://vaultsync:<password>@127.0.0.1:5432/vaultsync?sslmode=disable`
- Keep PostgreSQL listening on `127.0.0.1:5432` only (no external DB firewall port needed).

## 3. Storage Layout & Security Boundaries

Each storage node initializes and strictly confines all I/O inside `STORAGE_ROOT` (default `/srv/distributed-storage`):

```text
/srv/distributed-storage/
├── files/             # Active file objects keyed by internal storage_key (obj_...)
│   └── folders/       # Active folder markers keyed by folder UUID
├── temporary/         # Atomic staging files before Sync + os.Rename
├── archive/           # Immutable snapshots: <file_id>/<version_id>
│   └── folders/       # Archived folder markers
└── metadata/          # JSON sidecar metadata for files, folders, and archives
```

- **Path traversal prevention**: All keys pass strict regex validation (`^[a-zA-Z0-9_-]{1,128}$`) and `filepath.Rel` containment checks inside `safepath.ResolveUnder`.
- **Logical vs. physical separation**: Renaming or moving a file or folder updates PostgreSQL metadata and folder JSON markers without moving large binary blobs on disk.
- **Private storage authentication**: Every `/internal/v1/*` endpoint requires a constant-time-verified `Authorization: Bearer <token>` and firewall rules allowing only the Central API IP.

