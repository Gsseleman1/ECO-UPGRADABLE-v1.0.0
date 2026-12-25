package domain

import "time"

type OrgRole string

const (
	RoleViewer    OrgRole = "viewer"
	RoleDeveloper OrgRole = "developer"
	RoleAdmin     OrgRole = "admin"
	RoleOwner     OrgRole = "owner"
)

func (r OrgRole) Rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleDeveloper:
		return 2
	case RoleAdmin:
		return 3
	case RoleOwner:
		return 4
	default:
		return 0
	}
}

func (r OrgRole) Valid() bool {
	return r.Rank() > 0
}

func (r OrgRole) AtLeast(min OrgRole) bool {
	return r.Rank() >= min.Rank() && r.Rank() > 0
}

type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	AvatarURL    string    `json:"avatar_url,omitempty"`
	PasswordHash string    `json:"-"`
	HasPassword  bool      `json:"has_password"`
	CreatedAt    time.Time `json:"created_at"`

	// Milestone 1: real sign-up & email verification
	EmailVerified      bool       `json:"email_verified"`
	EmailVerifiedAt    *time.Time `json:"email_verified_at,omitempty"`
	SessionsValidAfter *time.Time `json:"-"`
}

// Auth token purposes.
const (
	AuthTokenEmailVerify   = "email_verify"
	AuthTokenPasswordReset = "password_reset"
	AuthTokenOAuthExchange = "oauth_exchange"
)

// OAuthIdentity links an external OAuth 2.0 provider account (GitHub or Google) to a PopDeploy user.
type OAuthIdentity struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	Provider       string    `json:"provider"`
	ProviderUserID string    `json:"provider_user_id"`
	Email          string    `json:"email"`
	AvatarURL      string    `json:"avatar_url,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// AuthToken is a single-use, SHA-256 hashed email verification or password reset token.
type AuthToken struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	TokenHash string     `json:"-"`
	Purpose   string     `json:"purpose"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type Organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Plan      string    `json:"plan"`
	Role      OrgRole   `json:"role,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type OrgMembership struct {
	OrgID    string    `json:"org_id"`
	OrgName  string    `json:"org_name"`
	OrgSlug  string    `json:"org_slug"`
	Role     OrgRole   `json:"role"`
	JoinedAt time.Time `json:"joined_at"`
}

type MemberRecord struct {
	OrgID    string    `json:"org_id"`
	UserID   string    `json:"user_id"`
	Email    string    `json:"email"`
	Name     string    `json:"name"`
	Role     OrgRole   `json:"role"`
	JoinedAt time.Time `json:"joined_at"`
}

type Project struct {
	ID              string    `json:"id"`
	OrgID           string    `json:"org_id"`
	Name            string    `json:"name"`
	Slug            string    `json:"slug"`
	Region          string    `json:"region"`
	PlatformVersion string    `json:"platform_version"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	// Batch 4: free-form project settings metadata
	Metadata map[string]any `json:"metadata"`
	// Batch 8: multi-region & data residency policy
	PrimaryRegion string `json:"primary_region"`
	DataResidency string `json:"data_residency"`
}

type Deployment struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"project_id"`
	Target        string     `json:"target"`
	Environment   string     `json:"environment"`
	Branch        string     `json:"branch"`
	CommitSHA     string     `json:"commit_sha"`
	CommitMessage string     `json:"commit_message"`
	PreviewURL    string     `json:"preview_url"`
	Status        string     `json:"status"`
	CreatedBy     string     `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	// Batch 7: PR preview environments
	PRNumber   *int       `json:"pr_number,omitempty"`
	IsPreview  bool       `json:"is_preview"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	// Phase 2 Batch 1: Bundle uploads & eco.json manifests
	BundleID     string         `json:"bundle_id,omitempty"`
	ManifestJSON map[string]any `json:"manifest_json,omitempty"`
	BundleSHA256 string         `json:"bundle_sha256,omitempty"`
	// Phase 2 Batch 2: Regional workload placement
	PlacedRegion    string `json:"placed_region,omitempty"`
	PlacementReason string `json:"placement_reason,omitempty"`
	// Upgrade 2: GitHub auto-deploy & branch preview metadata
	GitBranch        string `json:"git_branch,omitempty"`
	GitCommitSHA     string `json:"git_commit_sha,omitempty"`
	GitCommitMessage string `json:"git_commit_message,omitempty"`
	TriggerSource    string `json:"trigger_source,omitempty"` // manual | github_push | github_preview | github_pr
}

type R2Bucket struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	Name           string    `json:"name"`
	Jurisdiction   string    `json:"jurisdiction"`
	PublicAccess   bool      `json:"public_access"`
	CustomDomain   string    `json:"custom_domain"`
	ObjectCount    int64     `json:"object_count"`
	TotalSizeBytes int64     `json:"total_size_bytes"`
	CreatedAt      time.Time `json:"created_at"`
	// Batch 3: hydrated from persisted r2_bucket_configs
	CORSRules []R2CORSRule `json:"cors_rules"`
	// Phase 2 Batch 2: Regional workload placement
	PlacedRegion    string `json:"placed_region,omitempty"`
	PlacementReason string `json:"placement_reason,omitempty"`
}

type R2Object struct {
	ID          string    `json:"id"`
	BucketID    string    `json:"bucket_id"`
	ObjectKey   string    `json:"object_key"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	ETag        string    `json:"etag"`
	UploadedBy  string    `json:"uploaded_by"`
	UploadedAt  time.Time `json:"uploaded_at"`
}

type DatabaseInstance struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	Name           string    `json:"name"`
	Engine         string    `json:"engine"`
	Version        string    `json:"version"`
	Tier           string    `json:"tier"`
	Region         string    `json:"region"`
	Status         string    `json:"status"`
	PoolingEnabled bool      `json:"pooling_enabled"`
	StorageGB      int       `json:"storage_gb"`
	ParentDBID     string    `json:"parent_db_id,omitempty"`
	ConnectionURI  string    `json:"connection_uri"`
	MaskedURI      string    `json:"masked_uri"`
	CreatedAt      time.Time `json:"created_at"`

	// Batch 4: branching lineage and pause/resume lifecycle
	ParentID          string     `json:"parent_id,omitempty"`
	BranchName        string     `json:"branch_name,omitempty"`
	BranchPointLSN    string     `json:"branch_point_lsn,omitempty"`
	BranchPointInTime *time.Time `json:"branch_point_in_time,omitempty"`
	PausedAt          *time.Time `json:"paused_at,omitempty"`
	ResumedAt         *time.Time `json:"resumed_at,omitempty"`
	StorageMB         int        `json:"storage_mb"`
	LastBackupAt      *time.Time `json:"last_backup_at,omitempty"`
	WALLSN            string     `json:"wal_lsn,omitempty"`

	// Phase 2 Batch 2: tenant provisioning & regional placement
	ProvisionMode   string `json:"provision_mode,omitempty"`
	TenantSchema    string `json:"tenant_schema,omitempty"`
	FailoverRegion  string `json:"failover_region,omitempty"`
	PlacementScore  int    `json:"placement_score,omitempty"`
	PlacementReason string `json:"placement_reason,omitempty"`

	// Production Batch 1 (v1.0.0-rc1): stronger tenant isolation
	IsolationLevel string `json:"isolation_level,omitempty"` // schema | database | dedicated_cluster_stub
	TenantDB       string `json:"tenant_db,omitempty"`
	TenantRole     string `json:"tenant_role,omitempty"`

	// Milestone 2: live Neon tenant Postgres. Encrypted URIs are never serialized.
	Provider               string `json:"provider,omitempty"` // stub | local_postgres | neon
	ExternalProjectID      string `json:"external_project_id,omitempty"`
	ExternalBranchID       string `json:"external_branch_id,omitempty"`
	NeonRegion             string `json:"neon_region,omitempty"`
	NeonHost               string `json:"neon_host,omitempty"`
	NeonDatabase           string `json:"neon_database,omitempty"`
	NeonRole               string `json:"neon_role,omitempty"`
	ConnectionURIPooledEnc string `json:"-"`
	ConnectionURIDirectEnc string `json:"-"`
}

type UpgradeRelease struct {
	Version              string    `json:"version"`
	Channel              string    `json:"channel"`
	MinCompatibleVersion string    `json:"min_compatible_version"`
	Breaking             bool      `json:"breaking"`
	Summary              string    `json:"summary"`
	ReleaseNotes         string    `json:"release_notes"`
	ReleasedAt           time.Time `json:"released_at"`

	// Batch 5 release catalog metadata (enriched at read time)
	Changelog          []string `json:"changelog"`
	MigrationsIncluded []string `json:"migrations_included"`
	WorkerCompatDate   string   `json:"worker_compat_date"`
	MinFromVersion     string   `json:"min_from_version"`
	DeprecationNotes   []string `json:"deprecation_notes"`
}

type PreflightCheck struct {
	Name        string         `json:"name"`
	Status      string         `json:"status"`   // passed | warning | failed
	Severity    string         `json:"severity"` // blocker | warning | info
	Detail      string         `json:"detail"`
	DurationMs  int64          `json:"duration_ms"`
	Remediation string         `json:"remediation,omitempty"`
	Evidence    map[string]any `json:"evidence,omitempty"`
}

type PreflightResult struct {
	ProjectID      string           `json:"project_id"`
	CurrentVersion string           `json:"current_version"`
	TargetVersion  string           `json:"target_version"`
	Compatible     bool             `json:"compatible"`
	Checks         []PreflightCheck `json:"checks"`
	CheckedAt      time.Time        `json:"checked_at"`
}

type UpgradeStep struct {
	Name           string     `json:"name"`
	Status         string     `json:"status"` // pending | running | completed | paused | failed | rolled_back | skipped
	DurationMs     int64      `json:"duration_ms"`
	Message        string     `json:"message"`
	TrafficPercent int        `json:"traffic_percent"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	Logs           []string   `json:"logs,omitempty"`
}

type UpgradeHealth struct {
	ErrorRatePct float64 `json:"error_rate_pct"`
	P95LatencyMs int     `json:"p95_latency_ms"`
	Healthy      bool    `json:"healthy"`
	SampledAt    string  `json:"sampled_at"`
}

type UpgradeRun struct {
	ID          string        `json:"id"`
	ProjectID   string        `json:"project_id"`
	FromVersion string        `json:"from_version"`
	ToVersion   string        `json:"to_version"`
	Strategy    string        `json:"strategy"`
	Status      string        `json:"status"`
	Steps       []UpgradeStep `json:"steps"`
	InitiatedBy string        `json:"initiated_by"`
	StartedAt   time.Time     `json:"started_at"`
	CompletedAt *time.Time    `json:"completed_at,omitempty"`

	// Batch 2 staged rollout fields
	AutoAdvance     bool           `json:"auto_advance"`
	CurrentStage    string         `json:"current_stage,omitempty"`
	TrafficPercent  int            `json:"traffic_percent"`
	AwaitingAdvance bool           `json:"awaiting_advance"`
	JobID           string         `json:"job_id,omitempty"`
	Health          *UpgradeHealth `json:"health,omitempty"`
	Logs            []string       `json:"logs,omitempty"`
}

type AuditLog struct {
	ID           string         `json:"id"`
	OrgID        string         `json:"org_id"`
	ProjectID    string         `json:"project_id,omitempty"`
	ActorID      string         `json:"actor_id"`
	ActorUserID  string         `json:"actor_user_id,omitempty"`
	ActorEmail   string         `json:"actor_email,omitempty"`
	Summary      string         `json:"summary,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

// ---------- Batch 3: persisted jobs, R2 bucket configs, usage metering ----------

// JobLogEntry is one line in a persisted job's step log.
type JobLogEntry struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

// Job is a persisted background job record (jobs table).
type Job struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"project_id"`
	Subject     string         `json:"subject"`
	Type        string         `json:"type"`
	ResourceID  string         `json:"resource_id"`
	Status      string         `json:"status"` // queued | running | completed | failed
	Attempts    int            `json:"attempts"`
	MaxAttempts int            `json:"max_attempts"`
	Payload     map[string]any `json:"payload,omitempty"`
	Logs        []JobLogEntry  `json:"logs"`
	LastError   string         `json:"last_error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
	// Batch 6: durable retry / dead-letter state
	NextRetryAt    *time.Time `json:"next_retry_at,omitempty"`
	DeadLetteredAt *time.Time `json:"dead_lettered_at,omitempty"`
	DLQReason      string     `json:"dlq_reason,omitempty"`
}

// R2CORSRule is a persisted bucket CORS rule (same JSON shape as the R2 client).
type R2CORSRule struct {
	ID             string   `json:"id,omitempty"`
	AllowedOrigins []string `json:"allowed_origins"`
	AllowedMethods []string `json:"allowed_methods"`
	AllowedHeaders []string `json:"allowed_headers,omitempty"`
	ExposeHeaders  []string `json:"expose_headers,omitempty"`
	MaxAgeSeconds  int      `json:"max_age_seconds,omitempty"`
}

// R2BucketConfig is the persisted configuration of an R2 bucket (r2_bucket_configs table).
type R2BucketConfig struct {
	BucketID     string       `json:"bucket_id"`
	LocationHint string       `json:"location_hint"`
	StorageClass string       `json:"storage_class"`
	Jurisdiction string       `json:"jurisdiction"`
	CORSRules    []R2CORSRule `json:"cors_rules"`
	PublicAccess bool         `json:"public_access"`
	R2DevEnabled bool         `json:"r2_dev_enabled"`
	CustomDomain string       `json:"custom_domain"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// UsageEvent is one metered resource usage record (usage_events table).
type UsageEvent struct {
	ID         string         `json:"id"`
	OrgID      string         `json:"org_id"`
	ProjectID  string         `json:"project_id"`
	Meter      string         `json:"meter"`
	Quantity   float64        `json:"quantity"`
	Unit       string         `json:"unit"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	RecordedAt time.Time      `json:"recorded_at"`
}

// UsageMeterTotal aggregates one meter.
type UsageMeterTotal struct {
	Meter             string  `json:"meter"`
	Events            int64   `json:"events"`
	Quantity          float64 `json:"quantity"`
	Unit              string  `json:"unit"`
	UnitPriceUSDCents float64 `json:"unit_price_usd_cents"`
	EstimatedUSDCents float64 `json:"estimated_usd_cents"`
}

// UsageSummary is the aggregated usage for a project or organization.
type UsageSummary struct {
	Scope                  string            `json:"scope"` // project | org
	ScopeID                string            `json:"scope_id"`
	TotalEvents            int64             `json:"total_events"`
	EstimatedTotalUSDCents float64           `json:"estimated_total_usd_cents"`
	EstimatedTotalUSD      float64           `json:"estimated_total_usd"`
	Currency               string            `json:"currency"`
	Meters                 []UsageMeterTotal `json:"meters"`
	GeneratedAt            time.Time         `json:"generated_at"`
}

// ---------- Batch 4: webhooks / event notifications ----------

// Webhook is a project webhook endpoint subscription (webhooks table).
type Webhook struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	URL         string    `json:"url"`
	Secret      string    `json:"-"`
	SecretHint  string    `json:"secret_hint,omitempty"`
	Events      []string  `json:"events"`
	Enabled     bool      `json:"enabled"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// WebhookDelivery is one attempted/simulated delivery of an event to a webhook (webhook_deliveries table).
type WebhookDelivery struct {
	ID           string         `json:"id"`
	WebhookID    string         `json:"webhook_id"`
	ProjectID    string         `json:"project_id"`
	EventType    string         `json:"event_type"`
	Payload      map[string]any `json:"payload"`
	Status       string         `json:"status"` // pending | delivered | failed | stubbed
	ResponseCode int            `json:"response_code"`
	Attempts     int            `json:"attempts"`
	Error        string         `json:"error,omitempty"`
	Signature    string         `json:"signature,omitempty"`
	Mode         string         `json:"mode,omitempty"` // stub | live | local
	DurationMs   int64          `json:"duration_ms"`
	CreatedAt    time.Time      `json:"created_at"`
	DeliveredAt  *time.Time     `json:"delivered_at,omitempty"`
}

// ---------- Batch 5: environment variables & audit log queries ----------

// EnvVar is a project environment variable stored encrypted at rest (project_env_vars table).
type EnvVar struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	Key            string    `json:"key"`
	EncryptedValue string    `json:"-"`
	KeyVersion     string    `json:"key_version"`
	Environment    string    `json:"environment"` // production | preview | development
	IsSecret       bool      `json:"is_secret"`
	Description    string    `json:"description"`
	CreatedBy      string    `json:"created_by"`
	UpdatedBy      string    `json:"updated_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// AuditFilter narrows audit log queries.
type AuditFilter struct {
	Action       string
	ResourceType string
	Actor        string // matches actor user id or email (case-insensitive substring)
	Limit        int
}

// ---------- Batch 7: API tokens, database backups, git integration ----------

// APIToken is a Personal Access Token (eco_pat_...) stored as a SHA-256 hash.
type APIToken struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"`
	OrgID       string     `json:"org_id,omitempty"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	TokenHash   string     `json:"-"`
	Scopes      []string   `json:"scopes"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// DatabaseBackup is a point-in-time backup record for a managed Postgres instance.
type DatabaseBackup struct {
	ID          string     `json:"id"`
	DatabaseID  string     `json:"database_id"`
	ProjectID   string     `json:"project_id"`
	Label       string     `json:"label"`
	Status      string     `json:"status"` // creating | completed | restoring | failed
	SizeMB      float64    `json:"size_mb"`
	WALLSN      string     `json:"wal_lsn"`
	BackupType  string     `json:"backup_type"` // manual | scheduled | pre_upgrade
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`

	// Phase 2 Batch 2: WAL-style physical backup metadata & verification
	WALStartLSN    string     `json:"wal_start_lsn,omitempty"`
	WALEndLSN      string     `json:"wal_end_lsn,omitempty"`
	ArchiveURI     string     `json:"archive_uri,omitempty"`
	ChecksumSHA256 string     `json:"checksum_sha256,omitempty"`
	StorageMode    string     `json:"storage_mode,omitempty"`
	VerifiedAt     *time.Time `json:"verified_at,omitempty"`

	// Production Batch 1 (v1.0.0-rc1): backup format & retention policy
	BackupFormat  string `json:"backup_format,omitempty"`  // logical_sql | pg_basebackup_stub
	RetentionDays int    `json:"retention_days,omitempty"` // default 30
}

// GitConnection links a project to a Git repository for auto-deploy and branch/PR previews.
type GitConnection struct {
	ID                    string     `json:"id"`
	ProjectID             string     `json:"project_id"`
	OrgID                 string     `json:"org_id,omitempty"`
	Provider              string     `json:"provider"` // github | gitlab | origin
	RepoOwner             string     `json:"repo_owner"`
	RepoName              string     `json:"repo_name"`
	DefaultBranch         string     `json:"default_branch"`
	ProductionBranch      string     `json:"production_branch"`
	WebhookSecret         string     `json:"-"` // encrypted ciphertext (or legacy plaintext)
	WebhookSecretPrefix   string     `json:"webhook_secret_prefix,omitempty"`
	WebhookSecretMasked   string     `json:"webhook_secret_masked,omitempty"`
	AutoDeploy            bool       `json:"auto_deploy"`
	AutoDeployEnabled     bool       `json:"auto_deploy_enabled"`
	PRPreviews            bool       `json:"pr_previews"`
	PreviewDeploysEnabled bool       `json:"preview_deploys_enabled"`
	LastDeliveryID        string     `json:"last_delivery_id,omitempty"`
	LastDeliveryStatus    string     `json:"last_delivery_status,omitempty"`
	LastCommitSHA         string     `json:"last_commit_sha,omitempty"`
	LastCommitMessage     string     `json:"last_commit_message,omitempty"`
	LastBranch            string     `json:"last_branch,omitempty"`
	LastPushedAt          *time.Time `json:"last_pushed_at,omitempty"`
	LastSyncAt            *time.Time `json:"last_sync_at,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

// GitHubWebhookDelivery records an inbound GitHub webhook event and its outcome.
type GitHubWebhookDelivery struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"project_id"`
	OrgID         string    `json:"org_id"`
	DeliveryID    string    `json:"delivery_id"`
	EventType     string    `json:"event_type"`
	Branch        string    `json:"branch,omitempty"`
	CommitSHA     string    `json:"commit_sha,omitempty"`
	CommitMessage string    `json:"commit_message,omitempty"`
	Pusher        string    `json:"pusher,omitempty"`
	Status        string    `json:"status"` // processed | ignored | quota_exceeded | failed | ping
	DeploymentID  string    `json:"deployment_id,omitempty"`
	PreviewURL    string    `json:"preview_url,omitempty"`
	ErrorMessage  string    `json:"error_message,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// ---------- Batch 8: billing, invoices & multi-region readiness ----------

// BillingPlan describes a public or custom pricing tier.
type BillingPlan struct {
	ID               string             `json:"id"`
	Name             string             `json:"name"`
	MonthlyBaseCents int                `json:"monthly_base_cents"`
	IncludedQuotas   map[string]float64 `json:"included_quotas"`
	OverageRates     map[string]float64 `json:"overage_rates"`
	Features         []string           `json:"features"`
	IsPublic         bool               `json:"is_public"`
	CreatedAt        time.Time          `json:"created_at"`
}

// OrgSubscription tracks an organization's active billing plan and current billing cycle.
type OrgSubscription struct {
	ID                 string    `json:"id"`
	OrgID              string    `json:"org_id"`
	PlanID             string    `json:"plan_id"`
	Status             string    `json:"status"` // active | past_due | canceled
	BillingEmail       string    `json:"billing_email"`
	CurrentPeriodStart time.Time `json:"current_period_start"`
	CurrentPeriodEnd   time.Time `json:"current_period_end"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// QuotaUsage summarizes current-period consumption vs included plan quota for one meter.
type QuotaUsage struct {
	Meter            string  `json:"meter"`
	Included         float64 `json:"included"`
	Used             float64 `json:"used"`
	Overage          float64 `json:"overage"`
	UtilizationPct   float64 `json:"utilization_pct"`
	OverageRateCents float64 `json:"overage_rate_cents"`
	OverageCostCents float64 `json:"overage_cost_cents"`
	Status           string  `json:"status"` // ok | warning | exceeded
}

// InvoiceLineItem is one itemized charge on an org invoice.
type InvoiceLineItem struct {
	Code           string  `json:"code"`
	Description    string  `json:"description"`
	Meter          string  `json:"meter,omitempty"`
	Quantity       float64 `json:"quantity"`
	Included       float64 `json:"included,omitempty"`
	BillableUnits  float64 `json:"billable_units"`
	UnitPriceCents float64 `json:"unit_price_cents"`
	AmountCents    int     `json:"amount_cents"`
}

// Invoice is a persisted billing invoice for an organization.
type Invoice struct {
	ID             string            `json:"id"`
	OrgID          string            `json:"org_id"`
	SubscriptionID string            `json:"subscription_id,omitempty"`
	InvoiceNumber  string            `json:"invoice_number"`
	PeriodStart    time.Time         `json:"period_start"`
	PeriodEnd      time.Time         `json:"period_end"`
	Status         string            `json:"status"` // draft | issued | paid | void
	SubtotalCents  int               `json:"subtotal_cents"`
	OverageCents   int               `json:"overage_cents"`
	TotalCents     int               `json:"total_cents"`
	Currency       string            `json:"currency"`
	LineItems      []InvoiceLineItem `json:"line_items"`
	IssuedAt       *time.Time        `json:"issued_at,omitempty"`
	PaidAt         *time.Time        `json:"paid_at,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
}

// Region describes a control-plane or data-plane deployment region.
type Region struct {
	Code         string    `json:"code"`
	DisplayName  string    `json:"display_name"`
	Provider     string    `json:"provider"`     // cloudflare | hybrid | self-hosted
	Jurisdiction string    `json:"jurisdiction"` // GLOBAL | US | EU | AF | APAC
	Capabilities []string  `json:"capabilities"`
	Status       string    `json:"status"` // active | degraded | planned
	LatencyTier  string    `json:"latency_tier"`
	CreatedAt    time.Time `json:"created_at"`
}

// RegionPlacementItem summarizes where a database or bucket is placed vs policy.
type RegionPlacementItem struct {
	Kind      string `json:"kind"` // database | r2_bucket
	ID        string `json:"id"`
	Name      string `json:"name"`
	Location  string `json:"location"`
	Compliant bool   `json:"compliant"`
}

// ProjectRegionPolicy describes a project's primary region, residency constraint, and current placement.
type ProjectRegionPolicy struct {
	ProjectID      string                `json:"project_id"`
	PrimaryRegion  string                `json:"primary_region"`
	DataResidency  string                `json:"data_residency"` // any | us | eu | af | apac
	AllowedRegions []Region              `json:"allowed_regions"`
	Placement      []RegionPlacementItem `json:"placement"`
}

// EcoManifest describes the canonical eco.json manifest uploaded with a deployment bundle.
type EcoManifest struct {
	Name              string   `json:"name"`
	Target            string   `json:"target"` // workers | pages | cloudflare-workers | cloudflare-pages
	Region            string   `json:"region,omitempty"`
	Entry             string   `json:"entry"`
	CompatibilityDate string   `json:"compatibility_date,omitempty"`
	EnvRequired       []string `json:"env_required,omitempty"`
	StorageBuckets    []string `json:"storage_buckets,omitempty"`
	Databases         []string `json:"databases,omitempty"`
	Routes            []string `json:"routes,omitempty"`
}

// DeploymentBundle stores metadata and parsed eco.json manifest for an uploaded bundle.
type DeploymentBundle struct {
	ID             string         `json:"id"`
	DeploymentID   string         `json:"deployment_id"`
	ProjectID      string         `json:"project_id"`
	Filename       string         `json:"filename"`
	ContentType    string         `json:"content_type"`
	SizeBytes      int64          `json:"size_bytes"`
	SHA256Checksum string         `json:"sha256_checksum"`
	StoragePath    string         `json:"storage_path,omitempty"`
	ManifestJSON   map[string]any `json:"manifest_json"`
	Warnings       []string       `json:"warnings,omitempty"`
	CreatedBy      string         `json:"created_by"`
	CreatedAt      time.Time      `json:"created_at"`
}

// PlacementCandidate describes a single evaluated region for a workload placement recommendation.
type PlacementCandidate struct {
	RegionCode   string   `json:"region_code"`
	DisplayName  string   `json:"display_name"`
	Provider     string   `json:"provider"`
	Jurisdiction string   `json:"jurisdiction"`
	Status       string   `json:"status"`
	LatencyTier  string   `json:"latency_tier"`
	Capabilities []string `json:"capabilities"`
	Score        int      `json:"score"`
	Eligible     bool     `json:"eligible"`
	Reason       string   `json:"reason"`
}

// PlacementDecision is the ranked output of the regional workload placement engine.
type PlacementDecision struct {
	ProjectID      string               `json:"project_id"`
	WorkloadType   string               `json:"workload_type"`
	DataResidency  string               `json:"data_residency"`
	PrimaryRegion  string               `json:"primary_region"`
	SelectedRegion string               `json:"selected_region"`
	FailoverRegion string               `json:"failover_region"`
	Score          int                  `json:"score"`
	Reason         string               `json:"reason"`
	Candidates     []PlacementCandidate `json:"candidates"`
}

// Phase 2 Batch 3: Payment processor integration stub, TOTP MFA & Org SSO
type PaymentCustomer struct {
	ID                   string    `json:"id"`
	OrgID                string    `json:"org_id"`
	Provider             string    `json:"provider"`
	ExternalCustomerID   string    `json:"external_customer_id"`
	Email                string    `json:"email"`
	DefaultPaymentMethod string    `json:"default_payment_method"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

type CheckoutSession struct {
	ID                string     `json:"id"`
	OrgID             string     `json:"org_id"`
	InvoiceID         string     `json:"invoice_id"`
	Provider          string     `json:"provider"`
	ExternalSessionID string     `json:"external_session_id"`
	Status            string     `json:"status"` // open | completed | expired
	AmountCents       int        `json:"amount_cents"`
	Currency          string     `json:"currency"`
	CheckoutURL       string     `json:"checkout_url"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type UserMFA struct {
	UserID         string     `json:"user_id"`
	SecretEnc      string     `json:"-"`
	Enabled        bool       `json:"enabled"`
	RecoveryHashes []string   `json:"-"`
	EnrolledAt     time.Time  `json:"enrolled_at"`
	VerifiedAt     *time.Time `json:"verified_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type OrgSSOConfig struct {
	ID              string    `json:"id"`
	OrgID           string    `json:"org_id"`
	Provider        string    `json:"provider"` // oidc | saml
	IssuerURL       string    `json:"issuer_url"`
	ClientID        string    `json:"client_id"`
	ClientSecretEnc string    `json:"-"`
	SSODomains      []string  `json:"sso_domains"`
	Enforced        bool      `json:"enforced"`
	Enabled         bool      `json:"enabled"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Phase 2 Batch 4: Durable observability logs & metric rollups

type ObservabilityLog struct {
	ID        string         `json:"id"`
	OrgID     string         `json:"org_id,omitempty"`
	ProjectID string         `json:"project_id,omitempty"`
	Level     string         `json:"level"` // debug | info | warn | error
	Component string         `json:"component"`
	Message   string         `json:"message"`
	RequestID string         `json:"request_id,omitempty"`
	Fields    map[string]any `json:"fields,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

type ObservabilityLogFilter struct {
	ProjectID  string
	ProjectIDs []string
	OrgID      string
	Level      string
	ExactLevel bool
	Component  string
	Query      string
	Since      time.Time
	Limit      int
}

type ObservabilityMetricRollup struct {
	ID               string    `json:"id"`
	BucketStart      time.Time `json:"bucket_start"`
	WindowMinutes    int       `json:"window_minutes"`
	TotalRequests    int64     `json:"total_requests"`
	Status2xx        int64     `json:"status_2xx"`
	Status4xx        int64     `json:"status_4xx"`
	Status5xx        int64     `json:"status_5xx"`
	P95LatencyMs     float64   `json:"p95_latency_ms"`
	JobsCompleted    int64     `json:"jobs_completed"`
	JobsFailed       int64     `json:"jobs_failed"`
	JobsDeadLettered int64     `json:"jobs_dead_lettered"`
	CreatedAt        time.Time `json:"created_at"`
}

// Production Batch 1 (v1.0.0-rc1): Payment webhook idempotency record
type PaymentWebhookEvent struct {
	EventID           string    `json:"event_id"`
	Provider          string    `json:"provider"`
	EventType         string    `json:"event_type"`
	CheckoutSessionID string    `json:"checkout_session_id,omitempty"`
	InvoiceID         string    `json:"invoice_id,omitempty"`
	ProcessedAt       time.Time `json:"processed_at"`
}

// Production Batch 2 (v1.0.0): Per-org durable observability retention & pruning policy
type ObservabilityRetentionPolicy struct {
	OrgID                string     `json:"org_id"`
	LogRetentionDays     int        `json:"log_retention_days"`
	MetricRetentionDays  int        `json:"metric_retention_days"`
	AutoPruneEnabled     bool       `json:"auto_prune_enabled"`
	PruneIntervalMinutes int        `json:"prune_interval_minutes"`
	LastPrunedAt         *time.Time `json:"last_pruned_at,omitempty"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// Upgrade 7: Persisted Vercel & Supabase Migration Wizard run state.
type MigrationRun struct {
	ID                 string         `json:"id"`
	OrgID              string         `json:"org_id"`
	ProjectID          string         `json:"project_id"`
	SourcePlatform     string         `json:"source_platform"` // vercel_supabase | vercel | supabase
	Status             string         `json:"status"`          // in_progress | completed
	Steps              map[string]any `json:"steps"`
	TargetDatabaseID   string         `json:"target_database_id"`
	TargetBucketID     string         `json:"target_bucket_id"`
	TargetDomainID     string         `json:"target_domain_id"`
	ImportedEnvCount   int            `json:"imported_env_count"`
	VerifiedTableCount int            `json:"verified_table_count"`
	CreatedBy          string         `json:"created_by"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

// Upgrade 13: One-Click Starter Templates — a recorded template launch.
type TemplateLaunch struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"org_id"`
	ProjectID    string    `json:"project_id"`
	TemplateID   string    `json:"template_id"`
	TemplateName string    `json:"template_name"`
	DeploymentID string    `json:"deployment_id"`
	DatabaseID   string    `json:"database_id"`
	BucketID     string    `json:"bucket_id"`
	LiveURL      string    `json:"live_url"`
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
	// Hydrated for the console (not persisted).
	ProjectName string `json:"project_name,omitempty"`
	ProjectSlug string `json:"project_slug,omitempty"`
}

// Upgrade 14: Live Log Streaming (SSE) & Automatic Downtime / 5xx Alerts
type UptimeMonitor struct {
	ID                           string     `json:"id"`
	ProjectID                    string     `json:"project_id"`
	Name                         string     `json:"name"`
	TargetURL                    string     `json:"target_url"`
	CheckIntervalSec             int        `json:"check_interval_sec"`
	TimeoutMs                    int        `json:"timeout_ms"`
	ExpectedStatus               int        `json:"expected_status"`
	AlertEmail                   string     `json:"alert_email"`
	AlertWebhookURL              string     `json:"alert_webhook_url"`
	ConsecutiveFailuresThreshold int        `json:"consecutive_failures_threshold"`
	ConsecutiveFailures          int        `json:"consecutive_failures"`
	Enabled                      bool       `json:"enabled"`
	LastStatus                   string     `json:"last_status"` // pending | up | down
	LastHTTPStatus               int        `json:"last_http_status"`
	LastLatencyMs                int        `json:"last_latency_ms"`
	LastError                    string     `json:"last_error"`
	LastCheckedAt                *time.Time `json:"last_checked_at,omitempty"`
	LastAlertedAt                *time.Time `json:"last_alerted_at,omitempty"`
	CreatedAt                    time.Time  `json:"created_at"`
	UpdatedAt                    time.Time  `json:"updated_at"`
}

type UptimeIncident struct {
	ID                    string     `json:"id"`
	MonitorID             string     `json:"monitor_id"`
	ProjectID             string     `json:"project_id"`
	MonitorName           string     `json:"monitor_name,omitempty"`
	TargetURL             string     `json:"target_url,omitempty"`
	Status                string     `json:"status"` // open | resolved
	Reason                string     `json:"reason"` // 5xx_error | unexpected_status | network_error | timeout
	HTTPStatus            int        `json:"http_status"`
	ErrorMessage          string     `json:"error_message"`
	AlertDeliveredEmail   bool       `json:"alert_delivered_email"`
	AlertDeliveredWebhook bool       `json:"alert_delivered_webhook"`
	OpenedAt              time.Time  `json:"opened_at"`
	ResolvedAt            *time.Time `json:"resolved_at,omitempty"`
}
