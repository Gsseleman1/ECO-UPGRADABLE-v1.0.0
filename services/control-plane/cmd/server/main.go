package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/eco-upgradable/control-plane/internal/automation"
	"github.com/eco-upgradable/control-plane/internal/builds"
	"github.com/eco-upgradable/control-plane/internal/cloudflare"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/platformstatus"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()

	// Upgrade 36: refuse to boot production with missing, weak, or dev-default secrets.
	if err := cfg.ValidateProductionSecrets(); err != nil {
		logger.Error("production_secrets_invalid", "error", err.Error())
		os.Exit(1)
	}

	cipher, err := envvars.NewKeyRingFromEnv(cfg.EncryptionKeys, cfg.EncryptionKey)
	if err != nil {
		logger.Error("encryption_key_invalid", "error", err.Error())
		os.Exit(1)
	}
	if cipher.IsPlaceholder() {
		logger.Warn("using_dev_placeholder_encryption_key", "key_version", cipher.KeyVersion(),
			"hint", "set ECO_ENCRYPTION_KEY (32-byte hex/base64 or passphrase) outside local development")
	} else {
		logger.Info("env_var_encryption_configured", "primary_key_version", cipher.PrimaryKeyVersion(), "available_key_versions", cipher.AvailableKeyVersions())
	}

	var st store.Store
	var pgStore *store.PostgresStore
	if cfg.DatabaseURL != "" {
		pg, err := store.NewPostgresStore(context.Background(), cfg.DatabaseURL)
		if err != nil {
			logger.Warn("postgres_unavailable_falling_back_to_memory", "error", err.Error())
			st = store.NewMemoryStore()
		} else {
			logger.Info("connected_to_postgres")
			pgStore = pg
			st = pg
		}
	} else {
		logger.Info("using_in_memory_store_with_demo_seed")
		st = store.NewMemoryStore()
	}
	if pgStore != nil {
		defer pgStore.Close()
	}

	// Async job bus: NATS JetStream when reachable, otherwise in-process fallback.
	var bus jobs.Bus
	if cfg.NATSURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		nb, err := jobs.ConnectNATS(ctx, cfg.NATSURL)
		cancel()
		if err != nil {
			logger.Warn("nats_unavailable_falling_back_to_memory_bus", "error", err.Error())
		} else {
			logger.Info("connected_to_nats_jetstream", "stream", jobs.StreamName)
			bus = nb
		}
	}
	if bus == nil {
		bus = jobs.NewInMemoryJobBus()
	}
	defer bus.Close()

	delay := time.Duration(cfg.JobStepDelayMs) * time.Millisecond
	engine := upgrades.NewEngine(st, delay)
	manager := jobs.NewManager(bus, st, engine, delay, logger)
	workerCtx, stopWorkers := context.WithCancel(context.Background())
	defer stopWorkers()
	if err := manager.Start(workerCtx); err != nil {
		logger.Error("job_workers_failed_to_start", "error", err.Error())
		os.Exit(1)
	}

	r2 := storage.NewR2Client(cfg.R2Mode, cfg.R2Endpoint, cfg.CFAccountID, cfg.CFAPIToken, cfg.R2AccessKeyID, cfg.R2SecretKey)
	deployAdapter := deployments.NewDeployAdapterWithSubdomain(cfg.DeployMode, cfg.CFAccountID, cfg.CFAPIToken, cfg.CloudflareWorkersSubdomain)
	manager.Deployer = deployAdapter
	cfSvc := cloudflare.NewService(cfg)
	cfStatus := cfSvc.Status()
	logger.Info("cloudflare_adapters_configured",
		"CLOUDFLARE_R2_MODE", cfStatus.R2Mode,
		"CLOUDFLARE_DEPLOY_MODE", cfStatus.DeployMode,
		"status", cfStatus.Status,
		"account_id", cfStatus.AccountIDMasked,
		"bus", bus.Name(),
	)
	if cfStatus.Status == "live_misconfigured" {
		logger.Warn("cloudflare_live_mode_missing_credentials",
			"error_code", "cloudflare_credentials_missing",
			"missing_env_vars", cfStatus.MissingEnvVars,
			"hint", "See docs/CLOUDFLARE_LIVE.md or set CLOUDFLARE_R2_MODE=stub and CLOUDFLARE_DEPLOY_MODE=stub",
		)
	}

	obs := observability.NewHub()
	obs.AttachStore(st, 60*time.Second)
	if cfg.ObservabilityAutoPrune {
		obs.StartRetentionPruner(workerCtx, st, time.Minute)
	}

	monSvc := &observability.MonitorService{
		Store:                     st,
		Hub:                       obs,
		Mailer:                    identity.NewMailer(cfg.ResendAPIKey, cfg.EmailFrom, logger),
		Logger:                    logger,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
	}
	monSvc.StartMonitorLoop(workerCtx, 30*time.Second)

	autoSvc := &automation.Service{
		Store:                     st,
		Obs:                       obs,
		Logger:                    logger,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
	}
	autoSvc.StartSchedulerLoop(workerCtx, 30*time.Second)

	buildRunner := &builds.Runner{
		Store:                     st,
		Broker:                    builds.NewBuildLogBroker(),
		Obs:                       obs,
		Adapter:                   deployAdapter,
		WorkersSubdomain:          cfg.CloudflareWorkersSubdomain,
		GitHubToken:               cfg.GitHubToken,
		GitHubAPIBaseURL:          cfg.GitHubAPIBaseURL,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
		AllowLocalRepoFixtures:    cfg.AllowLocalRepoFixtures,
		APIPublicURL:              cfg.APIPublicURL,
	}
	buildRunner.Start(workerCtx)
	defer buildRunner.Stop()

	statusH := &platformstatus.Handler{Store: st, Metrics: obs.Metrics, Hub: obs, Region: "eu-west"}
	if cfg.ProbesEnabled && cfg.DatabaseURL != "" {
		statusH.StartBackgroundProbes(workerCtx, 12*time.Second, cfg.ProbeInterval, logger)
	}

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.New(cfg, st, logger, server.Deps{R2: r2, Jobs: manager, Cipher: cipher, Obs: obs, MonitorService: monSvc, DeployAdapter: deployAdapter, CloudflareService: cfSvc, BuildRunner: buildRunner, AutomationService: autoSvc, StatusHandler: statusH}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MB
	}

	go func() {
		logger.Info("control_plane_listening", "addr", httpServer.Addr, "backend", st.BackendName())
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server_failed", "error", err.Error())
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	logger.Info("shutting_down_control_plane")
	_ = httpServer.Shutdown(ctx)
	stopWorkers()
	obs.Close(ctx)
}
