package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
)

// UserService manages users, roles, and departments.
type UserService struct {
	pool *pgxpool.Pool
}

// NewUserService creates a UserService.
func NewUserService(pool *pgxpool.Pool) *UserService {
	return &UserService{pool: pool}
}

type CreateUserInput struct {
	Email        string     `json:"email"`
	Username     string     `json:"username"`
	FullName     string     `json:"full_name"`
	Password     string     `json:"password"`
	Role         string     `json:"role"`
	DepartmentID *uuid.UUID `json:"department_id"`
}

type UpdateUserInput struct {
	FullName     *string    `json:"full_name"`
	Role         *string    `json:"role"`
	DepartmentID *uuid.UUID `json:"department_id"`
	IsActive     *bool      `json:"is_active"`
	Password     *string    `json:"password"`
}

// ListUsers returns paginated users or all users with roles and departments.
func (s *UserService) ListUsers(ctx context.Context) ([]models.User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.email, u.username, u.full_name, u.department_id,
		       COALESCE(d.name, ''), u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM users u
		LEFT JOIN departments d ON d.id = u.department_id
		ORDER BY u.created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []models.User
	for rows.Next() {
		var u models.User
		if err := rows.Scan(
			&u.ID, &u.Email, &u.Username, &u.FullName, &u.DepartmentID,
			&u.DepartmentName, &u.IsActive, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range users {
		roleRows, err := s.pool.Query(ctx, `
			SELECT r.name FROM roles r
			JOIN user_roles ur ON ur.role_id = r.id
			WHERE ur.user_id = $1
		`, users[i].ID)
		if err != nil {
			return nil, err
		}
		for roleRows.Next() {
			var rn string
			if roleRows.Scan(&rn) == nil {
				users[i].Roles = append(users[i].Roles, rn)
			}
		}
		roleRows.Close()
	}
	return users, nil
}

// CreateUser creates a new user and assigns their role.
func (s *UserService) CreateUser(ctx context.Context, in CreateUserInput) (*models.User, error) {
	email := strings.TrimSpace(strings.ToLower(in.Email))
	username := strings.TrimSpace(strings.ToLower(in.Username))
	fullName := strings.TrimSpace(in.FullName)
	roleName := strings.TrimSpace(strings.ToLower(in.Role))
	if roleName == "" {
		roleName = "user"
	}
	if email == "" || !strings.Contains(email, "@") || username == "" || fullName == "" {
		return nil, fmt.Errorf("%w: valid email, username, and full_name are required", ErrBadInput)
	}
	if roleName != "admin" && roleName != "user" {
		return nil, fmt.Errorf("%w: role must be admin or user", ErrBadInput)
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO users (email, username, full_name, password_hash, department_id, is_active)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		RETURNING id
	`, email, username, fullName, hash, in.DepartmentID).Scan(&userID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, fmt.Errorf("%w: email or username already exists", ErrConflict)
		}
		return nil, err
	}

	var roleID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE name = $1`, roleName).Scan(&roleID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)`, userID, roleID); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	authSvc := NewAuthService(s.pool, nil)
	return authSvc.GetMe(ctx, userID)
}

// UpdateUser updates profile, role, department, active flag, or password.
func (s *UserService) UpdateUser(ctx context.Context, userID uuid.UUID, in UpdateUserInput) (*models.User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}

	if in.FullName != nil {
		trimmed := strings.TrimSpace(*in.FullName)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: full_name cannot be empty", ErrBadInput)
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET full_name = $2, updated_at = NOW() WHERE id = $1`, userID, trimmed); err != nil {
			return nil, err
		}
	}
	if in.DepartmentID != nil {
		if *in.DepartmentID == uuid.Nil {
			_, err = tx.Exec(ctx, `UPDATE users SET department_id = NULL, updated_at = NOW() WHERE id = $1`, userID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE users SET department_id = $2, updated_at = NOW() WHERE id = $1`, userID, *in.DepartmentID)
		}
		if err != nil {
			return nil, err
		}
	}
	if in.IsActive != nil {
		if _, err := tx.Exec(ctx, `UPDATE users SET is_active = $2, updated_at = NOW() WHERE id = $1`, userID, *in.IsActive); err != nil {
			return nil, err
		}
	}
	if in.Password != nil && *in.Password != "" {
		hash, err := auth.HashPassword(*in.Password)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`, userID, hash); err != nil {
			return nil, err
		}
	}
	if in.Role != nil {
		roleName := strings.TrimSpace(strings.ToLower(*in.Role))
		if roleName != "admin" && roleName != "user" {
			return nil, fmt.Errorf("%w: role must be admin or user", ErrBadInput)
		}
		var roleID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE name = $1`, roleName).Scan(&roleID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_roles WHERE user_id = $1`, userID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)`, userID, roleID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return NewAuthService(s.pool, nil).GetMe(ctx, userID)
}

// DeleteUser deactivates or deletes a user (prevents deleting self or owning users cleanly).
func (s *UserService) DeleteUser(ctx context.Context, actorID, targetID uuid.UUID) error {
	if actorID == targetID {
		return fmt.Errorf("%w: cannot delete your own active account", ErrBadInput)
	}
	var hasAssets bool
	_ = s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM folders WHERE owner_id = $1)
		    OR EXISTS(SELECT 1 FROM files WHERE owner_id = $1)
		    OR EXISTS(SELECT 1 FROM file_versions WHERE performed_by = $1)
	`, targetID).Scan(&hasAssets)

	if hasAssets {
		// Soft-deactivate when user owns files/versions to preserve referential audit history
		tag, err := s.pool.Exec(ctx, `UPDATE users SET is_active = FALSE, updated_at = NOW() WHERE id = $1`, targetID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	}

	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, targetID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListDepartments returns all departments.
func (s *UserService) ListDepartments(ctx context.Context) ([]models.Department, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, description, created_at, updated_at
		FROM departments
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.Department
	for rows.Next() {
		var d models.Department
		if err := rows.Scan(&d.ID, &d.Name, &d.Description, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CreateDepartment adds a new department.
func (s *UserService) CreateDepartment(ctx context.Context, name, description string) (*models.Department, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: department name is required", ErrBadInput)
	}
	var d models.Department
	err := s.pool.QueryRow(ctx, `
		INSERT INTO departments (name, description)
		VALUES ($1, $2)
		RETURNING id, name, description, created_at, updated_at
	`, trimmed, strings.TrimSpace(description)).Scan(&d.ID, &d.Name, &d.Description, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, fmt.Errorf("%w: department already exists", ErrConflict)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &d, nil
}

