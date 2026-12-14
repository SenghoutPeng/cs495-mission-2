# Database Schema Documentation

VaultSync uses PostgreSQL (`migrations/000001_initial_schema.up.sql`) with UUID primary keys, strict foreign-key constraints, partial unique indexes for soft-deleted entities, and zero binary file content stored in the database.

## Tables

| Table | Purpose |
|---|---|
| `roles` | System roles (`admin`, `user`) seeded by the initial migration. |
| `departments` | Organizational units for grouping users and assigning folder permissions. |
| `users` | User accounts with Argon2id PHC password hashes, active status, and optional `department_id`. |
| `user_roles` | Many-to-many mapping between `users` and `roles`. |
| `folders` | Logical folder tree (`parent_id` self-FK, `owner_id`, `department_id`, `storage_key`, `is_deleted`). Partial unique indexes allow recreating names after soft deletion. |
| `folder_permissions` | Explicit ACL grants (`can_read`, `can_write`, `can_delete`, `can_manage`) scoped to either a `user_id` or `department_id`. |
| `files` | Current live file metadata (`folder_id`, `name`, `size_bytes`, `sha256_checksum`, `storage_key`, `current_version`, `upload_status`, `replication_status`, `archive_status`). |
| `file_versions` | Append-only version history (`version_number`, `original_filename`, `sha256_checksum`, `operation_type`, `performed_by`, `archive_object_key`, `archive_verified`). |
| `storage_servers` | Registry of Primary, Secondary, and Archive nodes, regions, base URLs, live health, latency, and disk capacity (`total_bytes`, `used_bytes`, `free_bytes`). Credentials are **not** stored in DB. |
| `file_tombstones` | Durable deletion markers (`primary_deleted`, `secondary_deleted`, `archive_preserved`) preventing deleted files from ever being resurrected during synchronization. |
| `replication_tasks` | Durable PostgreSQL job queue (`FOR UPDATE SKIP LOCKED`) with exponential backoff (`attempts`, `max_attempts`, `next_retry_at`, `idempotency_key`). |
| `synchronization_runs` | Audit summary for each manual/scheduled sync execution (`checked_items`, `repaired_items`, `failed_items`, `status`). |
| `synchronization_items` | Per-entity reconciliation trace (`verify_checksum`, `repair_secondary`, `heal_primary`, `enforce_tombstone`, `purge_orphan_object`). |
| `audit_logs` | Immutable trail of authentication, file/folder, permission, user, and sync actions with caller IP and JSON details. |

