package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/service"
)

func (h *Handlers) handleListFolders(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var parentID *uuid.UUID
	if raw := r.URL.Query().Get("parent_id"); raw != "" {
		id, ok := parseUUIDParam(w, r, raw, "parent_id")
		if !ok {
			return
		}
		parentID = &id
	}
	all, _ := strconv.ParseBool(r.URL.Query().Get("all"))
	search := r.URL.Query().Get("search")

	folders, err := h.folderSvc.ListFolders(r.Context(), p, parentID, all, search)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if folders == nil {
		folders = []models.Folder{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

func (h *Handlers) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in service.CreateFolderInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid folder payload")
		return
	}
	folder, err := h.folderSvc.CreateFolder(r.Context(), p, in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "folder.create", "folder", &folder.ID, folder.Name, "success", map[string]any{
		"logical_path": folder.LogicalPath,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"folder": folder})
}

func (h *Handlers) handleGetFolder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	folderID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "folder")
	if !ok {
		return
	}
	details, err := h.folderSvc.GetFolderDetails(r.Context(), p, folderID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, details)
}

func (h *Handlers) handleUpdateFolder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	folderID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "folder")
	if !ok {
		return
	}
	var in service.UpdateFolderInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid folder update payload")
		return
	}
	folder, err := h.folderSvc.UpdateFolder(r.Context(), p, folderID, in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "folder.update", "folder", &folder.ID, folder.Name, "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{"folder": folder})
}

func (h *Handlers) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	folderID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "folder")
	if !ok {
		return
	}
	if err := h.folderSvc.DeleteFolder(r.Context(), p, folderID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "folder.delete", "folder", &folderID, folderID.String(), "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (h *Handlers) handleGetFolderPermissions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	folderID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "folder")
	if !ok {
		return
	}
	perms, err := h.folderSvc.GetPermissions(r.Context(), p, folderID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": perms})
}

func (h *Handlers) handleSetFolderPermissions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	folderID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "folder")
	if !ok {
		return
	}
	var req struct {
		Permissions []service.PermissionRuleInput `json:"permissions"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid permissions payload")
		return
	}
	perms, err := h.folderSvc.SetPermissions(r.Context(), p, folderID, req.Permissions)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "folder.permissions.update", "folder", &folderID, folderID.String(), "success", map[string]any{
		"rule_count": len(perms),
	})
	writeJSON(w, http.StatusOK, map[string]any{"permissions": perms})
}
