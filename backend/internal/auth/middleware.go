package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const (
	SessionCookieName = "vaultsync_session"
	CSRFCookieName    = "vaultsync_csrf"
	CSRFHeaderName    = "X-CSRF-Token"
)

type contextKey string

const principalCtxKey contextKey = "vaultsync_principal"

// WithPrincipal attaches a Principal to the context.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey, p)
}

// PrincipalFromContext retrieves the authenticated Principal from the context.
func PrincipalFromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalCtxKey).(*Principal)
	return p, ok && p != nil
}

// UserActiveChecker verifies whether a user is still active in PostgreSQL.
type UserActiveChecker interface {
	IsUserActive(ctx context.Context, userID string) (bool, error)
}

// SetAuthCookies writes the HttpOnly session cookie and readable CSRF double-submit cookie.
func SetAuthCookies(w http.ResponseWriter, token, csrfToken string, expiresAt time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    csrfToken,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearAuthCookies expires the session and CSRF cookies.
func ClearAuthCookies(w http.ResponseWriter, secure bool) {
	expired := time.Unix(0, 0).UTC()
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  expired,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    "",
		Path:     "/",
		Expires:  expired,
		MaxAge:   -1,
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// RequireAuth validates either Bearer JWT or Session Cookie + CSRF double-submit token.
func RequireAuth(tm *TokenManager, checker UserActiveChecker) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var tokenStr string
			usedCookie := false

			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if strings.HasPrefix(authHeader, "Bearer ") {
				tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			} else if c, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
				tokenStr = strings.TrimSpace(c.Value)
				usedCookie = true
			}

			if tokenStr == "" {
				writeAuthError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}

			if usedCookie && isStateChangingMethod(r.Method) {
				csrfCookie, err := r.Cookie(CSRFCookieName)
				csrfHeader := strings.TrimSpace(r.Header.Get(CSRFHeaderName))
				if err != nil || csrfCookie.Value == "" || csrfHeader == "" ||
					len(csrfCookie.Value) != len(csrfHeader) ||
					subtle.ConstantTimeCompare([]byte(csrfCookie.Value), []byte(csrfHeader)) != 1 {
					writeAuthError(w, http.StatusForbidden, "csrf_invalid", "missing or invalid CSRF token")
					return
				}
			}

			principal, err := tm.Verify(tokenStr)
			if err != nil {
				writeAuthError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired session")
				return
			}

			if checker != nil {
				active, err := checker.IsUserActive(r.Context(), principal.UserID.String())
				if err != nil || !active {
					writeAuthError(w, http.StatusUnauthorized, "account_inactive", "user account is inactive")
					return
				}
			}

			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), principal)))
		})
	}
}

// RequireAdmin rejects authenticated requests whose principal lacks the admin role.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := PrincipalFromContext(r.Context())
		if !ok {
			writeAuthError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if !p.IsAdmin() {
			writeAuthError(w, http.StatusForbidden, "forbidden", "administrator privileges required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isStateChangingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func writeAuthError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}

