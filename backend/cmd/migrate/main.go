package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"strings"
	"time"

	"vaultsync/backend/internal/db"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	dbURL := flag.String("database-url", os.Getenv("DATABASE_URL"), "PostgreSQL connection URL")
	migrationsDir := flag.String("migrations-dir", getEnv("MIGRATIONS_DIR", "./migrations"), "Path to SQL migrations")
	seed := flag.Bool("seed", strings.EqualFold(os.Getenv("SEED_DEV_DATA"), "true"), "Seed development accounts")
	appEnv := flag.String("env", getEnv("APP_ENV", "development"), "Application environment")
	flag.Parse()

	if strings.TrimSpace(*dbURL) == "" {
		logger.Error("DATABASE_URL must be provided")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, *dbURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.RunMigrations(ctx, pool, *migrationsDir); err != nil {
		logger.Error("migrations failed", "error", err)
		os.Exit(1)
	}
	logger.Info("database migrations applied successfully")

	if *seed {
		if err := db.SeedDevData(ctx, pool, strings.ToLower(*appEnv)); err != nil {
			logger.Error("development seed failed", "error", err)
			os.Exit(1)
		}
		logger.Info("development seed data ensured")
	}
}

func getEnv(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

