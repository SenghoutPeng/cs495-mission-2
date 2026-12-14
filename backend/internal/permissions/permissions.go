package permissions

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
)

var (
	ErrForbidden      = errors.New("insufficient permissions for this operation")
	ErrFolderNotFound = errors.New("folder not found")
)

// Action represents a requested folder or file capability.
type Action string

const (
	ActionRead   Action = "read"
	ActionWrite  Action = "write"
	ActionDelete Action = "delete"
	ActionManage Action = "manage"
)

// FolderAccessInfo holds folder ownership and permission rows for evaluation.
type FolderAccessInfo struct {
	FolderID uuid.UUID
	ParentID *uuid.UUID
	OwnerID  uuid.UUID
	Grants   []Grant
}

// Grant represents a single user or department ACL entry on a folder.
type Grant struct {
	UserID       *uuid.UUID
	DepartmentID *uuid.UUID
	CanRead      bool
	CanWrite     bool
	CanDelete    bool
	CanManage    bool
}

// Lookup abstracts database queries required for permission evaluation.
type Lookup interface {
	GetUserDepartmentID(ctx context.Context, userID uuid.UUID) (*uuid.UUID, error)
	GetFolderAccessChain(ctx context.Context, folderID uuid.UUID) ([]FolderAccessInfo, error)
}

// PGLookup implements Lookup against PostgreSQL.
type PGLookup struct {
	pool *pgxpool.Pool
}

// NewPGLookup creates a PostgreSQL-backed Lookup.
func NewPGLookup(pool *pgxpool.Pool) *PGLookup {
	return &PGLookup{pool: pool}
}

func (l *PGLookup) GetUserDepartmentID(ctx context.Context, userID uuid.UUID) (*uuid.UUID, error) {
	var deptID *uuid.UUID
	err := l.pool.QueryRow(ctx, `SELECT department_id FROM users WHERE id = $1`, userID).Scan(&deptID)
	if err != nil {
		return nil, err
	}
	return deptID, nil
}

func (l *PGLookup) GetFolderAccessChain(ctx context.Context, folderID uuid.UUID) ([]FolderAccessInfo, error) {
	var chain []FolderAccessInfo
	seen := make(map[uuid.UUID]bool)
	current := &folderID

	for current != nil && len(chain) < 32 {
		if seen[*current] {
			break
		}
		seen[*current] = true

		var info FolderAccessInfo
		err := l.pool.QueryRow(ctx, `
			SELECT id, parent_id, owner_id
			FROM folders
			WHERE id = $1 AND is_deleted = FALSE
		`, *current).Scan(&info.FolderID, &info.ParentID, &info.OwnerID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				if len(chain) == 0 {
					return nil, ErrFolderNotFound
				}
				break
			}
			return nil, err
		}

		rows, err := l.pool.Query(ctx, `
			SELECT user_id, department_id, can_read, can_write, can_delete, can_manage
			FROM folder_permissions
			WHERE folder_id = $1
		`, info.FolderID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var g Grant
			if scanErr := rows.Scan(&g.UserID, &g.DepartmentID, &g.CanRead, &g.CanWrite, &g.CanDelete, &g.CanManage); scanErr != nil {
				rows.Close()
				return nil, scanErr
			}
			info.Grants = append(info.Grants, g)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}

		chain = append(chain, info)
		current = info.ParentID
	}

	return chain, nil
}

// Evaluator evaluates effective permissions for a caller on folders.
type Evaluator struct {
	lookup Lookup
}

// NewEvaluator constructs an Evaluator.
func NewEvaluator(lookup Lookup) *Evaluator {
	return &Evaluator{lookup: lookup}
}

// EffectiveFolderPermissions computes effective read/write/delete/manage permissions.
// Rules:
//   - Admins always have full permissions.
//   - Folder owners (or owners of an ancestor folder) have full permissions.
//   - User-specific and department-wide grants on the folder and its ancestors combine additively.
func (e *Evaluator) EffectiveFolderPermissions(ctx context.Context, p *auth.Principal, folderID uuid.UUID) (models.EffectivePermission, error) {
	if p == nil {
		return models.EffectivePermission{}, ErrForbidden
	}
	if p.IsAdmin() {
		return models.EffectivePermission{
			CanRead:   true,
			CanWrite:  true,
			CanDelete: true,
			CanManage: true,
		}, nil
	}

	chain, err := e.lookup.GetFolderAccessChain(ctx, folderID)
	if err != nil {
		return models.EffectivePermission{}, err
	}

	deptID, err := e.lookup.GetUserDepartmentID(ctx, p.UserID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return models.EffectivePermission{}, fmt.Errorf("lookup user department: %w", err)
	}

	var eff models.EffectivePermission
	for _, node := range chain {
		if node.OwnerID == p.UserID {
			return models.EffectivePermission{
				CanRead:   true,
				CanWrite:  true,
				CanDelete: true,
				CanManage: true,
			}, nil
		}
		for _, g := range node.Grants {
			matchUser := g.UserID != nil && *g.UserID == p.UserID
			matchDept := g.DepartmentID != nil && deptID != nil && *g.DepartmentID == *deptID
			if matchUser || matchDept {
				eff.CanRead = eff.CanRead || g.CanRead
				eff.CanWrite = eff.CanWrite || g.CanWrite
				eff.CanDelete = eff.CanDelete || g.CanDelete
				eff.CanManage = eff.CanManage || g.CanManage
			}
		}
	}

	// Manage implies read; write/delete imply read when explicitly granted.
	if eff.CanManage {
		eff.CanRead = true
	}
	return eff, nil
}

// RequireFolder verifies that the caller holds the requested Action on folderID.
func (e *Evaluator) RequireFolder(ctx context.Context, p *auth.Principal, folderID uuid.UUID, action Action) error {
	eff, err := e.EffectiveFolderPermissions(ctx, p, folderID)
	if err != nil {
		return err
	}
	allowed := false
	switch action {
	case ActionRead:
		allowed = eff.CanRead
	case ActionWrite:
		allowed = eff.CanWrite
	case ActionDelete:
		allowed = eff.CanDelete
	case ActionManage:
		allowed = eff.CanManage
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

