package models

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID             uuid.UUID  `json:"id"`
	Email          string     `json:"email"`
	Username       string     `json:"username"`
	FullName       string     `json:"full_name"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	DepartmentName string     `json:"department_name,omitempty"`
	Roles          []string   `json:"roles"`
	IsActive       bool       `json:"is_active"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type Department struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Folder struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	ParentID       *uuid.UUID `json:"parent_id,omitempty"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	DepartmentName string     `json:"department_name,omitempty"`
	OwnerID        uuid.UUID  `json:"owner_id"`
	OwnerUsername  string     `json:"owner_username,omitempty"`
	StorageKey     string     `json:"storage_key"`
	LogicalPath    string     `json:"logical_path,omitempty"`
	IsDeleted      bool       `json:"is_deleted"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type Breadcrumb struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type FolderPermission struct {
	ID             uuid.UUID  `json:"id"`
	FolderID       uuid.UUID  `json:"folder_id"`
	UserID         *uuid.UUID `json:"user_id,omitempty"`
	Username       string     `json:"username,omitempty"`
	UserEmail      string     `json:"user_email,omitempty"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	DepartmentName string     `json:"department_name,omitempty"`
	CanRead        bool       `json:"can_read"`
	CanWrite       bool       `json:"can_write"`
	CanDelete      bool       `json:"can_delete"`
	CanManage      bool       `json:"can_manage"`
	GrantedBy      *uuid.UUID `json:"granted_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type EffectivePermission struct {
	CanRead   bool `json:"can_read"`
	CanWrite  bool `json:"can_write"`
	CanDelete bool `json:"can_delete"`
	CanManage bool `json:"can_manage"`
}

type FileRecord struct {
	ID                   uuid.UUID  `json:"id"`
	FolderID             uuid.UUID  `json:"folder_id"`
	FolderName           string     `json:"folder_name,omitempty"`
	Name                 string     `json:"name"`
	MimeType             string     `json:"mime_type"`
	SizeBytes            int64      `json:"size_bytes"`
	SHA256Checksum       string     `json:"sha256_checksum"`
	StorageKey           string     `json:"storage_key"`
	CurrentVersion       int        `json:"current_version"`
	OwnerID              uuid.UUID  `json:"owner_id"`
	OwnerUsername        string     `json:"owner_username,omitempty"`
	UploadStatus         string     `json:"upload_status"`
	ReplicationStatus    string     `json:"replication_status"`
	ArchiveStatus        string     `json:"archive_status"`
	LastReplicationError string     `json:"last_replication_error,omitempty"`
	IsDeleted            bool       `json:"is_deleted"`
	DeletedAt            *time.Time `json:"deleted_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type FileVersion struct {
	ID               uuid.UUID  `json:"id"`
	FileID           uuid.UUID  `json:"file_id"`
	VersionNumber    int        `json:"version_number"`
	OriginalFilename string     `json:"original_filename"`
	MimeType         string     `json:"mime_type"`
	SizeBytes        int64      `json:"size_bytes"`
	SHA256Checksum   string     `json:"sha256_checksum"`
	OperationType    string     `json:"operation_type"`
	PerformedBy      uuid.UUID  `json:"performed_by"`
	PerformedByName  string     `json:"performed_by_username,omitempty"`
	ArchiveServerID  *uuid.UUID `json:"archive_server_id,omitempty"`
	ArchiveObjectKey string     `json:"archive_object_key"`
	ArchiveVerified  bool       `json:"archive_verified"`
	CreatedAt        time.Time  `json:"created_at"`
}

type StorageServer struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	Role          string     `json:"role"`
	Region        string     `json:"region"`
	BaseURL       string     `json:"base_url"`
	Status        string     `json:"status"`
	IsEnabled     bool       `json:"is_enabled"`
	TotalBytes    int64      `json:"total_bytes"`
	UsedBytes     int64      `json:"used_bytes"`
	FreeBytes     int64      `json:"free_bytes"`
	LatencyMs     int        `json:"latency_ms"`
	LastError     string     `json:"last_error,omitempty"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type ReplicationTask struct {
	ID               uuid.UUID  `json:"id"`
	TaskType         string     `json:"task_type"`
	FileID           *uuid.UUID `json:"file_id,omitempty"`
	FolderID         *uuid.UUID `json:"folder_id,omitempty"`
	VersionID        *uuid.UUID `json:"version_id,omitempty"`
	TargetServerID   uuid.UUID  `json:"target_server_id"`
	TargetServerRole string     `json:"target_server_role,omitempty"`
	IdempotencyKey   string     `json:"idempotency_key"`
	Status           string     `json:"status"`
	Attempts         int        `json:"attempts"`
	MaxAttempts      int        `json:"max_attempts"`
	NextRetryAt      time.Time  `json:"next_retry_at"`
	LastError        string     `json:"last_error,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
}

type SyncRun struct {
	ID           uuid.UUID  `json:"id"`
	TriggeredBy  *uuid.UUID `json:"triggered_by,omitempty"`
	TriggeredByName string  `json:"triggered_by_username,omitempty"`
	TriggerType  string     `json:"trigger_type"`
	Status       string     `json:"status"`
	TotalItems   int        `json:"total_items"`
	CheckedItems int        `json:"checked_items"`
	RepairedItems int       `json:"repaired_items"`
	FailedItems  int        `json:"failed_items"`
	Summary      string     `json:"summary"`
	StartedAt    time.Time  `json:"started_at"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
}

type SyncItem struct {
	ID         uuid.UUID  `json:"id"`
	RunID      uuid.UUID  `json:"run_id"`
	EntityType string     `json:"entity_type"`
	EntityID   *uuid.UUID `json:"entity_id,omitempty"`
	EntityName string     `json:"entity_name"`
	Action     string     `json:"action"`
	SourceNode string     `json:"source_node,omitempty"`
	TargetNode string     `json:"target_node,omitempty"`
	Status     string     `json:"status"`
	Details    string     `json:"details"`
	CreatedAt  time.Time  `json:"created_at"`
}

type AuditLog struct {
	ID           uuid.UUID      `json:"id"`
	UserID       *uuid.UUID     `json:"user_id,omitempty"`
	Username     string         `json:"username"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   *uuid.UUID     `json:"resource_id,omitempty"`
	ResourceName string         `json:"resource_name"`
	IPAddress    string         `json:"ip_address"`
	UserAgent    string         `json:"user_agent,omitempty"`
	Status       string         `json:"status"`
	Details      map[string]any `json:"details"`
	CreatedAt    time.Time      `json:"created_at"`
}

type DashboardSummary struct {
	TotalFiles         int64           `json:"total_files"`
	TotalFolders       int64           `json:"total_folders"`
	TotalStorageBytes  int64           `json:"total_storage_bytes"`
	PendingTasks       int64           `json:"pending_tasks"`
	FailedTasks        int64           `json:"failed_tasks"`
	ReplicatedFiles    int64           `json:"replicated_files"`
	PendingFiles       int64           `json:"pending_files"`
	StorageServers     []StorageServer `json:"storage_servers"`
	LastSyncRun        *SyncRun        `json:"last_sync_run,omitempty"`
	RecentActivities   []AuditLog      `json:"recent_activities"`
}

