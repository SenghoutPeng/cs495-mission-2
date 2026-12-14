package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/models"
)

// DashboardService provides read models for dashboard metrics, sync history, tasks, and audit logs.
type DashboardService struct {
	pool  *pgxpool.Pool
	nodes *NodeRegistry
}

// NewDashboardService creates a DashboardService.
func NewDashboardService(pool *pgxpool.Pool, nodes *NodeRegistry) *DashboardService {
	return &DashboardService{pool: pool, nodes: nodes}
}

func (s *DashboardService) Summary(ctx context.Context) (*models.DashboardSummary, error) {
	var out models.DashboardSummary
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(size_bytes), 0) FROM files WHERE is_deleted = FALSE`).
		Scan(&out.TotalFiles, &out.TotalStorageBytes)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM folders WHERE is_deleted = FALSE`).
		Scan(&out.TotalFolders)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM replication_tasks WHERE status IN ('pending', 'in_progress')`).
		Scan(&out.PendingTasks)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM replication_tasks WHERE status = 'failed'`).
		Scan(&out.FailedTasks)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM files WHERE is_deleted = FALSE AND replication_status = 'replicated'`).
		Scan(&out.ReplicatedFiles)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM files WHERE is_deleted = FALSE AND replication_status <> 'replicated'`).
		Scan(&out.PendingFiles)

	servers, err := s.nodes.ListServers(ctx)
	if err == nil {
		out.StorageServers = servers
	}

	runs, err := s.ListSyncRuns(ctx, 1, 0)
	if err == nil && len(runs) > 0 {
		out.LastSyncRun = &runs[0]
	}

	logs, err := s.ListAuditLogs(ctx, 10, 0, "")
	if err == nil {
		out.RecentActivities = logs
	}
	return &out, nil
}

func (s *DashboardService) SyncStatus(ctx context.Context) (map[string]any, error) {
	var pending, inProgress, failed, completed int64
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM replication_tasks WHERE status = 'pending'`).Scan(&pending)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM replication_tasks WHERE status = 'in_progress'`).Scan(&inProgress)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM replication_tasks WHERE status = 'failed'`).Scan(&failed)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM replication_tasks WHERE status = 'completed'`).Scan(&completed)

	runs, _ := s.ListSyncRuns(ctx, 1, 0)
	var lastRun *models.SyncRun
	if len(runs) > 0 {
		lastRun = &runs[0]
	}
	tasks, _ := s.ListTasks(ctx, 50)
	return map[string]any{
		"pending_tasks":     pending,
		"in_progress_tasks": inProgress,
		"failed_tasks":      failed,
		"completed_tasks":   completed,
		"last_sync_run":     lastRun,
		"recent_tasks":      tasks,
	}, nil
}

func (s *DashboardService) ListSyncRuns(ctx context.Context, limit, offset int) ([]models.SyncRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.pool.Query(ctx, `
		SELECT sr.id, sr.triggered_by, COALESCE(u.username, 'system'), sr.trigger_type, sr.status,
		       sr.total_items, sr.checked_items, sr.repaired_items, sr.failed_items,
		       sr.summary, sr.started_at, sr.completed_at
		FROM synchronization_runs sr
		LEFT JOIN users u ON u.id = sr.triggered_by
		ORDER BY sr.started_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.SyncRun
	for rows.Next() {
		var r models.SyncRun
		if err := rows.Scan(
			&r.ID, &r.TriggeredBy, &r.TriggeredByName, &r.TriggerType, &r.Status,
			&r.TotalItems, &r.CheckedItems, &r.RepairedItems, &r.FailedItems,
			&r.Summary, &r.StartedAt, &r.CompletedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *DashboardService) GetSyncRun(ctx context.Context, runID uuid.UUID) (*models.SyncRun, []models.SyncItem, error) {
	var r models.SyncRun
	err := s.pool.QueryRow(ctx, `
		SELECT sr.id, sr.triggered_by, COALESCE(u.username, 'system'), sr.trigger_type, sr.status,
		       sr.total_items, sr.checked_items, sr.repaired_items, sr.failed_items,
		       sr.summary, sr.started_at, sr.completed_at
		FROM synchronization_runs sr
		LEFT JOIN users u ON u.id = sr.triggered_by
		WHERE sr.id = $1
	`, runID).Scan(
		&r.ID, &r.TriggeredBy, &r.TriggeredByName, &r.TriggerType, &r.Status,
		&r.TotalItems, &r.CheckedItems, &r.RepairedItems, &r.FailedItems,
		&r.Summary, &r.StartedAt, &r.CompletedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, run_id, entity_type, entity_id, entity_name, action,
		       source_node, target_node, status, details, created_at
		FROM synchronization_items
		WHERE run_id = $1
		ORDER BY created_at ASC
	`, runID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var items []models.SyncItem
	for rows.Next() {
		var it models.SyncItem
		if err := rows.Scan(
			&it.ID, &it.RunID, &it.EntityType, &it.EntityID, &it.EntityName,
			&it.Action, &it.SourceNode, &it.TargetNode, &it.Status, &it.Details, &it.CreatedAt,
		); err != nil {
			return nil, nil, err
		}
		items = append(items, it)
	}
	return &r, items, rows.Err()
}

func (s *DashboardService) ListTasks(ctx context.Context, limit int) ([]models.ReplicationTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT rt.id, rt.task_type, rt.file_id, rt.folder_id, rt.version_id,
		       rt.target_server_id, ss.role, rt.idempotency_key, rt.status,
		       rt.attempts, rt.max_attempts, rt.next_retry_at, rt.last_error,
		       rt.created_at, rt.updated_at, rt.completed_at
		FROM replication_tasks rt
		JOIN storage_servers ss ON ss.id = rt.target_server_id
		ORDER BY rt.created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.ReplicationTask
	for rows.Next() {
		var t models.ReplicationTask
		if err := rows.Scan(
			&t.ID, &t.TaskType, &t.FileID, &t.FolderID, &t.VersionID,
			&t.TargetServerID, &t.TargetServerRole, &t.IdempotencyKey, &t.Status,
			&t.Attempts, &t.MaxAttempts, &t.NextRetryAt, &t.LastError,
			&t.CreatedAt, &t.UpdatedAt, &t.CompletedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *DashboardService) RetryFailedTasks(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE replication_tasks
		SET status = 'pending', attempts = 0, next_retry_at = NOW(), updated_at = NOW()
		WHERE status = 'failed'
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *DashboardService) ListAuditLogs(ctx context.Context, limit, offset int, actionFilter string) ([]models.AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, username, action, resource_type, resource_id, resource_name,
		       ip_address, user_agent, status, details, created_at
		FROM audit_logs
		WHERE ($1 = '' OR action ILIKE '%' || $1 || '%' OR username ILIKE '%' || $1 || '%' OR resource_name ILIKE '%' || $1 || '%')
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`, actionFilter, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.AuditLog
	for rows.Next() {
		var l models.AuditLog
		var rawDetails []byte
		if err := rows.Scan(
			&l.ID, &l.UserID, &l.Username, &l.Action, &l.ResourceType, &l.ResourceID,
			&l.ResourceName, &l.IPAddress, &l.UserAgent, &l.Status, &rawDetails, &l.CreatedAt,
		); err != nil {
			return nil, err
		}
		l.Details = map[string]any{}
		if len(rawDetails) > 0 {
			_ = json.Unmarshal(rawDetails, &l.Details)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

