package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"vaultsync/storage/internal/config"
	"vaultsync/storage/internal/safepath"
	"vaultsync/storage/internal/store"
)

// Server exposes the private authenticated storage node HTTP API.
type Server struct {
	cfg    *config.Config
	store  *store.Store
	logger *slog.Logger
	router *chi.Mux
}

// New creates an HTTP server wrapping Store with Bearer token authentication.
func New(cfg *config.Config, st *store.Store, logger *slog.Logger) *Server {
	s := &Server{
		cfg:    cfg,
		store:  st,
		logger: logger,
		router: chi.NewRouter(),
	}
	s.routes()
	return s
}

// Handler returns the configured http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

func (s *Server) routes() {
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Recoverer)
	s.router.Use(s.accessLog)

	s.router.Route("/internal/v1", func(r chi.Router) {
		r.Use(s.requireToken)

		r.Get("/health", s.handleHealth)

		// Active objects (Primary / Secondary)
		r.Get("/objects", s.handleListObjects)
		r.Put("/objects/{key}", s.handlePutObject)
		r.Get("/objects/{key}", s.handleGetObject)
		r.Head("/objects/{key}", s.handleHeadObject)
		r.Post("/objects/{key}/verify", s.handleVerifyObject)
		r.Delete("/objects/{key}", s.handleDeleteObject)

		// Immutable historical archive objects
		r.Get("/archive", s.handleListArchive)
		r.Put("/archive/{fileID}/{versionID}", s.handlePutArchive)
		r.Get("/archive/{fileID}/{versionID}", s.handleGetArchive)
		r.Post("/archive/{fileID}/{versionID}/verify", s.handleVerifyArchive)
		r.Delete("/archive/{fileID}/{versionID}", s.handleDeleteArchive)

		// Folders
		r.Get("/folders", s.handleListFolders)
		r.Put("/folders/{folderID}", s.handlePutFolder)
		r.Get("/folders/{folderID}", s.handleGetFolder)
		r.Delete("/folders/{folderID}", s.handleDeleteFolder)
	})
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.logger.Info("storage request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", middleware.GetReqID(r.Context()),
		)
	})
}

func (s *Server) requireToken(next http.Handler) http.Handler {
	expected := []byte(s.cfg.AuthToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(authHeader, prefix) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		provided := []byte(strings.TrimSpace(strings.TrimPrefix(authHeader, prefix)))
		if len(provided) != len(expected) || subtle.ConstantTimeCompare(provided, expected) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	disk, err := s.store.DiskStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "disk_error", "failed to inspect storage disk")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "healthy",
		"node_name":   s.cfg.NodeName,
		"role":        s.cfg.Role,
		"region":      s.cfg.Region,
		"total_bytes": disk.TotalBytes,
		"used_bytes":  disk.UsedBytes,
		"free_bytes":  disk.FreeBytes,
		"timestamp":   time.Now().UTC(),
	})
}

func (s *Server) handleListObjects(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListObjects()
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"objects": items})
}

func (s *Server) handlePutObject(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	expected := strings.TrimSpace(r.Header.Get("X-Expected-SHA256"))
	folderID := strings.TrimSpace(r.Header.Get("X-Folder-ID"))
	filename := strings.TrimSpace(r.Header.Get("X-Original-Filename"))

	meta, err := s.store.PutObject(key, expected, folderID, filename, r.Body)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

func (s *Server) handleGetObject(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	rc, meta, err := s.store.GetObject(key)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(meta.SizeBytes, 10))
	w.Header().Set("X-SHA256-Checksum", meta.SHA256Checksum)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleHeadObject(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	meta, err := s.store.HeadObject(key)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	w.Header().Set("Content-Length", strconv.FormatInt(meta.SizeBytes, 10))
	w.Header().Set("X-SHA256-Checksum", meta.SHA256Checksum)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleVerifyObject(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	var req struct {
		ExpectedSHA256 string `json:"expected_sha256"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	res, err := s.store.VerifyObject(key, req.ExpectedSHA256)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteObject(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	if err := s.store.DeleteObject(key); err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "key": key})
}

func (s *Server) handleListArchive(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListArchive()
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"archives": items})
}

func (s *Server) handlePutArchive(w http.ResponseWriter, r *http.Request) {
	fileID := chi.URLParam(r, "fileID")
	versionID := chi.URLParam(r, "versionID")
	expected := strings.TrimSpace(r.Header.Get("X-Expected-SHA256"))
	filename := strings.TrimSpace(r.Header.Get("X-Original-Filename"))

	meta, err := s.store.PutArchive(fileID, versionID, expected, filename, r.Body)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

func (s *Server) handleGetArchive(w http.ResponseWriter, r *http.Request) {
	fileID := chi.URLParam(r, "fileID")
	versionID := chi.URLParam(r, "versionID")
	rc, meta, err := s.store.GetArchive(fileID, versionID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(meta.SizeBytes, 10))
	w.Header().Set("X-SHA256-Checksum", meta.SHA256Checksum)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleVerifyArchive(w http.ResponseWriter, r *http.Request) {
	fileID := chi.URLParam(r, "fileID")
	versionID := chi.URLParam(r, "versionID")
	var req struct {
		ExpectedSHA256 string `json:"expected_sha256"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	res, err := s.store.VerifyArchive(fileID, versionID, req.ExpectedSHA256)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteArchive(w http.ResponseWriter, r *http.Request) {
	fileID := chi.URLParam(r, "fileID")
	versionID := chi.URLParam(r, "versionID")
	err := s.store.DeleteArchive(fileID, versionID)
	s.handleStoreError(w, err)
}

func (s *Server) handleListFolders(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListFolders()
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": items})
}

func (s *Server) handlePutFolder(w http.ResponseWriter, r *http.Request) {
	folderID := chi.URLParam(r, "folderID")
	var meta store.FolderMetadata
	if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&meta); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid folder metadata payload")
		return
	}
	meta.FolderID = folderID
	saved, err := s.store.PutFolder(meta)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleGetFolder(w http.ResponseWriter, r *http.Request) {
	folderID := chi.URLParam(r, "folderID")
	meta, err := s.store.GetFolder(folderID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	folderID := chi.URLParam(r, "folderID")
	if err := s.store.DeleteFolder(folderID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "folder_id": folderID})
}

func (s *Server) handleStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, safepath.ErrInvalidKey), errors.Is(err, safepath.ErrPathTraversal):
		writeError(w, http.StatusBadRequest, "invalid_key", err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "object not found")
	case errors.Is(err, store.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", err.Error())
	case errors.Is(err, store.ErrChecksumMismatch):
		writeError(w, http.StatusUnprocessableEntity, "checksum_mismatch", err.Error())
	case errors.Is(err, store.ErrForbiddenRole):
		writeError(w, http.StatusForbidden, "forbidden_role", err.Error())
	case errors.Is(err, store.ErrArchiveImmutable):
		if strings.Contains(err.Error(), "different content") {
			writeError(w, http.StatusConflict, "archive_immutable", err.Error())
		} else {
			writeError(w, http.StatusForbidden, "archive_immutable", err.Error())
		}
	default:
		s.logger.Error("storage internal error", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal storage error")
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}

