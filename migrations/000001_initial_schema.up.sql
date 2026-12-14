-- VaultSync Initial Database Schema
-- PostgreSQL 16+

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Roles
CREATE TABLE IF NOT EXISTS roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(64) NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO roles (name, description) VALUES
    ('admin', 'System administrator with full access to users, storage servers, sync, audit logs, and permissions'),
    ('user', 'Standard user with access to assigned departments and permitted folders')
ON CONFLICT (name) DO NOTHING;

-- 2. Departments
CREATE TABLE IF NOT EXISTS departments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(120) NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3. Users
CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) NOT NULL UNIQUE,
    username VARCHAR(100) NOT NULL UNIQUE,
    full_name VARCHAR(150) NOT NULL,
    password_hash TEXT NOT NULL,
    department_id UUID REFERENCES departments(id) ON DELETE SET NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    last_login_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_department_id ON users(department_id);
CREATE INDEX IF NOT EXISTS idx_users_is_active ON users(is_active);

-- 4. User Roles
CREATE TABLE IF NOT EXISTS user_roles (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, role_id)
);

CREATE INDEX IF NOT EXISTS idx_user_roles_role_id ON user_roles(role_id);

-- 5. Folders
CREATE TABLE IF NOT EXISTS folders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    parent_id UUID REFERENCES folders(id) ON DELETE RESTRICT,
    department_id UUID REFERENCES departments(id) ON DELETE SET NULL,
    owner_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    storage_key VARCHAR(128) NOT NULL UNIQUE,
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_folder_no_self_parent CHECK (parent_id IS NULL OR parent_id <> id),
    CONSTRAINT chk_folder_name_nonempty CHECK (length(trim(name)) > 0)
);

-- Enforce unique folder name per parent for active folders (handling NULL parent_id cleanly)
CREATE UNIQUE INDEX IF NOT EXISTS uq_folders_active_root_name
    ON folders (lower(name))
    WHERE parent_id IS NULL AND is_deleted = FALSE;

CREATE UNIQUE INDEX IF NOT EXISTS uq_folders_active_child_name
    ON folders (parent_id, lower(name))
    WHERE parent_id IS NOT NULL AND is_deleted = FALSE;

CREATE INDEX IF NOT EXISTS idx_folders_parent_id ON folders(parent_id) WHERE is_deleted = FALSE;
CREATE INDEX IF NOT EXISTS idx_folders_owner_id ON folders(owner_id);
CREATE INDEX IF NOT EXISTS idx_folders_department_id ON folders(department_id);

-- 6. Folder Permissions
CREATE TABLE IF NOT EXISTS folder_permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    folder_id UUID NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    department_id UUID REFERENCES departments(id) ON DELETE CASCADE,
    can_read BOOLEAN NOT NULL DEFAULT FALSE,
    can_write BOOLEAN NOT NULL DEFAULT FALSE,
    can_delete BOOLEAN NOT NULL DEFAULT FALSE,
    can_manage BOOLEAN NOT NULL DEFAULT FALSE,
    granted_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_folder_perm_subject CHECK (
        (user_id IS NOT NULL AND department_id IS NULL) OR
        (user_id IS NULL AND department_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_folder_perm_user
    ON folder_permissions (folder_id, user_id)
    WHERE user_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_folder_perm_dept
    ON folder_permissions (folder_id, department_id)
    WHERE department_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_folder_perm_user_id ON folder_permissions(user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_folder_perm_dept_id ON folder_permissions(department_id) WHERE department_id IS NOT NULL;

-- 7. Files
CREATE TABLE IF NOT EXISTS files (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    folder_id UUID NOT NULL REFERENCES folders(id) ON DELETE RESTRICT,
    name VARCHAR(255) NOT NULL,
    mime_type VARCHAR(255) NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    sha256_checksum CHAR(64) NOT NULL,
    storage_key VARCHAR(128) NOT NULL UNIQUE,
    current_version INTEGER NOT NULL DEFAULT 1 CHECK (current_version >= 1),
    owner_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    upload_status VARCHAR(32) NOT NULL DEFAULT 'uploaded' CHECK (upload_status IN ('uploading', 'uploaded', 'failed')),
    replication_status VARCHAR(32) NOT NULL DEFAULT 'pending' CHECK (replication_status IN ('pending', 'replicating', 'replicated', 'failed')),
    archive_status VARCHAR(32) NOT NULL DEFAULT 'pending' CHECK (archive_status IN ('pending', 'archived', 'failed')),
    last_replication_error TEXT NOT NULL DEFAULT '',
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_file_name_nonempty CHECK (length(trim(name)) > 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_files_active_folder_name
    ON files (folder_id, lower(name))
    WHERE is_deleted = FALSE;

CREATE INDEX IF NOT EXISTS idx_files_folder_id ON files(folder_id) WHERE is_deleted = FALSE;
CREATE INDEX IF NOT EXISTS idx_files_owner_id ON files(owner_id);
CREATE INDEX IF NOT EXISTS idx_files_replication_status ON files(replication_status) WHERE is_deleted = FALSE;

-- 8. File Versions
CREATE TABLE IF NOT EXISTS file_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id UUID NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    version_number INTEGER NOT NULL CHECK (version_number >= 1),
    original_filename VARCHAR(255) NOT NULL,
    mime_type VARCHAR(255) NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    sha256_checksum CHAR(64) NOT NULL,
    operation_type VARCHAR(32) NOT NULL CHECK (operation_type IN ('upload', 'replace', 'restore', 'delete_snapshot')),
    performed_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    archive_server_id UUID,
    archive_object_key VARCHAR(256) NOT NULL,
    archive_verified BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_file_version_num UNIQUE (file_id, version_number)
);

CREATE INDEX IF NOT EXISTS idx_file_versions_file_id ON file_versions(file_id, version_number DESC);
CREATE INDEX IF NOT EXISTS idx_file_versions_performed_by ON file_versions(performed_by);

-- 9. Storage Servers
CREATE TABLE IF NOT EXISTS storage_servers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL UNIQUE,
    role VARCHAR(32) NOT NULL UNIQUE CHECK (role IN ('primary', 'secondary', 'archive')),
    region VARCHAR(64) NOT NULL DEFAULT 'local',
    base_url TEXT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'unknown' CHECK (status IN ('healthy', 'degraded', 'offline', 'unknown')),
    is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    total_bytes BIGINT NOT NULL DEFAULT 0,
    used_bytes BIGINT NOT NULL DEFAULT 0,
    free_bytes BIGINT NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Add FK from file_versions to storage_servers now that storage_servers exists
ALTER TABLE file_versions
    ADD CONSTRAINT fk_file_versions_archive_server
    FOREIGN KEY (archive_server_id) REFERENCES storage_servers(id) ON DELETE SET NULL;

-- 10. File Tombstones
CREATE TABLE IF NOT EXISTS file_tombstones (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id UUID NOT NULL UNIQUE REFERENCES files(id) ON DELETE CASCADE,
    folder_id UUID NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
    storage_key VARCHAR(128) NOT NULL,
    original_name VARCHAR(255) NOT NULL,
    deleted_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    primary_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    secondary_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    archive_preserved BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_file_tombstones_storage_key ON file_tombstones(storage_key);
CREATE INDEX IF NOT EXISTS idx_file_tombstones_pending_sec ON file_tombstones(secondary_deleted) WHERE secondary_deleted = FALSE;

-- 11. Replication Tasks (Durable Job Queue)
CREATE TABLE IF NOT EXISTS replication_tasks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_type VARCHAR(32) NOT NULL CHECK (task_type IN (
        'replicate_file',
        'archive_file',
        'delete_file',
        'create_folder',
        'rename_folder',
        'move_folder',
        'delete_folder',
        'repair_file'
    )),
    file_id UUID REFERENCES files(id) ON DELETE CASCADE,
    folder_id UUID REFERENCES folders(id) ON DELETE CASCADE,
    version_id UUID REFERENCES file_versions(id) ON DELETE CASCADE,
    target_server_id UUID NOT NULL REFERENCES storage_servers(id) ON DELETE CASCADE,
    idempotency_key VARCHAR(255) NOT NULL UNIQUE,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(32) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'in_progress', 'completed', 'failed', 'cancelled')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 10 CHECK (max_attempts >= 1),
    next_retry_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_replication_tasks_sched
    ON replication_tasks(status, next_retry_at)
    WHERE status IN ('pending', 'failed');

CREATE INDEX IF NOT EXISTS idx_replication_tasks_file_id ON replication_tasks(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_replication_tasks_folder_id ON replication_tasks(folder_id) WHERE folder_id IS NOT NULL;

-- 12. Synchronization Runs
CREATE TABLE IF NOT EXISTS synchronization_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    triggered_by UUID REFERENCES users(id) ON DELETE SET NULL,
    trigger_type VARCHAR(32) NOT NULL DEFAULT 'manual' CHECK (trigger_type IN ('manual', 'scheduled', 'recovery')),
    status VARCHAR(32) NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'completed', 'partial_failure', 'failed')),
    total_items INTEGER NOT NULL DEFAULT 0,
    checked_items INTEGER NOT NULL DEFAULT 0,
    repaired_items INTEGER NOT NULL DEFAULT 0,
    failed_items INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_sync_runs_started_at ON synchronization_runs(started_at DESC);

-- 13. Synchronization Items
CREATE TABLE IF NOT EXISTS synchronization_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id UUID NOT NULL REFERENCES synchronization_runs(id) ON DELETE CASCADE,
    entity_type VARCHAR(32) NOT NULL CHECK (entity_type IN ('file', 'folder', 'archive', 'tombstone')),
    entity_id UUID,
    entity_name VARCHAR(255) NOT NULL DEFAULT '',
    action VARCHAR(64) NOT NULL,
    source_node VARCHAR(32) NOT NULL DEFAULT '',
    target_node VARCHAR(32) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL CHECK (status IN ('ok', 'repaired', 'skipped', 'failed')),
    details TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sync_items_run_id ON synchronization_items(run_id, created_at ASC);

-- 14. Audit Logs
CREATE TABLE IF NOT EXISTS audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    username VARCHAR(100) NOT NULL DEFAULT 'system',
    action VARCHAR(64) NOT NULL,
    resource_type VARCHAR(32) NOT NULL,
    resource_id UUID,
    resource_name VARCHAR(255) NOT NULL DEFAULT '',
    ip_address VARCHAR(64) NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'success' CHECK (status IN ('success', 'failure', 'denied')),
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_user_id ON audit_logs(user_id);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs(action);

