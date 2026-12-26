package store

import (
	"context"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

var (
	ErrNotFound = errors.New("resource not found")
	ErrConflict = errors.New("resource already exists")
)

type Store interface {
	BackendName() string
	Ping(ctx context.Context) error

	// Users & Identity
	FindOrCreateUser(ctx context.Context, email, name string) (domain.User, error)
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	ListUserMemberships(ctx context.Context, userID string) ([]domain.OrgMembership, error)
	GetOrgMemberRole(ctx context.Context, orgID, userID string) (domain.OrgRole, error)
	ListOrgMembers(ctx context.Context, orgID string) ([]domain.MemberRecord, error)
	UpsertOrgMember(ctx context.Context, orgID, userID string, role domain.OrgRole) (domain.MemberRecord, error)
	RemoveOrgMember(ctx context.Context, orgID, userID string) error
	CountOrgOwners(ctx context.Context, orgID string) (int, error)

	// Organizations
	ListOrgsForUser(ctx context.Context, userID string) ([]domain.Organization, error)
	GetOrg(ctx context.Context, orgID string) (domain.Organization, error)
	CreateOrg(ctx context.Context, org domain.Organization, ownerUserID string) (domain.Organization, error)
	UpdateOrg(ctx context.Context, org domain.Organization) (domain.Organization, error)
	DeleteOrg(ctx context.Context, orgID string) error

	// Projects
	ListProjectsByOrg(ctx context.Context, orgID string) ([]domain.Project, error)
	GetProject(ctx context.Context, projectID string) (domain.Project, error)
	CreateProject(ctx context.Context, p domain.Project) (domain.Project, error)
	UpdateProject(ctx context.Context, p domain.Project) (domain.Project, error)
	DeleteProject(ctx context.Context, projectID string) error

	// Deployments
	ListDeployments(ctx context.Context, projectID string) ([]domain.Deployment, error)
	GetDeployment(ctx context.Context, projectID, deploymentID string) (domain.Deployment, error)
	CreateDeployment(ctx context.Context, d domain.Deployment) (domain.Deployment, error)
	UpdateDeployment(ctx context.Context, d domain.Deployment) (domain.Deployment, error)

	// R2 Storage
	ListBuckets(ctx context.Context, projectID string) ([]domain.R2Bucket, error)
	GetBucket(ctx context.Context, projectID, bucketID string) (domain.R2Bucket, error)
	CreateBucket(ctx context.Context, b domain.R2Bucket) (domain.R2Bucket, error)
	DeleteBucket(ctx context.Context, projectID, bucketID string) error
	ListObjects(ctx context.Context, bucketID string) ([]domain.R2Object, error)
	UpsertObject(ctx context.Context, obj domain.R2Object) (domain.R2Object, error)
	DeleteObject(ctx context.Context, bucketID, objectKey string) error

	// Databases
	ListDatabases(ctx context.Context, projectID string) ([]domain.DatabaseInstance, error)
	GetDatabase(ctx context.Context, projectID, dbID string) (domain.DatabaseInstance, error)
	CreateDatabase(ctx context.Context, db domain.DatabaseInstance) (domain.DatabaseInstance, error)
	UpdateDatabase(ctx context.Context, db domain.DatabaseInstance) (domain.DatabaseInstance, error)
	DeleteDatabase(ctx context.Context, projectID, dbID string) error
	// Milestone 2: persist live Neon provider metadata (encrypted connection URIs included).
	SetDatabaseProviderMeta(ctx context.Context, db domain.DatabaseInstance) error

	// Upgrade Engine
	ListUpgradeReleases(ctx context.Context) ([]domain.UpgradeRelease, error)
	GetUpgradeRelease(ctx context.Context, version string) (domain.UpgradeRelease, error)
	ListUpgradeRuns(ctx context.Context, projectID string) ([]domain.UpgradeRun, error)
	GetUpgradeRun(ctx context.Context, projectID, runID string) (domain.UpgradeRun, error)
	CreateUpgradeRun(ctx context.Context, run domain.UpgradeRun) (domain.UpgradeRun, error)
	UpdateUpgradeRun(ctx context.Context, run domain.UpgradeRun) (domain.UpgradeRun, error)

	// Audit Logs
	AppendAuditLog(ctx context.Context, log domain.AuditLog) error

	// Background jobs (Batch 3, persisted)
	CreateJob(ctx context.Context, job domain.Job) (domain.Job, error)
	GetJob(ctx context.Context, jobID string) (domain.Job, error)
	ListJobsByProject(ctx context.Context, projectID string) ([]domain.Job, error)
	UpdateJob(ctx context.Context, job domain.Job) (domain.Job, error)

	// R2 bucket configuration (Batch 3, persisted)
	GetR2BucketConfig(ctx context.Context, bucketID string) (domain.R2BucketConfig, error)
	UpsertR2BucketConfig(ctx context.Context, cfg domain.R2BucketConfig) (domain.R2BucketConfig, error)
	DeleteR2BucketConfig(ctx context.Context, bucketID string) error

	// Usage metering (Batch 3)
	RecordUsageEvent(ctx context.Context, ev domain.UsageEvent) (domain.UsageEvent, error)
	ListUsageEventsByProject(ctx context.Context, projectID string, limit int) ([]domain.UsageEvent, error)
	GetUsageSummary(ctx context.Context, scope, scopeID string) (domain.UsageSummary, error)

	// Webhooks & deliveries (Batch 4, persisted)
	ListWebhooks(ctx context.Context, projectID string) ([]domain.Webhook, error)
	GetWebhook(ctx context.Context, projectID, webhookID string) (domain.Webhook, error)
	CreateWebhook(ctx context.Context, wh domain.Webhook) (domain.Webhook, error)
	UpdateWebhook(ctx context.Context, wh domain.Webhook) (domain.Webhook, error)
	DeleteWebhook(ctx context.Context, projectID, webhookID string) error
	CreateWebhookDelivery(ctx context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error)
	UpdateWebhookDelivery(ctx context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error)
	ListWebhookDeliveries(ctx context.Context, projectID, webhookID string, limit int) ([]domain.WebhookDelivery, error)
	ListProjectWebhookDeliveries(ctx context.Context, projectID string, limit int) ([]domain.WebhookDelivery, error)

	// Project environment variables (Batch 5, values encrypted at rest)
	ListEnvVars(ctx context.Context, projectID, environment string) ([]domain.EnvVar, error)
	GetEnvVar(ctx context.Context, projectID, envVarID string) (domain.EnvVar, error)
	FindEnvVar(ctx context.Context, projectID, environment, key string) (domain.EnvVar, error)
	CreateEnvVar(ctx context.Context, v domain.EnvVar) (domain.EnvVar, error)
	UpdateEnvVar(ctx context.Context, v domain.EnvVar) (domain.EnvVar, error)
	DeleteEnvVar(ctx context.Context, projectID, envVarID string) error

	// Audit log queries (Batch 5)
	ListAuditLogsByOrg(ctx context.Context, orgID string, f domain.AuditFilter) ([]domain.AuditLog, error)
	ListAuditLogsByProject(ctx context.Context, projectID string, f domain.AuditFilter) ([]domain.AuditLog, error)

	// Batch 7: Password auth & Personal Access Tokens
	CreateUserWithPassword(ctx context.Context, email, name, passwordHash string) (domain.User, error)
	UpdateUserPassword(ctx context.Context, userID, passwordHash string) error
	CreateAPIToken(ctx context.Context, tok domain.APIToken) (domain.APIToken, error)
	ListAPITokens(ctx context.Context, userID string) ([]domain.APIToken, error)
	GetAPITokenByHash(ctx context.Context, tokenHash string) (domain.APIToken, error)
	TouchAPIToken(ctx context.Context, tokenID string, usedAt time.Time) error
	RevokeAPIToken(ctx context.Context, userID, tokenID string) (domain.APIToken, error)

	// Batch 7: Database backups
	ListDatabaseBackups(ctx context.Context, projectID, dbID string) ([]domain.DatabaseBackup, error)
	GetDatabaseBackup(ctx context.Context, projectID, dbID, backupID string) (domain.DatabaseBackup, error)
	CreateDatabaseBackup(ctx context.Context, b domain.DatabaseBackup) (domain.DatabaseBackup, error)
	UpdateDatabaseBackup(ctx context.Context, b domain.DatabaseBackup) (domain.DatabaseBackup, error)

	// Batch 7 & Upgrade 2: Git integration, webhook deliveries & preview environments
	GetGitConnection(ctx context.Context, projectID string) (domain.GitConnection, error)
	UpsertGitConnection(ctx context.Context, gc domain.GitConnection) (domain.GitConnection, error)
	DeleteGitConnection(ctx context.Context, projectID string) error
	ListPreviewDeployments(ctx context.Context, projectID string) ([]domain.Deployment, error)
	ArchivePRPreviews(ctx context.Context, projectID string, prNumber int) (int, error)
	CreateGitHubWebhookDelivery(ctx context.Context, d domain.GitHubWebhookDelivery) (domain.GitHubWebhookDelivery, error)
	GetGitHubWebhookDeliveryByDeliveryID(ctx context.Context, projectID, deliveryID string) (domain.GitHubWebhookDelivery, error)
	ListGitHubWebhookDeliveries(ctx context.Context, projectID string, limit int) ([]domain.GitHubWebhookDelivery, error)

	// Batch 8: Billing plans, subscriptions, invoices & multi-region readiness
	ListBillingPlans(ctx context.Context, publicOnly bool) ([]domain.BillingPlan, error)
	GetBillingPlan(ctx context.Context, planID string) (domain.BillingPlan, error)
	GetOrgSubscription(ctx context.Context, orgID string) (domain.OrgSubscription, error)
	UpsertOrgSubscription(ctx context.Context, sub domain.OrgSubscription) (domain.OrgSubscription, error)
	// Milestone 3: real billing (Stripe + East Africa mobile money)
	GetBillingProviderState(ctx context.Context, orgID string) (domain.BillingProviderState, error)
	UpsertBillingProviderState(ctx context.Context, st domain.BillingProviderState) (domain.BillingProviderState, error)
	FindOrgByBillingExternalID(ctx context.Context, provider, customerID, subscriptionID string) (string, error)
	CreateBillingPayment(ctx context.Context, p domain.BillingPayment) (domain.BillingPayment, error)
	GetBillingPayment(ctx context.Context, id string) (domain.BillingPayment, error)
	GetBillingPaymentByExternalRef(ctx context.Context, provider, externalRef string) (domain.BillingPayment, error)
	UpdateBillingPayment(ctx context.Context, p domain.BillingPayment) (domain.BillingPayment, error)
	ListBillingPayments(ctx context.Context, orgID string) ([]domain.BillingPayment, error)
	RecordBillingWebhookEvent(ctx context.Context, provider, eventID string) (bool, error)
	DeleteBillingWebhookEvent(ctx context.Context, provider, eventID string) error
	ListInvoices(ctx context.Context, orgID string) ([]domain.Invoice, error)
	GetInvoice(ctx context.Context, orgID, invoiceID string) (domain.Invoice, error)
	CreateInvoice(ctx context.Context, inv domain.Invoice) (domain.Invoice, error)
	UpdateInvoice(ctx context.Context, inv domain.Invoice) (domain.Invoice, error)
	GetOrgUsageInPeriod(ctx context.Context, orgID string, start, end time.Time) ([]MeterRow, error)
	ListRegions(ctx context.Context, capability, jurisdiction string) ([]domain.Region, error)
	GetRegion(ctx context.Context, code string) (domain.Region, error)
	UpdateProjectRegionPolicy(ctx context.Context, projectID, primaryRegion, dataResidency string) (domain.Project, error)

	// Phase 2 Batch 1: Deployment bundles
	CreateDeploymentBundle(ctx context.Context, b domain.DeploymentBundle) (domain.DeploymentBundle, error)
	GetDeploymentBundleByDeployment(ctx context.Context, projectID, deploymentID string) (domain.DeploymentBundle, error)
	GetDeploymentBundle(ctx context.Context, projectID, bundleID string) (domain.DeploymentBundle, error)

	// Phase 2 Batch 3: Payments, TOTP MFA & Org SSO
	GetPaymentCustomerByOrg(ctx context.Context, orgID string) (domain.PaymentCustomer, error)
	UpsertPaymentCustomer(ctx context.Context, c domain.PaymentCustomer) (domain.PaymentCustomer, error)
	CreateCheckoutSession(ctx context.Context, cs domain.CheckoutSession) (domain.CheckoutSession, error)
	GetCheckoutSession(ctx context.Context, orgID, sessionID string) (domain.CheckoutSession, error)
	GetCheckoutSessionByExternalID(ctx context.Context, externalSessionID string) (domain.CheckoutSession, error)
	UpdateCheckoutSession(ctx context.Context, cs domain.CheckoutSession) (domain.CheckoutSession, error)
	GetUserMFA(ctx context.Context, userID string) (domain.UserMFA, error)
	UpsertUserMFA(ctx context.Context, mfa domain.UserMFA) (domain.UserMFA, error)
	DeleteUserMFA(ctx context.Context, userID string) error
	GetOrgSSOConfig(ctx context.Context, orgID string) (domain.OrgSSOConfig, error)
	UpsertOrgSSOConfig(ctx context.Context, cfg domain.OrgSSOConfig) (domain.OrgSSOConfig, error)
	FindOrgSSOByDomain(ctx context.Context, emailDomain string) (domain.OrgSSOConfig, error)

	// Phase 2 Batch 4: Durable observability
	InsertObservabilityLog(ctx context.Context, entry domain.ObservabilityLog) error
	QueryObservabilityLogs(ctx context.Context, filter domain.ObservabilityLogFilter) ([]domain.ObservabilityLog, error)
	PruneObservabilityLogs(ctx context.Context, cutoff time.Time) (int64, error)
	UpsertObservabilityMetricRollup(ctx context.Context, rollup domain.ObservabilityMetricRollup) (domain.ObservabilityMetricRollup, error)
	ListObservabilityMetricRollups(ctx context.Context, limit int) ([]domain.ObservabilityMetricRollup, error)

	// Production Batch 1 (v1.0.0-rc1): Payment webhook idempotency
	GetPaymentWebhookEvent(ctx context.Context, eventID string) (domain.PaymentWebhookEvent, error)
	RecordPaymentWebhookEvent(ctx context.Context, ev domain.PaymentWebhookEvent) (bool, error) // returns (inserted, err)

	// Production Batch 2 (v1.0.0): Durable observability retention & pruning
	GetObservabilityRetentionPolicy(ctx context.Context, orgID string) (domain.ObservabilityRetentionPolicy, bool, error)
	UpsertObservabilityRetentionPolicy(ctx context.Context, p domain.ObservabilityRetentionPolicy) (domain.ObservabilityRetentionPolicy, error)
	ListObservabilityRetentionPolicies(ctx context.Context) ([]domain.ObservabilityRetentionPolicy, error)
	PruneObservabilityLogsForOrg(ctx context.Context, orgID string, cutoff time.Time) (int64, error)
	PruneObservabilityMetricRollups(ctx context.Context, cutoff time.Time) (int64, error)

	// Milestone 1: real sign-up, email verification & password reset
	CreateAuthToken(ctx context.Context, tok domain.AuthToken) (domain.AuthToken, error)
	GetAuthTokenByHash(ctx context.Context, tokenHash, purpose string) (domain.AuthToken, error)
	MarkAuthTokenUsed(ctx context.Context, tokenID string, usedAt time.Time) error
	InvalidateAuthTokens(ctx context.Context, userID, purpose string, usedAt time.Time) error

	// Upgrade 6: OAuth 2.0 identities
	UpsertOAuthIdentity(ctx context.Context, ident domain.OAuthIdentity) (domain.OAuthIdentity, error)
	GetOAuthIdentity(ctx context.Context, provider, providerUserID string) (domain.OAuthIdentity, error)
	ListUserOAuthIdentities(ctx context.Context, userID string) ([]domain.OAuthIdentity, error)
	MarkUserEmailVerified(ctx context.Context, userID string, verifiedAt time.Time) (domain.User, error)
	RevokeUserSessions(ctx context.Context, userID string, validAfter time.Time) error

	// Milestone 4: custom domains & branded URLs
	ListCustomDomains(ctx context.Context, projectID string) ([]domain.CustomDomain, error)
	GetCustomDomain(ctx context.Context, projectID, domainID string) (domain.CustomDomain, error)
	FindCustomDomainByHostname(ctx context.Context, hostname string) (domain.CustomDomain, error)
	CreateCustomDomain(ctx context.Context, d domain.CustomDomain) (domain.CustomDomain, error)
	UpdateCustomDomain(ctx context.Context, d domain.CustomDomain) (domain.CustomDomain, error)
	DeleteCustomDomain(ctx context.Context, projectID, domainID string) error

	// Upgrade 3: worker runtime logs
	InsertWorkerRuntimeLog(ctx context.Context, entry domain.WorkerRuntimeLog) (domain.WorkerRuntimeLog, error)
	ListWorkerRuntimeLogs(ctx context.Context, filter domain.WorkerRuntimeLogFilter) ([]domain.WorkerRuntimeLog, error)

	// Upgrade 4: production hardening — security alerts & policies
	GetOrgSecurityPolicy(ctx context.Context, orgID string) (domain.OrgSecurityPolicy, bool, error)
	UpsertOrgSecurityPolicy(ctx context.Context, policy domain.OrgSecurityPolicy) (domain.OrgSecurityPolicy, error)
	CreateSecurityAlert(ctx context.Context, alert domain.SecurityAlert) (domain.SecurityAlert, error)
	ListSecurityAlerts(ctx context.Context, orgID string, limit int) ([]domain.SecurityAlert, error)
	AcknowledgeSecurityAlert(ctx context.Context, orgID, alertID, actorID string, ackAt time.Time) (domain.SecurityAlert, error)

	// Upgrade 7: Vercel & Supabase Migration Wizard
	GetLatestMigrationRun(ctx context.Context, orgID, projectID string) (domain.MigrationRun, bool, error)
	UpsertMigrationRun(ctx context.Context, run domain.MigrationRun) (domain.MigrationRun, error)

	// Upgrade 12: SQL Studio (saved queries & query history)
	ListSQLSavedQueries(ctx context.Context, projectID, databaseID string) ([]domain.SQLSavedQuery, error)
	UpsertSQLSavedQuery(ctx context.Context, q domain.SQLSavedQuery) (domain.SQLSavedQuery, error)
	DeleteSQLSavedQuery(ctx context.Context, projectID, databaseID, queryID string) error
	InsertSQLQueryHistory(ctx context.Context, entry domain.SQLQueryHistoryEntry) (domain.SQLQueryHistoryEntry, error)
	ListSQLQueryHistory(ctx context.Context, projectID, databaseID string, limit int) ([]domain.SQLQueryHistoryEntry, error)

	// Upgrade 13: One-Click Starter Templates
	ListTemplateLaunches(ctx context.Context, orgID string, limit int) ([]domain.TemplateLaunch, error)
	InsertTemplateLaunch(ctx context.Context, launch domain.TemplateLaunch) (domain.TemplateLaunch, error)

	// Upgrade 14: Uptime & 5xx monitors + incidents
	ListUptimeMonitors(ctx context.Context, projectID string) ([]domain.UptimeMonitor, error)
	ListEnabledUptimeMonitors(ctx context.Context) ([]domain.UptimeMonitor, error)
	GetUptimeMonitor(ctx context.Context, projectID, monitorID string) (domain.UptimeMonitor, error)
	CreateUptimeMonitor(ctx context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, error)
	UpdateUptimeMonitor(ctx context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, error)
	DeleteUptimeMonitor(ctx context.Context, projectID, monitorID string) error
	ListUptimeIncidents(ctx context.Context, projectID string, limit int) ([]domain.UptimeIncident, error)
	GetOpenUptimeIncident(ctx context.Context, monitorID string) (domain.UptimeIncident, bool, error)
	CreateUptimeIncident(ctx context.Context, inc domain.UptimeIncident) (domain.UptimeIncident, error)
	UpdateUptimeIncident(ctx context.Context, inc domain.UptimeIncident) (domain.UptimeIncident, error)

	// Upgrade 15: Git-to-Build Pipeline & Live Build Logs
	GetBuildConfig(ctx context.Context, projectID string) (domain.ProjectBuildConfig, error)
	UpsertBuildConfig(ctx context.Context, cfg domain.ProjectBuildConfig) (domain.ProjectBuildConfig, error)
	CreateBuildRun(ctx context.Context, run domain.BuildRun) (domain.BuildRun, error)
	UpdateBuildRun(ctx context.Context, run domain.BuildRun) (domain.BuildRun, error)
	GetBuildRun(ctx context.Context, buildID string) (domain.BuildRun, error)
	ListBuildRuns(ctx context.Context, projectID string, limit int) ([]domain.BuildRun, error)
	AppendBuildLog(ctx context.Context, entry domain.BuildRunLog) (domain.BuildRunLog, error)
	ListBuildLogs(ctx context.Context, buildID string, limit int) ([]domain.BuildRunLog, error)

	// Upgrade 17: Project End-User Auth (BaaS), Auto-REST, Visual RLS & Realtime
	ListProjectAPIKeys(ctx context.Context, projectID string) ([]domain.ProjectAPIKey, error)
	GetProjectAPIKeyByHash(ctx context.Context, projectID, keyHash string) (domain.ProjectAPIKey, error)
	CreateProjectAPIKey(ctx context.Context, key domain.ProjectAPIKey) (domain.ProjectAPIKey, error)
	GetProjectAPIKey(ctx context.Context, projectID, keyID string) (domain.ProjectAPIKey, error)
	RevokeProjectAPIKey(ctx context.Context, projectID, keyID string, revokedAt time.Time) error
	SetProjectAPIKeyExpiry(ctx context.Context, projectID, keyID string, expiresAt time.Time) error
	TouchProjectAPIKey(ctx context.Context, keyID string, usedAt time.Time) error

	ListProjectEndUsers(ctx context.Context, projectID string, limit int) ([]domain.ProjectEndUser, error)
	GetProjectEndUserByEmail(ctx context.Context, projectID, email string) (domain.ProjectEndUser, error)
	GetProjectEndUser(ctx context.Context, projectID, userID string) (domain.ProjectEndUser, error)
	CreateProjectEndUser(ctx context.Context, user domain.ProjectEndUser) (domain.ProjectEndUser, error)
	UpdateProjectEndUser(ctx context.Context, user domain.ProjectEndUser) (domain.ProjectEndUser, error)
	DeleteProjectEndUser(ctx context.Context, projectID, userID string) error

	ListProjectRLSPolicies(ctx context.Context, projectID string) ([]domain.ProjectRLSPolicy, error)
	CreateProjectRLSPolicy(ctx context.Context, pol domain.ProjectRLSPolicy) (domain.ProjectRLSPolicy, error)
	DeleteProjectRLSPolicy(ctx context.Context, projectID, policyID string) error

	InsertProjectRealtimeEvent(ctx context.Context, ev domain.ProjectRealtimeEvent) (domain.ProjectRealtimeEvent, error)
	ListProjectRealtimeEvents(ctx context.Context, projectID, tableName string, limit int) ([]domain.ProjectRealtimeEvent, error)

	// Upgrade 18: Edge Asset CDN Manifests, Atomic Rollbacks & Routing Rules
	CreateSiteAssetManifest(ctx context.Context, man domain.SiteAssetManifest) (domain.SiteAssetManifest, error)
	ListSiteAssetManifests(ctx context.Context, projectID string, limit int) ([]domain.SiteAssetManifest, error)
	GetSiteAssetManifest(ctx context.Context, projectID, manifestID string) (domain.SiteAssetManifest, error)
	PromoteSiteAssetManifest(ctx context.Context, projectID, manifestID, deploymentID, previewURL string) (domain.SiteAssetManifest, error)
	ListSiteRoutingRules(ctx context.Context, projectID string) ([]domain.SiteRoutingRule, error)
	CreateSiteRoutingRule(ctx context.Context, rule domain.SiteRoutingRule) (domain.SiteRoutingRule, error)
	DeleteSiteRoutingRule(ctx context.Context, projectID, ruleID string) error

	// Upgrade 19: Scheduled Cron Workers & Database Event Webhooks
	ListCronJobs(ctx context.Context, projectID string) ([]domain.CronJob, error)
	ListDueCronJobs(ctx context.Context, now time.Time) ([]domain.CronJob, error)
	GetCronJob(ctx context.Context, projectID, cronID string) (domain.CronJob, error)
	CreateCronJob(ctx context.Context, job domain.CronJob) (domain.CronJob, error)
	UpdateCronJob(ctx context.Context, job domain.CronJob) (domain.CronJob, error)
	DeleteCronJob(ctx context.Context, projectID, cronID string) error
	InsertCronJobRun(ctx context.Context, run domain.CronJobRun) (domain.CronJobRun, error)
	ListCronJobRuns(ctx context.Context, projectID, cronID string, limit int) ([]domain.CronJobRun, error)
	ListDBEventWebhooks(ctx context.Context, projectID string) ([]domain.DBEventWebhook, error)
	ListMatchingDBEventWebhooks(ctx context.Context, projectID, tableName, eventType string) ([]domain.DBEventWebhook, error)
	GetDBEventWebhook(ctx context.Context, projectID, webhookID string) (domain.DBEventWebhook, error)
	CreateDBEventWebhook(ctx context.Context, wh domain.DBEventWebhook) (domain.DBEventWebhook, error)
	UpdateDBEventWebhook(ctx context.Context, wh domain.DBEventWebhook) (domain.DBEventWebhook, error)
	DeleteDBEventWebhook(ctx context.Context, projectID, webhookID string) error

	// Upgrade 20: Privacy-First Edge Web Analytics, Core Web Vitals & Speed Insights
	InsertAnalyticsPageview(ctx context.Context, pv domain.AnalyticsPageview) error
	InsertAnalyticsVitals(ctx context.Context, vitals []domain.AnalyticsVital) error
	ListAnalyticsPageviews(ctx context.Context, projectID string, since time.Time, limit int) ([]domain.AnalyticsPageview, error)
	ListAnalyticsVitals(ctx context.Context, projectID string, since time.Time, limit int) ([]domain.AnalyticsVital, error)
	GetAnalyticsSettings(ctx context.Context, projectID string) (domain.AnalyticsSettings, error)
	UpsertAnalyticsSettings(ctx context.Context, settings domain.AnalyticsSettings) (domain.AnalyticsSettings, error)

	// Upgrade 21: Full-Stack PR Preview Branches (Isolated Postgres DB Branches)
	CreatePreviewDBBranch(ctx context.Context, b domain.PreviewDBBranch) (domain.PreviewDBBranch, error)
	GetPreviewDBBranch(ctx context.Context, projectID, branchID string) (domain.PreviewDBBranch, error)
	ListPreviewDBBranches(ctx context.Context, projectID string) ([]domain.PreviewDBBranch, error)
	UpdatePreviewDBBranch(ctx context.Context, b domain.PreviewDBBranch) (domain.PreviewDBBranch, error)
	AppendPreviewBranchEvent(ctx context.Context, ev domain.PreviewBranchEvent) (domain.PreviewBranchEvent, error)
	ListPreviewBranchEvents(ctx context.Context, projectID, branchID string, limit int) ([]domain.PreviewBranchEvent, error)

	// Upgrade 22: AI Edge Gateway, Semantic Cache & pgvector Studio
	GetAIGatewayConfig(ctx context.Context, projectID string) (domain.AIGatewayConfig, error)
	UpsertAIGatewayConfig(ctx context.Context, cfg domain.AIGatewayConfig) (domain.AIGatewayConfig, error)
	InsertAIGatewayRequest(ctx context.Context, req domain.AIGatewayRequest) (domain.AIGatewayRequest, error)
	ListAIGatewayRequests(ctx context.Context, projectID string, since time.Time, limit int) ([]domain.AIGatewayRequest, error)
	SumAIGatewayMonthlySpend(ctx context.Context, projectID string, monthStart time.Time) (float64, error)
	ListAIVectorCollections(ctx context.Context, projectID string) ([]domain.AIVectorCollection, error)
	GetAIVectorCollection(ctx context.Context, projectID, collectionID string) (domain.AIVectorCollection, error)
	CreateAIVectorCollection(ctx context.Context, col domain.AIVectorCollection) (domain.AIVectorCollection, error)
	DeleteAIVectorCollection(ctx context.Context, projectID, collectionID string) error
	UpsertAIVectorDocument(ctx context.Context, doc domain.AIVectorDocument) (domain.AIVectorDocument, error)
	ListAIVectorDocuments(ctx context.Context, projectID, collectionID string, limit int) ([]domain.AIVectorDocument, error)

	// Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches
	ListFeatureFlags(ctx context.Context, projectID string) ([]domain.FeatureFlag, error)
	GetFeatureFlag(ctx context.Context, projectID, flagID string) (domain.FeatureFlag, error)
	GetFeatureFlagByKey(ctx context.Context, projectID, key string) (domain.FeatureFlag, error)
	CreateFeatureFlag(ctx context.Context, flag domain.FeatureFlag) (domain.FeatureFlag, error)
	UpdateFeatureFlag(ctx context.Context, flag domain.FeatureFlag) (domain.FeatureFlag, error)
	DeleteFeatureFlag(ctx context.Context, projectID, flagID string) error
	InsertFeatureFlagEvent(ctx context.Context, ev domain.FeatureFlagEvent) error
	ListFeatureFlagEvents(ctx context.Context, projectID, flagKey string, since time.Time, limit int) ([]domain.FeatureFlagEvent, error)

	// Upgrade 24: Durable Background Queues & Transactional Email Studio
	ListJobQueues(ctx context.Context, projectID string) ([]domain.JobQueue, error)
	GetJobQueue(ctx context.Context, projectID, queueID string) (domain.JobQueue, error)
	GetJobQueueByName(ctx context.Context, projectID, name string) (domain.JobQueue, error)
	CreateJobQueue(ctx context.Context, q domain.JobQueue) (domain.JobQueue, error)
	UpdateJobQueue(ctx context.Context, q domain.JobQueue) (domain.JobQueue, error)
	DeleteJobQueue(ctx context.Context, projectID, queueID string) error
	CreateQueueMessage(ctx context.Context, msg domain.QueueMessage) (domain.QueueMessage, error)
	GetQueueMessage(ctx context.Context, projectID, queueID, messageID string) (domain.QueueMessage, error)
	ListQueueMessages(ctx context.Context, projectID, queueID, status string, limit int) ([]domain.QueueMessage, error)
	ListDueQueueMessages(ctx context.Context, queueID string, now time.Time, limit int) ([]domain.QueueMessage, error)
	UpdateQueueMessage(ctx context.Context, msg domain.QueueMessage) (domain.QueueMessage, error)
	ListEmailTemplates(ctx context.Context, projectID string) ([]domain.EmailTemplate, error)
	GetEmailTemplate(ctx context.Context, projectID, templateID string) (domain.EmailTemplate, error)
	GetEmailTemplateBySlug(ctx context.Context, projectID, slug string) (domain.EmailTemplate, error)
	CreateEmailTemplate(ctx context.Context, tpl domain.EmailTemplate) (domain.EmailTemplate, error)
	UpdateEmailTemplate(ctx context.Context, tpl domain.EmailTemplate) (domain.EmailTemplate, error)
	DeleteEmailTemplate(ctx context.Context, projectID, templateID string) error
	CreateEmailDelivery(ctx context.Context, d domain.EmailDelivery) (domain.EmailDelivery, error)
	ListEmailDeliveries(ctx context.Context, projectID string, limit int) ([]domain.EmailDelivery, error)

	// Upgrade 25: Edge Image Optimization & Signed R2 Storage SDK
	GetImageOptSettings(ctx context.Context, projectID string) (domain.ImageOptSettings, error)
	UpsertImageOptSettings(ctx context.Context, cfg domain.ImageOptSettings) (domain.ImageOptSettings, error)
	CreateStorageSignedToken(ctx context.Context, tok domain.StorageSignedToken) (domain.StorageSignedToken, error)
	GetStorageSignedTokenByHash(ctx context.Context, tokenHash string) (domain.StorageSignedToken, error)
	MarkStorageSignedTokenUsed(ctx context.Context, tokenID string, usedAt time.Time) (domain.StorageSignedToken, error)
	ListStorageSignedTokens(ctx context.Context, projectID string, limit int) ([]domain.StorageSignedToken, error)
	RecordImageTransformEvent(ctx context.Context, ev domain.ImageTransformEvent) (domain.ImageTransformEvent, error)
	ListImageTransformEvents(ctx context.Context, projectID string, limit int) ([]domain.ImageTransformEvent, error)

	// Upgrade 26: Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield
	GetWafPolicy(ctx context.Context, projectID string) (domain.WafPolicy, error)
	UpsertWafPolicy(ctx context.Context, policy domain.WafPolicy) (domain.WafPolicy, error)
	ListWafRules(ctx context.Context, projectID string) ([]domain.WafRule, error)
	GetWafRule(ctx context.Context, projectID, ruleID string) (domain.WafRule, error)
	CreateWafRule(ctx context.Context, rule domain.WafRule) (domain.WafRule, error)
	UpdateWafRule(ctx context.Context, rule domain.WafRule) (domain.WafRule, error)
	DeleteWafRule(ctx context.Context, projectID, ruleID string) error
	RecordWafEvent(ctx context.Context, ev domain.WafEvent) (domain.WafEvent, error)
	ListWafEvents(ctx context.Context, projectID, action string, limit int) ([]domain.WafEvent, error)
	GetImageTransformSummary(ctx context.Context, projectID string) (domain.ImageTransformSummary, error)

	// Upgrade 29: Immutable Full-Stack Release Manifests, Idempotent Provisioning & Token Revocation
	ListReleaseManifests(ctx context.Context, projectID, environment string, limit int) ([]domain.ReleaseManifest, error)
	GetReleaseManifest(ctx context.Context, projectID, releaseID string) (domain.ReleaseManifest, error)
	GetLiveReleaseManifest(ctx context.Context, projectID, environment string) (domain.ReleaseManifest, error)
	NextReleaseVersion(ctx context.Context, projectID, environment string) (int, error)
	CreateReleaseManifest(ctx context.Context, m domain.ReleaseManifest) (domain.ReleaseManifest, error)
	UpdateReleaseManifest(ctx context.Context, m domain.ReleaseManifest) (domain.ReleaseManifest, error)
	ListIdempotentOperations(ctx context.Context, projectID string, limit int) ([]domain.IdempotentOperation, error)
	GetIdempotentOperation(ctx context.Context, projectID, opID string) (domain.IdempotentOperation, error)
	GetIdempotentOperationByKey(ctx context.Context, orgID, idempotencyKey string) (domain.IdempotentOperation, error)
	AcquireIdempotentOperation(ctx context.Context, op domain.IdempotentOperation, leaseTTL time.Duration) (domain.OperationAcquireResult, error)
	SaveOperationCheckpoint(ctx context.Context, opID, leaseOwner, providerRef string, checkpoint map[string]any, leaseTTL time.Duration) (domain.IdempotentOperation, error)
	CompleteIdempotentOperation(ctx context.Context, opID, leaseOwner, providerRef string, checkpoint map[string]any) (domain.IdempotentOperation, error)
	FailIdempotentOperation(ctx context.Context, opID, leaseOwner, lastErr string, requiresAttention bool) (domain.IdempotentOperation, error)
	RevokeProjectToken(ctx context.Context, tok domain.ProjectRevokedToken) error
	IsProjectTokenRevoked(ctx context.Context, projectID, jti string) (bool, error)

	// Upgrade 30: 6-Step Migration Safety System & Per-Project Budget Guardrails
	ListMigrationSafetyRuns(ctx context.Context, projectID string, limit int) ([]domain.MigrationSafetyRun, error)
	GetMigrationSafetyRun(ctx context.Context, projectID, runID string) (domain.MigrationSafetyRun, error)
	CreateMigrationSafetyRun(ctx context.Context, run domain.MigrationSafetyRun) (domain.MigrationSafetyRun, error)
	UpdateMigrationSafetyRun(ctx context.Context, run domain.MigrationSafetyRun) (domain.MigrationSafetyRun, error)
	GetProjectBudget(ctx context.Context, projectID string) (domain.ProjectBudget, bool, error)
	UpsertProjectBudget(ctx context.Context, b domain.ProjectBudget) (domain.ProjectBudget, error)
	RecordProjectBudgetEvent(ctx context.Context, ev domain.ProjectBudgetEvent) (domain.ProjectBudgetEvent, error)
	ListProjectBudgetEvents(ctx context.Context, projectID string, limit int) ([]domain.ProjectBudgetEvent, error)

	// Upgrade 31: PopApp Full-Stack Pilot & Reliability Evidence Packs
	CreatePilotEvidenceRun(ctx context.Context, run domain.PilotEvidenceRun) (domain.PilotEvidenceRun, error)
	ListPilotEvidenceRuns(ctx context.Context, projectID, suiteName string, limit int) ([]domain.PilotEvidenceRun, error)
	LatestPilotEvidenceBySuite(ctx context.Context) (map[string]domain.PilotEvidenceRun, error)

	// Upgrade 32: Public Platform Status & Incident Management
	ListPlatformIncidents(ctx context.Context, limit int) ([]domain.PlatformIncident, error)
	GetPlatformIncident(ctx context.Context, incidentID string) (domain.PlatformIncident, error)
	CreatePlatformIncident(ctx context.Context, inc domain.PlatformIncident) (domain.PlatformIncident, error)
	UpdatePlatformIncident(ctx context.Context, inc domain.PlatformIncident) (domain.PlatformIncident, error)
	// Upgrade 33: Durable Rolling-Window Telemetry, Per-Route Latency & Synthetic Journey Probes
	UpsertTelemetryRouteBucket(ctx context.Context, bucket domain.TelemetryRouteBucket) error
	UpsertTelemetryRouteBucketsBatch(ctx context.Context, buckets []domain.TelemetryRouteBucket) error
	QueryRollingSLOReport(ctx context.Context, windowHours int) (domain.RollingSLOWindow, error)
	QueryAllRollingSLOReports(ctx context.Context) ([]domain.RollingSLOWindow, error)
	ListPerRouteTelemetry(ctx context.Context, windowHours int, limit int) ([]domain.RouteLatencySummary, error)
	RecordSyntheticJourneyProbe(ctx context.Context, probe domain.SyntheticJourneyProbe) (domain.SyntheticJourneyProbe, error)
	ListSyntheticJourneyProbes(ctx context.Context, plane string, limit int) ([]domain.SyntheticJourneyProbe, error)
}
