package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/permissions"
	"vaultsync/backend/internal/storageclient"
)

// FileService coordinates streaming file uploads, downloads, renames, moves, and deletions.
type FileService struct {
	pool          *pgxpool.Pool
	perms         *permissions.Evaluator
	nodes         *NodeRegistry
	storage       storageclient.Client
	nudger        TaskNudger
	maxUploadSize int64
	tempDir       string
}

// NewFileService creates a FileService.
func NewFileService(
	pool *pgxpool.Pool,
	perms *permissions.Evaluator,
	nodes *NodeRegistry,
	storage storageclient.Client,
	nudger TaskNudger,
	maxUploadSize int64,
	tempDir string,
) *FileService {
	return &FileService{
		pool:          pool,
		perms:         perms,
		nodes:         nodes,
		storage:       storage,
		nudger:        nudger,
		maxUploadSize: maxUploadSize,
		tempDir:       tempDir,
	}
}

type UploadInput struct {
	FolderID uuid.UUID
	Filename string
	MimeType string
	Reader   io.Reader
}

type UpdateFileInput struct {
	Name     *string    `json:"name"`
	FolderID *uuid.UUID `json:"folder_id"`
}

// ListFiles lists active (or optionally deleted) files visible to the caller.
func (s *FileService) ListFiles(ctx context.Context, p *auth.Principal, folderID *uuid.UUID, search string, includeDeleted bool) ([]models.FileRecord, error) {
	if folderID != nil {
		if err := s.perms.RequireFolder(ctx, p, *folderID, permissions.ActionRead); err != nil {
			return nil, mapPermErr(err)
		}
	}

	search = strings.TrimSpace(search)
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.folder_id, fld.name, f.name, f.mime_type, f.size_bytes, f.sha256_checksum,
		       f.storage_key, f.current_version, f.owner_id, u.username,
		       f.upload_status, f.replication_status, f.archive_status, f.last_replication_error,
		       f.is_deleted, f.deleted_at, f.created_at, f.updated_at
		FROM files f
		JOIN folders fld ON fld.id = f.folder_id
		JOIN users u ON u.id = f.owner_id
		WHERE ($1::uuid IS NULL OR f.folder_id = $1)
		  AND ($2::boolean = TRUE OR f.is_deleted = FALSE)
		  AND fld.is_deleted = FALSE
		  AND ($3 = '' OR f.name ILIKE '%' || $3 || '%')
		ORDER BY f.updated_at DESC
	`, folderID, includeDeleted, search)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.FileRecord
	for rows.Next() {
		var rec models.FileRecord
		if err := rows.Scan(
			&rec.ID, &rec.FolderID, &rec.FolderName, &rec.Name, &rec.MimeType, &rec.SizeBytes,
			&rec.SHA256Checksum, &rec.StorageKey, &rec.CurrentVersion, &rec.OwnerID, &rec.OwnerUsername,
			&rec.UploadStatus, &rec.ReplicationStatus, &rec.ArchiveStatus, &rec.LastReplicationError,
			&rec.IsDeleted, &rec.DeletedAt, &rec.CreatedAt, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if p.IsAdmin() || folderID != nil {
			out = append(out, rec)
			continue
		}
		if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionRead); err == nil {
			out = append(out, rec)
		}
	}
	return out, rows.Err()
}

// GetFile returns metadata for a single file (verifying read permission).
func (s *FileService) GetFile(ctx context.Context, p *auth.Principal, fileID uuid.UUID) (*models.FileRecord, error) {
	rec, err := s.loadFile(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionRead); err != nil {
		return nil, mapPermErr(err)
	}
	return rec, nil
}

// UploadFile streams a file to temporary disk, hashes SHA-256, preserves any replaced version
// in Archive, commits atomically to Primary, updates PostgreSQL, and enqueues replication & archive tasks.
func (s *FileService) UploadFile(ctx context.Context, p *auth.Principal, in UploadInput) (*models.FileRecord, error) {
	filename, err := ValidateResourceName(in.Filename)
	if err != nil {
		return nil, err
	}
	if err := s.perms.RequireFolder(ctx, p, in.FolderID, permissions.ActionWrite); err != nil {
		return nil, mapPermErr(err)
	}

	tmpFile, err := os.CreateTemp(s.tempDir, "vaultsync-upload-*")
	if err != nil {
		return nil, fmt.Errorf("create upload temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	limited := io.LimitReader(in.Reader, s.maxUploadSize+1)
	written, err := io.Copy(tmpFile, io.TeeReader(limited, hasher))
	if err != nil {
		return nil, fmt.Errorf("stream upload: %w", err)
	}
	if written > s.maxUploadSize {
		return nil, ErrTooLarge
	}
	if err := tmpFile.Sync(); err != nil {
		return nil, err
	}

	checksum := hex.EncodeToString(hasher.Sum(nil))
	mimeType := strings.TrimSpace(in.MimeType)
	if mimeType == "" || mimeType == "application/octet-stream" {
		if _, err := tmpFile.Seek(0, io.SeekStart); err == nil {
			head := make([]byte, 512)
			n, _ := tmpFile.Read(head)
			if n > 0 {
				mimeType = http.DetectContentType(head[:n])
			}
		}
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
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

	// Check if an active file with this name already exists in the folder (replacement case)
	var existingID uuid.UUID
	var existingKey string
	var existingCurVer int
	var existingChecksum string
	var existingSize int64
	isReplace := false
	err = s.pool.QueryRow(ctx, `
		SELECT id, storage_key, current_version, sha256_checksum, size_bytes
		FROM files
		WHERE folder_id = $1 AND lower(name) = lower($2) AND is_deleted = FALSE
	`, in.FolderID, filename).Scan(&existingID, &existingKey, &existingCurVer, &existingChecksum, &existingSize)
	if err == nil {
		isReplace = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	if isReplace {
		// Ensure previous version is safely preserved on Archive BEFORE overwriting Primary
		if err := s.ensurePreviousArchived(ctx, existingID, existingCurVer, existingKey, existingChecksum, existingSize, filename, primaryNode, archNode); err != nil {
			return nil, err
		}
	}

	storageKey := existingKey
	if !isReplace {
		storageKey, err = NewStorageKey()
		if err != nil {
			return nil, err
		}
	}

	// Stream from temp file to Primary storage node
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if _, err := s.storage.PutObject(ctx, primaryNode, storageKey, checksum, in.FolderID.String(), filename, written, tmpFile); err != nil {
		return nil, fmt.Errorf("%w: primary upload failed: %v", ErrStorageDown, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var fileID uuid.UUID
	var versionNum int
	opType := "upload"

	if isReplace {
		fileID = existingID
		versionNum = existingCurVer + 1
		opType = "replace"
		_, err = tx.Exec(ctx, `
			UPDATE files
			SET name = $2, mime_type = $3, size_bytes = $4, sha256_checksum = $5,
			    current_version = $6, upload_status = 'uploaded',
			    replication_status = 'pending', archive_status = 'pending',
			    last_replication_error = '', updated_at = NOW()
			WHERE id = $1
		`, fileID, filename, mimeType, written, checksum, versionNum)
		if err != nil {
			return nil, err
		}
	} else {
		versionNum = 1
		err = tx.QueryRow(ctx, `
			INSERT INTO files (
				folder_id, name, mime_type, size_bytes, sha256_checksum, storage_key,
				current_version, owner_id, upload_status, replication_status, archive_status
			) VALUES ($1, $2, $3, $4, $5, $6, 1, $7, 'uploaded', 'pending', 'pending')
			RETURNING id
		`, in.FolderID, filename, mimeType, written, checksum, storageKey, p.UserID).Scan(&fileID)
		if err != nil {
			return nil, err
		}
	}

	versionID := uuid.New()
	archiveObjKey := fmt.Sprintf("%s/%s", fileID.String(), versionID.String())
	_, err = tx.Exec(ctx, `
		INSERT INTO file_versions (
			id, file_id, version_number, original_filename, mime_type, size_bytes,
			sha256_checksum, operation_type, performed_by, archive_server_id, archive_object_key, archive_verified
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, FALSE)
	`, versionID, fileID, versionNum, filename, mimeType, written, checksum, opType, p.UserID, archSrv.ID, archiveObjKey)
	if err != nil {
		return nil, err
	}

	// Enqueue durable replication task (Secondary) and archive task (Archive)
	repPayload, _ := json.Marshal(map[string]any{"storage_key": storageKey, "version": versionNum})
	repIdem := fmt.Sprintf("replicate_file:%s:v%d:%s", fileID, versionNum, uuid.NewString())
	if _, err := tx.Exec(ctx, `
		INSERT INTO replication_tasks (
			task_type, file_id, folder_id, version_id, target_server_id, idempotency_key, payload, status
		) VALUES ('replicate_file', $1, $2, $3, $4, $5, $6, 'pending')
	`, fileID, in.FolderID, versionID, secSrv.ID, repIdem, repPayload); err != nil {
		return nil, err
	}

	archPayload, _ := json.Marshal(map[string]any{"storage_key": storageKey, "version_id": versionID.String()})
	archIdem := fmt.Sprintf("archive_file:%s:%s", fileID, versionID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO replication_tasks (
			task_type, file_id, folder_id, version_id, target_server_id, idempotency_key, payload, status
		) VALUES ('archive_file', $1, $2, $3, $4, $5, $6, 'pending')
	`, fileID, in.FolderID, versionID, archSrv.ID, archIdem, archPayload); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	if s.nudger != nil {
		s.nudger.Nudge()
	}

	return s.loadFile(ctx, fileID)
}

// DownloadFile opens a streaming reader from Primary (or Secondary fallback if Primary is down and checksum matches).
func (s *FileService) DownloadFile(ctx context.Context, p *auth.Principal, fileID uuid.UUID) (io.ReadCloser, *models.FileRecord, error) {
	rec, err := s.loadFile(ctx, fileID)
	if err != nil {
		return nil, nil, err
	}
	if rec.IsDeleted {
		return nil, nil, ErrNotFound
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionRead); err != nil {
		return nil, nil, mapPermErr(err)
	}

	_, primaryNode, err := s.nodes.TargetByRole(ctx, "primary")
	if err == nil {
		rc, _, sum, gErr := s.storage.GetObject(ctx, primaryNode, rec.StorageKey)
		if gErr == nil && (sum == "" || strings.EqualFold(sum, rec.SHA256Checksum)) {
			return rc, rec, nil
		}
		if rc != nil {
			_ = rc.Close()
		}
	}

	// Fallback to verified Secondary replica if Primary is unavailable
	_, secNode, err := s.nodes.TargetByRole(ctx, "secondary")
	if err == nil {
		rc, _, sum, gErr := s.storage.GetObject(ctx, secNode, rec.StorageKey)
		if gErr == nil && (sum == "" || strings.EqualFold(sum, rec.SHA256Checksum)) {
			return rc, rec, nil
		}
		if rc != nil {
			_ = rc.Close()
		}
	}

	return nil, nil, fmt.Errorf("%w: file content unavailable on primary and secondary nodes", ErrStorageDown)
}

// UpdateFile renames or moves a file in logical metadata (physical storage key remains immutable).
func (s *FileService) UpdateFile(ctx context.Context, p *auth.Principal, fileID uuid.UUID, in UpdateFileInput) (*models.FileRecord, error) {
	rec, err := s.loadFile(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if rec.IsDeleted {
		return nil, ErrNotFound
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionWrite); err != nil {
		return nil, mapPermErr(err)
	}

	newName := rec.Name
	if in.Name != nil {
		validated, err := ValidateResourceName(*in.Name)
		if err != nil {
			return nil, err
		}
		newName = validated
	}

	newFolderID := rec.FolderID
	if in.FolderID != nil && *in.FolderID != rec.FolderID {
		if err := s.perms.RequireFolder(ctx, p, *in.FolderID, permissions.ActionWrite); err != nil {
			return nil, mapPermErr(err)
		}
		newFolderID = *in.FolderID
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE files SET name = $2, folder_id = $3, updated_at = NOW()
		WHERE id = $1 AND is_deleted = FALSE
	`, fileID, newName, newFolderID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, fmt.Errorf("%w: a file named %q already exists in destination folder", ErrConflict, newName)
		}
		return nil, err
	}
	return s.loadFile(ctx, fileID)
}

// DeleteFile preserves the archived snapshot on Archive storage, creates a tombstone,
// removes the current copy from Primary, and enqueues Secondary deletion.
func (s *FileService) DeleteFile(ctx context.Context, p *auth.Principal, fileID uuid.UUID) error {
	rec, err := s.loadFile(ctx, fileID)
	if err != nil {
		return err
	}
	if rec.IsDeleted {
		return ErrNotFound
	}
	if err := s.perms.RequireFolder(ctx, p, rec.FolderID, permissions.ActionDelete); err != nil {
		return mapPermErr(err)
	}

	_, primaryNode, err := s.nodes.TargetByRole(ctx, "primary")
	if err != nil {
		return err
	}
	secSrv, secNode, err := s.nodes.TargetByRole(ctx, "secondary")
	if err != nil {
		return err
	}
	_, archNode, err := s.nodes.TargetByRole(ctx, "archive")
	if err != nil {
		return err
	}

	// Ensure current version is preserved on Archive BEFORE deleting live copies
	if err := s.ensurePreviousArchived(ctx, rec.ID, rec.CurrentVersion, rec.StorageKey, rec.SHA256Checksum, rec.SizeBytes, rec.Name, primaryNode, archNode); err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE files
		SET is_deleted = TRUE, deleted_at = NOW(), archive_status = 'archived', updated_at = NOW()
		WHERE id = $1
	`, rec.ID); err != nil {
		return err
	}

	// Cancel any pending replicate/repair tasks so deleted files never get resurrected
	if _, err := tx.Exec(ctx, `
		UPDATE replication_tasks
		SET status = 'cancelled', updated_at = NOW()
		WHERE file_id = $1 AND task_type IN ('replicate_file', 'repair_file') AND status IN ('pending', 'failed')
	`, rec.ID); err != nil {
		return err
	}

	// Delete live copy from Primary
	primaryDeleted := false
	if delErr := s.storage.DeleteObject(ctx, primaryNode, rec.StorageKey); delErr == nil {
		primaryDeleted = true
	}

	// Best-effort immediate delete on Secondary; always record tombstone + durable task
	secondaryDeleted := false
	secStatus := "pending"
	secErrMsg := ""
	if delErr := s.storage.DeleteObject(ctx, secNode, rec.StorageKey); delErr == nil {
		secondaryDeleted = true
		secStatus = "completed"
	} else {
		secErrMsg = delErr.Error()
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO file_tombstones (
			file_id, folder_id, storage_key, original_name, deleted_by,
			primary_deleted, secondary_deleted, archive_preserved
		) VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE)
		ON CONFLICT (file_id) DO UPDATE SET
			primary_deleted = EXCLUDED.primary_deleted,
			secondary_deleted = EXCLUDED.secondary_deleted,
			archive_preserved = TRUE,
			deleted_by = EXCLUDED.deleted_by,
			deleted_at = NOW(),
			updated_at = NOW()
	`, rec.ID, rec.FolderID, rec.StorageKey, rec.Name, p.UserID, primaryDeleted, secondaryDeleted); err != nil {
		return err
	}

	delPayload, _ := json.Marshal(map[string]string{"storage_key": rec.StorageKey})
	delIdem := fmt.Sprintf("delete_file:%s:%s", rec.ID, uuid.NewString())
	var completedSQL string
	if secStatus == "completed" {
		completedSQL = "NOW()"
	} else {
		completedSQL = "NULL"
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`
		INSERT INTO replication_tasks (
			task_type, file_id, folder_id, target_server_id, idempotency_key, payload, status, last_error, completed_at
		) VALUES ('delete_file', $1, $2, $3, $4, $5, $6, $7, %s)
	`, completedSQL), rec.ID, rec.FolderID, secSrv.ID, delIdem, delPayload, secStatus, secErrMsg); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if s.nudger != nil && secStatus != "completed" {
		s.nudger.Nudge()
	}
	return nil
}

func (s *FileService) ensurePreviousArchived(
	ctx context.Context,
	fileID uuid.UUID,
	versionNum int,
	storageKey string,
	expectedSHA string,
	sizeBytes int64,
	filename string,
	primaryNode, archNode storageclient.NodeTarget,
) error {
	var verID uuid.UUID
	var verified bool
	err := s.pool.QueryRow(ctx, `
		SELECT id, archive_verified
		FROM file_versions
		WHERE file_id = $1 AND version_number = $2
	`, fileID, versionNum).Scan(&verID, &verified)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}

	if ver, vErr := s.storage.VerifyArchive(ctx, archNode, fileID.String(), verID.String(), expectedSHA); vErr == nil && ver.Exists && ver.Valid {
		if !verified {
			_, _ = s.pool.Exec(ctx, `UPDATE file_versions SET archive_verified = TRUE WHERE id = $1`, verID)
		}
		return nil
	}

	rc, _, _, gErr := s.storage.GetObject(ctx, primaryNode, storageKey)
	if gErr != nil {
		_, secNode, sErr := s.nodes.TargetByRole(ctx, "secondary")
		if sErr == nil {
			rc, _, _, gErr = s.storage.GetObject(ctx, secNode, storageKey)
		}
		if gErr != nil {
			return fmt.Errorf("%w: cannot archive current file copy before modification: %v", ErrStorageDown, gErr)
		}
	}
	defer rc.Close()

	if _, pErr := s.storage.PutArchive(ctx, archNode, fileID.String(), verID.String(), expectedSHA, filename, sizeBytes, rc); pErr != nil {
		if !errors.Is(pErr, storageclient.ErrArchiveImmutable) {
			return fmt.Errorf("%w: archive node unreachable or rejected snapshot: %v", ErrStorageDown, pErr)
		}
	}

	ver, vErr := s.storage.VerifyArchive(ctx, archNode, fileID.String(), verID.String(), expectedSHA)
	if vErr != nil || !ver.Exists || !ver.Valid {
		return fmt.Errorf("%w: failed to verify archived snapshot", ErrStorageDown)
	}
	_, _ = s.pool.Exec(ctx, `UPDATE file_versions SET archive_verified = TRUE WHERE id = $1`, verID)
	return nil
}

func (s *FileService) loadFile(ctx context.Context, fileID uuid.UUID) (*models.FileRecord, error) {
	var rec models.FileRecord
	err := s.pool.QueryRow(ctx, `
		SELECT f.id, f.folder_id, fld.name, f.name, f.mime_type, f.size_bytes, f.sha256_checksum,
		       f.storage_key, f.current_version, f.owner_id, u.username,
		       f.upload_status, f.replication_status, f.archive_status, f.last_replication_error,
		       f.is_deleted, f.deleted_at, f.created_at, f.updated_at
		FROM files f
		JOIN folders fld ON fld.id = f.folder_id
		JOIN users u ON u.id = f.owner_id
		WHERE f.id = $1
	`, fileID).Scan(
		&rec.ID, &rec.FolderID, &rec.FolderName, &rec.Name, &rec.MimeType, &rec.SizeBytes,
		&rec.SHA256Checksum, &rec.StorageKey, &rec.CurrentVersion, &rec.OwnerID, &rec.OwnerUsername,
		&rec.UploadStatus, &rec.ReplicationStatus, &rec.ArchiveStatus, &rec.LastReplicationError,
		&rec.IsDeleted, &rec.DeletedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rec, nil
}

