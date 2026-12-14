package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// FolderService handles logical folders, storage node directory sync, and folder ACLs.
type FolderService struct {
	pool    *pgxpool.Pool
	perms   *permissions.Evaluator
	nodes   *NodeRegistry
	storage storageclient.Client
	nudger  TaskNudger
}

// NewFolderService creates a FolderService.
func NewFolderService(
	pool *pgxpool.Pool,
	perms *permissions.Evaluator,
	nodes *NodeRegistry,
	storage storageclient.Client,
	nudger TaskNudger,
) *FolderService {
	return &FolderService{
		pool:    pool,
		perms:   perms,
		nodes:   nodes,
		storage: storage,
		nudger:  nudger,
	}
}

type CreateFolderInput struct {
	Name         string     `json:"name"`
	ParentID     *uuid.UUID `json:"parent_id"`
	DepartmentID *uuid.UUID `json:"department_id"`
}

type UpdateFolderInput struct {
	Name         *string    `json:"name"`
	ParentID     *uuid.UUID `json:"parent_id"`
	MoveToRoot   bool       `json:"move_to_root"`
	DepartmentID *uuid.UUID `json:"department_id"`
}

type FolderDetails struct {
	Folder      models.Folder              `json:"folder"`
	Breadcrumbs []models.Breadcrumb        `json:"breadcrumbs"`
	Subfolders  []models.Folder            `json:"subfolders"`
	Files       []models.FileRecord        `json:"files"`
	Permissions models.EffectivePermission `json:"permissions"`
}

// ListFolders returns folders visible to the caller, optionally filtered by parent_id or search query.
func (s *FolderService) ListFolders(ctx context.Context, p *auth.Principal, parentID *uuid.UUID, all bool, search string) ([]models.Folder, error) {
	var rows pgx.Rows
	var err error

	search = strings.TrimSpace(search)
	if all {
		rows, err = s.pool.Query(ctx, `
			SELECT f.id, f.name, f.parent_id, f.department_id, COALESCE(d.name, ''),
			       f.owner_id, u.username, f.storage_key, f.is_deleted, f.created_at, f.updated_at
			FROM folders f
			LEFT JOIN departments d ON d.id = f.department_id
			JOIN users u ON u.id = f.owner_id
			WHERE f.is_deleted = FALSE
			  AND ($1 = '' OR f.name ILIKE '%' || $1 || '%')
			ORDER BY f.name ASC
		`, search)
	} else if parentID == nil {
		rows, err = s.pool.Query(ctx, `
			SELECT f.id, f.name, f.parent_id, f.department_id, COALESCE(d.name, ''),
			       f.owner_id, u.username, f.storage_key, f.is_deleted, f.created_at, f.updated_at
			FROM folders f
			LEFT JOIN departments d ON d.id = f.department_id
			JOIN users u ON u.id = f.owner_id
			WHERE f.is_deleted = FALSE AND f.parent_id IS NULL
			  AND ($1 = '' OR f.name ILIKE '%' || $1 || '%')
			ORDER BY f.name ASC
		`, search)
	} else {
		if err := s.perms.RequireFolder(ctx, p, *parentID, permissions.ActionRead); err != nil {
			return nil, mapPermErr(err)
		}
		rows, err = s.pool.Query(ctx, `
			SELECT f.id, f.name, f.parent_id, f.department_id, COALESCE(d.name, ''),
			       f.owner_id, u.username, f.storage_key, f.is_deleted, f.created_at, f.updated_at
			FROM folders f
			LEFT JOIN departments d ON d.id = f.department_id
			JOIN users u ON u.id = f.owner_id
			WHERE f.is_deleted = FALSE AND f.parent_id = $1
			  AND ($2 = '' OR f.name ILIKE '%' || $2 || '%')
			ORDER BY f.name ASC
		`, *parentID, search)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []models.Folder
	for rows.Next() {
		var f models.Folder
		if err := rows.Scan(
			&f.ID, &f.Name, &f.ParentID, &f.DepartmentID, &f.DepartmentName,
			&f.OwnerID, &f.OwnerUsername, &f.StorageKey, &f.IsDeleted, &f.CreatedAt, &f.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if p.IsAdmin() {
			result = append(result, f)
			continue
		}
		if err := s.perms.RequireFolder(ctx, p, f.ID, permissions.ActionRead); err == nil {
			result = append(result, f)
		}
	}
	return result, rows.Err()
}

// CreateFolder creates a folder in PostgreSQL, commits it on Primary, and replicates to Secondary & Archive.
func (s *FolderService) CreateFolder(ctx context.Context, p *auth.Principal, in CreateFolderInput) (*models.Folder, error) {
	name, err := ValidateResourceName(in.Name)
	if err != nil {
		return nil, err
	}

	if in.ParentID != nil {
		if err := s.perms.RequireFolder(ctx, p, *in.ParentID, permissions.ActionWrite); err != nil {
			return nil, mapPermErr(err)
		}
	}

	storageKey, err := NewStorageKey()
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var folder models.Folder
	err = tx.QueryRow(ctx, `
		INSERT INTO folders (name, parent_id, department_id, owner_id, storage_key)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, name, parent_id, department_id, owner_id, storage_key, is_deleted, created_at, updated_at
	`, name, in.ParentID, in.DepartmentID, p.UserID, storageKey).Scan(
		&folder.ID, &folder.Name, &folder.ParentID, &folder.DepartmentID,
		&folder.OwnerID, &folder.StorageKey, &folder.IsDeleted, &folder.CreatedAt, &folder.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" {
				return nil, fmt.Errorf("%w: a folder named %q already exists here", ErrConflict, name)
			}
			if pgErr.Code == "23503" {
				return nil, fmt.Errorf("%w: parent folder or department not found", ErrBadInput)
			}
		}
		return nil, err
	}

	logicalPath := "/" + folder.Name
	if folder.ParentID != nil {
		parentPath, err := s.computePathTx(ctx, tx, *folder.ParentID)
		if err == nil {
			logicalPath = parentPath + "/" + folder.Name
		}
	}
	folder.LogicalPath = logicalPath

	// Create synchronously on Primary storage node before committing DB transaction
	_, primaryNode, err := s.nodes.TargetByRole(ctx, "primary")
	if err != nil {
		return nil, err
	}
	var pStr string
	if folder.ParentID != nil {
		pStr = folder.ParentID.String()
	}
	meta := storageclient.FolderMetadata{
		FolderID:    folder.ID.String(),
		Name:        folder.Name,
		ParentID:    pStr,
		LogicalPath: logicalPath,
	}
	if _, err := s.storage.PutFolder(ctx, primaryNode, meta); err != nil {
		return nil, fmt.Errorf("%w: primary storage folder creation failed: %v", ErrStorageDown, err)
	}

	// Enqueue durable folder creation tasks for Secondary and Archive (and try immediate sync too)
	secSrv, secNode, secErr := s.nodes.TargetByRole(ctx, "secondary")
	archSrv, archNode, archErr := s.nodes.TargetByRole(ctx, "archive")

	if secErr == nil {
		secStatus := "pending"
		secErrMsg := ""
		if _, err := s.storage.PutFolder(ctx, secNode, meta); err == nil {
			secStatus = "completed"
		} else {
			secErrMsg = err.Error()
		}
		if err := insertFolderTaskTx(ctx, tx, "create_folder", folder.ID, secSrv.ID, secStatus, secErrMsg); err != nil {
			return nil, err
		}
	}
	if archErr == nil {
		archStatus := "pending"
		archErrMsg := ""
		if _, err := s.storage.PutFolder(ctx, archNode, meta); err == nil {
			archStatus = "completed"
		} else {
			archErrMsg = err.Error()
		}
		if err := insertFolderTaskTx(ctx, tx, "create_folder", folder.ID, archSrv.ID, archStatus, archErrMsg); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	if s.nudger != nil {
		s.nudger.Nudge()
	}

	folder.OwnerUsername = p.Username
	return &folder, nil
}

// GetFolderDetails loads folder metadata, breadcrumbs, subfolders, files, and effective caller permissions.
func (s *FolderService) GetFolderDetails(ctx context.Context, p *auth.Principal, folderID uuid.UUID) (*FolderDetails, error) {
	eff, err := s.perms.EffectiveFolderPermissions(ctx, p, folderID)
	if err != nil {
		return nil, mapPermErr(err)
	}
	if !eff.CanRead {
		return nil, ErrForbidden
	}

	folder, err := s.getFolderByID(ctx, folderID)
	if err != nil {
		return nil, err
	}

	breadcrumbs, err := s.getBreadcrumbs(ctx, folderID)
	if err != nil {
		return nil, err
	}

	subfolders, err := s.ListFolders(ctx, p, &folderID, false, "")
	if err != nil {
		return nil, err
	}

	files, err := s.listFilesInFolder(ctx, folderID)
	if err != nil {
		return nil, err
	}

	return &FolderDetails{
		Folder:      *folder,
		Breadcrumbs: breadcrumbs,
		Subfolders:  subfolders,
		Files:       files,
		Permissions: eff,
	}, nil
}

// UpdateFolder renames or moves a folder and propagates metadata changes across storage nodes.
func (s *FolderService) UpdateFolder(ctx context.Context, p *auth.Principal, folderID uuid.UUID, in UpdateFolderInput) (*models.Folder, error) {
	if err := s.perms.RequireFolder(ctx, p, folderID, permissions.ActionWrite); err != nil {
		return nil, mapPermErr(err)
	}

	cur, err := s.getFolderByID(ctx, folderID)
	if err != nil {
		return nil, err
	}

	newName := cur.Name
	if in.Name != nil {
		validated, err := ValidateResourceName(*in.Name)
		if err != nil {
			return nil, err
		}
		newName = validated
	}

	newParentID := cur.ParentID
	if in.MoveToRoot {
		if !p.IsAdmin() {
			return nil, fmt.Errorf("%w: only administrators can move folders to root", ErrForbidden)
		}
		newParentID = nil
	} else if in.ParentID != nil {
		if *in.ParentID == folderID {
			return nil, fmt.Errorf("%w: cannot move a folder into itself", ErrBadInput)
		}
		if err := s.perms.RequireFolder(ctx, p, *in.ParentID, permissions.ActionWrite); err != nil {
			return nil, mapPermErr(err)
		}
		isDesc, err := s.isDescendant(ctx, *in.ParentID, folderID)
		if err != nil {
			return nil, err
		}
		if isDesc {
			return nil, fmt.Errorf("%w: cannot move a folder into one of its subfolders", ErrBadInput)
		}
		newParentID = in.ParentID
	}

	newDeptID := cur.DepartmentID
	if in.DepartmentID != nil {
		if *in.DepartmentID == uuid.Nil {
			newDeptID = nil
		} else {
			newDeptID = in.DepartmentID
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		UPDATE folders
		SET name = $2, parent_id = $3, department_id = $4, updated_at = NOW()
		WHERE id = $1 AND is_deleted = FALSE
	`, folderID, newName, newParentID, newDeptID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, fmt.Errorf("%w: a folder named %q already exists in target location", ErrConflict, newName)
		}
		return nil, err
	}

	logicalPath, err := s.computePathTx(ctx, tx, folderID)
	if err != nil {
		logicalPath = "/" + newName
	}

	var pStr string
	if newParentID != nil {
		pStr = newParentID.String()
	}
	meta := storageclient.FolderMetadata{
		FolderID:    folderID.String(),
		Name:        newName,
		ParentID:    pStr,
		LogicalPath: logicalPath,
	}

	_, primaryNode, err := s.nodes.TargetByRole(ctx, "primary")
	if err == nil {
		_, _ = s.storage.PutFolder(ctx, primaryNode, meta)
	}

	for _, role := range []string{"secondary", "archive"} {
		srv, node, err := s.nodes.TargetByRole(ctx, role)
		if err != nil {
			continue
		}
		status := "pending"
		errMsg := ""
		if _, putErr := s.storage.PutFolder(ctx, node, meta); putErr == nil {
			status = "completed"
		} else {
			errMsg = putErr.Error()
		}
		_ = insertFolderTaskTx(ctx, tx, "rename_folder", folderID, srv.ID, status, errMsg)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if s.nudger != nil {
		s.nudger.Nudge()
	}

	return s.getFolderByID(ctx, folderID)
}

// DeleteFolder soft-deletes an empty folder (or rejects if it still contains active items unless recursive=true).
func (s *FolderService) DeleteFolder(ctx context.Context, p *auth.Principal, folderID uuid.UUID) error {
	if err := s.perms.RequireFolder(ctx, p, folderID, permissions.ActionDelete); err != nil {
		return mapPermErr(err)
	}

	var hasChildren bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM folders WHERE parent_id = $1 AND is_deleted = FALSE)
		    OR EXISTS(SELECT 1 FROM files WHERE folder_id = $1 AND is_deleted = FALSE)
	`, folderID).Scan(&hasChildren)
	if err != nil {
		return err
	}
	if hasChildren {
		return fmt.Errorf("%w: folder is not empty; delete or move contained files and subfolders first", ErrConflict)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE folders SET is_deleted = TRUE, deleted_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND is_deleted = FALSE
	`, folderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if _, primaryNode, err := s.nodes.TargetByRole(ctx, "primary"); err == nil {
		if delErr := s.storage.DeleteFolder(ctx, primaryNode, folderID.String()); delErr != nil {
			return fmt.Errorf("%w: failed removing folder from primary: %v", ErrStorageDown, delErr)
		}
	}

	for _, role := range []string{"secondary", "archive"} {
		srv, node, err := s.nodes.TargetByRole(ctx, role)
		if err != nil {
			continue
		}
		status := "pending"
		errMsg := ""
		if delErr := s.storage.DeleteFolder(ctx, node, folderID.String()); delErr == nil {
			status = "completed"
		} else {
			errMsg = delErr.Error()
		}
		_ = insertFolderTaskTx(ctx, tx, "delete_folder", folderID, srv.ID, status, errMsg)
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if s.nudger != nil {
		s.nudger.Nudge()
	}
	return nil
}

// GetPermissions lists explicit ACL grants on a folder.
func (s *FolderService) GetPermissions(ctx context.Context, p *auth.Principal, folderID uuid.UUID) ([]models.FolderPermission, error) {
	if err := s.perms.RequireFolder(ctx, p, folderID, permissions.ActionManage); err != nil {
		return nil, mapPermErr(err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT fp.id, fp.folder_id, fp.user_id, COALESCE(u.username, ''), COALESCE(u.email, ''),
		       fp.department_id, COALESCE(d.name, ''),
		       fp.can_read, fp.can_write, fp.can_delete, fp.can_manage, fp.granted_by,
		       fp.created_at, fp.updated_at
		FROM folder_permissions fp
		LEFT JOIN users u ON u.id = fp.user_id
		LEFT JOIN departments d ON d.id = fp.department_id
		WHERE fp.folder_id = $1
		ORDER BY fp.created_at ASC
	`, folderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.FolderPermission
	for rows.Next() {
		var fp models.FolderPermission
		if err := rows.Scan(
			&fp.ID, &fp.FolderID, &fp.UserID, &fp.Username, &fp.UserEmail,
			&fp.DepartmentID, &fp.DepartmentName,
			&fp.CanRead, &fp.CanWrite, &fp.CanDelete, &fp.CanManage, &fp.GrantedBy,
			&fp.CreatedAt, &fp.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, fp)
	}
	return out, rows.Err()
}

type PermissionRuleInput struct {
	UserID       *uuid.UUID `json:"user_id"`
	DepartmentID *uuid.UUID `json:"department_id"`
	CanRead      bool       `json:"can_read"`
	CanWrite     bool       `json:"can_write"`
	CanDelete    bool       `json:"can_delete"`
	CanManage    bool       `json:"can_manage"`
}

// SetPermissions replaces explicit ACL grants on a folder.
func (s *FolderService) SetPermissions(ctx context.Context, p *auth.Principal, folderID uuid.UUID, rules []PermissionRuleInput) ([]models.FolderPermission, error) {
	if err := s.perms.RequireFolder(ctx, p, folderID, permissions.ActionManage); err != nil {
		return nil, mapPermErr(err)
	}

	for _, r := range rules {
		if (r.UserID == nil && r.DepartmentID == nil) || (r.UserID != nil && r.DepartmentID != nil) {
			return nil, fmt.Errorf("%w: each permission rule must specify exactly one of user_id or department_id", ErrBadInput)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM folder_permissions WHERE folder_id = $1`, folderID); err != nil {
		return nil, err
	}

	for _, r := range rules {
		_, err := tx.Exec(ctx, `
			INSERT INTO folder_permissions (
				folder_id, user_id, department_id, can_read, can_write, can_delete, can_manage, granted_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, folderID, r.UserID, r.DepartmentID, r.CanRead, r.CanWrite, r.CanDelete, r.CanManage, p.UserID)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) {
				if pgErr.Code == "23503" {
					return nil, fmt.Errorf("%w: referenced user or department not found", ErrBadInput)
				}
				if pgErr.Code == "23505" {
					return nil, fmt.Errorf("%w: duplicate permission subject", ErrConflict)
				}
			}
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetPermissions(ctx, p, folderID)
}

func (s *FolderService) getFolderByID(ctx context.Context, folderID uuid.UUID) (*models.Folder, error) {
	var f models.Folder
	err := s.pool.QueryRow(ctx, `
		SELECT f.id, f.name, f.parent_id, f.department_id, COALESCE(d.name, ''),
		       f.owner_id, u.username, f.storage_key, f.is_deleted, f.created_at, f.updated_at
		FROM folders f
		LEFT JOIN departments d ON d.id = f.department_id
		JOIN users u ON u.id = f.owner_id
		WHERE f.id = $1 AND f.is_deleted = FALSE
	`, folderID).Scan(
		&f.ID, &f.Name, &f.ParentID, &f.DepartmentID, &f.DepartmentName,
		&f.OwnerID, &f.OwnerUsername, &f.StorageKey, &f.IsDeleted, &f.CreatedAt, &f.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	bc, err := s.getBreadcrumbs(ctx, folderID)
	if err == nil && len(bc) > 0 {
		var parts []string
		for _, b := range bc {
			parts = append(parts, b.Name)
		}
		f.LogicalPath = "/" + strings.Join(parts, "/")
	}
	return &f, nil
}

func (s *FolderService) getBreadcrumbs(ctx context.Context, folderID uuid.UUID) ([]models.Breadcrumb, error) {
	var chain []models.Breadcrumb
	seen := make(map[uuid.UUID]bool)
	cur := &folderID
	for cur != nil && len(chain) < 32 {
		if seen[*cur] {
			break
		}
		seen[*cur] = true
		var bc models.Breadcrumb
		var parent *uuid.UUID
		err := s.pool.QueryRow(ctx, `SELECT id, name, parent_id FROM folders WHERE id = $1`, *cur).Scan(&bc.ID, &bc.Name, &parent)
		if err != nil {
			break
		}
		chain = append([]models.Breadcrumb{bc}, chain...)
		cur = parent
	}
	return chain, nil
}

func (s *FolderService) listFilesInFolder(ctx context.Context, folderID uuid.UUID) ([]models.FileRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.folder_id, fld.name, f.name, f.mime_type, f.size_bytes, f.sha256_checksum,
		       f.storage_key, f.current_version, f.owner_id, u.username,
		       f.upload_status, f.replication_status, f.archive_status, f.last_replication_error,
		       f.is_deleted, f.deleted_at, f.created_at, f.updated_at
		FROM files f
		JOIN folders fld ON fld.id = f.folder_id
		JOIN users u ON u.id = f.owner_id
		WHERE f.folder_id = $1 AND f.is_deleted = FALSE
		ORDER BY f.name ASC
	`, folderID)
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
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *FolderService) computePathTx(ctx context.Context, tx pgx.Tx, folderID uuid.UUID) (string, error) {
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
		if err := tx.QueryRow(ctx, `SELECT name, parent_id FROM folders WHERE id = $1`, *cur).Scan(&name, &parent); err != nil {
			return "", err
		}
		parts = append([]string{name}, parts...)
		cur = parent
	}
	return "/" + strings.Join(parts, "/"), nil
}

func (s *FolderService) isDescendant(ctx context.Context, candidateID, ancestorID uuid.UUID) (bool, error) {
	cur := &candidateID
	seen := make(map[uuid.UUID]bool)
	for cur != nil && len(seen) < 32 {
		if *cur == ancestorID {
			return true, nil
		}
		if seen[*cur] {
			break
		}
		seen[*cur] = true
		var parent *uuid.UUID
		err := s.pool.QueryRow(ctx, `SELECT parent_id FROM folders WHERE id = $1`, *cur).Scan(&parent)
		if err != nil {
			return false, err
		}
		cur = parent
	}
	return false, nil
}

func insertFolderTaskTx(ctx context.Context, tx pgx.Tx, taskType string, folderID, serverID uuid.UUID, status, errMsg string) error {
	idem := fmt.Sprintf("%s:%s:%s:%s", taskType, folderID, serverID, uuid.NewString())
	payload, _ := json.Marshal(map[string]string{"folder_id": folderID.String()})
	var completedSQL string
	if status == "completed" {
		completedSQL = "NOW()"
	} else {
		completedSQL = "NULL"
	}
	_, err := tx.Exec(ctx, fmt.Sprintf(`
		INSERT INTO replication_tasks (
			task_type, folder_id, target_server_id, idempotency_key, payload, status, last_error, completed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, %s)
	`, completedSQL), taskType, folderID, serverID, idem, payload, status, errMsg)
	return err
}

func mapPermErr(err error) error {
	switch {
	case errors.Is(err, permissions.ErrFolderNotFound):
		return ErrNotFound
	case errors.Is(err, permissions.ErrForbidden):
		return ErrForbidden
	default:
		return err
	}
}

