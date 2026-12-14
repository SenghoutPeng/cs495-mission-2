package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// StorageNodeConfig holds connection parameters for a storage node.
type StorageNodeConfig struct {
	Name   string
	Role   string
	Region string
	URL    string
	Token  string
}

// Config holds validated runtime configuration for the VaultSync API server.
type Config struct {
	AppEnv               string
	ListenAddr           string
	DatabaseURL          string
	JWTSecret            string
	JWTExpiryHours       int
	CookieSecure         bool
	CORSAllowedOrigins   []string
	MaxUploadSizeBytes   int64
	UploadTempDir        string
	MigrationsDir        string
	OpenAPISpecPath      string
	WorkerPollIntervalMs int
	WorkerBackoffBaseMs  int
	HealthCheckIntervalS int
	LoginRateLimitPerMin int
	SeedDevData          bool
	SSHPrivateKeyPath    string
	SSHDefaultUser       string
	SSHRemoteRoot        string
	StorageNodes         []StorageNodeConfig
}

// Load reads configuration from environment variables and validates security constraints.
func Load() (*Config, error) {
	appEnv := strings.ToLower(getEnv("APP_ENV", "development"))
	if appEnv != "development" && appEnv != "production" && appEnv != "test" {
		return nil, fmt.Errorf("invalid APP_ENV %q: must be development, test, or production", appEnv)
	}

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL must be set")
	}

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if len(jwtSecret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET must be set and at least 32 characters")
	}

	jwtHours, err := parseIntEnv("JWT_EXPIRY_HOURS", 24)
	if err != nil || jwtHours <= 0 {
		return nil, fmt.Errorf("invalid JWT_EXPIRY_HOURS: %v", err)
	}

	cookieSecure, err := parseBoolEnv("COOKIE_SECURE", appEnv == "production")
	if err != nil {
		return nil, fmt.Errorf("invalid COOKIE_SECURE: %v", err)
	}

	maxUpload, err := parseInt64Env("MAX_UPLOAD_SIZE_BYTES", 512*1024*1024)
	if err != nil || maxUpload <= 0 {
		return nil, fmt.Errorf("invalid MAX_UPLOAD_SIZE_BYTES: %v", err)
	}

	pollMs, err := parseIntEnv("WORKER_POLL_INTERVAL_MS", 1000)
	if err != nil || pollMs < 50 {
		return nil, fmt.Errorf("invalid WORKER_POLL_INTERVAL_MS: %v", err)
	}

	backoffMs, err := parseIntEnv("WORKER_BACKOFF_BASE_MS", 2000)
	if err != nil || backoffMs < 100 {
		return nil, fmt.Errorf("invalid WORKER_BACKOFF_BASE_MS: %v", err)
	}

	healthS, err := parseIntEnv("HEALTH_CHECK_INTERVAL_S", 15)
	if err != nil || healthS < 2 {
		return nil, fmt.Errorf("invalid HEALTH_CHECK_INTERVAL_S: %v", err)
	}

	rateLimit, err := parseIntEnv("LOGIN_RATE_LIMIT_PER_MIN", 10)
	if err != nil || rateLimit < 1 {
		return nil, fmt.Errorf("invalid LOGIN_RATE_LIMIT_PER_MIN: %v", err)
	}

	seedDev, err := parseBoolEnv("SEED_DEV_DATA", false)
	if err != nil {
		return nil, fmt.Errorf("invalid SEED_DEV_DATA: %v", err)
	}
	if appEnv == "production" && seedDev {
		return nil, fmt.Errorf("SEED_DEV_DATA cannot be enabled when APP_ENV=production")
	}

	originsRaw := getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://localhost:5173")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			origins = append(origins, o)
		}
	}

	var nodes []StorageNodeConfig
	for _, spec := range []struct {
		role   string
		prefix string
		def    string
	}{
		{"primary", "PRIMARY_STORAGE", "storage-primary"},
		{"secondary", "SECONDARY_STORAGE", "storage-secondary"},
		{"archive", "ARCHIVE_STORAGE", "storage-archive"},
	} {
		u := strings.TrimRight(strings.TrimSpace(os.Getenv(spec.prefix+"_URL")), "/")
		if u == "" {
			continue
		}
		nodes = append(nodes, StorageNodeConfig{
			Name:   getEnv(spec.prefix+"_NAME", spec.def),
			Role:   spec.role,
			Region: strings.TrimSpace(os.Getenv(spec.prefix + "_REGION")),
			URL:    u,
			Token:  strings.TrimSpace(os.Getenv(spec.prefix + "_TOKEN")),
		})
	}

	tempDir := getEnv("UPLOAD_TEMP_DIR", os.TempDir())
	if err := os.MkdirAll(tempDir, 0o750); err != nil {
		return nil, fmt.Errorf("create upload temp dir: %w", err)
	}

	return &Config{
		AppEnv:               appEnv,
		ListenAddr:           getEnv("API_LISTEN_ADDR", ":8080"),
		DatabaseURL:          dbURL,
		JWTSecret:            jwtSecret,
		JWTExpiryHours:       jwtHours,
		CookieSecure:         cookieSecure,
		CORSAllowedOrigins:   origins,
		MaxUploadSizeBytes:   maxUpload,
		UploadTempDir:        tempDir,
		MigrationsDir:        getEnv("MIGRATIONS_DIR", "/app/migrations"),
		OpenAPISpecPath:      getEnv("OPENAPI_SPEC_PATH", "/app/docs/openapi.yaml"),
		WorkerPollIntervalMs: pollMs,
		WorkerBackoffBaseMs:  backoffMs,
		HealthCheckIntervalS: healthS,
		LoginRateLimitPerMin: rateLimit,
		SeedDevData:          seedDev,
		SSHPrivateKeyPath:    getEnv("SSH_PRIVATE_KEY_PATH", "/etc/vaultsync/lightsail.pem"),
		SSHDefaultUser:       getEnv("SSH_USER", "ubuntu"),
		SSHRemoteRoot:        getEnv("SSH_REMOTE_DIR", "/srv/distributed-storage"),
		StorageNodes:         nodes,
	}, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseIntEnv(key string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.Atoi(v)
}

func parseInt64Env(key string, fallback int64) (int64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.ParseInt(v, 10, 64)
}

func parseBoolEnv(key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.ParseBool(v)
}

