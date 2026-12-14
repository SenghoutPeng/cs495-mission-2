package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"vaultsync/backend/internal/api"
	"vaultsync/backend/internal/audit"
	"vaultsync/backend/internal/auth"
	"vaultsync/backend/internal/config"
	"vaultsync/backend/internal/db"
	"vaultsync/backend/internal/health"
	"vaultsync/backend/internal/permissions"
	"vaultsync/backend/internal/service"
	"vaultsync/backend/internal/storageclient"
	"vaultsync/backend/internal/syncengine"
	"vaultsync/backend/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed connecting to PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if strings.EqualFold(os.Getenv("AUTO_MIGRATE"), "true") {
		if err := db.RunMigrations(ctx, pool, cfg.MigrationsDir); err != nil {
			logger.Error("auto-migration failed", "error", err)
			os.Exit(1)
		}
		logger.Info("auto-migrations completed")
	}

	if cfg.SeedDevData {
		if err := db.SeedDevData(ctx, pool, cfg.AppEnv); err != nil {
			logger.Error("dev data seed failed", "error", err)
			os.Exit(1)
		}
		logger.Info("dev data seed verified")
	}

	nodeReg := service.NewNodeRegistry(pool, cfg.StorageNodes)
	if len(os.Args) >= 3 && os.Args[1] == "on_board" && os.Args[2] == "addnode" {
		runOnboardCLI(ctx, os.Args[3:], cfg, nodeReg, logger)
		return
	}
	if err := nodeReg.EnsureRegistered(ctx, cfg.StorageNodes); err != nil {
		logger.Error("failed registering storage nodes", "error", err)
		os.Exit(1)
	}

	storageClient := storageclient.NewHybridClient(cfg.SSHPrivateKeyPath, cfg.SSHDefaultUser, cfg.SSHRemoteRoot)
	auditLogger := audit.NewLogger(pool)
	tokenMgr := auth.NewTokenManager(cfg.JWTSecret, time.Duration(cfg.JWTExpiryHours)*time.Hour)
	permEval := permissions.NewEvaluator(permissions.NewPGLookup(pool))

	repWorker := worker.NewReplicationWorker(
		pool,
		nodeReg,
		storageClient,
		logger,
		time.Duration(cfg.WorkerPollIntervalMs)*time.Millisecond,
		time.Duration(cfg.WorkerBackoffBaseMs)*time.Millisecond,
	)

	healthMon := health.NewMonitor(
		pool,
		nodeReg,
		storageClient,
		repWorker,
		logger,
		time.Duration(cfg.HealthCheckIntervalS)*time.Second,
	)

	syncEng := syncengine.New(pool, nodeReg, storageClient, auditLogger, logger)

	authSvc := service.NewAuthService(pool, tokenMgr)
	userSvc := service.NewUserService(pool)
	folderSvc := service.NewFolderService(pool, permEval, nodeReg, storageClient, repWorker)
	fileSvc := service.NewFileService(pool, permEval, nodeReg, storageClient, repWorker, cfg.MaxUploadSizeBytes, cfg.UploadTempDir)
	verSvc := service.NewVersionService(pool, permEval, nodeReg, storageClient, repWorker)
	dashSvc := service.NewDashboardService(pool, nodeReg)

	// Start background workers
	go repWorker.Start(ctx)
	go healthMon.Start(ctx)

	handlers := api.NewHandlers(
		cfg, pool, logger, tokenMgr, auditLogger, nodeReg,
		authSvc, userSvc, folderSvc, fileSvc, verSvc, dashSvc,
		repWorker, syncEng, healthMon,
	)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handlers.Router(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       10 * time.Minute,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("starting VaultSync central API",
			"env", cfg.AppEnv,
			"listen", cfg.ListenAddr,
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down VaultSync API")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP server shutdown error", "error", err)
	}
}

func runOnboardCLI(ctx context.Context, args []string, cfg *config.Config, reg *service.NodeRegistry, logger *slog.Logger) {
	var ip, role, region, user, dir string
	user = cfg.SSHDefaultUser
	dir = cfg.SSHRemoteRoot

	for _, arg := range args {
		parts := strings.SplitN(arg, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(parts[0]))
		v := strings.TrimSpace(parts[1])
		switch k {
		case "ip":
			ip = v
		case "role":
			role = v
		case "region":
			region = v
		case "user":
			user = v
		case "dir":
			dir = v
		}
	}
	if ip == "" || role == "" {
		fmt.Println("Usage: vaultsync-api on_board addnode ip=<SERVER_IP> role=<primary|secondary|archive> [user=ubuntu] [dir=/srv/distributed-storage] [region=...]")
		os.Exit(1)
	}
	srv, err := reg.OnboardNode(ctx, role, ip, region, user, dir)
	if err != nil {
		logger.Error("onboard node failed", "error", err)
		os.Exit(1)
	}
	fmt.Printf("Node onboarded: role=%s ip=%s region=%q url=%s\n", srv.Role, ip, srv.Region, srv.BaseURL)
}

