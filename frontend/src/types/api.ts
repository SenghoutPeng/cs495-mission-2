export interface User {
  id: string;
  email: string;
  username: string;
  full_name: string;
  department_id?: string | null;
  department_name?: string;
  roles: string[];
  is_active: boolean;
  last_login_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface Department {
  id: string;
  name: string;
  description: string;
  created_at: string;
  updated_at: string;
}

export interface Folder {
  id: string;
  name: string;
  parent_id?: string | null;
  department_id?: string | null;
  department_name?: string;
  owner_id: string;
  owner_username?: string;
  storage_key: string;
  logical_path?: string;
  is_deleted: boolean;
  created_at: string;
  updated_at: string;
}

export interface Breadcrumb {
  id: string;
  name: string;
}

export interface EffectivePermission {
  can_read: boolean;
  can_write: boolean;
  can_delete: boolean;
  can_manage: boolean;
}

export interface FolderPermission {
  id: string;
  folder_id: string;
  user_id?: string | null;
  username?: string;
  user_email?: string;
  department_id?: string | null;
  department_name?: string;
  can_read: boolean;
  can_write: boolean;
  can_delete: boolean;
  can_manage: boolean;
  created_at: string;
  updated_at: string;
}

export interface FileRecord {
  id: string;
  folder_id: string;
  folder_name?: string;
  name: string;
  mime_type: string;
  size_bytes: number;
  sha256_checksum: string;
  storage_key: string;
  current_version: number;
  owner_id: string;
  owner_username?: string;
  upload_status: 'uploading' | 'uploaded' | 'failed';
  replication_status: 'pending' | 'replicating' | 'replicated' | 'failed';
  archive_status: 'pending' | 'archived' | 'failed';
  last_replication_error?: string;
  is_deleted: boolean;
  deleted_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface FolderDetails {
  folder: Folder;
  breadcrumbs: Breadcrumb[];
  subfolders: Folder[];
  files: FileRecord[];
  permissions: EffectivePermission;
}

export interface FileVersion {
  id: string;
  file_id: string;
  version_number: number;
  original_filename: string;
  mime_type: string;
  size_bytes: number;
  sha256_checksum: string;
  operation_type: 'upload' | 'replace' | 'restore' | 'delete_snapshot';
  performed_by: string;
  performed_by_username?: string;
  archive_server_id?: string | null;
  archive_object_key: string;
  archive_verified: boolean;
  created_at: string;
}

export interface StorageServer {
  id: string;
  name: string;
  role: 'primary' | 'secondary' | 'archive';
  region: string;
  base_url: string;
  status: 'healthy' | 'degraded' | 'offline' | 'unknown';
  is_enabled: boolean;
  total_bytes: number;
  used_bytes: number;
  free_bytes: number;
  latency_ms: number;
  last_error?: string;
  last_checked_at?: string | null;
}

export interface ReplicationTask {
  id: string;
  task_type: string;
  file_id?: string | null;
  folder_id?: string | null;
  version_id?: string | null;
  target_server_id: string;
  target_server_role?: string;
  idempotency_key: string;
  status: 'pending' | 'in_progress' | 'completed' | 'failed' | 'cancelled';
  attempts: number;
  max_attempts: number;
  next_retry_at: string;
  last_error?: string;
  created_at: string;
  completed_at?: string | null;
}

export interface SyncRun {
  id: string;
  triggered_by?: string | null;
  triggered_by_username?: string;
  trigger_type: string;
  status: 'running' | 'completed' | 'partial_failure' | 'failed';
  total_items: number;
  checked_items: number;
  repaired_items: number;
  failed_items: number;
  summary: string;
  started_at: string;
  completed_at?: string | null;
}

export interface SyncItem {
  id: string;
  run_id: string;
  entity_type: string;
  entity_id?: string | null;
  entity_name: string;
  action: string;
  source_node?: string;
  target_node?: string;
  status: 'ok' | 'repaired' | 'skipped' | 'failed';
  details: string;
  created_at: string;
}

export interface AuditLog {
  id: string;
  user_id?: string | null;
  username: string;
  action: string;
  resource_type: string;
  resource_id?: string | null;
  resource_name: string;
  ip_address: string;
  status: string;
  details: Record<string, unknown>;
  created_at: string;
}

export interface DashboardSummary {
  total_files: number;
  total_folders: number;
  total_storage_bytes: number;
  pending_tasks: number;
  failed_tasks: number;
  replicated_files: number;
  pending_files: number;
  storage_servers: StorageServer[];
  last_sync_run?: SyncRun | null;
  recent_activities: AuditLog[];
}

export interface SyncStatusResponse {
  pending_tasks: number;
  in_progress_tasks: number;
  failed_tasks: number;
  completed_tasks: number;
  last_sync_run?: SyncRun | null;
  recent_tasks: ReplicationTask[];
}

