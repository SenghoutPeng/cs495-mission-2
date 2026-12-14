package api

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/service"
)

func (h *Handlers) handleListFiles(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var folderID *uuid.UUID
	if raw := r.URL.Query().Get("folder_id"); raw != "" {
		id, ok := parseUUIDParam(w, r, raw, "folder_id")
		if !ok {
			return
		}
		folderID = &id
	}
	includeDeleted, _ := strconv.ParseBool(r.URL.Query().Get("include_deleted"))
	search := r.URL.Query().Get("search")

	files, err := h.fileSvc.ListFiles(r.Context(), p, folderID, search, includeDeleted)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if files == nil {
		files = []models.FileRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

// handleUploadFile streams multipart/form-data without buffering the full file in RAM.
func (h *Handlers) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())

	// Enforce total request body limit slightly above MaxUploadSizeBytes for multipart overhead
	r.Body = http.MaxBytesReader(w, r.Body, h.cfg.MaxUploadSizeBytes+10*1024*1024)

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_multipart", "expected multipart/form-data upload")
		return
	}

	var folderIDStr string
	if q := strings.TrimSpace(r.URL.Query().Get("folder_id")); q != "" {
		folderIDStr = q
	}

	var uploadedFile *models.FileRecord
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "multipart_read_error", "failed reading multipart stream")
			return
		}

		if part.FormName() == "folder_id" {
			buf, _ := io.ReadAll(io.LimitReader(part, 128))
			_ = part.Close()
			folderIDStr = strings.TrimSpace(string(buf))
			continue
		}

		if part.FormName() == "file" {
			if folderIDStr == "" {
				_ = part.Close()
				writeError(w, r, http.StatusBadRequest, "missing_folder_id", "folder_id must precede file part or be passed as query parameter")
				return
			}
			folderID, parseErr := uuid.Parse(folderIDStr)
			if parseErr != nil {
				_ = part.Close()
				writeError(w, r, http.StatusBadRequest, "invalid_folder_id", "invalid folder_id UUID")
				return
			}

			filename := part.FileName()
			mimeType := part.Header.Get("Content-Type")
			rec, upErr := h.fileSvc.UploadFile(r.Context(), p, service.UploadInput{
				FolderID: folderID,
				Filename: filename,
				MimeType: mimeType,
				Reader:   part,
			})
			_ = part.Close()
			if upErr != nil {
				writeServiceError(w, r, upErr)
				return
			}
			uploadedFile = rec
			break
		}
		_ = part.Close()
	}

	if uploadedFile == nil {
		writeError(w, r, http.StatusBadRequest, "missing_file", "multipart form field 'file' is required")
		return
	}

	h.audit.RecordFromRequest(r.Context(), r, "file.upload", "file", &uploadedFile.ID, uploadedFile.Name, "success", map[string]any{
		"size_bytes":         uploadedFile.SizeBytes,
		"sha256_checksum":    uploadedFile.SHA256Checksum,
		"version":            uploadedFile.CurrentVersion,
		"replication_status": uploadedFile.ReplicationStatus,
	})

	writeJSON(w, http.StatusCreated, map[string]any{
		"file": uploadedFile,
		"status": map[string]any{
			"upload_status":      uploadedFile.UploadStatus,
			"replication_status": uploadedFile.ReplicationStatus,
			"archive_status":     uploadedFile.ArchiveStatus,
		},
	})
}

func (h *Handlers) handleGetFile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	rec, err := h.fileSvc.GetFile(r.Context(), p, fileID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": rec})
}

func (h *Handlers) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	rc, rec, err := h.fileSvc.DownloadFile(r.Context(), p, fileID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	defer rc.Close()

	h.audit.RecordFromRequest(r.Context(), r, "file.download", "file", &rec.ID, rec.Name, "success", nil)

	w.Header().Set("Content-Type", rec.MimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, rec.Name))
	w.Header().Set("Content-Length", strconv.FormatInt(rec.SizeBytes, 10))
	w.Header().Set("X-SHA256-Checksum", rec.SHA256Checksum)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (h *Handlers) handleUpdateFile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	var in service.UpdateFileInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid file update payload")
		return
	}
	rec, err := h.fileSvc.UpdateFile(r.Context(), p, fileID, in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "file.update", "file", &rec.ID, rec.Name, "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{"file": rec})
}

func (h *Handlers) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	if err := h.fileSvc.DeleteFile(r.Context(), p, fileID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "file.delete", "file", &fileID, fileID.String(), "success", map[string]any{
		"archive_preserved": true,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":           true,
		"archive_preserved": true,
	})
}

func (h *Handlers) handleListVersions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	fileRec, versions, err := h.verSvc.ListVersions(r.Context(), p, fileID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if versions == nil {
		versions = []models.FileVersion{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"file":     fileRec,
		"versions": versions,
	})
}

func (h *Handlers) handleDownloadVersion(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	verID, ok := parseUUIDParam(w, r, chi.URLParam(r, "versionId"), "version")
	if !ok {
		return
	}
	rc, ver, err := h.verSvc.DownloadVersion(r.Context(), p, fileID, verID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	defer rc.Close()

	h.audit.RecordFromRequest(r.Context(), r, "file.version.download", "file_version", &ver.ID, ver.OriginalFilename, "success", map[string]any{
		"version_number": ver.VersionNumber,
	})

	w.Header().Set("Content-Type", ver.MimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, fmt.Sprintf("v%d-%s", ver.VersionNumber, ver.OriginalFilename)))
	w.Header().Set("Content-Length", strconv.FormatInt(ver.SizeBytes, 10))
	w.Header().Set("X-SHA256-Checksum", ver.SHA256Checksum)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (h *Handlers) handleRestoreVersion(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fileID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "file")
	if !ok {
		return
	}
	verID, ok := parseUUIDParam(w, r, chi.URLParam(r, "versionId"), "version")
	if !ok {
		return
	}
	rec, err := h.verSvc.RestoreVersion(r.Context(), p, fileID, verID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "file.version.restore", "file", &rec.ID, rec.Name, "success", map[string]any{
		"restored_from_version_id": verID.String(),
		"new_current_version":      rec.CurrentVersion,
	})
	writeJSON(w, http.StatusOK, map[string]any{"file": rec})
}

