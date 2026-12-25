package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
)

type MemoryStore struct {
	mu          sync.RWMutex
	users       map[string]domain.User
	orgs        map[string]domain.Organization
	members     map[string]map[string]memberEntry // orgID -> userID -> entry
	projects    map[string]domain.Project
	deployments map[string]domain.Deployment
	buckets     map[string]domain.R2Bucket
	objects     map[string]map[string]domain.R2Object // bucketID -> objectKey -> obj
	databases   map[string]domain.DatabaseInstance
	releases    map[string]domain.UpgradeRelease
	upgradeRuns map[string]domain.UpgradeRun
	auditLogs   []domain.AuditLog

	// Batch 3
	jobs        map[string]domain.Job
	r2Configs   map[string]domain.R2BucketConfig
	usageEvents []domain.UsageEvent

	// Batch 4
	webhooks          map[string]domain.Webhook
	webhookDeliveries []domain.WebhookDelivery

	// Batch 5
	envVars map[string]domain.EnvVar

	// Batch 7
	apiTokens      map[string]domain.APIToken
	dbBackups      map[string]domain.DatabaseBackup
	gitConnections map[string]domain.GitConnection           // projectID -> connection
	gitDeliveries  map[string][]domain.GitHubWebhookDelivery // projectID -> deliveries

	// Batch 8
	billingPlans  map[string]domain.BillingPlan
	subscriptions map[string]domain.OrgSubscription // orgID -> subscription
	// Milestone 3: real billing
	billingStates        map[string]domain.BillingProviderState
	billingPayments      map[string]domain.BillingPayment
	billingWebhookEvents map[string]time.Time
	invoices             map[string]domain.Invoice
	regions              map[string]domain.Region

	// Phase 2 Batch 1
	bundles map[string]domain.DeploymentBundle

	// Phase 2 Batch 3
	paymentCustomers map[string]domain.PaymentCustomer // orgID -> customer
	checkoutSessions map[string]domain.CheckoutSession // sessionID -> session
	userMFA          map[string]domain.UserMFA         // userID -> mfa
	orgSSOConfigs    map[string]domain.OrgSSOConfig    // orgID -> sso config

	// Phase 2 Batch 4
	obsLogs    []domain.ObservabilityLog
	obsRollups map[string]domain.ObservabilityMetricRollup // bucketKey -> rollup

	// Production Batch 1 (v1.0.0-rc1)
	paymentWebhookEvents map[string]domain.PaymentWebhookEvent

	// Production Batch 2 (v1.0.0)
	obsRetentionPolicies map[string]domain.ObservabilityRetentionPolicy

	// Milestone 1: real auth tokens (token ID -> token)
	authTokens      map[string]domain.AuthToken
	oauthIdentities map[string]domain.OAuthIdentity

	// Milestone 4: custom domains (domain ID -> domain)
	customDomains map[string]domain.CustomDomain

	// Upgrade 3: worker runtime logs
	workerLogs []domain.WorkerRuntimeLog

	// Upgrade 4: security alerts & policies
	securityAlerts   map[string][]domain.SecurityAlert   // orgID -> alerts
	securityPolicies map[string]domain.OrgSecurityPolicy // orgID -> policy

	// Upgrade 7: migration wizard runs (runID -> run)
	migrationRuns map[string]domain.MigrationRun

	// Upgrade 12: SQL Studio
	sqlSavedQueries map[string]domain.SQLSavedQuery
	sqlQueryHistory []domain.SQLQueryHistoryEntry

	// Upgrade 13: One-Click Starter Template launches
	templateLaunches []domain.TemplateLaunch

	// Upgrade 14: Uptime monitors & incidents
	uptimeMonitors  map[string]domain.UptimeMonitor
	uptimeIncidents map[string]domain.UptimeIncident

	// Upgrade 15: Git-to-Build pipeline
	buildConfigs map[string]domain.ProjectBuildConfig
	buildRuns    map[string]domain.BuildRun
	buildLogs    map[string][]domain.BuildRunLog
	buildLogSeq  int64

	// Upgrade 17: Project End-User Auth (BaaS), Visual RLS & Realtime
	projectAPIKeys        map[string]domain.ProjectAPIKey
	projectEndUsers       map[string]domain.ProjectEndUser
	projectRLSPolicies    map[string]domain.ProjectRLSPolicy
	projectRealtimeEvents map[string][]domain.ProjectRealtimeEvent
	realtimeSeq           int64

	// Upgrade 18: Edge Asset CDN Manifests & Routing Rules
	siteManifests   map[string]domain.SiteAssetManifest
	siteRules       map[string]domain.SiteRoutingRule
	cronJobs        map[string]domain.CronJob
	cronJobRuns     map[string][]domain.CronJobRun
	dbEventWebhooks map[string]domain.DBEventWebhook

	// Upgrade 20: Edge Web Analytics & Core Web Vitals
	analyticsPageviews []domain.AnalyticsPageview
	analyticsVitals    []domain.AnalyticsVital
	analyticsSettings  map[string]domain.AnalyticsSettings

	// Upgrade 21: Full-Stack PR Preview Branches
	previewDBBranches   map[string]domain.PreviewDBBranch
	previewBranchEvents map[string][]domain.PreviewBranchEvent

	// Upgrade 22: AI Edge Gateway & pgvector Studio
	aiGatewayConfigs    map[string]domain.AIGatewayConfig
	aiGatewayRequests   map[string][]domain.AIGatewayRequest
	aiVectorCollections map[string]domain.AIVectorCollection
	aiVectorDocuments   map[string][]domain.AIVectorDocument

	// Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches
	featureFlags      map[string]domain.FeatureFlag
	featureFlagEvents []domain.FeatureFlagEvent

	// Upgrade 24: Durable Background Queues & Transactional Email Studio
	jobQueues       map[string]domain.JobQueue
	queueMessages   map[string]domain.QueueMessage
	emailTemplates  map[string]domain.EmailTemplate
	emailDeliveries []domain.EmailDelivery

	// Upgrade 25: Edge Image Optimization & Signed R2 Storage SDK
	imageOptSettings     map[string]domain.ImageOptSettings
	storageSignedTokens  map[string]domain.StorageSignedToken // tokenHash -> token
	imageTransformEvents []domain.ImageTransformEvent

	// Upgrade 26: Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield
	wafPolicies map[string]domain.WafPolicy
	wafRules    map[string]domain.WafRule
	wafEvents   []domain.WafEvent

	// Upgrade 29: Immutable Full-Stack Release Manifests, Idempotent Provisioning & Token Revocation
	releaseManifests     map[string]domain.ReleaseManifest
	idempotentOps        map[string]domain.IdempotentOperation
	projectRevokedTokens map[string]domain.ProjectRevokedToken

	// Upgrade 30: 6-Step Migration Safety System & Per-Project Budget Guardrails
	migrationSafetyRuns map[string]domain.MigrationSafetyRun
	projectBudgets      map[string]domain.ProjectBudget
	projectBudgetEvents []domain.ProjectBudgetEvent

	// Upgrade 31: PopApp Full-Stack Pilot & Reliability Evidence Packs
	pilotEvidenceRuns []domain.PilotEvidenceRun

	// Upgrade 32: Public Platform Status & Incident Management
	platformIncidents map[string]domain.PlatformIncident

	// Upgrade 33: Durable Rolling-Window Telemetry & Synthetic Journey Probes
	telemetryBuckets       map[string]domain.TelemetryRouteBucket
	syntheticJourneyProbes []domain.SyntheticJourneyProbe
}

type memberEntry struct {
	Role     domain.OrgRole
	JoinedAt time.Time
}

func NewMemoryStore() *MemoryStore {
	s := &MemoryStore{
		users:                 make(map[string]domain.User),
		orgs:                  make(map[string]domain.Organization),
		members:               make(map[string]map[string]memberEntry),
		projects:              make(map[string]domain.Project),
		deployments:           make(map[string]domain.Deployment),
		buckets:               make(map[string]domain.R2Bucket),
		objects:               make(map[string]map[string]domain.R2Object),
		databases:             make(map[string]domain.DatabaseInstance),
		releases:              make(map[string]domain.UpgradeRelease),
		upgradeRuns:           make(map[string]domain.UpgradeRun),
		jobs:                  make(map[string]domain.Job),
		r2Configs:             make(map[string]domain.R2BucketConfig),
		webhooks:              make(map[string]domain.Webhook),
		envVars:               make(map[string]domain.EnvVar),
		apiTokens:             make(map[string]domain.APIToken),
		bundles:               make(map[string]domain.DeploymentBundle),
		paymentCustomers:      make(map[string]domain.PaymentCustomer),
		checkoutSessions:      make(map[string]domain.CheckoutSession),
		userMFA:               make(map[string]domain.UserMFA),
		orgSSOConfigs:         make(map[string]domain.OrgSSOConfig),
		dbBackups:             make(map[string]domain.DatabaseBackup),
		gitConnections:        make(map[string]domain.GitConnection),
		gitDeliveries:         make(map[string][]domain.GitHubWebhookDelivery),
		billingPlans:          make(map[string]domain.BillingPlan),
		subscriptions:         make(map[string]domain.OrgSubscription),
		invoices:              make(map[string]domain.Invoice),
		regions:               make(map[string]domain.Region),
		obsRollups:            make(map[string]domain.ObservabilityMetricRollup),
		paymentWebhookEvents:  make(map[string]domain.PaymentWebhookEvent),
		obsRetentionPolicies:  make(map[string]domain.ObservabilityRetentionPolicy),
		authTokens:            make(map[string]domain.AuthToken),
		oauthIdentities:       make(map[string]domain.OAuthIdentity),
		securityAlerts:        make(map[string][]domain.SecurityAlert),
		securityPolicies:      make(map[string]domain.OrgSecurityPolicy),
		migrationRuns:         make(map[string]domain.MigrationRun),
		sqlSavedQueries:       make(map[string]domain.SQLSavedQuery),
		uptimeMonitors:        make(map[string]domain.UptimeMonitor),
		uptimeIncidents:       make(map[string]domain.UptimeIncident),
		buildConfigs:          make(map[string]domain.ProjectBuildConfig),
		buildRuns:             make(map[string]domain.BuildRun),
		buildLogs:             make(map[string][]domain.BuildRunLog),
		projectAPIKeys:        make(map[string]domain.ProjectAPIKey),
		projectEndUsers:       make(map[string]domain.ProjectEndUser),
		projectRLSPolicies:    make(map[string]domain.ProjectRLSPolicy),
		projectRealtimeEvents: make(map[string][]domain.ProjectRealtimeEvent),
		siteManifests:         make(map[string]domain.SiteAssetManifest),
		siteRules:             make(map[string]domain.SiteRoutingRule),
		cronJobs:              make(map[string]domain.CronJob),
		cronJobRuns:           make(map[string][]domain.CronJobRun),
		dbEventWebhooks:       make(map[string]domain.DBEventWebhook),
		analyticsSettings:     make(map[string]domain.AnalyticsSettings),
		previewDBBranches:     make(map[string]domain.PreviewDBBranch),
		previewBranchEvents:   make(map[string][]domain.PreviewBranchEvent),
		aiGatewayConfigs:      make(map[string]domain.AIGatewayConfig),
		aiGatewayRequests:     make(map[string][]domain.AIGatewayRequest),
		aiVectorCollections:   make(map[string]domain.AIVectorCollection),
		aiVectorDocuments:     make(map[string][]domain.AIVectorDocument),
		featureFlags:          make(map[string]domain.FeatureFlag),
		jobQueues:             make(map[string]domain.JobQueue),
		queueMessages:         make(map[string]domain.QueueMessage),
		emailTemplates:        make(map[string]domain.EmailTemplate),
		imageOptSettings:      make(map[string]domain.ImageOptSettings),
		storageSignedTokens:   make(map[string]domain.StorageSignedToken),
		wafPolicies:           make(map[string]domain.WafPolicy),
		wafRules:              make(map[string]domain.WafRule),
		releaseManifests:      make(map[string]domain.ReleaseManifest),
		idempotentOps:         make(map[string]domain.IdempotentOperation),
		projectRevokedTokens:  make(map[string]domain.ProjectRevokedToken),
		migrationSafetyRuns:   make(map[string]domain.MigrationSafetyRun),
		projectBudgets:        make(map[string]domain.ProjectBudget),
		platformIncidents:     make(map[string]domain.PlatformIncident),
		telemetryBuckets:      make(map[string]domain.TelemetryRouteBucket),
	}
	s.seedDemoData()
	return s
}

func NewID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func MaskURI(uri string) string {
	atIdx := strings.Index(uri, "@")
	schemeIdx := strings.Index(uri, "://")
	if schemeIdx < 0 || atIdx < 0 || atIdx <= schemeIdx+3 {
		return uri
	}
	creds := uri[schemeIdx+3 : atIdx]
	colonIdx := strings.Index(creds, ":")
	if colonIdx < 0 {
		return uri
	}
	return uri[:schemeIdx+3+colonIdx+1] + "••••••••" + uri[atIdx:]
}

func (s *MemoryStore) seedDemoData() {
	now := time.Now().UTC()
	earlier := now.Add(-48 * time.Hour)

	users := []domain.User{
		{ID: "usr_owner_01", Email: "gidion@acmecloud.dev", Name: "Gidion Seleman", EmailVerified: true, CreatedAt: earlier},
		{ID: "usr_admin_02", Email: "amara@acmecloud.dev", Name: "Amara Okafor", EmailVerified: true, CreatedAt: earlier},
		{ID: "usr_dev_03", Email: "dev@acmecloud.dev", Name: "Kofi Mensah", EmailVerified: true, CreatedAt: earlier},
		{ID: "usr_view_04", Email: "auditor@acmecloud.dev", Name: "Neema Hassan", EmailVerified: true, CreatedAt: earlier},
	}
	for _, u := range users {
		s.users[u.ID] = u
	}

	s.orgs["org_acme_01"] = domain.Organization{
		ID: "org_acme_01", Name: "Acme Cloud", Slug: "acme-cloud", Plan: "enterprise",
		CreatedAt: earlier, UpdatedAt: earlier,
	}
	s.obsRetentionPolicies["org_acme_01"] = domain.ObservabilityRetentionPolicy{
		OrgID:                "org_acme_01",
		LogRetentionDays:     30,
		MetricRetentionDays:  90,
		AutoPruneEnabled:     true,
		PruneIntervalMinutes: 60,
		UpdatedAt:            now,
	}
	s.members["org_acme_01"] = map[string]memberEntry{
		"usr_owner_01": {Role: domain.RoleOwner, JoinedAt: earlier},
		"usr_admin_02": {Role: domain.RoleAdmin, JoinedAt: earlier},
		"usr_dev_03":   {Role: domain.RoleDeveloper, JoinedAt: earlier},
		"usr_view_04":  {Role: domain.RoleViewer, JoinedAt: earlier},
	}

	s.projects["prj_edge_01"] = domain.Project{
		ID: "prj_edge_01", OrgID: "org_acme_01", Name: "Edge Commerce API", Slug: "edge-commerce-api",
		Region: "auto", PlatformVersion: "2.4.0", Status: "active", PrimaryRegion: "global-edge", DataResidency: "any", CreatedAt: earlier, UpdatedAt: now,
	}
	s.projects["prj_pay_02"] = domain.Project{
		ID: "prj_pay_02", OrgID: "org_acme_01", Name: "KiliPay Ledger", Slug: "kilipay-ledger",
		Region: "eu", PlatformVersion: "2.3.1", Status: "active", PrimaryRegion: "eu-west", DataResidency: "eu", CreatedAt: earlier, UpdatedAt: now,
	}

	fin1 := now.Add(-2 * time.Hour)
	fin2 := now.Add(-5 * time.Hour)
	fin3 := now.Add(-12 * time.Hour)
	s.deployments["dep_01"] = domain.Deployment{
		ID: "dep_01", ProjectID: "prj_edge_01", Target: "cloudflare-workers", Environment: "production",
		Branch: "main", CommitSHA: "9f4a2c1", CommitMessage: "feat(edge): add R2 image transform cache headers",
		PreviewURL: "https://edge-commerce-api.eco.workers.dev", Status: "ready", CreatedBy: "usr_dev_03",
		CreatedAt: fin1.Add(-2 * time.Minute), FinishedAt: &fin1,
	}
	s.deployments["dep_02"] = domain.Deployment{
		ID: "dep_02", ProjectID: "prj_edge_01", Target: "cloudflare-pages", Environment: "preview",
		Branch: "feat/checkout-v2", CommitSHA: "3b8e7d0", CommitMessage: "chore(ui): faster cart hydration",
		PreviewURL: "https://feat-checkout-v2.edge-commerce-api.pages.dev", Status: "ready", CreatedBy: "usr_dev_03",
		CreatedAt: fin2.Add(-90 * time.Second), FinishedAt: &fin2,
	}
	s.deployments["dep_03"] = domain.Deployment{
		ID: "dep_03", ProjectID: "prj_pay_02", Target: "cloudflare-workers", Environment: "production",
		Branch: "main", CommitSHA: "c71d90a", CommitMessage: "fix(ledger): idempotency key validation",
		PreviewURL: "https://kilipay-ledger.eco.workers.dev", Status: "ready", CreatedBy: "usr_admin_02",
		CreatedAt: fin3.Add(-2 * time.Minute), FinishedAt: &fin3,
	}

	s.buckets["bkt_assets_01"] = domain.R2Bucket{
		ID: "bkt_assets_01", ProjectID: "prj_edge_01", Name: "storefront-assets", Jurisdiction: "auto",
		PublicAccess: true, CustomDomain: "cdn.acmecloud.dev", ObjectCount: 2, TotalSizeBytes: 3145728, CreatedAt: earlier,
	}
	s.buckets["bkt_backups_02"] = domain.R2Bucket{
		ID: "bkt_backups_02", ProjectID: "prj_edge_01", Name: "pg-wal-archives", Jurisdiction: "eu",
		PublicAccess: false, CustomDomain: "", ObjectCount: 1, TotalSizeBytes: 52428800, CreatedAt: earlier,
	}
	s.buckets["bkt_receipts_03"] = domain.R2Bucket{
		ID: "bkt_receipts_03", ProjectID: "prj_pay_02", Name: "ledger-receipts", Jurisdiction: "eu",
		PublicAccess: false, CustomDomain: "", ObjectCount: 1, TotalSizeBytes: 1048576, CreatedAt: earlier,
	}

	s.objects["bkt_assets_01"] = map[string]domain.R2Object{
		"hero/banner-2026.webp": {
			ID: "obj_01", BucketID: "bkt_assets_01", ObjectKey: "hero/banner-2026.webp",
			ContentType: "image/webp", SizeBytes: 2097152, ETag: `"a1b2c3d4e5"`, UploadedBy: "usr_dev_03", UploadedAt: now.Add(-6 * time.Hour),
		},
		"catalog/sku-manifest.json": {
			ID: "obj_02", BucketID: "bkt_assets_01", ObjectKey: "catalog/sku-manifest.json",
			ContentType: "application/json", SizeBytes: 1048576, ETag: `"f6e5d4c3b2"`, UploadedBy: "usr_dev_03", UploadedAt: now.Add(-3 * time.Hour),
		},
	}
	s.objects["bkt_backups_02"] = map[string]domain.R2Object{
		"2026-12-18/wal-00001.tar.gz": {
			ID: "obj_03", BucketID: "bkt_backups_02", ObjectKey: "2026-12-18/wal-00001.tar.gz",
			ContentType: "application/gzip", SizeBytes: 52428800, ETag: `"9988776655"`, UploadedBy: "usr_admin_02", UploadedAt: now.Add(-1 * time.Hour),
		},
	}
	s.objects["bkt_receipts_03"] = map[string]domain.R2Object{
		"2026/12/tx-88412.pdf": {
			ID: "obj_04", BucketID: "bkt_receipts_03", ObjectKey: "2026/12/tx-88412.pdf",
			ContentType: "application/pdf", SizeBytes: 1048576, ETag: `"1122334455"`, UploadedBy: "usr_admin_02", UploadedAt: now.Add(-4 * time.Hour),
		},
	}

	uri1 := "postgres://eco_app:ecopg_live_94f8a2@commerce-primary.db.eco-upgradable.internal:6432/commerce?sslmode=require"
	uri2 := "postgres://eco_app:ecopg_stg_18c3b1@commerce-staging.db.eco-upgradable.internal:6432/commerce?sslmode=require"
	uri3 := "postgres://eco_app:ecopg_eu_77d2e9@ledger-eu-core.db.eco-upgradable.internal:6432/ledger?sslmode=require"

	s.databases["db_primary_01"] = domain.DatabaseInstance{
		ID: "db_primary_01", ProjectID: "prj_edge_01", Name: "commerce-primary", Engine: "postgres",
		Version: "17.2", Tier: "small", Region: "iad-us-east", Status: "running", PoolingEnabled: true,
		StorageGB: 50, ConnectionURI: uri1, MaskedURI: MaskURI(uri1), CreatedAt: earlier,
	}
	s.databases["db_staging_02"] = domain.DatabaseInstance{
		ID: "db_staging_02", ProjectID: "prj_edge_01", Name: "commerce-staging", Engine: "postgres",
		Version: "17.2", Tier: "micro", Region: "iad-us-east", Status: "paused", PoolingEnabled: true,
		StorageGB: 20, ConnectionURI: uri2, MaskedURI: MaskURI(uri2), CreatedAt: earlier,
	}
	s.databases["db_ledger_03"] = domain.DatabaseInstance{
		ID: "db_ledger_03", ProjectID: "prj_pay_02", Name: "ledger-eu-core", Engine: "postgres",
		Version: "17.2", Tier: "medium", Region: "fra-eu-central", Status: "running", PoolingEnabled: true,
		StorageGB: 100, ConnectionURI: uri3, MaskedURI: MaskURI(uri3), CreatedAt: earlier,
	}

	s.releases["2.4.0"] = domain.UpgradeRelease{
		Version: "2.4.0", Channel: "stable", MinCompatibleVersion: "2.2.0", Breaking: false,
		Summary:      "Cloudflare R2 jurisdiction routing & Postgres 17.2 pooling",
		ReleaseNotes: "Adds EU/FedRAMP R2 jurisdiction enforcement, PgBouncer transaction pooling defaults, and zero-downtime worker bindings.",
		ReleasedAt:   now.Add(-14 * 24 * time.Hour),
	}
	s.releases["2.5.0"] = domain.UpgradeRelease{
		Version: "2.5.0", Channel: "stable", MinCompatibleVersion: "2.3.0", Breaking: false,
		Summary:      "Workers Smart Placement v2 & automated WAL snapshots",
		ReleaseNotes: "Improves edge-to-DB p95 latency by 28%, adds pre-upgrade automated DB snapshots, and introduces canary traffic shifting.",
		ReleasedAt:   now.Add(-2 * 24 * time.Hour),
	}
	s.releases["3.0.0-canary.1"] = domain.UpgradeRelease{
		Version: "3.0.0-canary.1", Channel: "canary", MinCompatibleVersion: "2.4.0", Breaking: true,
		Summary:      "Next-gen Hyperdrive SQL multiplexer & strict RBAC v2",
		ReleaseNotes: "Requires platform >= 2.4.0. Drops legacy v1 token format and enables native Cloudflare Hyperdrive connection multiplexing.",
		ReleasedAt:   now.Add(-12 * time.Hour),
	}

	runDone := now.Add(-36 * time.Hour)
	s.upgradeRuns["upg_seed_01"] = domain.UpgradeRun{
		ID: "upg_seed_01", ProjectID: "prj_edge_01", FromVersion: "2.3.1", ToVersion: "2.4.0",
		Strategy: "blue-green", Status: "completed", InitiatedBy: "usr_admin_02",
		StartedAt: runDone.Add(-42 * time.Second), CompletedAt: &runDone,
		Steps: []domain.UpgradeStep{
			{Name: "preflight", Status: "completed", DurationMs: 410, Message: "All 4 compatibility checks passed"},
			{Name: "snapshot", Status: "completed", DurationMs: 1280, Message: "Captured Postgres WAL snapshot snap_92a1c"},
			{Name: "migrate", Status: "completed", DurationMs: 950, Message: "Applied schema and R2 binding migrations"},
			{Name: "rollout", Status: "completed", DurationMs: 1640, Message: "Blue-green Worker traffic cutover complete"},
			{Name: "verify", Status: "completed", DurationMs: 520, Message: "Edge health probes and DB pool checks green"},
		},
	}
	s.seedBatch8Data(now)
}

func (s *MemoryStore) BackendName() string          { return "memory" }
func (s *MemoryStore) Ping(_ context.Context) error { return nil }

func (s *MemoryStore) FindOrCreateUser(_ context.Context, email, name string) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	norm := strings.ToLower(strings.TrimSpace(email))
	for _, u := range s.users {
		if strings.ToLower(u.Email) == norm {
			return u, nil
		}
	}
	if strings.TrimSpace(name) == "" {
		parts := strings.Split(norm, "@")
		name = parts[0]
	}
	u := domain.User{
		ID:        NewID("usr"),
		Email:     norm,
		Name:      strings.TrimSpace(name),
		CreatedAt: time.Now().UTC(),
	}
	s.users[u.ID] = u
	return u, nil
}

func (s *MemoryStore) GetUserByID(_ context.Context, id string) (domain.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	if !ok {
		return domain.User{}, ErrNotFound
	}
	return u, nil
}

func (s *MemoryStore) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	norm := strings.ToLower(strings.TrimSpace(email))
	for _, u := range s.users {
		if strings.ToLower(u.Email) == norm {
			return u, nil
		}
	}
	return domain.User{}, ErrNotFound
}

func (s *MemoryStore) ListUserMemberships(_ context.Context, userID string) ([]domain.OrgMembership, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.OrgMembership, 0)
	for orgID, mMap := range s.members {
		if entry, ok := mMap[userID]; ok {
			org := s.orgs[orgID]
			out = append(out, domain.OrgMembership{
				OrgID:    org.ID,
				OrgName:  org.Name,
				OrgSlug:  org.Slug,
				Role:     entry.Role,
				JoinedAt: entry.JoinedAt,
			})
		}
	}
	slices.SortFunc(out, func(a, b domain.OrgMembership) int { return strings.Compare(a.OrgName, b.OrgName) })
	return out, nil
}

func (s *MemoryStore) GetOrgMemberRole(_ context.Context, orgID, userID string) (domain.OrgRole, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return "", ErrNotFound
	}
	mMap := s.members[orgID]
	entry, ok := mMap[userID]
	if !ok {
		return "", ErrNotFound
	}
	return entry.Role, nil
}

func (s *MemoryStore) ListOrgMembers(_ context.Context, orgID string) ([]domain.MemberRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return nil, ErrNotFound
	}
	out := make([]domain.MemberRecord, 0)
	for uid, entry := range s.members[orgID] {
		u := s.users[uid]
		out = append(out, domain.MemberRecord{
			OrgID:    orgID,
			UserID:   uid,
			Email:    u.Email,
			Name:     u.Name,
			Role:     entry.Role,
			JoinedAt: entry.JoinedAt,
		})
	}
	slices.SortFunc(out, func(a, b domain.MemberRecord) int {
		if a.Role.Rank() != b.Role.Rank() {
			return b.Role.Rank() - a.Role.Rank()
		}
		return strings.Compare(a.Email, b.Email)
	})
	return out, nil
}

func (s *MemoryStore) UpsertOrgMember(_ context.Context, orgID, userID string, role domain.OrgRole) (domain.MemberRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[orgID]; !ok {
		return domain.MemberRecord{}, ErrNotFound
	}
	u, ok := s.users[userID]
	if !ok {
		return domain.MemberRecord{}, ErrNotFound
	}
	if s.members[orgID] == nil {
		s.members[orgID] = make(map[string]memberEntry)
	}
	joined := time.Now().UTC()
	if existing, exists := s.members[orgID][userID]; exists {
		joined = existing.JoinedAt
	}
	s.members[orgID][userID] = memberEntry{Role: role, JoinedAt: joined}
	return domain.MemberRecord{
		OrgID: orgID, UserID: userID, Email: u.Email, Name: u.Name, Role: role, JoinedAt: joined,
	}, nil
}

func (s *MemoryStore) RemoveOrgMember(_ context.Context, orgID, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	mMap, ok := s.members[orgID]
	if !ok {
		return ErrNotFound
	}
	if _, exists := mMap[userID]; !exists {
		return ErrNotFound
	}
	delete(mMap, userID)
	return nil
}

func (s *MemoryStore) CountOrgOwners(_ context.Context, orgID string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := 0
	for _, entry := range s.members[orgID] {
		if entry.Role == domain.RoleOwner {
			count++
		}
	}
	return count, nil
}

func (s *MemoryStore) ListOrgsForUser(_ context.Context, userID string) ([]domain.Organization, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Organization, 0)
	for orgID, org := range s.orgs {
		if entry, ok := s.members[orgID][userID]; ok {
			o := org
			o.Role = entry.Role
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b domain.Organization) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *MemoryStore) GetOrg(_ context.Context, orgID string) (domain.Organization, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	org, ok := s.orgs[orgID]
	if !ok {
		return domain.Organization{}, ErrNotFound
	}
	return org, nil
}

func (s *MemoryStore) CreateOrg(_ context.Context, org domain.Organization, ownerUserID string) (domain.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.orgs {
		if strings.EqualFold(existing.Slug, org.Slug) {
			return domain.Organization{}, ErrConflict
		}
	}
	now := time.Now().UTC()
	if org.ID == "" {
		org.ID = NewID("org")
	}
	if org.Plan == "" {
		org.Plan = "pro"
	}
	org.CreatedAt = now
	org.UpdatedAt = now
	org.Role = domain.RoleOwner
	s.orgs[org.ID] = org
	s.members[org.ID] = map[string]memberEntry{
		ownerUserID: {Role: domain.RoleOwner, JoinedAt: now},
	}
	return org, nil
}

func (s *MemoryStore) UpdateOrg(_ context.Context, org domain.Organization) (domain.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.orgs[org.ID]
	if !ok {
		return domain.Organization{}, ErrNotFound
	}
	if org.Name != "" {
		existing.Name = org.Name
	}
	if org.Plan != "" {
		existing.Plan = org.Plan
	}
	if org.Slug != "" && org.Slug != existing.Slug {
		for id, o := range s.orgs {
			if id != org.ID && strings.EqualFold(o.Slug, org.Slug) {
				return domain.Organization{}, ErrConflict
			}
		}
		existing.Slug = org.Slug
	}
	existing.UpdatedAt = time.Now().UTC()
	s.orgs[org.ID] = existing
	return existing, nil
}

func (s *MemoryStore) DeleteOrg(_ context.Context, orgID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[orgID]; !ok {
		return ErrNotFound
	}
	delete(s.orgs, orgID)
	delete(s.members, orgID)
	for pid, p := range s.projects {
		if p.OrgID == orgID {
			delete(s.projects, pid)
		}
	}
	return nil
}

func (s *MemoryStore) ListProjectsByOrg(_ context.Context, orgID string) ([]domain.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Project, 0)
	for _, p := range s.projects {
		if p.OrgID == orgID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b domain.Project) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *MemoryStore) GetProject(_ context.Context, projectID string) (domain.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.projects[projectID]
	if !ok {
		return domain.Project{}, ErrNotFound
	}
	return p, nil
}

func (s *MemoryStore) CreateProject(_ context.Context, p domain.Project) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.projects {
		if existing.OrgID == p.OrgID && strings.EqualFold(existing.Slug, p.Slug) {
			return domain.Project{}, ErrConflict
		}
	}
	now := time.Now().UTC()
	if p.ID == "" {
		p.ID = NewID("prj")
	}
	if p.Region == "" {
		p.Region = "auto"
	}
	if p.PlatformVersion == "" {
		p.PlatformVersion = "2.4.0"
	}
	if p.Status == "" {
		p.Status = "active"
	}
	if p.PrimaryRegion == "" {
		p.PrimaryRegion = "global-edge"
	}
	if p.DataResidency == "" {
		p.DataResidency = "any"
	}
	p.CreatedAt = now
	p.UpdatedAt = now
	s.projects[p.ID] = p
	return p, nil
}

func (s *MemoryStore) UpdateProject(_ context.Context, p domain.Project) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.projects[p.ID]
	if !ok {
		return domain.Project{}, ErrNotFound
	}
	if p.Name != "" {
		existing.Name = p.Name
	}
	if p.Region != "" {
		existing.Region = p.Region
	}
	if p.PlatformVersion != "" {
		existing.PlatformVersion = p.PlatformVersion
	}
	if p.Status != "" {
		existing.Status = p.Status
	}
	if p.Slug != "" && p.Slug != existing.Slug {
		for id, o := range s.projects {
			if id != p.ID && o.OrgID == existing.OrgID && strings.EqualFold(o.Slug, p.Slug) {
				return domain.Project{}, ErrConflict
			}
		}
		existing.Slug = p.Slug
	}
	if p.Metadata != nil {
		existing.Metadata = p.Metadata
	}
	existing.UpdatedAt = time.Now().UTC()
	s.projects[p.ID] = existing
	return existing, nil
}

func (s *MemoryStore) DeleteProject(_ context.Context, projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[projectID]; !ok {
		return ErrNotFound
	}
	delete(s.projects, projectID)
	return nil
}

func (s *MemoryStore) ListDeployments(_ context.Context, projectID string) ([]domain.Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Deployment, 0)
	for _, d := range s.deployments {
		if d.ProjectID == projectID {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b domain.Deployment) int {
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return 0
	})
	return out, nil
}

func (s *MemoryStore) GetDeployment(_ context.Context, projectID, deploymentID string) (domain.Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.deployments[deploymentID]
	if !ok || d.ProjectID != projectID {
		return domain.Deployment{}, ErrNotFound
	}
	return d, nil
}

func (s *MemoryStore) CreateDeployment(_ context.Context, d domain.Deployment) (domain.Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.ID == "" {
		d.ID = NewID("dep")
	}
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	s.deployments[d.ID] = d
	return d, nil
}

func (s *MemoryStore) UpdateDeployment(_ context.Context, d domain.Deployment) (domain.Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.deployments[d.ID]; !ok {
		return domain.Deployment{}, ErrNotFound
	}
	s.deployments[d.ID] = d
	return d, nil
}

func (s *MemoryStore) ListBuckets(_ context.Context, projectID string) ([]domain.R2Bucket, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.R2Bucket, 0)
	for _, b := range s.buckets {
		if b.ProjectID == projectID {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b domain.R2Bucket) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *MemoryStore) GetBucket(_ context.Context, projectID, bucketID string) (domain.R2Bucket, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.buckets[bucketID]
	if !ok || b.ProjectID != projectID {
		return domain.R2Bucket{}, ErrNotFound
	}
	return b, nil
}

func (s *MemoryStore) CreateBucket(_ context.Context, b domain.R2Bucket) (domain.R2Bucket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.buckets {
		if existing.ProjectID == b.ProjectID && strings.EqualFold(existing.Name, b.Name) {
			return domain.R2Bucket{}, ErrConflict
		}
	}
	if b.ID == "" {
		b.ID = NewID("bkt")
	}
	b.CreatedAt = time.Now().UTC()
	s.buckets[b.ID] = b
	s.objects[b.ID] = make(map[string]domain.R2Object)
	return b, nil
}

func (s *MemoryStore) DeleteBucket(_ context.Context, projectID, bucketID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.buckets[bucketID]
	if !ok || b.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.buckets, bucketID)
	delete(s.objects, bucketID)
	delete(s.r2Configs, bucketID)
	return nil
}

func (s *MemoryStore) ListObjects(_ context.Context, bucketID string) ([]domain.R2Object, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.R2Object, 0)
	for _, obj := range s.objects[bucketID] {
		out = append(out, obj)
	}
	slices.SortFunc(out, func(a, b domain.R2Object) int { return strings.Compare(a.ObjectKey, b.ObjectKey) })
	return out, nil
}

func (s *MemoryStore) UpsertObject(_ context.Context, obj domain.R2Object) (domain.R2Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.buckets[obj.BucketID]
	if !ok {
		return domain.R2Object{}, ErrNotFound
	}
	if s.objects[obj.BucketID] == nil {
		s.objects[obj.BucketID] = make(map[string]domain.R2Object)
	}
	if obj.ID == "" {
		obj.ID = NewID("obj")
	}
	if obj.UploadedAt.IsZero() {
		obj.UploadedAt = time.Now().UTC()
	}
	s.objects[obj.BucketID][obj.ObjectKey] = obj
	var count, size int64
	for _, o := range s.objects[obj.BucketID] {
		count++
		size += o.SizeBytes
	}
	b.ObjectCount = count
	b.TotalSizeBytes = size
	s.buckets[obj.BucketID] = b
	return obj, nil
}

func (s *MemoryStore) DeleteObject(_ context.Context, bucketID, objectKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.buckets[bucketID]
	if !ok {
		return ErrNotFound
	}
	objs := s.objects[bucketID]
	if _, exists := objs[objectKey]; !exists {
		return ErrNotFound
	}
	delete(objs, objectKey)
	var count, size int64
	for _, o := range objs {
		count++
		size += o.SizeBytes
	}
	b.ObjectCount = count
	b.TotalSizeBytes = size
	s.buckets[bucketID] = b
	return nil
}

func (s *MemoryStore) ListDatabases(_ context.Context, projectID string) ([]domain.DatabaseInstance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.DatabaseInstance, 0)
	for _, db := range s.databases {
		if db.ProjectID == projectID {
			NormalizeDatabaseProvider(&db)
			out = append(out, db)
		}
	}
	slices.SortFunc(out, func(a, b domain.DatabaseInstance) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *MemoryStore) GetDatabase(_ context.Context, projectID, dbID string) (domain.DatabaseInstance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, ok := s.databases[dbID]
	if !ok || db.ProjectID != projectID {
		return domain.DatabaseInstance{}, ErrNotFound
	}
	NormalizeDatabaseProvider(&db)
	return db, nil
}

func (s *MemoryStore) CreateDatabase(_ context.Context, db domain.DatabaseInstance) (domain.DatabaseInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.databases {
		if existing.ProjectID == db.ProjectID && strings.EqualFold(existing.Name, db.Name) {
			return domain.DatabaseInstance{}, ErrConflict
		}
	}
	if db.ID == "" {
		db.ID = NewID("db")
	}
	if db.ProvisionMode == "" {
		db.ProvisionMode = "stub"
	}
	if db.IsolationLevel == "" {
		db.IsolationLevel = "schema"
	}
	db.MaskedURI = MaskURI(db.ConnectionURI)
	NormalizeDatabaseProvider(&db)
	db.CreatedAt = time.Now().UTC()
	s.databases[db.ID] = db
	return db, nil
}

func (s *MemoryStore) UpdateDatabase(_ context.Context, db domain.DatabaseInstance) (domain.DatabaseInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.databases[db.ID]
	if !ok {
		return domain.DatabaseInstance{}, ErrNotFound
	}
	preserveNeonMeta(&db, prev)
	db.MaskedURI = MaskURI(db.ConnectionURI)
	s.databases[db.ID] = db
	return db, nil
}

func (s *MemoryStore) DeleteDatabase(_ context.Context, projectID, dbID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	db, ok := s.databases[dbID]
	if !ok || db.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.databases, dbID)
	return nil
}

func (s *MemoryStore) ListUpgradeReleases(_ context.Context) ([]domain.UpgradeRelease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UpgradeRelease, 0, len(s.releases))
	for _, r := range s.releases {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b domain.UpgradeRelease) int { return strings.Compare(b.Version, a.Version) })
	return out, nil
}

func (s *MemoryStore) GetUpgradeRelease(_ context.Context, version string) (domain.UpgradeRelease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.releases[version]
	if !ok {
		return domain.UpgradeRelease{}, ErrNotFound
	}
	return r, nil
}

func cloneRun(r domain.UpgradeRun) domain.UpgradeRun {
	c := r
	if r.Steps != nil {
		c.Steps = make([]domain.UpgradeStep, len(r.Steps))
		for i, st := range r.Steps {
			st.Logs = append([]string(nil), st.Logs...)
			c.Steps[i] = st
		}
	}
	c.Logs = append([]string(nil), r.Logs...)
	if r.Health != nil {
		h := *r.Health
		c.Health = &h
	}
	return c
}

func (s *MemoryStore) ListUpgradeRuns(_ context.Context, projectID string) ([]domain.UpgradeRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UpgradeRun, 0)
	for _, r := range s.upgradeRuns {
		if r.ProjectID == projectID {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b domain.UpgradeRun) int {
		if b.StartedAt.After(a.StartedAt) {
			return 1
		}
		if a.StartedAt.After(b.StartedAt) {
			return -1
		}
		return 0
	})
	return out, nil
}

func (s *MemoryStore) GetUpgradeRun(_ context.Context, projectID, runID string) (domain.UpgradeRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.upgradeRuns[runID]
	if !ok || r.ProjectID != projectID {
		return domain.UpgradeRun{}, ErrNotFound
	}
	return cloneRun(r), nil
}

func (s *MemoryStore) CreateUpgradeRun(_ context.Context, run domain.UpgradeRun) (domain.UpgradeRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.ID == "" {
		run.ID = NewID("upg")
	}
	s.upgradeRuns[run.ID] = cloneRun(run)
	return cloneRun(run), nil
}

func (s *MemoryStore) UpdateUpgradeRun(_ context.Context, run domain.UpgradeRun) (domain.UpgradeRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.upgradeRuns[run.ID]; !ok {
		return domain.UpgradeRun{}, ErrNotFound
	}
	s.upgradeRuns[run.ID] = cloneRun(run)
	return cloneRun(run), nil
}

func (s *MemoryStore) AppendAuditLog(ctx context.Context, log domain.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if log.ID == "" {
		log.ID = NewID("aud")
	}
	if log.RequestID == "" {
		log.RequestID = httputil.RequestID(ctx)
	}
	s.enrichAuditLocked(&log)
	if log.CreatedAt.IsZero() {
		log.CreatedAt = time.Now().UTC()
	}
	s.auditLogs = append(s.auditLogs, log)
	return nil
}
