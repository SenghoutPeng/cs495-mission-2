package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
)

// SeedDevData inserts development-only accounts, department, and starter folder.
// Refuses to run when appEnv == "production".
func SeedDevData(ctx context.Context, pool *pgxpool.Pool, appEnv string) error {
	if appEnv == "production" {
		return fmt.Errorf("refusing to seed default development credentials in production")
	}

	var deptID uuid.UUID
	err := pool.QueryRow(ctx, `
		INSERT INTO departments (name, description)
		VALUES ('Engineering', 'Default development engineering department')
		ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description
		RETURNING id
	`).Scan(&deptID)
	if err != nil {
		return fmt.Errorf("seed department: %w", err)
	}

	adminID, err := ensureUser(ctx, pool, "admin@example.com", "admin", "System Administrator", "password", "admin", &deptID)
	if err != nil {
		return err
	}
	aliceID, err := ensureUser(ctx, pool, "user@example.com", "user", "Normal User", "password", "user", &deptID)
	if err != nil {
		return err
	}

	// Create example starter folder if no active root folders exist
	var folderID uuid.UUID
	err = pool.QueryRow(ctx, `
		SELECT id FROM folders WHERE lower(name) = 'shared documents' AND parent_id IS NULL AND is_deleted = FALSE
	`).Scan(&folderID)
	if err != nil {
		err = pool.QueryRow(ctx, `
			INSERT INTO folders (name, parent_id, department_id, owner_id, storage_key)
			VALUES ('Shared Documents', NULL, $1, $2, $3)
			RETURNING id
		`, deptID, adminID, "obj_seed_shared_docs").Scan(&folderID)
		if err != nil {
			return fmt.Errorf("seed folder: %w", err)
		}
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO folder_permissions (folder_id, user_id, can_read, can_write, can_delete, can_manage, granted_by)
		VALUES ($1, $2, TRUE, TRUE, TRUE, FALSE, $3)
		ON CONFLICT DO NOTHING
	`, folderID, aliceID, adminID)
	if err != nil {
		return fmt.Errorf("seed folder permission: %w", err)
	}

	return nil
}

func ensureUser(
	ctx context.Context,
	pool *pgxpool.Pool,
	email, username, fullName, plainPass, roleName string,
	deptID *uuid.UUID,
) (uuid.UUID, error) {
	var uid uuid.UUID
	err := pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&uid)
	if err == nil {
		return uid, nil
	}

	hash, err := auth.HashPassword(plainPass)
	if err != nil {
		return uuid.Nil, err
	}

	err = pool.QueryRow(ctx, `
		INSERT INTO users (email, username, full_name, password_hash, department_id, is_active)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		RETURNING id
	`, email, username, fullName, hash, deptID).Scan(&uid)
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert dev user %s: %w", email, err)
	}

	var roleID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM roles WHERE name = $1`, roleName).Scan(&roleID); err != nil {
		return uuid.Nil, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, uid, roleID); err != nil {
		return uuid.Nil, err
	}
	return uid, nil
}

