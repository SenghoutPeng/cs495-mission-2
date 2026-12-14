package api

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/audit"
	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/config"
	"vaultsync/backend/internal/health"
	"vaultsync/backend/internal/service"
	"vaultsync/backend/internal/syncengine"
	"vaultsync/backend/internal/worker"
)

// Handlers aggregates all HTTP route handlers and dependencies.
type Handlers struct {
	cfg          *config.Config
	pool         *pgxpool.Pool
	logger       *slog.Logger
	tokens       *auth.TokenManager
	loginLimiter *auth.RateLimiter
	audit        *audit.Logger
	nodes        *service.NodeRegistry
	authSvc      *service.AuthService
	userSvc      *service.UserService
	folderSvc    *service.FolderService
	fileSvc      *service.FileService
	verSvc       *service.VersionService
	dashSvc      *service.DashboardService
	worker       *worker.ReplicationWorker
	syncEng      *syncengine.Engine
	healthMon    *health.Monitor
	router       *chi.Mux
}

// NewHandlers wires services and constructs the HTTP router.
func NewHandlers(
	cfg *config.Config,
	pool *pgxpool.Pool,
	logger *slog.Logger,
	tokens *auth.TokenManager,
	auditLogger *audit.Logger,
	nodes *service.NodeRegistry,
	authSvc *service.AuthService,
	userSvc *service.UserService,
	folderSvc *service.FolderService,
	fileSvc *service.FileService,
	verSvc *service.VersionService,
	dashSvc *service.DashboardService,
	rw *worker.ReplicationWorker,
	syncEng *syncengine.Engine,
	healthMon *health.Monitor,
) *Handlers {
	h := &Handlers{
		cfg:          cfg,
		pool:         pool,
		logger:       logger,
		tokens:       tokens,
		loginLimiter: auth.NewRateLimiter(cfg.LoginRateLimitPerMin, time.Minute),
		audit:        auditLogger,
		nodes:        nodes,
		authSvc:      authSvc,
		userSvc:      userSvc,
		folderSvc:    folderSvc,
		fileSvc:      fileSvc,
		verSvc:       verSvc,
		dashSvc:      dashSvc,
		worker:       rw,
		syncEng:      syncEng,
		healthMon:    healthMon,
		router:       chi.NewRouter(),
	}
	h.setupRoutes()
	return h
}

// Router returns the root http.Handler.
func (h *Handlers) Router() http.Handler {
	return h.router
}

func (h *Handlers) setupRoutes() {
	r := h.router
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(h.securityHeaders)
	r.Use(h.corsMiddleware)
	r.Use(h.accessLogger)

	r.Get("/healthz", h.handleHealthz)
	r.Get("/api/openapi.yaml", h.handleOpenAPISpec)
	r.Get("/api/docs", h.handleSwaggerUI)

	r.Route("/api", func(api chi.Router) {
		api.Post("/auth/login", h.handleLogin)
		api.Post("/auth/logout", h.handleLogout)

		api.Group(func(authed chi.Router) {
			authed.Use(auth.RequireAuth(h.tokens, h.authSvc))

			authed.Get("/auth/me", h.handleMe)
			authed.Post("/auth/password", h.handleChangePassword)

			authed.Get("/dashboard", h.handleDashboard)

			// Folders
			authed.Get("/folders", h.handleListFolders)
			authed.Post("/folders", h.handleCreateFolder)
			authed.Get("/folders/{id}", h.handleGetFolder)
			authed.Patch("/folders/{id}", h.handleUpdateFolder)
			authed.Delete("/folders/{id}", h.handleDeleteFolder)
			authed.Get("/folders/{id}/permissions", h.handleGetFolderPermissions)
			authed.Put("/folders/{id}/permissions", h.handleSetFolderPermissions)

			// Files & Versions
			authed.Get("/files", h.handleListFiles)
			authed.Post("/files/upload", h.handleUploadFile)
			authed.Get("/files/{id}", h.handleGetFile)
			authed.Get("/files/{id}/download", h.handleDownloadFile)
			authed.Patch("/files/{id}", h.handleUpdateFile)
			authed.Delete("/files/{id}", h.handleDeleteFile)
			authed.Get("/files/{id}/versions", h.handleListVersions)
			authed.Get("/files/{id}/versions/{versionId}/download", h.handleDownloadVersion)
			authed.Post("/files/{id}/versions/{versionId}/restore", h.handleRestoreVersion)

			// Storage & Sync status (readable by authenticated users; triggers restricted to admin)
			authed.Get("/storage/servers", h.handleListStorageServers)
			authed.Get("/storage/health", h.handleCheckStorageHealth)
			authed.Get("/sync/status", h.handleSyncStatus)
			authed.Get("/sync/runs", h.handleListSyncRuns)
			authed.Get("/sync/runs/{id}", h.handleGetSyncRun)

			// Admin-only routes
			authed.Group(func(admin chi.Router) {
				admin.Use(auth.RequireAdmin)

				admin.Post("/sync", h.handleTriggerSync)
				admin.Post("/sync/tasks/retry", h.handleRetryFailedTasks)
				admin.Post("/storage/servers", h.handleOnboardStorageServer)

				admin.Get("/users", h.handleListUsers)
				admin.Post("/users", h.handleCreateUser)
				admin.Patch("/users/{id}", h.handleUpdateUser)
				admin.Delete("/users/{id}", h.handleDeleteUser)

				admin.Get("/departments", h.handleListDepartments)
				admin.Post("/departments", h.handleCreateDepartment)

				admin.Get("/audit-logs", h.handleListAuditLogs)
			})
		})
	})
}

func (h *Handlers) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func (h *Handlers) corsMiddleware(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(h.cfg.CORSAllowedOrigins))
	for _, o := range h.cfg.CORSAllowedOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(r.Header.Get("Origin"), "/")
		if origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handlers) accessLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		h.logger.Info("api request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"duration_ms", time.Since(start).Milliseconds(),
			"ip", audit.ClientIP(r),
			"request_id", middleware.GetReqID(r.Context()),
		)
	})
}
