package api

import (
	"net/http"
	"strconv"
	"strings"

	"vaultsync/backend/internal/audit"
	"vaultsync/backend/internal/auth"
)

func (h *Handlers) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Identifier string `json:"identifier"`
		Email      string `json:"email"`
		Password   string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid login payload")
		return
	}
	ident := strings.TrimSpace(req.Identifier)
	if ident == "" {
		ident = strings.TrimSpace(req.Email)
	}

	ip := audit.ClientIP(r)
	if ok, retryAfter := h.loginLimiter.Allow("ip:" + ip); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(w, r, http.StatusTooManyRequests, "rate_limited", "too many login attempts; please try again later")
		return
	}
	if ident != "" {
		if ok, retryAfter := h.loginLimiter.Allow("id:" + strings.ToLower(ident)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(w, r, http.StatusTooManyRequests, "rate_limited", "too many login attempts for this account")
			return
		}
	}

	user, token, exp, err := h.authSvc.Login(r.Context(), ident, req.Password)
	if err != nil {
		_ = h.audit.Record(r.Context(), audit.Entry{
			Username:     ident,
			Action:       "auth.login",
			ResourceType: "session",
			ResourceName: ident,
			IPAddress:    ip,
			UserAgent:    r.UserAgent(),
			Status:       "failure",
		})
		writeServiceError(w, r, err)
		return
	}

	csrfToken, err := auth.GenerateCSRFToken()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "failed to generate CSRF token")
		return
	}
	auth.SetAuthCookies(w, token, csrfToken, exp, h.cfg.CookieSecure)

	_ = h.audit.Record(r.Context(), audit.Entry{
		UserID:       &user.ID,
		Username:     user.Username,
		Action:       "auth.login",
		ResourceType: "session",
		ResourceID:   &user.ID,
		ResourceName: user.Email,
		IPAddress:    ip,
		UserAgent:    r.UserAgent(),
		Status:       "success",
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"user":       user,
		"token":      token,
		"csrf_token": csrfToken,
		"expires_at": exp,
	})
}

func (h *Handlers) handleLogout(w http.ResponseWriter, r *http.Request) {
	h.audit.RecordFromRequest(r.Context(), r, "auth.logout", "session", nil, "", "success", nil)
	auth.ClearAuthCookies(w, h.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

func (h *Handlers) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	user, err := h.authSvc.GetMe(r.Context(), p.UserID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (h *Handlers) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "invalid password payload")
		return
	}
	if err := h.authSvc.ChangePassword(r.Context(), p.UserID, req.CurrentPassword, req.NewPassword); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.audit.RecordFromRequest(r.Context(), r, "auth.password_change", "user", &p.UserID, p.Username, "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

