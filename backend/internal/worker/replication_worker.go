package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/service"
	"vaultsync/backend/internal/storageclient"
)

// ReplicationWorker processes durable PostgreSQL replication_tasks asynchronously
// with exponential backoff retries, tombstone checks, and checksum verification.
type ReplicationWorker struct {
	pool        *pgxpool.Pool
	nodes       *service.NodeRegistry
	storage     storageclient.Client
	logger      *slog.Logger
	pollInt     time.Duration
	backoffBase time.Duration
	wakeup      chan struct{}
}

// NewReplicationWorker creates a ReplicationWorker.
func NewReplicationWorker(
	pool *pgxpool.Pool,
	nodes *service.NodeRegistry,
	storage storageclient.Client,
	logger *slog.Logger,
	pollInterval time.Duration,
	backoffBase time.Duration,
) *ReplicationWorker {
	return &ReplicationWorker{
		pool:        pool,
		nodes:       nodes,
		storage:     storage,
		logger:      logger,
		pollInt:     pollInterval,
		backoffBase: backoffBase,
		wakeup:      make(chan struct{}, 1),
	}
}

// Nudge signals the worker loop to poll immediately without waiting for pollInt.
func (w *ReplicationWorker) Nudge() {
	select {
	case w.wakeup <- struct{}{}:
	default:
	}
}

// ComputeBackoff calculates capped exponential backoff for a given attempt count (1-based).
func ComputeBackoff(base time.Duration, attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	mult := math.Pow(2, float64(attempts-1))
	d := time.Duration(float64(base) * mult)
	const maxBackoff = 5 * time.Minute
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

// Start runs the background worker loop until ctx is cancelled.
func (w *ReplicationWorker) Start(ctx context.Context) {
	if err := w.recoverStaleTasks(ctx); err != nil {
		w.logger.Error("failed to recover stale replication tasks", "error", err)
	}

	ticker := time.NewTicker(w.pollInt)
	defer ticker.Stop()

	for {
		w.ProcessBatch(ctx, 10)

		select {
		case <-ctx.Done():
			return
		case <-w.wakeup:
		case <-ticker.C:
		}
	}
}

// ProcessBatch claims and executes up to limit ready tasks. Exposed for deterministic testing.
func (w *ReplicationWorker) ProcessBatch(ctx context.Context, limit int) int {
	processed := 0
	for i := 0; i < limit; i++ {
		if ctx.Err() != nil {
			break
		}
		didWork, err := w.processNext(ctx)
		if err != nil {
			w.logger.Error("replication worker iteration error", "error", err)
			break
		}
		if !didWork {
			break
		}
		processed++
	}
	return processed
}

func (w *ReplicationWorker) recoverStaleTasks(ctx context.Context) error {
	_, err := w.pool.Exec(ctx, `
		UPDATE replication_tasks
		SET status = 'pending', next_retry_at = NOW(), updated_at = NOW()
		WHERE status = 'in_progress'
	`)
	return err
}

type claimedTask struct {
	ID             uuid.UUID
	TaskType       string
	FileID         *uuid.UUID
	FolderID       *uuid.UUID
	VersionID      *uuid.UUID
	TargetServerID uuid.UUID
	Payload        []byte
	Attempts       int
	MaxAttempts    int
}

func (w *ReplicationWorker) processNext(ctx context.Context) (bool, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var t claimedTask
	err = tx.QueryRow(ctx, `
		SELECT id, task_type, file_id, folder_id, version_id, target_server_id, payload, attempts, max_attempts
		FROM replication_tasks
		WHERE status IN ('pending', 'failed')
		  AND attempts < max_attempts
		  AND next_retry_at <= NOW()
		ORDER BY created_at ASC
		FOR UPDATE SKIP LOCKED
		LIMIT 1
	`).Scan(&t.ID, &t.TaskType, &t.FileID, &t.FolderID, &t.VersionID, &t.TargetServerID, &t.Payload, &t.Attempts, &t.MaxAttempts)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE replication_tasks
		SET status = 'in_progress', attempts = attempts + 1, updated_at = NOW()
		WHERE id = $1
	`, t.ID); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	t.Attempts++

	execErr := w.executeTask(ctx, t)
	if execErr == nil {
		_, err = w.pool.Exec(ctx, `
			UPDATE replication_tasks
			SET status = 'completed', last_error = '', completed_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, t.ID)
		return true, err
	}

	delay := ComputeBackoff(w.backoffBase, t.Attempts)
	nextRetry := time.Now().UTC().Add(delay)
	newStatus := "failed"
	if t.Attempts >= t.MaxAttempts {
		newStatus = "failed"
	}

	_, err = w.pool.Exec(ctx, `
		UPDATE replication_tasks
		SET status = $2, last_error = $3, next_retry_at = $4, updated_at = NOW()
		WHERE id = $1
	`, t.ID, newStatus, execErr.Error(), nextRetry)

	w.markEntityFailure(ctx, t, execErr.Error())
	w.logger.Warn("replication task failed; scheduled retry",
		"task_id", t.ID,
		"task_type", t.TaskType,
		"attempt", t.Attempts,
		"next_retry_at", nextRetry,
		"error", execErr,
	)
	return true, err
}

func (w *ReplicationWorker) executeTask(ctx context.Context, t claimedTask) error {
	_, targetNode, err := w.nodes.TargetByID(ctx, t.TargetServerID)
	if err != nil {
		return err
	}

	switch t.TaskType {
	case "replicate_file", "repair_file":
		return w.handleReplicateFile(ctx, t, targetNode)
	case "archive_file":
		return w.handleArchiveFile(ctx, t, targetNode)
	case "delete_file":
		return w.handleDeleteFile(ctx, t, targetNode)
	case "create_folder", "rename_folder", "move_folder":
		return w.handleUpsertFolder(ctx, t, targetNode)
	case "delete_folder":
		return w.handleDeleteFolder(ctx, t, targetNode)
	default:
		return fmt.Errorf("unknown task type %q", t.TaskType)
	}
}

func (w *ReplicationWorker) handleReplicateFile(ctx context.Context, t claimedTask, target storageclient.NodeTarget) error {
	if t.FileID == nil {
		return errors.New("replicate_file missing file_id")
	}

	// Enforce tombstone: never resurrect a deleted file.
	var hasTombstone bool
	err := w.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM file_tombstones WHERE file_id = $1)`, *t.FileID).Scan(&hasTombstone)
	if err != nil {
		return err
	}
	if hasTombstone {
		return nil
	}

	var storageKey, expectedSHA, filename string
	var folderID uuid.UUID
	var sizeBytes int64
	var isDeleted bool
	err = w.pool.QueryRow(ctx, `
		SELECT storage_key, sha256_checksum, name, folder_id, size_bytes, is_deleted
		FROM files WHERE id = $1
	`, *t.FileID).Scan(&storageKey, &expectedSHA, &filename, &folderID, &sizeBytes, &isDeleted)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if isDeleted {
		return nil
	}

	_, primary, err := w.nodes.TargetByRole(ctx, "primary")
	if err != nil {
		return err
	}

	// Stream from Primary -> Target
	rc, _, _, err := w.storage.GetObject(ctx, primary, storageKey)
	if err != nil {
		return fmt.Errorf("read primary object %s: %w", storageKey, err)
	}
	defer rc.Close()

	if _, err := w.storage.PutObject(ctx, target, storageKey, expectedSHA, folderID.String(), filename, sizeBytes, rc); err != nil {
		return fmt.Errorf("write target object %s: %w", storageKey, err)
	}

	ver, err := w.storage.VerifyObject(ctx, target, storageKey, expectedSHA)
	if err != nil {
		return fmt.Errorf("verify target object %s: %w", storageKey, err)
	}
	if !ver.Exists || !ver.Valid {
		return fmt.Errorf("target verification failed for %s (actual=%s expected=%s)", storageKey, ver.ActualSHA256, expectedSHA)
	}

	if target.Role == "secondary" {
		_, err = w.pool.Exec(ctx, `
			UPDATE files
			SET replication_status = 'replicated', last_replication_error = '', updated_at = NOW()
			WHERE id = $1 AND is_deleted = FALSE
		`, *t.FileID)
		return err
	}
	return nil
}

func (w *ReplicationWorker) handleArchiveFile(ctx context.Context, t claimedTask, archiveNode storageclient.NodeTarget) error {
	if t.FileID == nil || t.VersionID == nil {
		return errors.New("archive_file missing file_id or version_id")
	}

	var storageKey string
	err := w.pool.QueryRow(ctx, `SELECT storage_key FROM files WHERE id = $1`, *t.FileID).Scan(&storageKey)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}

	var expectedSHA, origName string
	var sizeBytes int64
	var verified bool
	err = w.pool.QueryRow(ctx, `
		SELECT sha256_checksum, original_filename, size_bytes, archive_verified
		FROM file_versions WHERE id = $1
	`, *t.VersionID).Scan(&expectedSHA, &origName, &sizeBytes, &verified)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}

	// Check if already safely present on archive
	if existing, verErr := w.storage.VerifyArchive(ctx, archiveNode, t.FileID.String(), t.VersionID.String(), expectedSHA); verErr == nil && existing.Exists && existing.Valid {
		return w.markArchived(ctx, *t.FileID, *t.VersionID)
	}

	// Stream from Primary (fallback to Secondary if Primary is unavailable)
	_, primary, err := w.nodes.TargetByRole(ctx, "primary")
	if err != nil {
		return err
	}
	rc, _, _, err := w.storage.GetObject(ctx, primary, storageKey)
	if err != nil {
		_, secondary, secErr := w.nodes.TargetByRole(ctx, "secondary")
		if secErr == nil {
			rc, _, _, err = w.storage.GetObject(ctx, secondary, storageKey)
		}
		if err != nil {
			return fmt.Errorf("fetch live object for archival %s: %w", storageKey, err)
		}
	}
	defer rc.Close()

	if _, err := w.storage.PutArchive(ctx, archiveNode, t.FileID.String(), t.VersionID.String(), expectedSHA, origName, sizeBytes, rc); err != nil {
		if !errors.Is(err, storageclient.ErrArchiveImmutable) {
			return fmt.Errorf("put archive %s/%s: %w", t.FileID, t.VersionID, err)
		}
	}

	ver, err := w.storage.VerifyArchive(ctx, archiveNode, t.FileID.String(), t.VersionID.String(), expectedSHA)
	if err != nil {
		return fmt.Errorf("verify archive %s/%s: %w", t.FileID, t.VersionID, err)
	}
	if !ver.Exists || !ver.Valid {
		return fmt.Errorf("archive checksum verification failed for %s/%s", t.FileID, t.VersionID)
	}

	return w.markArchived(ctx, *t.FileID, *t.VersionID)
}

func (w *ReplicationWorker) markArchived(ctx context.Context, fileID, versionID uuid.UUID) error {
	_, err := w.pool.Exec(ctx, `
		UPDATE file_versions SET archive_verified = TRUE WHERE id = $1
	`, versionID)
	if err != nil {
		return err
	}
	_, err = w.pool.Exec(ctx, `
		UPDATE files SET archive_status = 'archived', updated_at = NOW() WHERE id = $1
	`, fileID)
	return err
}

func (w *ReplicationWorker) handleDeleteFile(ctx context.Context, t claimedTask, target storageclient.NodeTarget) error {
	if target.Role == "archive" {
		// Never delete archived versions
		return nil
	}
	var payload struct {
		StorageKey string `json:"storage_key"`
	}
	_ = json.Unmarshal(t.Payload, &payload)
	key := payload.StorageKey
	if key == "" && t.FileID != nil {
		_ = w.pool.QueryRow(ctx, `SELECT storage_key FROM files WHERE id = $1`, *t.FileID).Scan(&key)
	}
	if key == "" {
		return nil
	}

	if err := w.storage.DeleteObject(ctx, target, key); err != nil {
		return err
	}
	if t.FileID != nil && target.Role == "secondary" {
		_, err := w.pool.Exec(ctx, `
			UPDATE file_tombstones
			SET secondary_deleted = TRUE, updated_at = NOW()
			WHERE file_id = $1
		`, *t.FileID)
		return err
	}
	return nil
}

func (w *ReplicationWorker) handleUpsertFolder(ctx context.Context, t claimedTask, target storageclient.NodeTarget) error {
	if t.FolderID == nil {
		return errors.New("folder task missing folder_id")
	}
	var name string
	var parentID *uuid.UUID
	var isDeleted bool
	err := w.pool.QueryRow(ctx, `
		SELECT name, parent_id, is_deleted FROM folders WHERE id = $1
	`, *t.FolderID).Scan(&name, &parentID, &isDeleted)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if isDeleted {
		return nil
	}

	logicalPath, err := ComputeFolderLogicalPath(ctx, w.pool, *t.FolderID)
	if err != nil {
		logicalPath = "/" + name
	}

	var pStr string
	if parentID != nil {
		pStr = parentID.String()
	}
	_, err = w.storage.PutFolder(ctx, target, storageclient.FolderMetadata{
		FolderID:    t.FolderID.String(),
		Name:        name,
		ParentID:    pStr,
		LogicalPath: logicalPath,
	})
	return err
}

func (w *ReplicationWorker) handleDeleteFolder(ctx context.Context, t claimedTask, target storageclient.NodeTarget) error {
	if t.FolderID == nil {
		return nil
	}
	return w.storage.DeleteFolder(ctx, target, t.FolderID.String())
}

func (w *ReplicationWorker) markEntityFailure(ctx context.Context, t claimedTask, errMsg string) {
	if t.FileID == nil {
		return
	}
	if t.TaskType == "replicate_file" || t.TaskType == "repair_file" {
		_, _ = w.pool.Exec(ctx, `
			UPDATE files
			SET replication_status = 'failed', last_replication_error = $2, updated_at = NOW()
			WHERE id = $1 AND is_deleted = FALSE
		`, *t.FileID, errMsg)
	} else if t.TaskType == "archive_file" {
		_, _ = w.pool.Exec(ctx, `
			UPDATE files
			SET archive_status = 'failed', updated_at = NOW()
			WHERE id = $1
		`, *t.FileID)
	}
}

// ComputeFolderLogicalPath resolves the full human-readable logical path (e.g. "/Engineering/Private folder").
func ComputeFolderLogicalPath(ctx context.Context, pool *pgxpool.Pool, folderID uuid.UUID) (string, error) {
	var parts []string
	seen := make(map[uuid.UUID]bool)
	cur := &folderID
	for cur != nil && len(parts) < 32 {
		if seen[*cur] {
			break
		}
		seen[*cur] = true
		var name string
		var parent *uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT name, parent_id FROM folders WHERE id = $1`, *cur).Scan(&name, &parent); err != nil {
			return "", err
		}
		parts = append([]string{name}, parts...)
		cur = parent
	}
	return "/" + strings.Join(parts, "/"), nil
}

