package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/config"
	"vaultsync/backend/internal/geo"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/storageclient"
)

// NodeRegistry synchronizes configured storage nodes into PostgreSQL and pairs them
// with in-memory Bearer tokens (tokens are never persisted in PostgreSQL).
type NodeRegistry struct {
	pool   *pgxpool.Pool
	tokens map[string]string
}

// NewNodeRegistry creates a NodeRegistry from runtime configuration.
func NewNodeRegistry(pool *pgxpool.Pool, nodes []config.StorageNodeConfig) *NodeRegistry {
	tokens := make(map[string]string, len(nodes))
	for _, n := range nodes {
		tokens[n.Role] = n.Token
	}
	return &NodeRegistry{pool: pool, tokens: tokens}
}

// EnsureRegistered upserts any storage nodes configured via environment variables.
func (r *NodeRegistry) EnsureRegistered(ctx context.Context, nodes []config.StorageNodeConfig) error {
	for _, n := range nodes {
		region := strings.TrimSpace(n.Region)
		if region == "" || strings.EqualFold(region, "auto") {
			region = geo.LookupIP(ctx, n.URL).Region
		}
		_, err := r.pool.Exec(ctx, `
			INSERT INTO storage_servers (name, role, region, base_url, status, is_enabled)
			VALUES ($1, $2, $3, $4, 'unknown', TRUE)
			ON CONFLICT (role) DO UPDATE SET
				name = EXCLUDED.name,
				region = EXCLUDED.region,
				base_url = EXCLUDED.base_url,
				updated_at = NOW()
		`, n.Name, n.Role, region, strings.TrimRight(n.URL, "/"))
		if err != nil {
			return fmt.Errorf("register storage node %s: %w", n.Role, err)
		}
	}
	return nil
}

// OnboardNode registers or updates a storage node by IP/URL and auto-detects its region via ip-api.com.
func (r *NodeRegistry) OnboardNode(ctx context.Context, role, ipOrURL, customRegion, sshUser, remoteDir string) (models.StorageServer, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role != "primary" && role != "secondary" && role != "archive" {
		return models.StorageServer{}, fmt.Errorf("%w: role must be primary, secondary, or archive", ErrBadInput)
	}
	raw := strings.TrimSpace(ipOrURL)
	if raw == "" {
		return models.StorageServer{}, fmt.Errorf("%w: ip or url is required", ErrBadInput)
	}

	baseURL := raw
	if !strings.Contains(raw, "://") {
		if strings.TrimSpace(sshUser) == "" {
			sshUser = "ubuntu"
		}
		if strings.TrimSpace(remoteDir) == "" {
			remoteDir = "/srv/distributed-storage"
		}
		baseURL = fmt.Sprintf("ssh://%s@%s:22%s", sshUser, raw, "/"+strings.TrimLeft(remoteDir, "/"))
	}

	region := strings.TrimSpace(customRegion)
	if region == "" || strings.EqualFold(region, "auto") {
		region = geo.LookupIP(ctx, raw).Region
	}
	name := "storage-" + role

	var srv models.StorageServer
	err := r.pool.QueryRow(ctx, `
		INSERT INTO storage_servers (name, role, region, base_url, status, is_enabled)
		VALUES ($1, $2, $3, $4, 'unknown', TRUE)
		ON CONFLICT (role) DO UPDATE SET
			name = EXCLUDED.name,
			region = EXCLUDED.region,
			base_url = EXCLUDED.base_url,
			updated_at = NOW()
		RETURNING id, name, role, region, base_url, status, is_enabled,
		          total_bytes, used_bytes, free_bytes, latency_ms, last_error,
		          last_checked_at, created_at, updated_at
	`, name, role, region, strings.TrimRight(baseURL, "/")).Scan(
		&srv.ID, &srv.Name, &srv.Role, &srv.Region, &srv.BaseURL, &srv.Status, &srv.IsEnabled,
		&srv.TotalBytes, &srv.UsedBytes, &srv.FreeBytes, &srv.LatencyMs, &srv.LastError,
		&srv.LastCheckedAt, &srv.CreatedAt, &srv.UpdatedAt,
	)
	return srv, err
}

// TargetByRole returns the StorageServer row and authenticated NodeTarget for a role.
func (r *NodeRegistry) TargetByRole(ctx context.Context, role string) (models.StorageServer, storageclient.NodeTarget, error) {
	var srv models.StorageServer
	err := r.pool.QueryRow(ctx, `
		SELECT id, name, role, region, base_url, status, is_enabled,
		       total_bytes, used_bytes, free_bytes, latency_ms, last_error,
		       last_checked_at, created_at, updated_at
		FROM storage_servers
		WHERE role = $1
	`, role).Scan(
		&srv.ID, &srv.Name, &srv.Role, &srv.Region, &srv.BaseURL, &srv.Status, &srv.IsEnabled,
		&srv.TotalBytes, &srv.UsedBytes, &srv.FreeBytes, &srv.LatencyMs, &srv.LastError,
		&srv.LastCheckedAt, &srv.CreatedAt, &srv.UpdatedAt,
	)
	if err != nil {
		return models.StorageServer{}, storageclient.NodeTarget{}, fmt.Errorf("lookup storage server %s: %w", role, err)
	}
	target := storageclient.NodeTarget{
		Role:  srv.Role,
		URL:   srv.BaseURL,
		Token: r.tokens[srv.Role],
	}
	return srv, target, nil
}

// TargetByID returns the StorageServer row and authenticated NodeTarget for a server UUID.
func (r *NodeRegistry) TargetByID(ctx context.Context, id uuid.UUID) (models.StorageServer, storageclient.NodeTarget, error) {
	var srv models.StorageServer
	err := r.pool.QueryRow(ctx, `
		SELECT id, name, role, region, base_url, status, is_enabled,
		       total_bytes, used_bytes, free_bytes, latency_ms, last_error,
		       last_checked_at, created_at, updated_at
		FROM storage_servers
		WHERE id = $1
	`, id).Scan(
		&srv.ID, &srv.Name, &srv.Role, &srv.Region, &srv.BaseURL, &srv.Status, &srv.IsEnabled,
		&srv.TotalBytes, &srv.UsedBytes, &srv.FreeBytes, &srv.LatencyMs, &srv.LastError,
		&srv.LastCheckedAt, &srv.CreatedAt, &srv.UpdatedAt,
	)
	if err != nil {
		return models.StorageServer{}, storageclient.NodeTarget{}, fmt.Errorf("lookup storage server %s: %w", id, err)
	}
	target := storageclient.NodeTarget{
		Role:  srv.Role,
		URL:   srv.BaseURL,
		Token: r.tokens[srv.Role],
	}
	return srv, target, nil
}

// ListServers returns all registered storage servers (never including tokens).
func (r *NodeRegistry) ListServers(ctx context.Context) ([]models.StorageServer, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, role, region, base_url, status, is_enabled,
		       total_bytes, used_bytes, free_bytes, latency_ms, last_error,
		       last_checked_at, created_at, updated_at
		FROM storage_servers
		ORDER BY CASE role WHEN 'primary' THEN 1 WHEN 'secondary' THEN 2 ELSE 3 END
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.StorageServer
	for rows.Next() {
		var srv models.StorageServer
		if err := rows.Scan(
			&srv.ID, &srv.Name, &srv.Role, &srv.Region, &srv.BaseURL, &srv.Status, &srv.IsEnabled,
			&srv.TotalBytes, &srv.UsedBytes, &srv.FreeBytes, &srv.LatencyMs, &srv.LastError,
			&srv.LastCheckedAt, &srv.CreatedAt, &srv.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, srv)
	}
	return out, rows.Err()
}

// TokenForRole returns the configured Bearer token for a storage role.
func (r *NodeRegistry) TokenForRole(role string) string {
	return r.tokens[role]
}

