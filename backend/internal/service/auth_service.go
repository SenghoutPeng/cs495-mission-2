package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
)

// AuthService handles login, session verification, and password updates.
type AuthService struct {
	pool   *pgxpool.Pool
	tokens *auth.TokenManager
}

// NewAuthService creates an AuthService.
func NewAuthService(pool *pgxpool.Pool, tokens *auth.TokenManager) *AuthService {
	return &AuthService{pool: pool, tokens: tokens}
}

// IsUserActive satisfies auth.UserActiveChecker.
func (s *AuthService) IsUserActive(ctx context.Context, userID string) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT is_active FROM users WHERE id = $1`, userID).Scan(&active)
	if err != nil {
		return false, err
	}
	return active, nil
}

// Login authenticates by email or username using Argon2id and returns user + JWT.
func (s *AuthService) Login(ctx context.Context, identifier, password string) (*models.User, string, time.Time, error) {
	ident := strings.TrimSpace(strings.ToLower(identifier))
	if ident == "" || password == "" {
		return nil, "", time.Time{}, ErrUnauthorized
	}

	var u models.User
	var passwordHash string
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.email, u.username, u.full_name, u.password_hash, u.department_id,
		       COALESCE(d.name, ''), u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM users u
		LEFT JOIN departments d ON d.id = u.department_id
		WHERE lower(u.email) = $1 OR lower(u.username) = $1
	`, ident).Scan(
		&u.ID, &u.Email, &u.Username, &u.FullName, &passwordHash, &u.DepartmentID,
		&u.DepartmentName, &u.IsActive, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", time.Time{}, ErrUnauthorized
		}
		return nil, "", time.Time{}, err
	}
	if !u.IsActive {
		return nil, "", time.Time{}, ErrUnauthorized
	}

	ok, err := auth.VerifyPassword(password, passwordHash)
	if err != nil || !ok {
		return nil, "", time.Time{}, ErrUnauthorized
	}

	roles, err := s.getUserRoles(ctx, u.ID)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	u.Roles = roles

	token, exp, err := s.tokens.Issue(u.ID, u.Username, u.Email, u.Roles)
	if err != nil {
		return nil, "", time.Time{}, err
	}

	now := time.Now().UTC()
	_, _ = s.pool.Exec(ctx, `UPDATE users SET last_login_at = $2, updated_at = $2 WHERE id = $1`, u.ID, now)
	u.LastLoginAt = &now

	return &u, token, exp, nil
}

// GetMe loads the current user profile from PostgreSQL.
func (s *AuthService) GetMe(ctx context.Context, userID uuid.UUID) (*models.User, error) {
	var u models.User
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.email, u.username, u.full_name, u.department_id,
		       COALESCE(d.name, ''), u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM users u
		LEFT JOIN departments d ON d.id = u.department_id
		WHERE u.id = $1
	`, userID).Scan(
		&u.ID, &u.Email, &u.Username, &u.FullName, &u.DepartmentID,
		&u.DepartmentName, &u.IsActive, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	roles, err := s.getUserRoles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	u.Roles = roles
	return &u, nil
}

// ChangePassword verifies currentPassword and updates to newPassword.
func (s *AuthService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	var storedHash string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&storedHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	ok, err := auth.VerifyPassword(currentPassword, storedHash)
	if err != nil || !ok {
		return ErrUnauthorized
	}
	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return ErrBadInput
	}
	_, err = s.pool.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`, userID, newHash)
	return err
}

func (s *AuthService) getUserRoles(ctx context.Context, userID uuid.UUID) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.name
		FROM roles r
		JOIN user_roles ur ON ur.role_id = r.id
		WHERE ur.user_id = $1
		ORDER BY r.name ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var roles []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		roles = append(roles, r)
	}
	return roles, rows.Err()
}

