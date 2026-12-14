package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/permissions"
	"vaultsync/backend/internal/storageclient"
)

// VersionService manages immutable file history listing, downloading, and non-destructive restore.
type VersionService struct {
	pool    *pgxpool.Pool
	perms   *permissions.Evaluator
	nodes   *NodeRegistry
	storage storageclient.Client
	nudger  TaskNudger
}

// NewVersionService creates a VersionService.
func NewVersionService(
	pool *pgxpool.Pool,
	perms *permissions.Evaluator,
	nodes *NodeRegistry,
	storage storageclient.Client,
	nudger TaskNudger,
) *VersionService {
	return &VersionService{
		pool:    pool,
		perms:   perms,
		nodes:   nodes,
		storage: storage,
		nudger:  nudger,
	}
}

// ListVersions returns all versions for a file (including deleted files if caller has folder read access).
func (s *VersionService) ListVersions(ctx context.Context, p *auth.Principal, fileID uuid.UUID) (*models.FileRecord, []models.FileVersion, error) {
	fileSvc := NewFileService(s.pool, s.perms, s.nodes, s.storage, s.nudger, 1, "")
	rec, err := fileSvc.loadFile(ctx, fileID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionRead); err != nil {
		return nil, nil, mapPermErr(err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT fv.id, fv.file_id, fv.version_number, fv.original_filename, fv.mime_type,
		       fv.size_bytes, fv.sha256_checksum, fv.operation_type, fv.performed_by,
		       u.username, fv.archive_server_id, fv.archive_object_key, fv.archive_verified, fv.created_at
		FROM file_versions fv
		JOIN users u ON u.id = fv.performed_by
		WHERE fv.file_id = $1
		ORDER BY fv.version_number DESC
	`, fileID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var versions []models.FileVersion
	for rows.Next() {
		var v models.FileVersion
		if err := rows.Scan(
			&v.ID, &v.FileID, &v.VersionNumber, &v.OriginalFilename, &v.MimeType,
			&v.SizeBytes, &v.SHA256Checksum, &v.OperationType, &v.PerformedBy,
			&v.PerformedByName, &v.ArchiveServerID, &v.ArchiveObjectKey, &v.ArchiveVerified, &v.CreatedAt,
		); err != nil {
			return nil, nil, err
		}
		versions = append(versions, v)
	}
	return rec, versions, rows.Err()
}

// DownloadVersion streams an archived historical version from Archive storage.
func (s *VersionService) DownloadVersion(ctx context.Context, p *auth.Principal, fileID, versionID uuid.UUID) (io.ReadCloser, *models.FileVersion, error) {
	fileSvc := NewFileService(s.pool, s.perms, s.nodes, s.storage, s.nudger, 1, "")
	rec, err := fileSvc.loadFile(ctx, fileID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionRead); err != nil {
		return nil, nil, mapPermErr(err)
	}

	ver, err := s.loadVersion(ctx, fileID, versionID)
	if err != nil {
		return nil, nil, err
	}

	_, archNode, err := s.nodes.TargetByRole(ctx, "archive")
	if err != nil {
		return nil, nil, err
	}

	rc, _, _, err := s.storage.GetArchive(ctx, archNode, fileID.String(), versionID.String())
	if err != nil {
		if errors.Is(err, storageclient.ErrNotFound) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, fmt.Errorf("%w: failed to stream archived version: %v", ErrStorageDown, err)
	}
	return rc, ver, nil
}

// RestoreVersion restores a historical version from Archive into Primary as a brand-new current version
// without modifying or destroying existing historical records.
func (s *VersionService) RestoreVersion(ctx context.Context, p *auth.Principal, fileID, versionID uuid.UUID) (*models.FileRecord, error) {
	fileSvc := NewFileService(s.pool, s.perms, s.nodes, s.storage, s.nudger, 1, "")
	rec, err := fileSvc.loadFile(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionWrite); err != nil {
		return nil, mapPermErr(err)
	}

	targetVer, err := s.loadVersion(ctx, fileID, versionID)
	if err != nil {
		return nil, err
	}

	_, primaryNode, err := s.nodes.TargetByRole(ctx, "primary")
	if err != nil {
		return nil, err
	}
	secSrv, _, err := s.nodes.TargetByRole(ctx, "secondary")
	if err != nil {
		return nil, err
	}
	archSrv, archNode, err := s.nodes.TargetByRole(ctx, "archive")
	if err != nil {
		return nil, err
	}

	// Verify archived version on Archive node
	verRes, err := s.storage.VerifyArchive(ctx, archNode, fileID.String(), versionID.String(), targetVer.SHA256Checksum)
	if err != nil || !verRes.Exists || !verRes.Valid {
		return nil, fmt.Errorf("%w: archived version missing or failed integrity check", ErrStorageDown)
	}

	// If file is currently live, ensure current live version is archived before replacing
	if !rec.IsDeleted {
		_ = fileSvc.ensurePreviousArchived(ctx, rec.ID, rec.CurrentVersion, rec.StorageKey, rec.SHA256Checksum, rec.SizeBytes, rec.Name, primaryNode, archNode)
	}

	// Stream archived bytes -> Primary live object
	rc, _, _, err := s.storage.GetArchive(ctx, archNode, fileID.String(), versionID.String())
	if err != nil {
		return nil, fmt.Errorf("%w: failed reading archive version: %v", ErrStorageDown, err)
	}
	_, putErr := s.storage.PutObject(ctx, primaryNode, rec.StorageKey, targetVer.SHA256Checksum, rec.FolderID.String(), rec.Name, targetVer.SizeBytes, rc)
	_ = rc.Close()
	if putErr != nil {
		return nil, fmt.Errorf("%w: failed restoring object to primary: %v", ErrStorageDown, putErr)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var maxVer int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_number), 0) FROM file_versions WHERE file_id = $1`, fileID).Scan(&maxVer); err != nil {
		return nil, err
	}
	newVerNum := maxVer + 1
	newVerID := uuid.New()
	archiveObjKey := fmt.Sprintf("%s/%s", fileID.String(), newVerID.String())

	if _, err := tx.Exec(ctx, `
		UPDATE files
		SET mime_type = $2, size_bytes = $3, sha256_checksum = $4, current_version = $5,
		    is_deleted = FALSE, deleted_at = NULL, upload_status = 'uploaded',
		    replication_status = 'pending', archive_status = 'pending',
		    last_replication_error = '', updated_at = NOW()
		WHERE id = $1
	`, fileID, targetVer.MimeType, targetVer.SizeBytes, targetVer.SHA256Checksum, newVerNum); err != nil {
		return nil, err
	}

	// Remove tombstone if file was previously deleted
	if _, err := tx.Exec(ctx, `DELETE FROM file_tombstones WHERE file_id = $1`, fileID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO file_versions (
			id, file_id, version_number, original_filename, mime_type, size_bytes,
			sha256_checksum, operation_type, performed_by, archive_server_id, archive_object_key, archive_verified
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 'restore', $8, $9, $10, FALSE)
	`, newVerID, fileID, newVerNum, targetVer.OriginalFilename, targetVer.MimeType, targetVer.SizeBytes,
		targetVer.SHA256Checksum, p.UserID, archSrv.ID, archiveObjKey); err != nil {
		return nil, err
	}

	repPayload, _ := json.Marshal(map[string]any{"storage_key": rec.StorageKey, "version": newVerNum})
	repIdem := fmt.Sprintf("replicate_file:%s:v%d:%s", fileID, newVerNum, uuid.NewString())
	if _, err := tx.Exec(ctx, `
		INSERT INTO replication_tasks (
			task_type, file_id, folder_id, version_id, target_server_id, idempotency_key, payload, status
		) VALUES ('replicate_file', $1, $2, $3, $4, $5, $6, 'pending')
	`, fileID, rec.FolderID, newVerID, secSrv.ID, repIdem, repPayload); err != nil {
		return nil, err
	}

	archPayload, _ := json.Marshal(map[string]any{"storage_key": rec.StorageKey, "version_id": newVerID.String()})
	archIdem := fmt.Sprintf("archive_file:%s:%s", fileID, newVerID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO replication_tasks (
			task_type, file_id, folder_id, version_id, target_server_id, idempotency_key, payload, status
		) VALUES ('archive_file', $1, $2, $3, $4, $5, $6, 'pending')
	`, fileID, rec.FolderID, newVerID, archSrv.ID, archIdem, archPayload); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if s.nudger != nil {
		s.nudger.Nudge()
	}

	return fileSvc.loadFile(ctx, fileID)
}

func (s *VersionService) loadVersion(ctx context.Context, fileID, versionID uuid.UUID) (*models.FileVersion, error) {
	var v models.FileVersion
	err := s.pool.QueryRow(ctx, `
		SELECT fv.id, fv.file_id, fv.version_number, fv.original_filename, fv.mime_type,
		       fv.size_bytes, fv.sha256_checksum, fv.operation_type, fv.performed_by,
		       u.username, fv.archive_server_id, fv.archive_object_key, fv.archive_verified, fv.created_at
		FROM file_versions fv
		JOIN users u ON u.id = fv.performed_by
		WHERE fv.id = $1 AND fv.file_id = $2
	`, versionID, fileID).Scan(
		&v.ID, &v.FileID, &v.VersionNumber, &v.OriginalFilename, &v.MimeType,
		&v.SizeBytes, &v.SHA256Checksum, &v.OperationType, &v.PerformedBy,
		&v.PerformedByName, &v.ArchiveServerID, &v.ArchiveObjectKey, &v.ArchiveVerified, &v.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &v, nil
}

