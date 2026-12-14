package api

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/storageclient"
)

func (h *Handlers) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := h.pool.Ping(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "db_unavailable", "database connection unhealthy")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "vaultsync-api",
		"env":     h.cfg.AppEnv,
	})
}

func (h *Handlers) handleDashboard(w http.ResponseWriter, r *http.Request) {
	summary, err := h.dashSvc.Summary(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (h *Handlers) handleTriggerSync(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	run, items, err := h.syncEng.RunSync(r.Context(), &p.UserID, "manual")
	if err != nil && run == nil {
		writeError(w, r, http.StatusConflict, "sync_conflict", err.Error())
		return
	}
	if items == nil {
		items = []models.SyncItem{}
	}
	status := http.StatusOK
	if err != nil {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, map[string]any{
		"run":   run,
		"items": items,
	})
}

func (h *Handlers) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.dashSvc.SyncStatus(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handlers) handleListSyncRuns(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r, 25)
	runs, err := h.dashSvc.ListSyncRuns(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if runs == nil {
		runs = []models.SyncRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (h *Handlers) handleGetSyncRun(w http.ResponseWriter, r *http.Request) {
	runID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "sync run")
	if !ok {
		return
	}
	run, items, err := h.dashSvc.GetSyncRun(r.Context(), runID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if items == nil {
		items = []models.SyncItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":   run,
		"items": items,
	})
}

func (h *Handlers) handleRetryFailedTasks(w http.ResponseWriter, r *http.Request) {
	count, err := h.dashSvc.RetryFailedTasks(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.worker.Nudge()
	h.audit.RecordFromRequest(r.Context(), r, "sync.retry_tasks", "replication_tasks", nil, "failed_tasks", "success", map[string]any{
		"requeued": count,
	})
	writeJSON(w, http.StatusOK, map[string]any{"requeued": count})
}

func (h *Handlers) handleListStorageServers(w http.ResponseWriter, r *http.Request) {
	servers, err := h.nodes.ListServers(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if servers == nil {
		servers = []models.StorageServer{}
	}
	pubKey := ""
	if h.cfg.SSHPrivateKeyPath != "" {
		sshCli := storageclient.NewSSHClient(h.cfg.SSHPrivateKeyPath, h.cfg.SSHDefaultUser, h.cfg.SSHRemoteRoot)
		if pk, pkErr := sshCli.PublicKey(); pkErr == nil {
			pubKey = pk
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"servers":        servers,
		"api_public_key": pubKey,
	})
}

func (h *Handlers) handleOnboardStorageServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role              string `json:"role"`
		IP                string `json:"ip"`
		Region            string `json:"region"`
		SSHUser           string `json:"ssh_user"`
		RemoteDir         string `json:"remote_dir"`
		BootstrapPassword string `json:"bootstrap_password"`
		BootstrapKey      string `json:"bootstrap_key"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid storage node payload")
		return
	}
	if req.BootstrapPassword != "" || strings.TrimSpace(req.BootstrapKey) != "" {
		user := strings.TrimSpace(req.SSHUser)
		if user == "" {
			user = h.cfg.SSHDefaultUser
		}
		dir := strings.TrimSpace(req.RemoteDir)
		if dir == "" {
			dir = h.cfg.SSHRemoteRoot
		}
		rawIP := strings.TrimSpace(req.IP)
		targetURL := rawIP
		if !strings.Contains(rawIP, "://") {
			targetURL = fmt.Sprintf("ssh://%s@%s:22/%s", user, rawIP, strings.TrimLeft(dir, "/"))
		}
		sshCli := storageclient.NewSSHClient(h.cfg.SSHPrivateKeyPath, h.cfg.SSHDefaultUser, h.cfg.SSHRemoteRoot)
		if err := sshCli.BootstrapNode(r.Context(), targetURL, req.BootstrapPassword, req.BootstrapKey); err != nil {
			writeError(w, r, http.StatusBadGateway, "ssh_bootstrap_failed", err.Error())
			return
		}
	}
	srv, err := h.nodes.OnboardNode(r.Context(), req.Role, req.IP, req.Region, req.SSHUser, req.RemoteDir)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	_, _ = h.healthMon.CheckAll(r.Context())
	h.audit.RecordFromRequest(r.Context(), r, "storage.onboard", "storage_server", &srv.ID, srv.Role, "success", map[string]any{
		"ip":       req.IP,
		"region":   srv.Region,
		"base_url": srv.BaseURL,
	})
	servers, _ := h.nodes.ListServers(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"server": srv, "servers": servers})
}

func (h *Handlers) handleCheckStorageHealth(w http.ResponseWriter, r *http.Request) {
	servers, err := h.healthMon.CheckAll(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if servers == nil {
		servers = []models.StorageServer{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": servers})
}

func (h *Handlers) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r, 50)
	q := r.URL.Query().Get("q")
	logs, err := h.dashSvc.ListAuditLogs(r.Context(), limit, offset, q)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if logs == nil {
		logs = []models.AuditLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (h *Handlers) handleOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(h.cfg.OpenAPISpecPath)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "spec_not_found", "OpenAPI specification file not found")
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (h *Handlers) handleSwaggerUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>VaultSync API Documentation</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css" />
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => {
      SwaggerUIBundle({ url: '/api/openapi.yaml', dom_id: '#swagger-ui' });
    };
  </script>
</body>
</html>`))
}

