package health

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/service"
	"vaultsync/backend/internal/storageclient"
	"vaultsync/backend/internal/worker"
)

// Monitor periodically checks all storage servers, persists disk & health metrics,
// and nudges the replication worker whenever a previously offline node recovers.
type Monitor struct {
	pool     *pgxpool.Pool
	nodes    *service.NodeRegistry
	storage  storageclient.Client
	worker   *worker.ReplicationWorker
	logger   *slog.Logger
	interval time.Duration
}

// NewMonitor creates a storage health Monitor.
func NewMonitor(
	pool *pgxpool.Pool,
	nodes *service.NodeRegistry,
	storage storageclient.Client,
	rw *worker.ReplicationWorker,
	logger *slog.Logger,
	interval time.Duration,
) *Monitor {
	return &Monitor{
		pool:     pool,
		nodes:    nodes,
		storage:  storage,
		worker:   rw,
		logger:   logger,
		interval: interval,
	}
}

// Start polls storage servers on a fixed interval until ctx is cancelled.
func (m *Monitor) Start(ctx context.Context) {
	_, _ = m.CheckAll(ctx)
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = m.CheckAll(ctx)
		}
	}
}

// CheckAll probes every enabled storage node, updates storage_servers, and returns fresh status.
func (m *Monitor) CheckAll(ctx context.Context) ([]models.StorageServer, error) {
	servers, err := m.nodes.ListServers(ctx)
	if err != nil {
		return nil, err
	}

	recovered := false
	for _, srv := range servers {
		if !srv.IsEnabled {
			continue
		}
		target := storageclient.NodeTarget{
			Role:  srv.Role,
			URL:   srv.BaseURL,
			Token: m.nodes.TokenForRole(srv.Role),
		}
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		resp, latencyMs, hErr := m.storage.Health(probeCtx, target)
		cancel()

		newStatus := "healthy"
		lastErr := ""
		totalBytes, usedBytes, freeBytes := srv.TotalBytes, srv.UsedBytes, srv.FreeBytes
		if hErr != nil {
			newStatus = "offline"
			lastErr = hErr.Error()
		} else if resp != nil {
			totalBytes = resp.TotalBytes
			usedBytes = resp.UsedBytes
			freeBytes = resp.FreeBytes
		}

		if srv.Status != "healthy" && newStatus == "healthy" {
			recovered = true
		}

		_, updErr := m.pool.Exec(ctx, `
			UPDATE storage_servers
			SET status = $2,
			    total_bytes = $3,
			    used_bytes = $4,
			    free_bytes = $5,
			    latency_ms = $6,
			    last_error = $7,
			    last_checked_at = NOW(),
			    updated_at = NOW()
			WHERE id = $1
		`, srv.ID, newStatus, totalBytes, usedBytes, freeBytes, latencyMs, lastErr)
		if updErr != nil {
			m.logger.Error("failed updating storage server health", "role", srv.Role, "error", updErr)
		}
	}

	if recovered && m.worker != nil {
		// Release retry backoff on nodes that just came back online so pending tasks run immediately.
		_, _ = m.pool.Exec(ctx, `
			UPDATE replication_tasks
			SET next_retry_at = NOW(), updated_at = NOW()
			WHERE status IN ('pending', 'failed') AND attempts < max_attempts
		`)
		m.worker.Nudge()
	}

	return m.nodes.ListServers(ctx)
}

