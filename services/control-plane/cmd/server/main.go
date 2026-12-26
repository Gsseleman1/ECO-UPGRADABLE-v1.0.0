package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/eco-upgradable/control-plane/internal/automation"
	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/builds"
	"github.com/eco-upgradable/control-plane/internal/cloudflare"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domains"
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

	// Upgrade 37: production refuses to boot without a reachable Postgres (3 attempts, ~3s backoff)
	// instead of silently serving from volatile in-memory storage. Dev/test keep the fallback.
	production := config.IsProductionEnv(cfg.Env)
	opened, err := store.OpenStoreWithRetry(context.Background(), cfg.DatabaseURL, production, 3, time.Second)
	if err != nil {
		logger.Error("production_database_unavailable", "error", err.Error(),
			"hint", "set DATABASE_URL to a reachable Postgres instance; production never falls back to in-memory storage")
		os.Exit(1)
	}
	var st store.Store = opened.Store
	pgStore := opened.Postgres
	switch {
	case pgStore != nil:
		logger.Info("connected_to_postgres", "attempts", opened.Attempts)
	case opened.Fallback != nil:
		logger.Warn("postgres_unavailable_falling_back_to_memory", "error", opened.Fallback.Error())
	default:
		logger.Info("using_in_memory_store_with_demo_seed")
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

	r2 := storage.NewConfiguredR2Client(cfg.R2Mode, cfg.R2Endpoint, cfg.CFAccountID, cfg.CFAPIToken, cfg.R2AccessKeyID, cfg.R2SecretKey)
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

	// Upgrade 37: recover deployments/build runs abandoned in queued/building after a crash or redeploy.
	deployments.NewStuckSweeper(st, logger).Start(workerCtx)

	// Upgrade 38: periodically re-verify custom domain DNS (auto-verify pending, flag drift).
	if n := domains.StartBackgroundReverification(workerCtx, logger); n > 0 {
		logger.Info("domain_reverify_worker_started", "handlers", n, "interval_env", "DOMAIN_REVERIFY_INTERVAL")
	}

	statusH := &platformstatus.Handler{Store: st, Metrics: obs.Metrics, Hub: obs, Region: "eu-west"}
	if cfg.ProbesEnabled && cfg.DatabaseURL != "" {
		statusH.StartBackgroundProbes(workerCtx, 12*time.Second, cfg.ProbeInterval, logger)
	}

	handler := server.New(cfg, st, logger, server.Deps{R2: r2, Jobs: manager, Cipher: cipher, Obs: obs, MonitorService: monSvc, DeployAdapter: deployAdapter, CloudflareService: cfSvc, BuildRunner: buildRunner, AutomationService: autoSvc, StatusHandler: statusH})

	// Upgrade 39: non-blocking startup warm-up of the public status/probes/evidence SWR caches
	// (bounded by 10s, cancelled on shutdown) so cold replicas serve cache hits on first request.
	server.StartPlatformCacheWarmup(workerCtx, server.DefaultWarmupTimeout, logger)

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: envDuration("HTTP_READ_HEADER_TIMEOUT", 10*time.Second),
		ReadTimeout:       envDuration("HTTP_READ_TIMEOUT", 30*time.Second),
		WriteTimeout:      envDuration("HTTP_WRITE_TIMEOUT", 60*time.Second),
		IdleTimeout:       envDuration("HTTP_IDLE_TIMEOUT", 120*time.Second),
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

	// Upgrade 37: drain in-flight requests for up to 20s (SHUTDOWN_TIMEOUT), stop background
	// workers, then flush durable telemetry before the deferred DB pool close so redeploys lose
	// zero metrics.
	shutdownTimeout := envDuration("SHUTDOWN_TIMEOUT", 20*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	logger.Info("shutting_down_control_plane", "drain_timeout", shutdownTimeout.String())
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Warn("http_shutdown_incomplete", "error", err.Error())
	}
	stopWorkers()
	buildRunner.Stop()
	// Upgrade 38: close pooled per-project BaaS tenant connections.
	baas.CloseTenantPools()
	flushCtx, flushCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer flushCancel()
	if err := obs.FlushTelemetry(flushCtx); err != nil {
		logger.Error("telemetry_flush_on_shutdown_failed", "error", err.Error())
	} else {
		logger.Info("telemetry_flushed_on_shutdown")
	}
	obs.Close(flushCtx)
}

// envDuration reads a Go duration (e.g. "20s") or plain seconds from env, else fallback.
func envDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return fallback
}
