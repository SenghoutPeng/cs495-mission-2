package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Role identifies the logical storage node role.
type Role string

const (
	RolePrimary   Role = "primary"
	RoleSecondary Role = "secondary"
	RoleArchive   Role = "archive"
)

// Config holds runtime configuration for a storage-service node.
type Config struct {
	NodeName       string
	Role           Role
	Region         string
	StorageRoot    string
	AuthToken      string
	ListenAddr     string
	MaxFileSize    int64
	ReadTimeoutSec int
}

// Load reads and validates storage-service configuration from environment variables.
func Load() (*Config, error) {
	role := Role(strings.ToLower(strings.TrimSpace(getEnv("STORAGE_ROLE", "primary"))))
	switch role {
	case RolePrimary, RoleSecondary, RoleArchive:
	default:
		return nil, fmt.Errorf("invalid STORAGE_ROLE %q: must be primary, secondary, or archive", role)
	}

	token := strings.TrimSpace(os.Getenv("STORAGE_AUTH_TOKEN"))
	if len(token) < 16 {
		return nil, fmt.Errorf("STORAGE_AUTH_TOKEN must be set and at least 16 characters")
	}

	root := strings.TrimSpace(getEnv("STORAGE_ROOT", "/srv/distributed-storage"))
	if root == "" {
		return nil, fmt.Errorf("STORAGE_ROOT must not be empty")
	}

	maxSize, err := parseInt64Env("MAX_FILE_SIZE_BYTES", 512*1024*1024)
	if err != nil || maxSize <= 0 {
		return nil, fmt.Errorf("invalid MAX_FILE_SIZE_BYTES: %v", err)
	}

	readTimeout, err := parseInt64Env("STORAGE_READ_TIMEOUT_SEC", 300)
	if err != nil || readTimeout <= 0 {
		return nil, fmt.Errorf("invalid STORAGE_READ_TIMEOUT_SEC: %v", err)
	}

	return &Config{
		NodeName:       getEnv("STORAGE_NODE_NAME", "storage-"+string(role)),
		Role:           role,
		Region:         getEnv("STORAGE_REGION", "local"),
		StorageRoot:    root,
		AuthToken:      token,
		ListenAddr:     getEnv("STORAGE_LISTEN_ADDR", ":8090"),
		MaxFileSize:    maxSize,
		ReadTimeoutSec: int(readTimeout),
	}, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseInt64Env(key string, fallback int64) (int64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.ParseInt(v, 10, 64)
}

