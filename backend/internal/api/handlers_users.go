package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/service"
)

func (h *Handlers) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.userSvc.ListUsers(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (h *Handlers) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var in service.CreateUserInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid user payload")
		return
	}
	user, err := h.userSvc.CreateUser(r.Context(), in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "user.create", "user", &user.ID, user.Username, "success", map[string]any{
		"roles": user.Roles,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (h *Handlers) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	targetID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "user")
	if !ok {
		return
	}
	var in service.UpdateUserInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid update payload")
		return
	}
	user, err := h.userSvc.UpdateUser(r.Context(), targetID, in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "user.update", "user", &user.ID, user.Username, "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (h *Handlers) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, ok := parseUUIDParam(w, r, chi.URLParam(r, "id"), "user")
	if !ok {
		return
	}
	if err := h.userSvc.DeleteUser(r.Context(), p.UserID, targetID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "user.delete", "user", &targetID, targetID.String(), "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (h *Handlers) handleListDepartments(w http.ResponseWriter, r *http.Request) {
	depts, err := h.userSvc.ListDepartments(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"departments": depts})
}

func (h *Handlers) handleCreateDepartment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid department payload")
		return
	}
	dept, err := h.userSvc.CreateDepartment(r.Context(), req.Name, req.Description)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "department.create", "department", &dept.ID, dept.Name, "success", nil)
	writeJSON(w, http.StatusCreated, map[string]any{"department": dept})
}

