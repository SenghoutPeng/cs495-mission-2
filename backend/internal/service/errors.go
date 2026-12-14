package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrNotFound      = errors.New("resource not found")
	ErrConflict      = errors.New("resource already exists or conflicts")
	ErrBadInput      = errors.New("invalid input")
	ErrForbidden     = errors.New("forbidden")
	ErrUnauthorized  = errors.New("invalid credentials")
	ErrTooLarge      = errors.New("file exceeds maximum upload size")
	ErrStorageDown   = errors.New("required storage node unavailable")
)

// TaskNudger allows services to wake up the background replication worker immediately.
type TaskNudger interface {
	Nudge()
}

// ValidateResourceName ensures folder and file names are non-empty and free of path traversal characters.
func ValidateResourceName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len(trimmed) > 255 {
		return "", fmt.Errorf("%w: name must be between 1 and 255 characters", ErrBadInput)
	}
	if trimmed == "." || trimmed == ".." {
		return "", fmt.Errorf("%w: invalid name %q", ErrBadInput, trimmed)
	}
	if strings.ContainsAny(trimmed, "/\\\x00") {
		return "", fmt.Errorf("%w: name cannot contain slashes or null bytes", ErrBadInput)
	}
	return trimmed, nil
}

// NewStorageKey generates a safe internal UUID-like hex storage key.
func NewStorageKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "obj_" + hex.EncodeToString(b), nil
}

