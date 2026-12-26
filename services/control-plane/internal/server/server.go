package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/eco-upgradable/control-plane/internal/aigateway"
	"github.com/eco-upgradable/control-plane/internal/analytics"
	"github.com/eco-upgradable/control-plane/internal/audit"
	"github.com/eco-upgradable/control-plane/internal/automation"
	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/budgets"
	"github.com/eco-upgradable/control-plane/internal/builds"
	"github.com/eco-upgradable/control-plane/internal/bundles"
	"github.com/eco-upgradable/control-plane/internal/cloudflare"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/databases"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/domains"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/evidence"
	"github.com/eco-upgradable/control-plane/internal/flags"
	"github.com/eco-upgradable/control-plane/internal/gitint"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/mediaopt"
	"github.com/eco-upgradable/control-plane/internal/messaging"
	"github.com/eco-upgradable/control-plane/internal/metering"
	"github.com/eco-upgradable/control-plane/internal/middleware"
	"github.com/eco-upgradable/control-plane/internal/migrations"
	"github.com/eco-upgradable/control-plane/internal/migrationsafety"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/openapi"
	"github.com/eco-upgradable/control-plane/internal/orgs"
	"github.com/eco-upgradable/control-plane/internal/payments"
	"github.com/eco-upgradable/control-plane/internal/platformstatus"
	"github.com/eco-upgradable/control-plane/internal/previewbranches"
	"github.com/eco-upgradable/control-plane/internal/projects"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"github.com/eco-upgradable/control-plane/internal/releases"
	"github.com/eco-upgradable/control-plane/internal/security"
	"github.com/eco-upgradable/control-plane/internal/sites"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/templates"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
	"github.com/eco-upgradable/control-plane/internal/waf"
	"github.com/eco-upgradable/control-plane/internal/webhooks"
	"github.com/eco-upgradable/control-plane/internal/workers"
)

// NewHandler builds the HTTP handler with default dependencies (stub R2, no job bus).
func NewHandler(cfg config.Config, st store.Store, logger *slog.Logger) http.Handler {
	return New(cfg, st, logger, Deps{})
}

// Deps allows callers (main, integration tests) to inject infrastructure adapters.
type Deps struct {
	R2   storage.R2Client
	Jobs *jobs.Manager
	// Batch 4 (optional; created if nil)
	Obs            *observability.Hub
	MonitorService *observability.MonitorService
	Webhooks       *webhooks.Dispatcher
	// Batch 5 (optional; built from cfg.EncryptionKey if nil)
	Cipher envvars.Cipher
	// Batch 6 (optional)
	KeyRing       *envvars.KeyRing
	DeployAdapter deployments.DeployAdapter
	// Phase 2 Batch 1 (optional)
	CloudflareService *cloudflare.Service
	// Phase 2 Batch 2 (optional)
	DBProvisioner databases.Provisioner
	// Milestone 4 (optional; built from config if nil)
	CustomDomains *domains.Handler
	// Upgrade 3 (optional; built from config if nil)
	Workers *workers.Handler
	// Upgrade 15 (optional; built from config if nil)
	BuildRunner *builds.Runner
	// Upgrade 17 (optional; built from config if nil)
	BaaSBroker *baas.RealtimeBroker
	// Upgrade 19 (optional; built from config if nil)
	AutomationService *automation.Service
	// Upgrade 21 (optional; built from config if nil)
	PreviewBranchService *previewbranches.Service
	// Upgrade 35 (optional; built from st/obs if nil)
	StatusHandler *platformstatus.Handler
}

// New builds the HTTP handler with explicit dependencies.
func New(cfg config.Config, st store.Store, logger *slog.Logger, deps Deps) http.Handler {
	signer := identity.NewTokenSigner(cfg.JWTSecret, 24*time.Hour)
	guard := &identity.Guard{Store: st, Signer: signer}

	ring := deps.KeyRing
	if ring == nil {
		if kc, ok := deps.Cipher.(*envvars.KeyRing); ok {
			ring = kc
		} else if deps.Cipher != nil {
			ring = envvars.WrapCipher(deps.Cipher)
		} else {
			kr, err := envvars.NewKeyRingFromEnv(cfg.EncryptionKeys, cfg.EncryptionKey)
			if err != nil {
				panic("envvars key ring: " + err.Error())
			}
			ring = kr
		}
	}
	mailer := identity.NewMailer(cfg.ResendAPIKey, cfg.EmailFrom, logger)
	idH := &identity.Handler{
		Store:     st,
		Signer:    signer,
		Cipher:    ring,
		Lockout:   newSharedLoginLockout(cfg.RedisURL),
		Turnstile: identity.NewTurnstileVerifier(cfg.TurnstileSiteKey, cfg.TurnstileSecretKey, cfg.TurnstileVerifyURL),
	}
	idH.SetAuthOptions(mailer, cfg.DemoLoginAllowed(), cfg.ConsolePublicURL, logger)
	idH.SetOAuthConfig(identity.OAuthConfig{
		GitHubClientID:     cfg.GitHubOAuthClientID,
		GitHubClientSecret: cfg.GitHubOAuthClientSecret,
		GoogleClientID:     cfg.GoogleOAuthClientID,
		GoogleClientSecret: cfg.GoogleOAuthClientSecret,
		APIPublicURL:       cfg.APIPublicURL,
	})
	orgH := &orgs.Handler{Store: st}
	// Upgrade 1: per-plan free-tier quota guardrails (QUOTA_ENFORCEMENT_ENABLED, default true)
	quotaGuard := billing.NewQuotaGuard(st, cfg.QuotaEnforcement())
	projH := &projects.Handler{Store: st, Quotas: quotaGuard}
	obs := deps.Obs
	if obs == nil {
		obs = observability.NewHub()
	}
	obs.AttachStore(st, 60*time.Second)
	dispatcher := deps.Webhooks
	if dispatcher == nil {
		dispatcher = webhooks.NewDispatcher(st, obs, cfg.WebhookMode, logger)
	}
	deployAdapter := deps.DeployAdapter
	if deployAdapter == nil {
		deployAdapter = deployments.NewDeployAdapterWithSubdomain(cfg.DeployMode, cfg.CFAccountID, cfg.CFAPIToken, cfg.CloudflareWorkersSubdomain)
	}
	if live, ok := deployAdapter.(*deployments.LiveCloudflareDeployAdapter); ok && live.ConfiguredWorkersSubdomain() == "" && cfg.CloudflareWorkersSubdomain != "" {
		live.SetWorkersSubdomain(cfg.CloudflareWorkersSubdomain)
	}
	depH := &deployments.Handler{Store: st, Obs: obs, Events: dispatcher, Adapter: deployAdapter, WorkersSubdomain: cfg.CloudflareWorkersSubdomain, Quotas: quotaGuard}
	bundleH := &bundles.Handler{Store: st, Obs: obs, Events: dispatcher, Adapter: deployAdapter, BundleDir: cfg.BundleDir, Quotas: quotaGuard}
	cfSvc := deps.CloudflareService
	if cfSvc == nil {
		cfSvc = cloudflare.NewService(cfg)
	}
	cfH := &cloudflare.Handler{Service: cfSvc}
	r2 := deps.R2
	if r2 == nil {
		r2 = storage.NewConfiguredR2Client(cfg.R2Mode, cfg.R2Endpoint, cfg.CFAccountID, cfg.CFAPIToken, cfg.R2AccessKeyID, cfg.R2SecretKey)
	}
	storH := &storage.Handler{Store: st, R2: storage.NewStubR2Adapter(cfg.R2Endpoint, cfg.JWTSecret), Client: r2, Quotas: quotaGuard}
	dbProv := deps.DBProvisioner
	if dbProv == nil {
		dbProv = databases.NewProvisioner(cfg.DBProvisionMode, cfg.TenantDatabaseURL, cfg.BackupDir, cfg.DBIsolationMode)
	}
	dbH := &databases.Handler{Store: st, Obs: obs, Provisioner: dbProv, Quotas: quotaGuard, AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes}
	configureNeonDatabases(cfg, dbH, ring, logger)
	delay := time.Duration(cfg.JobStepDelayMs) * time.Millisecond
	engine := upgrades.NewEngine(st, delay)
	if deps.Jobs != nil && deps.Jobs.Upgrades != nil {
		// Share the worker's engine so pause/advance/rollback signals reach the executing worker.
		engine = deps.Jobs.Upgrades
	} else if deps.Jobs != nil {
		deps.Jobs.Upgrades = engine
	}
	engine.SetObservers(obs, dispatcher)
	if deps.Jobs != nil {
		deps.Jobs.Obs = obs
		deps.Jobs.Events = dispatcher
		if deps.Jobs.Deployer == nil {
			deps.Jobs.Deployer = deployAdapter
		}
		if deps.Jobs.EnvCipher == nil {
			deps.Jobs.EnvCipher = ring
		}
	}
	upgH := &upgrades.Handler{Store: st, Engine: engine, Subject: jobs.SubjectUpgrades}
	if deps.Jobs != nil {
		upgH.Jobs = deps.Jobs
	}

	if deps.Jobs != nil {
		depH.Jobs = deps.Jobs
		bundleH.Jobs = deps.Jobs
		dbH.Jobs = deps.Jobs
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "popdeploy-control-plane", "backend": st.BackendName()})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := st.Ping(r.Context()); err != nil {
			httputil.WriteError(w, r, http.StatusServiceUnavailable, "not_ready", "datastore ping failed", nil)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ready", "backend": st.BackendName()})
	})

	// Auth & Identity
	mux.HandleFunc("GET /api/v1/auth/config", idH.AuthConfig)
	mux.HandleFunc("POST /api/v1/auth/register", idH.Register)
	mux.HandleFunc("POST /api/v1/auth/login", idH.Login)
	mux.HandleFunc("POST /api/v1/auth/signup", idH.Signup)
	mux.HandleFunc("POST /api/v1/auth/verify-email", idH.VerifyEmail)
	mux.HandleFunc("POST /api/v1/auth/resend-verification", guard.RequireAuth(idH.ResendVerification))
	mux.HandleFunc("POST /api/v1/auth/forgot-password", idH.ForgotPassword)
	mux.HandleFunc("POST /api/v1/auth/reset-password", idH.ResetPassword)
	// Upgrade 6: OAuth 2.0 sign-in (GitHub & Google)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/start", idH.OAuthStart)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/callback", idH.OAuthCallback)
	mux.HandleFunc("POST /api/v1/auth/oauth/exchange", idH.OAuthExchange)
	mux.HandleFunc("GET /api/v1/auth/me", guard.RequireAuth(idH.Me))
	// Batch 7: Personal Access Tokens
	mux.HandleFunc("GET /api/v1/auth/tokens", guard.RequireAuth(idH.ListTokens))
	mux.HandleFunc("POST /api/v1/auth/tokens", guard.RequireAuth(idH.CreateToken))
	mux.HandleFunc("DELETE /api/v1/auth/tokens/{tokenId}", guard.RequireAuth(idH.RevokeToken))
	// Phase 2 Batch 3: TOTP MFA & Org SSO
	mux.HandleFunc("GET /api/v1/auth/mfa/status", guard.RequireAuth(idH.MFAStatus))
	mux.HandleFunc("POST /api/v1/auth/mfa/enroll", guard.RequireAuth(idH.MFAEnroll))
	mux.HandleFunc("POST /api/v1/auth/mfa/verify", guard.RequireAuth(idH.MFAVerify))
	mux.HandleFunc("POST /api/v1/auth/mfa/confirm", guard.RequireAuth(idH.MFAVerify))
	mux.HandleFunc("POST /api/v1/auth/mfa/challenge", idH.MFAChallengeVerify)
	mux.HandleFunc("POST /api/v1/auth/mfa/disable", guard.RequireAuth(idH.MFADisable))
	mux.HandleFunc("DELETE /api/v1/auth/mfa", guard.RequireAuth(idH.MFADisable))
	mux.HandleFunc("POST /api/v1/auth/mfa/recovery-codes/regenerate", guard.RequireAuth(idH.MFARegenerateRecoveryCodes))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/sso", guard.RequireOrgRole(domain.RoleAdmin, idH.GetOrgSSO))
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/sso", guard.RequireOrgRole(domain.RoleAdmin, idH.UpsertOrgSSO))
	mux.HandleFunc("POST /api/v1/auth/sso/authorize", idH.AuthorizeSSO)

	// Organizations
	mux.HandleFunc("GET /api/v1/orgs", guard.RequireAuth(orgH.List))
	mux.HandleFunc("POST /api/v1/orgs", guard.RequireAuth(orgH.Create))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}", guard.RequireOrgRole(domain.RoleViewer, orgH.Get))
	mux.HandleFunc("PATCH /api/v1/orgs/{orgId}", guard.RequireOrgRole(domain.RoleAdmin, orgH.Update))
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}", guard.RequireOrgRole(domain.RoleOwner, orgH.Delete))

	// Org Members (RBAC)
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/members", guard.RequireOrgRole(domain.RoleViewer, idH.ListMembers))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/members", guard.RequireOrgRole(domain.RoleAdmin, idH.AddMember))
	mux.HandleFunc("PATCH /api/v1/orgs/{orgId}/members/{userId}", guard.RequireOrgRole(domain.RoleAdmin, idH.UpdateMemberRole))
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}/members/{userId}", guard.RequireOrgRole(domain.RoleAdmin, idH.RemoveMember))

	// Projects
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects", guard.RequireOrgRole(domain.RoleViewer, projH.ListByOrg))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects", guard.RequireOrgRole(domain.RoleAdmin, projH.Create))
	mux.HandleFunc("GET /api/v1/projects/{projectId}", guard.RequireProjectRole(domain.RoleViewer, projH.Get))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}", guard.RequireProjectRole(domain.RoleAdmin, projH.Update))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}", guard.RequireProjectRole(domain.RoleAdmin, projH.Delete))

	// Deployments
	mux.HandleFunc("GET /api/v1/projects/{projectId}/deployments", guard.RequireProjectRole(domain.RoleViewer, depH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/deployments", guard.RequireProjectRole(domain.RoleDeveloper, depH.Create))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/deployments/{deploymentId}/rollback", guard.RequireProjectRole(domain.RoleDeveloper, depH.Rollback))
	// Phase 2 Batch 1: Bundle upload reading eco.json
	mux.HandleFunc("POST /api/v1/projects/{projectId}/deployments/bundle", guard.RequireProjectRole(domain.RoleDeveloper, bundleH.UploadAndDeploy))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/deployments/{deploymentId}/bundle", guard.RequireProjectRole(domain.RoleViewer, bundleH.GetBundle))

	// Cloudflare R2 Storage
	mux.HandleFunc("GET /api/v1/projects/{projectId}/storage/buckets", guard.RequireProjectRole(domain.RoleViewer, storH.ListBuckets))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/storage/buckets", guard.RequireProjectRole(domain.RoleAdmin, storH.CreateBucket))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/storage/buckets/{bucketId}", guard.RequireProjectRole(domain.RoleAdmin, storH.DeleteBucket))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects", guard.RequireProjectRole(domain.RoleViewer, storH.ListObjects))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/presign", guard.RequireProjectRole(domain.RoleDeveloper, storH.PresignObject))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/confirm", guard.RequireProjectRole(domain.RoleDeveloper, storH.ConfirmObjectUpload))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/{objectKey...}", guard.RequireProjectRole(domain.RoleDeveloper, storH.DeleteObject))

	// Databases
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases", guard.RequireProjectRole(domain.RoleViewer, dbH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases", guard.RequireProjectRole(domain.RoleAdmin, dbH.Create))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}", guard.RequireProjectRole(domain.RoleViewer, dbH.Get))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/pause", guard.RequireProjectRole(domain.RoleAdmin, dbH.Pause))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/resume", guard.RequireProjectRole(domain.RoleAdmin, dbH.Resume))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/branch", guard.RequireProjectRole(domain.RoleDeveloper, dbH.Branch))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/databases/{dbId}", guard.RequireProjectRole(domain.RoleAdmin, dbH.Delete))
	// Milestone 2: connection strings (masked by default; ?reveal=true for developer+) and provisioner status
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}/connection", guard.RequireProjectRole(domain.RoleViewer, dbH.Connection))
	mux.HandleFunc("GET /api/v1/system/databases/provisioner", guard.RequireAnyOrgRole(domain.RoleViewer, dbH.ProvisionerStatus))
	// Batch 7: Database backups & restore
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}/backups", guard.RequireProjectRole(domain.RoleViewer, dbH.ListBackups))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/backups", guard.RequireProjectRole(domain.RoleAdmin, dbH.CreateBackup))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore", guard.RequireProjectRole(domain.RoleAdmin, dbH.RestoreBackup))
	// Phase 2 Batch 2: WAL backup integrity verification
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/verify", guard.RequireProjectRole(domain.RoleAdmin, dbH.VerifyBackup))
	// Production Batch 1: Non-destructive backup restore dry-run
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore-dry-run", guard.RequireProjectRole(domain.RoleAdmin, dbH.RestoreDryRun))
	// Upgrade 12: In-Browser SQL Studio (Schema Explorer, Table Browser, Query Runner, Saved Queries & History)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}/sql/schema", guard.RequireProjectRole(domain.RoleViewer, dbH.SQLSchema))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}/sql/tables/{schema}/{table}/rows", guard.RequireProjectRole(domain.RoleViewer, dbH.SQLTableRows))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/sql/query", guard.RequireProjectRole(domain.RoleViewer, dbH.SQLQuery))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}/sql/saved", guard.RequireProjectRole(domain.RoleViewer, dbH.ListSQLSavedQueries))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/databases/{dbId}/sql/saved", guard.RequireProjectRole(domain.RoleDeveloper, dbH.SaveSQLQuery))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/databases/{dbId}/sql/saved/{queryId}", guard.RequireProjectRole(domain.RoleDeveloper, dbH.DeleteSQLSavedQuery))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/databases/{dbId}/sql/history", guard.RequireProjectRole(domain.RoleViewer, dbH.ListSQLHistory))

	// Background jobs
	if deps.Jobs != nil {
		jobH := &jobs.HTTPHandler{Manager: deps.Jobs, Store: st}
		mux.HandleFunc("GET /api/v1/projects/{projectId}/jobs", guard.RequireProjectRole(domain.RoleViewer, jobH.ListByProject))
		mux.HandleFunc("GET /api/v1/jobs/{jobId}", guard.RequireAuth(jobH.Get))
	} else {
		mux.HandleFunc("GET /api/v1/projects/{projectId}/jobs", guard.RequireProjectRole(domain.RoleViewer, func(w http.ResponseWriter, r *http.Request) {
			project, _ := identity.CurrentProject(r.Context())
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"project_id": project.ID, "bus": "disabled", "subjects": jobs.Subjects, "jobs": []any{}})
		}))
	}

	// R2 bucket configuration
	mux.HandleFunc("GET /api/v1/projects/{projectId}/storage/buckets/{bucketId}/cors", guard.RequireProjectRole(domain.RoleViewer, storH.GetCORS))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/storage/buckets/{bucketId}/cors", guard.RequireProjectRole(domain.RoleAdmin, storH.PutCORS))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/storage/buckets/{bucketId}/public-access", guard.RequireProjectRole(domain.RoleAdmin, storH.PatchPublicAccess))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/storage/buckets/{bucketId}/usage", guard.RequireProjectRole(domain.RoleViewer, storH.GetUsage))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/presign-get", guard.RequireProjectRole(domain.RoleViewer, storH.PresignGetObject))

	// Upgrade Engine
	mux.HandleFunc("GET /api/v1/projects/{projectId}/upgrades/{runId}", guard.RequireProjectRole(domain.RoleViewer, upgH.GetRun))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/upgrades/{runId}/pause", guard.RequireProjectRole(domain.RoleAdmin, upgH.Pause))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/upgrades/{runId}/advance", guard.RequireProjectRole(domain.RoleAdmin, upgH.Advance))
	mux.HandleFunc("GET /api/v1/upgrades/releases", guard.RequireAuth(upgH.ListReleases))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/upgrades", guard.RequireProjectRole(domain.RoleViewer, upgH.ListProjectUpgrades))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/upgrades/preflight", guard.RequireProjectRole(domain.RoleDeveloper, upgH.Preflight))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/upgrades/apply", guard.RequireProjectRole(domain.RoleAdmin, upgH.Apply))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/upgrades/{runId}/rollback", guard.RequireProjectRole(domain.RoleAdmin, upgH.Rollback))

	// Webhooks & event notifications (Batch 4)
	if dispatcher != nil {
		dispatcher.AllowPrivateNetworkProbes = cfg.AllowPrivateNetworkProbes
		if cfg.AllowPrivateNetworkProbes {
			dispatcher.Client = httputil.NewSafeHTTPClient(5*time.Second, true)
		}
	}
	whH := &webhooks.Handler{Store: st, Dispatcher: dispatcher, Obs: obs, AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/webhooks", guard.RequireProjectRole(domain.RoleViewer, whH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/webhooks", guard.RequireProjectRole(domain.RoleAdmin, whH.Create))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/webhooks/{webhookId}", guard.RequireProjectRole(domain.RoleAdmin, whH.Update))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/webhooks/{webhookId}", guard.RequireProjectRole(domain.RoleAdmin, whH.Delete))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/webhooks/{webhookId}/deliveries", guard.RequireProjectRole(domain.RoleViewer, whH.Deliveries))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/webhooks/{webhookId}/test", guard.RequireProjectRole(domain.RoleAdmin, whH.Test))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/webhook-deliveries", guard.RequireProjectRole(domain.RoleViewer, whH.ProjectDeliveries))

	// Observability (Batch 4 + Phase 2 Batch 4 + Production Batch 2 retention policies)
	monSvc := deps.MonitorService
	if monSvc == nil {
		monSvc = &observability.MonitorService{
			Store:                     st,
			Hub:                       obs,
			Mailer:                    mailer,
			Logger:                    logger,
			AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
		}
	}
	obsH := &observability.Handler{
		Hub:      obs,
		Store:    st,
		Monitors: monSvc,
		RetentionDefaults: &observability.RetentionDefaults{
			LogRetentionDays:     cfg.LogRetentionDays,
			MetricRetentionDays:  cfg.MetricRetentionDays,
			AutoPruneEnabled:     cfg.ObservabilityAutoPrune,
			PruneIntervalMinutes: 60,
		},
	}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/logs", guard.RequireProjectRole(domain.RoleViewer, obsH.ProjectLogs))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/logs/stream", guard.RequireProjectRole(domain.RoleViewer, obsH.StreamProjectLogs))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/monitors", guard.RequireProjectRole(domain.RoleViewer, obsH.ListMonitors))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/monitors", guard.RequireProjectRole(domain.RoleDeveloper, obsH.CreateMonitor))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/monitors/{monitorId}", guard.RequireProjectRole(domain.RoleDeveloper, obsH.UpdateMonitor))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/monitors/{monitorId}", guard.RequireProjectRole(domain.RoleDeveloper, obsH.DeleteMonitor))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/monitors/{monitorId}/check", guard.RequireProjectRole(domain.RoleDeveloper, obsH.RunMonitorCheck))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/monitors/incidents", guard.RequireProjectRole(domain.RoleViewer, obsH.ListMonitorIncidents))
	mux.HandleFunc("GET /api/v1/observability/logs", guard.RequireAuth(obsH.GlobalLogs))
	mux.HandleFunc("GET /api/v1/observability/logs/history", guard.RequireAnyOrgRole(domain.RoleViewer, obsH.LogsHistory))
	mux.HandleFunc("POST /api/v1/observability/logs/prune", guard.RequireAnyOrgRole(domain.RoleAdmin, obsH.PruneLogs))
	mux.HandleFunc("GET /api/v1/observability/metrics", guard.RequireAuth(obsH.MetricsJSON))
	mux.HandleFunc("GET /api/v1/observability/slo", guard.RequireAuth(obsH.SLOJSON))
	mux.HandleFunc("GET /api/v1/observability/metrics/history", guard.RequireAnyOrgRole(domain.RoleViewer, obsH.MetricsHistory))
	mux.HandleFunc("POST /api/v1/observability/metrics/snapshot", guard.RequireAnyOrgRole(domain.RoleAdmin, obsH.SnapshotMetrics))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/observability/retention", guard.RequireOrgRole(domain.RoleViewer, obsH.GetRetentionPolicy))
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/observability/retention", guard.RequireOrgRole(domain.RoleAdmin, obsH.UpdateRetentionPolicy))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/observability/prune", guard.RequireOrgRole(domain.RoleAdmin, obsH.PruneOrgObservability))
	mux.HandleFunc("GET /metrics", obsH.Prometheus)

	// Usage metering (Batch 3)
	meterH := &metering.Handler{Store: st}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/usage", guard.RequireProjectRole(domain.RoleViewer, meterH.ProjectUsage))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/usage/events", guard.RequireProjectRole(domain.RoleDeveloper, meterH.RecordCustom))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/usage", guard.RequireOrgRole(domain.RoleViewer, meterH.OrgUsage))

	// Environment variables (Batch 5, encrypted at rest)
	envH := &envvars.Handler{Store: st, Cipher: ring, RevealLimiter: envvars.NewRevealLimiter(cfg.RevealRateLimit, cfg.RevealRateWindow)}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/env-vars", guard.RequireProjectRole(domain.RoleViewer, envH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/env-vars", guard.RequireProjectRole(domain.RoleAdmin, envH.Upsert))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/env-vars/{envVarId}", guard.RequireProjectRole(domain.RoleAdmin, envH.Update))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/env-vars/{envVarId}", guard.RequireProjectRole(domain.RoleAdmin, envH.Delete))
	// Batch 7: allow viewer+ through guard so non-admin reveal attempts are audited inside Reveal before 403
	mux.HandleFunc("POST /api/v1/projects/{projectId}/env-vars/{envVarId}/reveal", guard.RequireProjectRole(domain.RoleViewer, envH.Reveal))
	// Batch 6: key rotation
	mux.HandleFunc("POST /api/v1/projects/{projectId}/env-vars/rotate", guard.RequireProjectRole(domain.RoleAdmin, envH.Rotate))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/env-vars/key-status", guard.RequireProjectRole(domain.RoleAdmin, envH.KeyStatus))

	// Git integration, GitHub auto-deploy webhooks & preview environments (Batch 7 + Upgrade 2)
	meterRec := metering.NewRecorder(st, logger)
	// Upgrade 21: Full-Stack PR Preview Branches (Edge Preview + Isolated Postgres DB Branch)
	previewBranchSvc := deps.PreviewBranchService
	if previewBranchSvc == nil {
		previewBranchSvc = &previewbranches.Service{
			Store: st,
			Adapter: &previewbranches.Adapter{
				NeonMode:       cfg.DatabaseProvisionerMode,
				NeonAPIKey:     cfg.NeonAPIKey,
				NeonAPIBaseURL: cfg.NeonAPIBaseURL,
			},
			Cipher:           ring,
			Obs:              obs,
			WorkersSubdomain: cfg.CloudflareWorkersSubdomain,
		}
	}

	// Upgrade 15: Real Git-to-Build Pipeline & Live Build Logs (SSE)
	buildRunner := deps.BuildRunner
	if buildRunner == nil {
		buildRunner = &builds.Runner{
			PreviewBranches:           previewBranchSvc,
			Store:                     st,
			Broker:                    builds.NewBuildLogBroker(),
			Obs:                       obs,
			Adapter:                   deployAdapter,
			WorkersSubdomain:          cfg.CloudflareWorkersSubdomain,
			APIPublicURL:              cfg.APIPublicURL,
			GitHubToken:               cfg.GitHubToken,
			GitHubAPIBaseURL:          cfg.GitHubAPIBaseURL,
			AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
			AllowLocalRepoFixtures:    cfg.AllowLocalRepoFixtures,
		}
	}
	buildH := &builds.Handler{Store: st, Runner: buildRunner, Quotas: quotaGuard}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/build-config", guard.RequireProjectRole(domain.RoleViewer, buildH.GetConfig))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/build-config", guard.RequireProjectRole(domain.RoleDeveloper, buildH.UpdateConfig))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/builds", guard.RequireProjectRole(domain.RoleViewer, buildH.ListBuilds))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/builds", guard.RequireProjectRole(domain.RoleDeveloper, buildH.TriggerBuild))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/builds/{buildId}", guard.RequireProjectRole(domain.RoleViewer, buildH.GetBuild))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/builds/{buildId}/logs/stream", guard.RequireProjectRole(domain.RoleViewer, buildH.StreamBuildLogs))

	gitH := &gitint.Handler{
		Store:            st,
		Obs:              obs,
		Webhooks:         dispatcher,
		Metering:         meterRec,
		Cipher:           ring,
		Quotas:           quotaGuard,
		Jobs:             deps.Jobs,
		Builds:           buildRunner,
		PreviewBranches:  previewBranchSvc,
		APIPublicURL:     cfg.APIPublicURL,
		WorkersSubdomain: cfg.CloudflareWorkersSubdomain,
		DeployMode:       cfg.DeployMode,
	}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/git", guard.RequireProjectRole(domain.RoleViewer, gitH.Get))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/git", guard.RequireProjectRole(domain.RoleDeveloper, gitH.Upsert))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/git", guard.RequireProjectRole(domain.RoleDeveloper, gitH.Delete))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/git/rotate-secret", guard.RequireProjectRole(domain.RoleDeveloper, gitH.RotateSecret))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/git/deliveries", guard.RequireProjectRole(domain.RoleViewer, gitH.ListDeliveries))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/git/test-webhook", guard.RequireProjectRole(domain.RoleDeveloper, gitH.TestWebhook))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/previews", guard.RequireProjectRole(domain.RoleViewer, gitH.ListPreviews))
	mux.HandleFunc("POST /api/v1/webhooks/github/{projectId}", gitH.GitHubWebhook)
	mux.HandleFunc("POST /api/v1/webhooks/git/{projectId}", gitH.Webhook)

	// Billing & pricing foundation (Batch 8)
	billH := &billing.Handler{Store: st}
	mux.HandleFunc("GET /api/v1/billing/plans", guard.RequireAuth(billH.ListPlans))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/billing/subscription", guard.RequireOrgRole(domain.RoleViewer, billH.GetSubscription))
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/billing/subscription", guard.RequireOrgRole(domain.RoleAdmin, billH.UpdateSubscription))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/billing/invoices", guard.RequireOrgRole(domain.RoleViewer, billH.ListInvoices))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/billing/invoices/generate", guard.RequireOrgRole(domain.RoleAdmin, billH.GenerateInvoice))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/billing/invoices/{invoiceId}/mark-paid", guard.RequireOrgRole(domain.RoleAdmin, billH.MarkInvoicePaid))

	// Phase 2 Batch 3: Payment processor integration stub (Stripe-style checkout & HMAC webhook)
	payH := &payments.Handler{
		Store:         st,
		Mode:          cfg.PaymentMode,
		WebhookSecret: cfg.PaymentWebhookSecret,
		Events:        dispatcher,
		Obs:           obs,
	}
	if cfg.PaymentWebhookSecret == payments.DefaultWebhookSecretPlaceholder && logger != nil {
		logger.Warn("using default ECO_PAYMENT_WEBHOOK_SECRET dev placeholder; set ECO_PAYMENT_WEBHOOK_SECRET in production", "payment_mode", cfg.PaymentMode)
	}
	// Milestone 3: plan checkout (body has "provider") is handled by real billing; legacy invoice checkout unchanged.
	realBill := billing.NewLiveHandler(billH, billing.LiveConfig{
		Mode: cfg.BillingProviderMode, StripeSecretKey: cfg.StripeSecretKey, StripeWebhookSecret: cfg.StripeWebhookSecret,
		StripePricePro: cfg.StripePricePro, StripePriceTeam: cfg.StripePriceTeam, StripeAPIBaseURL: cfg.StripeAPIBaseURL,
		FlutterwaveSecretKey: cfg.FlutterwaveSecretKey, FlutterwaveWebhookHash: cfg.FlutterwaveWebhookHash,
		FlutterwaveAPIBaseURL: cfg.FlutterwaveAPIBaseURL, ConsolePublicURL: cfg.ConsolePublicURL,
	}, logger)
	realBill.Legacy = payH.CreateCheckout
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/billing/checkout", guard.RequireOrgRole(domain.RoleAdmin, realBill.CheckoutDispatch))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/billing/providers", guard.RequireOrgRole(domain.RoleViewer, realBill.Providers))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/billing/portal", guard.RequireOrgRole(domain.RoleAdmin, realBill.Portal))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/billing/payments", guard.RequireOrgRole(domain.RoleViewer, realBill.ListPayments))
	mux.HandleFunc("POST /api/v1/billing/webhooks/stripe", realBill.StripeWebhook)
	mux.HandleFunc("POST /api/v1/billing/webhooks/flutterwave", realBill.FlutterwaveWebhook)
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/billing/checkout/{sessionId}", guard.RequireOrgRole(domain.RoleViewer, payH.GetCheckout))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/billing/checkout/{sessionId}/complete-stub", guard.RequireOrgRole(domain.RoleAdmin, payH.CompleteStub))
	mux.HandleFunc("POST /api/v1/webhooks/payments", payH.Webhook)

	// Multi-region & data residency policy (Batch 8)
	regH := &regions.Handler{Store: st}
	mux.HandleFunc("GET /api/v1/regions", guard.RequireAuth(regH.ListRegions))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/region-policy", guard.RequireProjectRole(domain.RoleViewer, regH.GetProjectPolicy))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/region-policy", guard.RequireProjectRole(domain.RoleAdmin, regH.UpdateProjectPolicy))
	// Phase 2 Batch 2: Regional workload placement engine
	mux.HandleFunc("POST /api/v1/projects/{projectId}/placement/recommend", guard.RequireProjectRole(domain.RoleViewer, regH.RecommendPlacement))

	// Cloudflare verification & diagnostics (Phase 2 Batch 1)
	mux.HandleFunc("GET /api/v1/system/cloudflare/status", guard.RequireAnyOrgRole(domain.RoleViewer, cfH.Status))
	mux.HandleFunc("POST /api/v1/system/cloudflare/verify", guard.RequireAnyOrgRole(domain.RoleAdmin, cfH.Verify))

	// Audit logs (Batch 5)
	auditH := &audit.Handler{Store: st}
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/audit-logs", guard.RequireOrgRole(domain.RoleViewer, auditH.OrgLogs))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/audit-logs", guard.RequireProjectRole(domain.RoleViewer, auditH.ProjectLogs))

	// Milestone 4 + Upgrade 3: custom domains, branded URLs & Worker routing
	domH := deps.CustomDomains
	if domH == nil {
		domH = domains.NewHandler(st, domains.Options{
			Mode: cfg.CustomDomainMode, DeployMode: cfg.DeployMode, AppDomain: cfg.PopDeployAppDomain,
			WorkersSubdomain: cfg.CloudflareWorkersSubdomain, AccountID: cfg.CFAccountID,
			ZoneID: cfg.CloudflareZoneID, APIToken: cfg.CFAPIToken,
		}, logger)
	}
	if domH.Quotas == nil {
		domH.Quotas = quotaGuard
	}
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/quotas", guard.RequireOrgRole(domain.RoleViewer, quotaGuard.GetQuotas))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/domains", guard.RequireProjectRole(domain.RoleViewer, domH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/domains", guard.RequireProjectRole(domain.RoleDeveloper, domH.Create))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/domains/{domainId}/verify", guard.RequireProjectRole(domain.RoleDeveloper, domH.Verify))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/domains/{domainId}/bind-worker", guard.RequireProjectRole(domain.RoleDeveloper, domH.BindWorker))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/domains/{domainId}", guard.RequireProjectRole(domain.RoleDeveloper, domH.Delete))

	// Upgrade 3: live Worker metrics, runtime logs & edge probes
	workersH := deps.Workers
	if workersH == nil {
		workersH = workers.NewHandler(st, workers.Options{
			DeployMode:                cfg.DeployMode,
			AccountID:                 cfg.CFAccountID,
			APIToken:                  cfg.CFAPIToken,
			WorkersSubdomain:          cfg.CloudflareWorkersSubdomain,
			AppDomain:                 cfg.PopDeployAppDomain,
			AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
		}, logger)
	}
	workersH.Obs = obs
	mux.HandleFunc("GET /api/v1/projects/{projectId}/workers/metrics", guard.RequireProjectRole(domain.RoleViewer, workersH.GetMetrics))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/workers/logs", guard.RequireProjectRole(domain.RoleViewer, workersH.ListLogs))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/workers/logs/probe", guard.RequireProjectRole(domain.RoleDeveloper, workersH.ProbeWorker))

	// Upgrade 4: production hardening — security posture, alerting policy & alerts
	secH := security.NewHandler(st, cfg, mailer, logger)
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/security/overview", guard.RequireOrgRole(domain.RoleViewer, secH.Overview))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/security/policy", guard.RequireOrgRole(domain.RoleViewer, secH.GetPolicy))
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/security/policy", guard.RequireOrgRole(domain.RoleAdmin, secH.UpdatePolicy))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/security/alerts", guard.RequireOrgRole(domain.RoleViewer, secH.ListAlerts))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/security/alerts/{alertId}/ack", guard.RequireOrgRole(domain.RoleAdmin, secH.AcknowledgeAlert))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/security/alerts/test", guard.RequireOrgRole(domain.RoleAdmin, secH.SendTestAlert))

	// Upgrade 7: Deeply Wired "Migrate from Vercel & Supabase" Engine
	migH := &migrations.Handler{
		Store:                     st,
		Cipher:                    ring,
		R2:                        r2,
		Logger:                    logger,
		WorkersSubdomain:          cfg.CloudflareWorkersSubdomain,
		R2AccountID:               cfg.R2AccountID,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
	}
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/migrations/state", guard.RequireProjectRole(domain.RoleViewer, migH.GetState))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/env-import", guard.RequireProjectRole(domain.RoleDeveloper, migH.ImportEnv))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/verify-postgres", guard.RequireProjectRole(domain.RoleDeveloper, migH.VerifyPostgres))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/verify-storage", guard.RequireProjectRole(domain.RoleDeveloper, migH.VerifyStorage))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/verify-cutover", guard.RequireProjectRole(domain.RoleDeveloper, migH.VerifyCutover))

	// Upgrade 13: One-Click Starter Templates
	tplH := &templates.Handler{
		Store: st, Cipher: ring, Quotas: quotaGuard, Databases: dbH, Storage: storH,
		Adapter: deployAdapter, WorkersSubdomain: cfg.CloudflareWorkersSubdomain, Obs: obs, Events: dispatcher,
	}
	mux.HandleFunc("GET /api/v1/templates", tplH.List)
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/templates/deploy", guard.RequireOrgRole(domain.RoleDeveloper, tplH.Deploy))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/templates/launches", guard.RequireOrgRole(domain.RoleViewer, tplH.ListLaunches))

	// Upgrade 19: Scheduled Cron Workers & Database Event Webhooks
	autoSvc := deps.AutomationService
	if autoSvc == nil {
		autoSvc = &automation.Service{
			Store:                     st,
			Obs:                       obs,
			Logger:                    logger,
			AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
		}
	}

	// Upgrade 17: Project End-User Auth (BaaS), Auto-REST API, Visual RLS & Realtime Stream
	baasBroker := deps.BaaSBroker
	if baasBroker == nil {
		baasBroker = baas.NewRealtimeBroker()
	}
	baasH := &baas.Handler{
		Store:                     st,
		Broker:                    baasBroker,
		JWTSecret:                 cfg.JWTSecret,
		Cipher:                    ring,
		FallbackDatabaseURL:       cfg.TenantDatabaseURL,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
		Obs:                       obs,
		OnDBEvent:                 autoSvc.DispatchDBEvent,
		LoginLockout:              newSharedLoginLockout(cfg.RedisURL),
	}
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys", guard.RequireProjectRole(domain.RoleViewer, baasH.ListKeys))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys", guard.RequireProjectRole(domain.RoleDeveloper, baasH.CreateKey))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}/rotate", guard.RequireProjectRole(domain.RoleDeveloper, baasH.RotateKey))
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}", guard.RequireProjectRole(domain.RoleDeveloper, baasH.RevokeKey))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/baas/users", guard.RequireProjectRole(domain.RoleViewer, baasH.ListEndUsers))
	mux.HandleFunc("PATCH /api/v1/orgs/{orgId}/projects/{projectId}/baas/users/{userId}/ban", guard.RequireProjectRole(domain.RoleDeveloper, baasH.ToggleBanEndUser))
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}/projects/{projectId}/baas/users/{userId}", guard.RequireProjectRole(domain.RoleDeveloper, baasH.DeleteEndUser))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/baas/rls", guard.RequireProjectRole(domain.RoleViewer, baasH.ListRLSPolicies))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/baas/rls", guard.RequireProjectRole(domain.RoleDeveloper, baasH.CreateRLSPolicy))
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}/projects/{projectId}/baas/rls/{policyId}", guard.RequireProjectRole(domain.RoleDeveloper, baasH.DeleteRLSPolicy))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/baas/realtime/events", guard.RequireProjectRole(domain.RoleViewer, baasH.ListRealtimeEvents))
	mux.HandleFunc("POST /api/v1/baas/{projectId}/auth/signup", baasH.EndUserSignUp)
	mux.HandleFunc("POST /api/v1/baas/{projectId}/auth/login", baasH.EndUserLogin)
	// Upgrade 38: Supabase-compatible token endpoint alias shares the same brute-force lockout.
	mux.HandleFunc("POST /api/v1/baas/{projectId}/auth/token", baasH.EndUserLogin)
	mux.HandleFunc("GET /api/v1/baas/{projectId}/auth/user", baasH.EndUserGetMe)
	mux.HandleFunc("POST /api/v1/baas/{projectId}/auth/logout", baasH.EndUserLogout)
	mux.HandleFunc("GET /api/v1/baas/{projectId}/rest/{table}", baasH.HandleREST)
	mux.HandleFunc("POST /api/v1/baas/{projectId}/rest/{table}", baasH.HandleREST)
	mux.HandleFunc("PATCH /api/v1/baas/{projectId}/rest/{table}", baasH.HandleREST)
	mux.HandleFunc("DELETE /api/v1/baas/{projectId}/rest/{table}", baasH.HandleREST)
	mux.HandleFunc("GET /api/v1/baas/{projectId}/realtime/stream", baasH.RealtimeStream)
	mux.HandleFunc("GET /api/v1/baas/{projectId}/realtime", baasH.RealtimeStream)

	// Upgrade 18: Full Multi-File Static / SPA / SSR Edge Asset CDN, Atomic Rollbacks & Routing Rules
	sitesH := &sites.Handler{
		Store:            st,
		Adapter:          deployAdapter,
		WorkersSubdomain: cfg.CloudflareWorkersSubdomain,
		APIPublicURL:     cfg.APIPublicURL,
		Obs:              obs,
	}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/sites/manifests", guard.RequireProjectRole(domain.RoleViewer, sitesH.ListManifests))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/sites/manifests/{manifestId}/promote", guard.RequireProjectRole(domain.RoleDeveloper, sitesH.PromoteManifest))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/sites/rules", guard.RequireProjectRole(domain.RoleViewer, sitesH.ListRules))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/sites/rules", guard.RequireProjectRole(domain.RoleDeveloper, sitesH.CreateRule))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/sites/rules/{ruleId}", guard.RequireProjectRole(domain.RoleDeveloper, sitesH.DeleteRule))

	// Upgrade 19: Scheduled Cron Workers & Database Event Webhooks
	autoH := &automation.Handler{Store: st, Service: autoSvc}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/crons", guard.RequireProjectRole(domain.RoleViewer, autoH.ListCrons))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/crons", guard.RequireProjectRole(domain.RoleDeveloper, autoH.CreateCron))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/crons/{cronId}", guard.RequireProjectRole(domain.RoleDeveloper, autoH.UpdateCron))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/crons/{cronId}", guard.RequireProjectRole(domain.RoleDeveloper, autoH.DeleteCron))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/crons/{cronId}/run", guard.RequireProjectRole(domain.RoleDeveloper, autoH.RunCronNow))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/crons/{cronId}/runs", guard.RequireProjectRole(domain.RoleViewer, autoH.ListCronRuns))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/db-webhooks", guard.RequireProjectRole(domain.RoleViewer, autoH.ListDBWebhooks))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/db-webhooks", guard.RequireProjectRole(domain.RoleDeveloper, autoH.CreateDBWebhook))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/db-webhooks/{webhookId}", guard.RequireProjectRole(domain.RoleDeveloper, autoH.DeleteDBWebhook))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/db-webhooks/{webhookId}/test", guard.RequireProjectRole(domain.RoleDeveloper, autoH.TestDBWebhook))

	// Upgrade 20: Privacy-First Edge Web Analytics, Core Web Vitals & Speed Insights
	analyticsH := &analytics.Handler{
		Store:        st,
		APIPublicURL: cfg.APIPublicURL,
		Salt:         cfg.JWTSecret,
	}
	mux.HandleFunc("OPTIONS /api/v1/projects/{projectId}/analytics/collect", analyticsH.CollectPreflight)
	mux.HandleFunc("POST /api/v1/projects/{projectId}/analytics/collect", analyticsH.Collect)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/analytics/beacon.js", analyticsH.BeaconJS)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/analytics/summary", guard.RequireProjectRole(domain.RoleViewer, analyticsH.GetSummary))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/analytics/settings", guard.RequireProjectRole(domain.RoleViewer, analyticsH.GetSettings))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/analytics/settings", guard.RequireProjectRole(domain.RoleDeveloper, analyticsH.UpdateSettings))

	// Upgrade 21: Full-Stack PR Preview Branches (Isolated Postgres DB Branch + Schema Diff + Auto-Teardown)
	previewBranchH := &previewbranches.Handler{Store: st, Service: previewBranchSvc}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/preview-branches", guard.RequireProjectRole(domain.RoleViewer, previewBranchH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/preview-branches", guard.RequireProjectRole(domain.RoleDeveloper, previewBranchH.Create))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/preview-branches/{branchId}/diff", guard.RequireProjectRole(domain.RoleViewer, previewBranchH.Diff))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/preview-branches/{branchId}/reseed", guard.RequireProjectRole(domain.RoleDeveloper, previewBranchH.Reseed))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/preview-branches/{branchId}", guard.RequireProjectRole(domain.RoleDeveloper, previewBranchH.Destroy))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/preview-branches/{branchId}/events", guard.RequireProjectRole(domain.RoleViewer, previewBranchH.Events))

	// Upgrade 22: AI Edge Gateway, Semantic Cache & pgvector Studio
	aiH := &aigateway.Handler{
		Store:        st,
		Cache:        aigateway.NewSemanticCache(cfg.RedisURL),
		Cipher:       ring,
		Tokens:       signer,
		APIPublicURL: cfg.APIPublicURL,
	}
	mux.HandleFunc("OPTIONS /api/v1/ai/{projectId}/v1/chat/completions", aiH.ChatCompletionsPreflight)
	mux.HandleFunc("POST /api/v1/ai/{projectId}/v1/chat/completions", aiH.ChatCompletions)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/ai/config", guard.RequireProjectRole(domain.RoleViewer, aiH.GetConfig))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/ai/config", guard.RequireProjectRole(domain.RoleDeveloper, aiH.UpdateConfig))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/ai/stats", guard.RequireProjectRole(domain.RoleViewer, aiH.GetStats))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/ai/vectors/collections", guard.RequireProjectRole(domain.RoleViewer, aiH.ListCollections))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/ai/vectors/collections", guard.RequireProjectRole(domain.RoleDeveloper, aiH.CreateCollection))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/ai/vectors/collections/{collectionId}", guard.RequireProjectRole(domain.RoleDeveloper, aiH.DeleteCollection))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/ai/vectors/collections/{collectionId}/upsert", guard.RequireProjectRole(domain.RoleDeveloper, aiH.UpsertDocument))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/ai/vectors/collections/{collectionId}/search", guard.RequireProjectRole(domain.RoleViewer, aiH.SearchDocuments))

	// Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches
	flagsH := &flags.Handler{
		Store: st,
		Obs:   obs,
		Salt:  cfg.JWTSecret,
	}
	mux.HandleFunc("OPTIONS /api/v1/flags/{projectId}/evaluate", flagsH.PublicPreflight)
	mux.HandleFunc("POST /api/v1/flags/{projectId}/evaluate", flagsH.Evaluate)
	mux.HandleFunc("OPTIONS /api/v1/flags/{projectId}/manifest.json", flagsH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/flags/{projectId}/manifest.json", flagsH.ManifestJSON)
	mux.HandleFunc("OPTIONS /api/v1/flags/{projectId}/convert", flagsH.PublicPreflight)
	mux.HandleFunc("POST /api/v1/flags/{projectId}/convert", flagsH.Convert)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/flags", guard.RequireProjectRole(domain.RoleViewer, flagsH.List))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/flags", guard.RequireProjectRole(domain.RoleDeveloper, flagsH.Create))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/flags/{flagId}", guard.RequireProjectRole(domain.RoleDeveloper, flagsH.Update))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/flags/{flagId}", guard.RequireProjectRole(domain.RoleDeveloper, flagsH.Delete))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/flags/{flagId}/kill-switch", guard.RequireProjectRole(domain.RoleDeveloper, flagsH.ToggleKillSwitch))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/flags/{flagId}/results", guard.RequireProjectRole(domain.RoleViewer, flagsH.GetResults))

	// Upgrade 24: Durable Background Queues (with Dead-Letter Replay) & Transactional Email Studio
	queueSvc := &messaging.QueueService{
		Store:                     st,
		Obs:                       obs,
		Logger:                    logger,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
	}
	emailSvc := &messaging.EmailService{
		Store:        st,
		ResendAPIKey: cfg.ResendAPIKey,
		EmailFrom:    cfg.EmailFrom,
		Logger:       logger,
	}
	msgH := &messaging.Handler{
		Store:                     st,
		Queues:                    queueSvc,
		Emails:                    emailSvc,
		Tokens:                    signer,
		AllowPrivateNetworkProbes: cfg.AllowPrivateNetworkProbes,
	}
	mux.HandleFunc("OPTIONS /api/v1/messaging/{projectId}/queues/{queueName}/enqueue", msgH.PublicPreflight)
	mux.HandleFunc("POST /api/v1/messaging/{projectId}/queues/{queueName}/enqueue", msgH.SDKEnqueueByName)
	mux.HandleFunc("OPTIONS /api/v1/messaging/{projectId}/emails/send", msgH.PublicPreflight)
	mux.HandleFunc("POST /api/v1/messaging/{projectId}/emails/send", msgH.SDKSendEmail)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/queues", guard.RequireProjectRole(domain.RoleViewer, msgH.ListQueues))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/queues", guard.RequireProjectRole(domain.RoleDeveloper, msgH.CreateQueue))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/queues/{queueId}", guard.RequireProjectRole(domain.RoleDeveloper, msgH.UpdateQueue))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/queues/{queueId}", guard.RequireProjectRole(domain.RoleDeveloper, msgH.DeleteQueue))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/queues/{queueId}/messages", guard.RequireProjectRole(domain.RoleViewer, msgH.ListMessages))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/queues/{queueId}/messages", guard.RequireProjectRole(domain.RoleDeveloper, msgH.EnqueueMessage))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/queues/{queueId}/dispatch", guard.RequireProjectRole(domain.RoleDeveloper, msgH.DispatchNow))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/queues/{queueId}/messages/{messageId}/replay", guard.RequireProjectRole(domain.RoleDeveloper, msgH.ReplayMessage))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/email-templates", guard.RequireProjectRole(domain.RoleViewer, msgH.ListEmailTemplates))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/email-templates", guard.RequireProjectRole(domain.RoleDeveloper, msgH.CreateEmailTemplate))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/email-templates/{templateId}", guard.RequireProjectRole(domain.RoleDeveloper, msgH.UpdateEmailTemplate))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/email-templates/{templateId}", guard.RequireProjectRole(domain.RoleDeveloper, msgH.DeleteEmailTemplate))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/emails/send", guard.RequireProjectRole(domain.RoleDeveloper, msgH.SendEmail))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/emails/deliveries", guard.RequireProjectRole(domain.RoleViewer, msgH.ListEmailDeliveries))

	// Upgrade 25: On-the-Fly Edge Image Optimization & Signed R2 Storage SDK
	mediaH := &mediaopt.Handler{
		Store: st,
		Signed: &mediaopt.SignedService{
			Store:  st,
			Secret: cfg.JWTSecret,
		},
		Blobs:        mediaopt.NewBlobStore(r2),
		Cache:        mediaopt.NewTransformCache(512),
		Tokens:       signer,
		APIPublicURL: cfg.APIPublicURL,
	}
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/media/image-settings", guard.RequireProjectRole(domain.RoleViewer, mediaH.ConsoleGetImageSettings))
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/projects/{projectId}/media/image-settings", guard.RequireProjectRole(domain.RoleDeveloper, mediaH.ConsoleUpdateImageSettings))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/media/image-transforms/summary", guard.RequireProjectRole(domain.RoleViewer, mediaH.ConsoleGetTransformSummary))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/media/image-transforms/events", guard.RequireProjectRole(domain.RoleViewer, mediaH.ConsoleListTransformEvents))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/media/signed-urls", guard.RequireProjectRole(domain.RoleDeveloper, mediaH.ConsoleCreateSignedURL))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/media/signed-tokens", guard.RequireProjectRole(domain.RoleViewer, mediaH.ConsoleListSignedTokens))
	mux.HandleFunc("OPTIONS /api/v1/storage/{projectId}/signed-urls", mediaH.PublicPreflight)
	mux.HandleFunc("POST /api/v1/storage/{projectId}/signed-urls", mediaH.SDKCreateSignedURL)
	mux.HandleFunc("OPTIONS /api/v1/storage/{projectId}/signed-upload/{token}", mediaH.PublicPreflight)
	mux.HandleFunc("PUT /api/v1/storage/{projectId}/signed-upload/{token}", mediaH.SignedUpload)
	mux.HandleFunc("OPTIONS /api/v1/storage/{projectId}/signed-download/{token}", mediaH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/storage/{projectId}/signed-download/{token}", mediaH.SignedDownload)
	mux.HandleFunc("OPTIONS /api/v1/img/{projectId}/{bucket}/{key...}", mediaH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/img/{projectId}/{bucket}/{key...}", mediaH.ServeOptimizedImage)

	// Upgrade 26: Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield
	wafH := &waf.Handler{
		Store:  st,
		Engine: waf.NewEngine(waf.NewSlidingWindowLimiter(nil)),
	}
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/waf/policy", guard.RequireProjectRole(domain.RoleViewer, wafH.ConsoleGetPolicy))
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/projects/{projectId}/waf/policy", guard.RequireProjectRole(domain.RoleDeveloper, wafH.ConsoleUpdatePolicy))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules", guard.RequireProjectRole(domain.RoleViewer, wafH.ConsoleListRules))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules", guard.RequireProjectRole(domain.RoleDeveloper, wafH.ConsoleCreateRule))
	mux.HandleFunc("PATCH /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules/{ruleId}", guard.RequireProjectRole(domain.RoleDeveloper, wafH.ConsoleUpdateRule))
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules/{ruleId}", guard.RequireProjectRole(domain.RoleDeveloper, wafH.ConsoleDeleteRule))
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/waf/simulate", guard.RequireProjectRole(domain.RoleDeveloper, wafH.ConsoleSimulate))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/waf/events", guard.RequireProjectRole(domain.RoleViewer, wafH.ConsoleListEvents))
	mux.HandleFunc("GET /api/v1/orgs/{orgId}/projects/{projectId}/waf/summary", guard.RequireProjectRole(domain.RoleViewer, wafH.ConsoleGetSummary))
	mux.HandleFunc("OPTIONS /api/v1/waf/{projectId}/evaluate", wafH.PublicPreflight)
	mux.HandleFunc("POST /api/v1/waf/{projectId}/evaluate", wafH.PublicEvaluate)
	mux.HandleFunc("OPTIONS /api/v1/waf/{projectId}/manifest.json", wafH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/waf/{projectId}/manifest.json", wafH.PublicManifestJSON)

	// Upgrade 29: Immutable Full-Stack Release Manifests & Idempotent Provisioning Operations
	releasesH := &releases.Handler{
		Store:   st,
		Service: &releases.Service{Store: st},
	}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/releases", guard.RequireProjectRole(domain.RoleViewer, releasesH.ListReleases))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/releases", guard.RequireProjectRole(domain.RoleDeveloper, releasesH.CreateRelease))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/releases/{releaseId}/preflight", guard.RequireProjectRole(domain.RoleDeveloper, releasesH.RunPreflight))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/releases/{releaseId}/promote", guard.RequireProjectRole(domain.RoleDeveloper, releasesH.PromoteRelease))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/releases/{releaseId}/rollback", guard.RequireProjectRole(domain.RoleDeveloper, releasesH.RollbackRelease))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/operations", guard.RequireProjectRole(domain.RoleViewer, releasesH.ListOperations))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/operations", guard.RequireProjectRole(domain.RoleDeveloper, releasesH.CreateOrResumeOperation))

	// Upgrade 30: 6-Step Migration Safety System, Budget Guardrails, OpenAPI 3.1 Spec & Compatibility Matrix
	migSafetyH := &migrationsafety.Handler{
		Store:   st,
		Service: &migrationsafety.Service{Store: st, TargetDatabaseURL: cfg.TenantDatabaseURL},
	}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/migrations", guard.RequireProjectRole(domain.RoleViewer, migSafetyH.ListRuns))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/migrations", guard.RequireProjectRole(domain.RoleDeveloper, migSafetyH.StartRun))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/migrations/{runId}/plan", guard.RequireProjectRole(domain.RoleDeveloper, migSafetyH.PlanRun))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/migrations/{runId}/rehearse", guard.RequireProjectRole(domain.RoleDeveloper, migSafetyH.RehearseRun))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/migrations/{runId}/approve-cutover", guard.RequireProjectRole(domain.RoleAdmin, migSafetyH.ApproveCutover))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/migrations/{runId}/cutover", guard.RequireProjectRole(domain.RoleAdmin, migSafetyH.Cutover))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/migrations/{runId}/rollback", guard.RequireProjectRole(domain.RoleDeveloper, migSafetyH.Rollback))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/migrations/{runId}/export", guard.RequireProjectRole(domain.RoleViewer, migSafetyH.ExportBundle))

	budgetsH := &budgets.Handler{
		Store:   st,
		Service: &budgets.Service{Store: st},
	}
	mux.HandleFunc("GET /api/v1/projects/{projectId}/budget", guard.RequireProjectRole(domain.RoleViewer, budgetsH.GetBudget))
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/budget", guard.RequireProjectRole(domain.RoleAdmin, budgetsH.UpsertBudget))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/budget/record-spend", guard.RequireProjectRole(domain.RoleDeveloper, budgetsH.RecordSpend))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/budget/reset", guard.RequireProjectRole(domain.RoleAdmin, budgetsH.ResetBudget))

	openapiH := &openapi.Handler{ServerURL: cfg.APIPublicURL}
	mux.HandleFunc("OPTIONS /api/v1/openapi.json", openapiH.Preflight)
	mux.HandleFunc("GET /api/v1/openapi.json", openapiH.OpenAPIJSON)
	mux.HandleFunc("OPTIONS /api/v1/platform/compatibility", openapiH.Preflight)
	mux.HandleFunc("GET /api/v1/platform/compatibility", openapiH.CompatibilityMatrix)

	// Upgrade 31: Synthetic PopApp Social App Pilot & Reliability Evidence Packs
	evidenceH := &evidence.Handler{
		Store: st,
		Service: &evidence.Service{
			Store:    st,
			Releases: releasesH.Service,
			Budgets:  budgetsH.Service,
		},
	}
	mux.HandleFunc("OPTIONS /api/v1/platform/evidence", evidenceH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/platform/evidence", evidenceH.GetPlatformEvidence)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/evidence", guard.RequireProjectRole(domain.RoleViewer, evidenceH.ListProjectEvidence))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/evidence/run-pilot", guard.RequireProjectRole(domain.RoleDeveloper, evidenceH.RunProjectPilot))

	// Upgrade 32, 33 & 35: Public Platform Status, Durable Telemetry, Probes, Incidents & SLO Burn Rate
	statusH := deps.StatusHandler
	if statusH == nil {
		statusH = &platformstatus.Handler{Store: st, Metrics: obs.Metrics, Hub: obs, Region: "eu-west"}
	}
	mux.HandleFunc("OPTIONS /api/v1/platform/status", statusH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/platform/status", statusH.GetPlatformStatus)
	mux.HandleFunc("OPTIONS /api/v1/platform/probes", statusH.PublicPreflight)
	mux.HandleFunc("GET /api/v1/platform/probes", statusH.GetPlatformProbes)
	mux.HandleFunc("POST /api/v1/platform/probes/run", guard.RequireAnyOrgRole(domain.RoleDeveloper, statusH.RunPlatformProbes))
	mux.HandleFunc("POST /api/v1/platform/incidents", guard.RequireAnyOrgRole(domain.RoleAdmin, statusH.CreateIncident))
	mux.HandleFunc("PATCH /api/v1/platform/incidents/{incidentId}", guard.RequireAnyOrgRole(domain.RoleAdmin, statusH.UpdateIncident))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteError(w, r, http.StatusNotFound, "route_not_found", "no route matches "+r.Method+" "+r.URL.Path, nil)
	})

	var h http.Handler = mux
	h = meterRec.Middleware(st)(h)
	h = middleware.NewRouteRateLimiter(middleware.RouteLimits{
		Enabled:       cfg.RateLimitEffective(),
		AuthPerMin:    cfg.EffectiveRateLimitAuth(),
		APIPerMin:     cfg.EffectiveRateLimitAPI(),
		WebhookPerMin: cfg.EffectiveRateLimitWebhook(),
		Window:        cfg.APIRateWindow,
		RedisURL:      cfg.RedisURL,
	}).Middleware(h)
	h = middleware.MaxBodySize(middleware.DefaultMaxBodyBytes, middleware.UploadMaxBodyBytes)(h)
	h = obs.Middleware(h)
	h = middleware.Logger(logger)(h)
	h = middleware.Recover(logger)(h)
	h = middleware.SecurityHeaders(h)
	h = middleware.CORS(cfg.CORSAllowedOrigins)(h)
	h = middleware.RequestID(h)
	// Upgrade 39: register the public platform SWR caches for async startup warm-up.
	registerCacheWarmup(newCacheWarmup(statusH, evidenceH))
	return h
}
