package audit

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/auth"
)

// Entry represents an audit event to persist in audit_logs.
type Entry struct {
	UserID       *uuid.UUID
	Username     string
	Action       string
	ResourceType string
	ResourceID   *uuid.UUID
	ResourceName string
	IPAddress    string
	UserAgent    string
	Status       string
	Details      map[string]any
}

// Logger writes structured security and operational audit trails into PostgreSQL.
type Logger struct {
	pool *pgxpool.Pool
}

// NewLogger creates an audit Logger.
func NewLogger(pool *pgxpool.Pool) *Logger {
	return &Logger{pool: pool}
}

// Record inserts an audit entry (best-effort without crashing caller on transient issues).
func (l *Logger) Record(ctx context.Context, entry Entry) error {
	if entry.Username == "" {
		entry.Username = "system"
	}
	if entry.Status == "" {
		entry.Status = "success"
	}
	if entry.Details == nil {
		entry.Details = map[string]any{}
	}
	detailsJSON, err := json.Marshal(entry.Details)
	if err != nil {
		detailsJSON = []byte("{}")
	}

	_, err = l.pool.Exec(ctx, `
		INSERT INTO audit_logs (
			user_id, username, action, resource_type, resource_id, resource_name,
			ip_address, user_agent, status, details
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, entry.UserID, entry.Username, entry.Action, entry.ResourceType, entry.ResourceID,
		entry.ResourceName, entry.IPAddress, entry.UserAgent, entry.Status, detailsJSON)
	return err
}

// RecordFromRequest captures caller identity, IP, and User-Agent from an HTTP request.
func (l *Logger) RecordFromRequest(ctx context.Context, r *http.Request, action, resType string, resID *uuid.UUID, resName, status string, details map[string]any) {
	var uid *uuid.UUID
	uname := "anonymous"
	if p, ok := auth.PrincipalFromContext(r.Context()); ok {
		uid = &p.UserID
		uname = p.Username
	}
	_ = l.Record(ctx, Entry{
		UserID:       uid,
		Username:     uname,
		Action:       action,
		ResourceType: resType,
		ResourceID:   resID,
		ResourceName: resName,
		IPAddress:    ClientIP(r),
		UserAgent:    r.UserAgent(),
		Status:       status,
		Details:      details,
	})
}

// ClientIP extracts the client IP address from X-Forwarded-For or RemoteAddr.
func ClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 {
			return strings.TrimSpace(parts[0])
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host := r.RemoteAddr
	if idx := strings.LastIndex(host, ":"); idx != -1 && !strings.Contains(host[idx:], "]") {
		return host[:idx]
	}
	return host
}

