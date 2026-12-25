export type OrgRole = "owner" | "admin" | "developer" | "viewer";

export interface ApiErrorEnvelope {
  error: {
    code: string;
    message: string;
    details?: unknown;
    request_id?: string;
  };
}

export interface User {
  id: string;
  email: string;
  name: string;
  avatar_url?: string;
  created_at: string;
  /** Milestone 1: true when the account has a bcrypt password set. */
  has_password?: boolean;
  /** Milestone 1: true once the user confirmed their email address. */
  email_verified?: boolean;
  email_verified_at?: string | null;
}

export interface OrgMembership {
  org_id: string;
  org_name: string;
  org_slug: string;
  role: OrgRole;
  joined_at: string;
}

export interface AuthSessionResponse {
  token: string;
  user: User;
  memberships: OrgMembership[];
}

export interface Organization {
  id: string;
  name: string;
  slug: string;
  plan: string;
  role?: OrgRole;
  created_at: string;
  updated_at: string;
}

export interface MemberRecord {
  org_id: string;
  user_id: string;
  email: string;
  name: string;
  role: OrgRole;
  joined_at: string;
}

export interface Project {
  id: string;
  org_id: string;
  name: string;
  slug: string;
  region: string;
  platform_version: string;
  status: string;
  created_at: string;
  updated_at: string;
  metadata?: Record<string, unknown>;
  primary_region?: string;
  data_residency?: DataResidency;
}

export type DeploymentStatus = "queued" | "building" | "ready" | "failed" | "rolled_back" | "archived";

export interface Deployment {
  id: string;
  project_id: string;
  target: "cloudflare-workers" | "cloudflare-pages";
  environment: "production" | "preview";
  branch: string;
  commit_sha: string;
  commit_message: string;
  preview_url: string;
  status: DeploymentStatus;
  created_by: string;
  created_at: string;
  finished_at?: string;
  // Batch 7: PR preview environments
  pr_number?: number;
  is_preview?: boolean;
  archived_at?: string;
  // Phase 2 Batch 1: Bundle uploads & eco.json manifests
  bundle_id?: string;
  manifest_json?: Record<string, unknown>;
  bundle_sha256?: string;
  // Upgrade 2: GitHub auto-deploy & branch previews
  git_branch?: string;
  git_commit_sha?: string;
  git_commit_message?: string;
  trigger_source?: "manual" | "github_push" | "github_preview" | "github_pr" | string;
}

export type R2Jurisdiction = "auto" | "eu" | "fedramp";

export interface R2Bucket {
  id: string;
  project_id: string;
  name: string;
  jurisdiction: R2Jurisdiction;
  public_access: boolean;
  custom_domain: string;
  object_count: number;
  total_size_bytes: number;
  created_at: string;
  cors_rules?: R2CORSRule[];
}

export interface R2Object {
  id: string;
  bucket_id: string;
  object_key: string;
  content_type: string;
  size_bytes: number;
  etag: string;
  uploaded_by: string;
  uploaded_at: string;
}

export interface ApplyUpgradeRequest {
  target_version: string;
  strategy: UpgradeStrategy;
  auto_advance?: boolean;
}

export interface PresignResponse {
  upload_url: string;
  method: "PUT";
  expires_at: string;
  object: R2Object;
}

export type DatabaseTier = "nano" | "micro" | "small" | "medium";
export type DatabaseStatus = "provisioning" | "running" | "ready" | "pausing" | "paused" | "resuming" | "branching" | "deleting" | "failed";

export interface DatabaseInstance {
  id: string;
  project_id: string;
  name: string;
  engine: "postgres";
  version: string;
  tier: DatabaseTier;
  region: string;
  status: DatabaseStatus;
  pooling_enabled: boolean;
  storage_gb: number;
  parent_db_id?: string;
  connection_uri: string;
  masked_uri: string;
  created_at: string;
  // Batch 4 lifecycle
  parent_id?: string;
  branch_name?: string;
  branch_point_lsn?: string;
  branch_point_in_time?: string;
  paused_at?: string;
  resumed_at?: string;
  storage_mb?: number;
  last_backup_at?: string;
  wal_lsn?: string;
  job_id?: string;
  // Phase 2 Batch 2: tenant provisioning & regional placement
  provision_mode?: "stub" | "local_postgres";
  tenant_schema?: string;
  failover_region?: string;
  placement_score?: number;
  placement_reason?: string;
  // Production Batch 1 (v1.0.0-rc1): stronger tenant isolation
  isolation_level?: "schema" | "database" | "dedicated_cluster_stub" | string;
  tenant_db?: string;
  tenant_role?: string;
  // Milestone 2: live Neon tenant Postgres
  provider?: "stub" | "local_postgres" | "neon" | string;
  external_project_id?: string;
  external_branch_id?: string;
  neon_region?: string;
  neon_host?: string;
  neon_database?: string;
  neon_role?: string;
}

export type UpgradeChannel = "stable" | "canary" | "candidate" | "lts";
export type UpgradeStrategy = "blue-green" | "canary";
export type UpgradeRunStatus = "pending" | "running" | "paused" | "completed" | "failed" | "rolled_back";

export interface UpgradeRelease {
  version: string;
  channel: UpgradeChannel;
  min_compatible_version: string;
  breaking: boolean;
  summary: string;
  release_notes: string;
  released_at: string;
  // Batch 5 catalog metadata
  changelog?: string[];
  migrations_included?: string[];
  worker_compat_date?: string;
  min_from_version?: string;
  deprecation_notes?: string[];
}

export type PreflightSeverity = "blocker" | "warning" | "info";

export type PreflightCheckName =
  | "version_path"
  | "schema_migrations"
  | "worker_runtime_compat"
  | "r2_bindings"
  | "database_health"
  | "active_deployments"
  | "rollback_snapshot";

export interface PreflightCheck {
  name: string;
  status: "passed" | "warning" | "failed";
  severity?: PreflightSeverity;
  detail: string;
  duration_ms?: number;
  remediation?: string;
  evidence?: Record<string, unknown>;
}

export interface PreflightResult {
  project_id: string;
  current_version: string;
  target_version: string;
  compatible: boolean;
  checks: PreflightCheck[];
  checked_at: string;
}

export type UpgradeStepStatus = "pending" | "running" | "completed" | "paused" | "failed" | "rolled_back" | "skipped";

export type CanaryStage = "preflight" | "snapshot" | "migrate" | "canary_10" | "canary_50" | "rollout_100" | "verify" | "completed";
export type BlueGreenStage = "preflight" | "snapshot" | "migrate" | "green_deploy" | "health_gate" | "traffic_cutover" | "verify" | "completed";
export type UpgradeStage = CanaryStage | BlueGreenStage | "rollback";

export interface UpgradeStep {
  name: string;
  status: UpgradeStepStatus;
  duration_ms: number;
  message: string;
  traffic_percent?: number;
  started_at?: string;
  completed_at?: string;
  logs?: string[];
}

export interface UpgradeHealth {
  error_rate_pct: number;
  p95_latency_ms: number;
  healthy: boolean;
  sampled_at: string;
}

export interface UpgradeRun {
  id: string;
  project_id: string;
  from_version: string;
  to_version: string;
  strategy: UpgradeStrategy;
  status: UpgradeRunStatus;
  steps: UpgradeStep[];
  initiated_by: string;
  started_at: string;
  completed_at?: string;
  auto_advance?: boolean;
  current_stage?: string;
  traffic_percent?: number;
  awaiting_advance?: boolean;
  job_id?: string;
  health?: UpgradeHealth;
  logs?: string[];
}

export interface ProjectUpgradesResponse {
  project_id: string;
  current_version: string;
  runs: UpgradeRun[];
}

// ---------- Batch 2: Cloudflare R2 adapter surface ----------

export type R2StorageClass = "Standard" | "InfrequentAccess";
export type R2LocationHint = "wnam" | "enam" | "weur" | "eeur" | "apac" | "oc";

export interface R2CORSRule {
  id?: string;
  allowed_origins: string[];
  allowed_methods: string[];
  allowed_headers?: string[];
  expose_headers?: string[];
  max_age_seconds?: number;
}

export interface R2CORSResponse {
  bucket_id: string;
  bucket: string;
  rules: R2CORSRule[];
  r2_mode: "stub" | "live";
}

export interface R2BucketUsage {
  bucket_name: string;
  object_count: number;
  payload_bytes: number;
  metadata_bytes: number;
  storage_class: string;
  class_a_ops_estimate: number;
  class_b_ops_estimate: number;
  measured_at: string;
}

export interface R2PublicAccess {
  r2_dev_enabled?: boolean;
  r2_dev_domain?: string;
  custom_domains?: string[];
  [key: string]: unknown;
}

export interface R2BucketUsageResponse {
  bucket_id: string;
  usage: R2BucketUsage;
  public_access?: R2PublicAccess;
  jurisdiction: R2Jurisdiction;
  r2_mode: "stub" | "live";
}

export interface PresignGetResponse {
  download_url: string;
  method: "GET";
  expires_at: string;
  signed_headers: string;
  object_key: string;
  r2_mode: "stub" | "live";
}

export interface SigV4QueryParams {
  "X-Amz-Algorithm": "AWS4-HMAC-SHA256";
  "X-Amz-Credential": string;
  "X-Amz-Date": string;
  "X-Amz-Expires": string;
  "X-Amz-SignedHeaders": string;
  "X-Amz-Signature": string;
}

// ---------- Batch 2: background jobs (NATS JetStream / in-memory bus) ----------

export type JobSubject = "eco.jobs.deployments" | "eco.jobs.upgrades" | "eco.jobs.databases";
export type JobStatus = "queued" | "running" | "completed" | "failed";

export interface JobLogEntry {
  at: string;
  level: string;
  message: string;
}

export interface Job {
  id: string;
  project_id: string;
  subject: JobSubject;
  type: string;
  resource_id: string;
  status: JobStatus;
  attempts: number;
  max_attempts: number;
  payload?: Record<string, unknown>;
  logs: JobLogEntry[];
  last_error?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
}

export interface ProjectJobsResponse {
  project_id: string;
  bus: "nats-jetstream" | "memory" | "disabled" | "demo";
  subjects: JobSubject[];
  jobs: Job[];
}

/** Deployment / database create responses may carry the enqueued background job id (HTTP 202). */
export interface AsyncJobRef {
  job_id?: string;
}

// ---------- Batch 3: persisted R2 config + usage metering ----------

export interface R2BucketConfig {
  bucket_id: string;
  location_hint: string;
  storage_class: string;
  jurisdiction: string;
  cors_rules: R2CORSRule[];
  public_access: boolean;
  r2_dev_enabled: boolean;
  custom_domain: string;
  updated_at: string;
}

export interface R2PublicAccessUpdate {
  public_access?: boolean;
  custom_domain?: string;
}

export interface R2PublicAccessResponse {
  bucket_id: string;
  bucket: string;
  public_access: boolean;
  custom_domain: string;
  r2_public_access: R2PublicAccess;
  config: R2BucketConfig;
  r2_mode: "stub" | "live";
}

export type UsageMeter =
  | "deployment.triggered"
  | "r2.bucket_created"
  | "r2.presign_put"
  | "r2.presign_get"
  | "db.provisioned"
  | "db.branched"
  | "upgrade.applied"
  // Batch 6
  | "deployment.rolled_back"
  | "r2.cors_updated"
  | "r2.public_access_updated"
  | "db.paused"
  | "db.resumed"
  | "upgrade.rolled_back"
  | "env.secret_revealed"
  | "env.keys_rotated"
  | "webhook.delivered"
  | (string & {});

export interface UsageEvent {
  id: string;
  org_id: string;
  project_id: string;
  meter: UsageMeter;
  quantity: number;
  unit: string;
  metadata?: Record<string, unknown>;
  recorded_at: string;
}

export interface UsageMeterTotal {
  meter: UsageMeter;
  events: number;
  quantity: number;
  unit: string;
  unit_price_usd_cents: number;
  estimated_usd_cents: number;
}

export interface UsageSummary {
  scope: "project" | "org";
  scope_id: string;
  total_events: number;
  estimated_total_usd_cents: number;
  estimated_total_usd: number;
  currency: string;
  meters: UsageMeterTotal[];
  generated_at: string;
}

export interface ProjectUsageResponse {
  project_id: string;
  summary: UsageSummary;
  recent_events: UsageEvent[];
  stub_pricing_usd_cents: Record<string, number>;
}

// Batch 6
export interface ProjectUsageQuery {
  meter?: string;
  limit?: number;
}

export interface ProjectUsageResponseBatch6 extends ProjectUsageResponse {
  active_meters?: number;
  known_meters?: string[];
  meter_filter?: string;
  limit?: number;
}

export type JobStatusBatch6 = "queued" | "running" | "completed" | "failed" | "dead_letter";

export interface JobDurabilityFields {
  attempts: number;
  max_attempts: number;
  last_error?: string;
  next_retry_at?: string;
  dead_lettered_at?: string;
  dlq_reason?: string;
}

export interface EnvKeyStatusResponse {
  project_id: string;
  primary_key_version: string;
  available_key_versions: string[];
  counts_by_key_version: Record<string, number>;
  total_env_vars: number;
  pending_rotation: number;
  algorithm: string;
}

export interface EnvKeyRotationResponse {
  project_id: string;
  rotated_count: number;
  already_current_count: number;
  primary_key_version: string;
  failed_ids: string[];
}

export interface OrgUsageResponse {
  org_id: string;
  summary: UsageSummary;
  stub_pricing_usd_cents: Record<string, number>;
}

// ---------- Batch 4: webhooks, observability, DB lifecycle ----------

export interface DatabaseLifecycleFields {
  parent_id?: string;
  branch_name?: string;
  branch_point_lsn?: string;
  branch_point_in_time?: string;
  paused_at?: string;
  resumed_at?: string;
  storage_mb?: number;
  last_backup_at?: string;
  wal_lsn?: string;
}

export interface ProjectSettings {
  slug?: string;
  metadata?: Record<string, unknown>;
}

export type WebhookEventPattern =
  | "*"
  | "deployment.*"
  | "upgrade.*"
  | "deployment.queued"
  | "deployment.ready"
  | "deployment.rolled_back"
  | "upgrade.started"
  | "upgrade.paused"
  | "upgrade.completed"
  | "upgrade.rolled_back";

export interface Webhook {
  id: string;
  project_id: string;
  url: string;
  secret?: string;
  secret_hint?: string;
  events: string[];
  enabled: boolean;
  description?: string;
  created_at: string;
  updated_at: string;
}

export type WebhookDeliveryStatus = "pending" | "delivered" | "failed" | "stubbed";

export interface WebhookDelivery {
  id: string;
  webhook_id: string;
  project_id: string;
  event_type: string;
  payload: Record<string, unknown>;
  status: WebhookDeliveryStatus;
  response_code: number;
  attempts: number;
  error?: string;
  signature?: string;
  mode?: string;
  duration_ms: number;
  created_at: string;
  delivered_at?: string;
}

export interface WebhookListResponse {
  project_id: string;
  webhooks: Webhook[];
  event_catalog: string[];
  delivery_mode: "stub" | "live";
  recent_deliveries: WebhookDelivery[];
}

export type LogLevel = "info" | "warn" | "error";

export interface LogEntry {
  id: string;
  timestamp: string;
  level: LogLevel;
  component: string;
  project_id?: string;
  request_id?: string;
  message: string;
  fields?: Record<string, unknown>;
}

export interface LogsResponse {
  logs: LogEntry[];
  count: number;
  by_level: Record<LogLevel, number>;
  components: string[];
  buffered: number;
  capacity: number;
  project_id?: string;
}

export interface LogQuery {
  level?: string;
  component?: string;
  q?: string;
  limit?: number;
  since?: string;
}

export interface MetricsSnapshot {
  generated_at: string;
  http: {
    total: number;
    by_status_class: Record<string, number>;
    routes: { method: string; route: string; status_class: string; count: number; avg_ms: number }[];
  };
  latency: { count: number; avg_ms: number; p50_ms: number; p95_ms: number; max_ms: number };
  jobs_by_type: Record<string, Record<string, number>>;
  jobs_by_status: Record<string, number>;
  upgrade_runs_by_status: Record<string, number>;
  webhook_deliveries_by_status: Record<string, number>;
  runtime: { goroutines: number; heap_alloc_mb: number; heap_sys_mb: number; gc_cycles: number; go_version: string; uptime_seconds: number };
}

// ---------- Batch 5: auth session, environment variables, audit logs ----------

export type EnvVarEnvironment = "production" | "preview" | "development";

export interface EnvVar {
  id: string;
  project_id: string;
  key: string;
  value: string;
  has_value: boolean;
  masked: boolean;
  key_version: string;
  environment: EnvVarEnvironment;
  is_secret: boolean;
  description: string;
  created_by: string;
  updated_by: string;
  created_at: string;
  updated_at: string;
}

export interface EnvVarListResponse {
  env_vars: EnvVar[];
  environment: string;
  encryption: { algorithm: string; key_version: string };
}

export interface EnvVarRevealResponse {
  id: string;
  key: string;
  environment: EnvVarEnvironment;
  is_secret: boolean;
  value: string;
  key_version: string;
}

export interface EnvVarInput {
  key?: string;
  value?: string;
  environment?: EnvVarEnvironment;
  is_secret?: boolean;
  description?: string;
}

export interface AuditLogEntry {
  id: string;
  org_id: string;
  project_id?: string;
  actor_id: string;
  actor_user_id?: string;
  actor_email?: string;
  action: string;
  resource_type: string;
  resource_id: string;
  summary?: string;
  metadata?: Record<string, unknown>;
  request_id?: string;
  created_at: string;
}

export interface AuditLogQuery {
  action?: string;
  resource_type?: string;
  actor?: string;
  limit?: number;
}

export interface AuditLogResponse {
  audit_logs: AuditLogEntry[];
  count: number;
  scope: "org" | "project";
  scope_id: string;
}

// ---------- Batch 7: Personal Access Tokens, DB Backups, Git Integration & PR Previews ----------

export interface APIToken {
  id: string;
  user_id: string;
  org_id?: string;
  name: string;
  token_prefix: string;
  scopes: string[];
  expires_at?: string;
  last_used_at?: string;
  revoked_at?: string;
  created_at: string;
}

export interface CreateAPITokenResponse {
  token: APIToken;
  plaintext_token: string;
}

export interface DatabaseBackup {
  id: string;
  database_id: string;
  project_id: string;
  label: string;
  status: "creating" | "completed" | "restoring" | "failed";
  size_mb: number;
  wal_lsn: string;
  backup_type: "manual" | "scheduled" | "pre_upgrade";
  created_by: string;
  created_at: string;
  completed_at?: string;
  // Phase 2 Batch 2: WAL-style physical backup metadata & verification
  wal_start_lsn?: string;
  wal_end_lsn?: string;
  archive_uri?: string;
  checksum_sha256?: string;
  storage_mode?: "stub" | "local_fs";
  verified_at?: string;
  // Production Batch 1 (v1.0.0-rc1): backup format & retention
  backup_format?: "logical_sql" | "pg_basebackup_stub" | string;
  retention_days?: number;
}

export interface BackupRestoreDryRunCheck {
  name: string;
  status: "pass" | "warn" | "fail";
  detail: string;
}

export interface BackupRestoreDryRunResult {
  safe_to_restore: boolean;
  backup_id: string;
  database_id: string;
  backup_format: string;
  isolation_level: string;
  wal_start_lsn: string;
  wal_end_lsn: string;
  estimated_rto_seconds: number;
  checks: BackupRestoreDryRunCheck[];
}

export interface BackupVerifyResponse {
  backup: DatabaseBackup;
  verified: boolean;
  checksum_match: boolean;
  details?: string;
}

export interface DatabaseBackupsResponse {
  database_id: string;
  last_backup_at?: string;
  backups: DatabaseBackup[];
  count: number;
}

export type GitProvider = "github" | "gitlab" | "origin";

export interface GitConnection {
  id: string;
  project_id: string;
  org_id?: string;
  provider: GitProvider;
  repo_owner: string;
  repo_name: string;
  default_branch: string;
  production_branch?: string;
  webhook_secret_prefix?: string;
  webhook_secret_masked?: string;
  auto_deploy: boolean;
  auto_deploy_enabled?: boolean;
  pr_previews: boolean;
  preview_deploys_enabled?: boolean;
  last_delivery_id?: string;
  last_delivery_status?: string;
  last_commit_sha?: string;
  last_commit_message?: string;
  last_branch?: string;
  last_pushed_at?: string;
  last_sync_at?: string;
  created_at: string;
  updated_at: string;
}

export interface GitConnectionResponse {
  connected: boolean;
  connection: GitConnection | null;
  webhook_url: string;
  webhook_secret?: string;
}

export type GitHubWebhookDeliveryStatus = "processed" | "ignored" | "quota_exceeded" | "failed" | "ping";

export interface GitHubWebhookDelivery {
  id: string;
  project_id: string;
  org_id: string;
  delivery_id: string;
  event_type: string;
  branch?: string;
  commit_sha?: string;
  commit_message?: string;
  pusher?: string;
  status: GitHubWebhookDeliveryStatus;
  deployment_id?: string;
  preview_url?: string;
  error_message?: string;
  created_at: string;
}

export interface GitHubWebhookDeliveriesResponse {
  deliveries: GitHubWebhookDelivery[];
  count: number;
}

export interface TestGitWebhookResponse {
  ok: boolean;
  status: string;
  reason?: string;
  delivery?: GitHubWebhookDelivery;
  deployment?: Deployment;
  job_id?: string;
}

export interface PreviewsResponse {
  previews: Deployment[];
  count: number;
  active_count: number;
  archived_count: number;
}

// ---------- Batch 8: Billing & Multi-Region Readiness ----------

export interface BillingPlan {
  id: string;
  name: string;
  monthly_base_cents: number;
  included_quotas: Record<string, number>;
  overage_rates: Record<string, number>;
  features: string[];
  is_public: boolean;
  created_at: string;
}

export type SubscriptionStatus = "active" | "past_due" | "canceled";

export interface OrgSubscription {
  id: string;
  org_id: string;
  plan_id: string;
  status: SubscriptionStatus;
  billing_email: string;
  current_period_start: string;
  current_period_end: string;
  created_at: string;
  updated_at: string;
}

export interface QuotaUsage {
  meter: string;
  included: number;
  used: number;
  overage: number;
  utilization_pct: number;
  overage_rate_cents: number;
  overage_cost_cents: number;
  status: "ok" | "warning" | "exceeded";
}

export interface OrgSubscriptionResponse {
  subscription: OrgSubscription;
  plan: BillingPlan;
  quotas: QuotaUsage[];
  estimated_overage_cents: number;
  estimated_total_cents: number;
  warnings?: string[];
}

export interface InvoiceLineItem {
  code: string;
  description: string;
  meter?: string;
  quantity: number;
  included?: number;
  billable_units: number;
  unit_price_cents: number;
  amount_cents: number;
}

export type InvoiceStatus = "draft" | "issued" | "paid" | "void";

export interface Invoice {
  id: string;
  org_id: string;
  subscription_id?: string;
  invoice_number: string;
  period_start: string;
  period_end: string;
  status: InvoiceStatus;
  subtotal_cents: number;
  overage_cents: number;
  total_cents: number;
  currency: string;
  line_items: InvoiceLineItem[];
  issued_at?: string;
  paid_at?: string;
  created_at: string;
}

export type RegionProvider = "cloudflare" | "hybrid" | "self-hosted";
export type RegionJurisdiction = "GLOBAL" | "US" | "EU" | "AF" | "APAC";
export type DataResidency = "any" | "us" | "eu" | "af" | "apac";

export interface Region {
  code: string;
  display_name: string;
  provider: RegionProvider;
  jurisdiction: RegionJurisdiction;
  capabilities: string[];
  status: "active" | "degraded" | "planned";
  latency_tier: string;
  created_at: string;
}

export interface RegionPlacementItem {
  kind: "database" | "r2_bucket";
  id: string;
  name: string;
  location: string;
  compliant: boolean;
}

export interface ProjectRegionPolicy {
  project_id: string;
  primary_region: string;
  data_residency: DataResidency;
  allowed_regions: Region[];
  placement: RegionPlacementItem[];
}

export interface DeploymentBundle {
  id: string;
  deployment_id: string;
  project_id: string;
  filename: string;
  content_type: string;
  size_bytes: number;
  sha256_checksum: string;
  manifest_json: Record<string, unknown>;
  warnings?: string[];
  created_by: string;
  created_at: string;
}

export interface CloudflareCheck {
  name: string;
  status: "pass" | "warn" | "fail" | "stub" | "skipped";
  detail?: string;
  message: string;
  latency_ms?: number;
}

export interface CloudflareStatusReport {
  status: "stub_ready" | "live_ready" | "live_misconfigured";
  r2_mode: "stub" | "live";
  deploy_mode: "stub" | "live";
  configured: boolean;
  account_id_masked: string;
  api_token_configured: boolean;
  r2_s3_keys_configured: boolean;
  missing_env_vars: string[];
  checks: CloudflareCheck[];
  checked_at: string;
}

export interface CloudflareVerifyResult extends CloudflareStatusReport {
  verified: boolean;
  ready_for_live?: boolean;
  token_status: "stub_skipped" | "active" | "invalid" | "error" | "missing_credentials";
  token_id?: string;
  error_code?: string;
}

// Phase 2 Batch 2: Regional Workload Placement Advisor
export type PlacementWorkloadType = "postgres" | "r2" | "workers";

export interface PlacementCandidate {
  region_code: string;
  display_name: string;
  provider: string;
  jurisdiction: string;
  status: string;
  latency_tier: string;
  capabilities: string[];
  score: number;
  eligible: boolean;
  reason: string;
}

export interface PlacementDecision {
  project_id: string;
  workload_type: PlacementWorkloadType;
  data_residency: DataResidency;
  primary_region: string;
  selected_region: string;
  failover_region: string;
  score: number;
  reason: string;
  candidates: PlacementCandidate[];
}

// Phase 2 Batch 3: Payment Processor Stub, TOTP MFA, Org SSO & PAT Scopes
export type PATScope =
  | "*"
  | "read:all"
  | "read:projects"
  | "write:deployments"
  | "write:databases"
  | "write:storage"
  | "write:env"
  | "admin:billing"
  | "admin:security";

export interface PaymentCustomer {
  id: string;
  org_id: string;
  provider: string;
  external_customer_id: string;
  email: string;
  default_payment_method: string;
  created_at: string;
  updated_at: string;
}

export interface CheckoutSession {
  id: string;
  org_id: string;
  invoice_id: string;
  provider: string;
  external_session_id: string;
  status: "open" | "completed" | "expired";
  amount_cents: number;
  currency: string;
  checkout_url: string;
  completed_at?: string;
  created_at: string;
}

export interface CheckoutCreateResponse {
  session: CheckoutSession;
  customer: PaymentCustomer;
}

export interface CheckoutCompleteResponse {
  session: CheckoutSession;
  invoice: Invoice;
  signature?: string;
  stub_mode: boolean;
}

export interface MFAStatus {
  enabled: boolean;
  enrolled: boolean;
  recovery_codes_remaining: number;
  enrolled_at?: string;
  verified_at?: string;
}

export interface MFAEnrollResponse {
  secret: string;
  otpauth_uri: string;
  recovery_codes: string[];
  enabled: boolean;
}

export interface MFAVerifyResponse {
  enabled: boolean;
  enrolled: boolean;
  verified_at?: string;
  recovery_codes_remaining: number;
  used_recovery_code?: boolean;
}

export interface MFARegenerateRecoveryCodesResponse {
  recovery_codes: string[];
  recovery_codes_remaining: number;
}

export interface OrgSSOConfig {
  configured: boolean;
  id?: string;
  org_id: string;
  provider?: "oidc" | "saml";
  issuer_url?: string;
  client_id?: string;
  client_secret_configured: boolean;
  sso_domains: string[];
  enforced: boolean;
  enabled: boolean;
  updated_at?: string;
}

export interface SSOAuthorizeResponse {
  redirect_url: string;
  state: string;
  provider: "oidc" | "saml";
  org_id: string;
  issuer_url: string;
  stub_mode: boolean;
}

// Phase 2 Batch 4: Durable Observability Logs & Metric Rollups
export interface ObservabilityMetricRollup {
  id: string;
  bucket_start: string;
  window_minutes: number;
  total_requests: number;
  status_2xx: number;
  status_4xx: number;
  status_5xx: number;
  p95_latency_ms: number;
  jobs_completed: number;
  jobs_failed: number;
  jobs_dead_lettered: number;
  created_at: string;
}

export interface ObservabilityMetricsHistoryResponse {
  rollups: ObservabilityMetricRollup[];
  count: number;
  backend: string;
}

export interface ObservabilityMetricsSnapshotResponse {
  rollup: ObservabilityMetricRollup;
  backend: string;
}

export interface ObservabilityLogPruneResponse {
  deleted_count: number;
  retention_days: number;
  cutoff: string;
}

// Production Batch 2 (v1.0.0): Durable Observability Retention & Pruning Policies
export interface ObservabilityRetentionPolicy {
  org_id: string;
  log_retention_days: number;
  metric_retention_days: number;
  auto_prune_enabled: boolean;
  prune_interval_minutes: number;
  last_pruned_at?: string | null;
  updated_at: string;
}

export interface ObservabilityRetentionPolicyResponse {
  policy: ObservabilityRetentionPolicy;
  backend: string;
}

export interface ObservabilityOrgPruneResponse {
  org_id: string;
  pruned_logs: number;
  pruned_metrics: number;
  log_retention_days: number;
  metric_retention_days: number;
  log_cutoff: string;
  metric_cutoff: string;
  pruned_at: string;
  policy: ObservabilityRetentionPolicy;
}

// ---------- Milestone 1: real sign-up, email verification & password reset ----------
export interface SignupRequest {
  email: string;
  name: string;
  password: string;
  org_name?: string;
  turnstile_token?: string;
}

export interface SignupResponse extends AuthSessionResponse {
  org: Organization;
  project: Project;
  verification_sent: boolean;
  /** Present when the verification email could not be delivered at signup time. */
  verification_error?: string;
  /** Only present when the API runs without RESEND_API_KEY (dev log mailer). */
  verification_preview_token?: string;
}

export interface VerifyEmailResponse {
  verified: boolean;
  already_verified?: boolean;
  user: User;
}

export interface ResendVerificationResponse {
  verification_sent: boolean;
  already_verified: boolean;
  delivery_error?: string;
  verification_preview_token?: string;
}

export interface ForgotPasswordResponse {
  ok: boolean;
  message: string;
  /** Only present in dev log-mailer mode and only when the account exists. */
  reset_preview_token?: string;
}

export interface ResetPasswordResponse {
  ok: boolean;
  password_reset: boolean;
  sessions_revoked: boolean;
}

// Milestone 2: database connection strings (masked unless reveal=true)
export interface DatabaseConnectionInfo {
  database_id: string;
  name: string;
  provider: string;
  neon_region?: string;
  host?: string;
  database?: string;
  role?: string;
  pooled_uri: string;
  direct_uri: string;
  masked_pooled_uri: string;
  masked_direct_uri: string;
  revealed: boolean;
  pooling_enabled: boolean;
  external_project_id?: string;
  external_branch_id?: string;
}

export interface DatabaseProvisionerStatus {
  mode: "stub" | "live" | string;
  requested_mode: string;
  provider: string;
  live: boolean;
  api_key_set: boolean;
  default_region: string;
  regions: string[];
  org_id_set: boolean;
  note?: string;
  probe?: { reachable: boolean; project_count: number; latency_ms: number; error?: string };
}

// ---------- Milestone 3: Real Billing & Payments (Stripe + East Africa Mobile Money) ----------

export type BillingProvider = "stub" | "stripe" | "flutterwave";
export type BillingCurrency = "USD" | "TZS" | "KES" | "UGX";
export type BillingPaymentStatus = "pending" | "succeeded" | "failed" | "canceled";

export interface MobileMoneyNetwork {
  country: string;
  currency: BillingCurrency;
  network: string;
  label: string;
}

export interface BillingProviderState {
  org_id: string;
  billing_provider: BillingProvider;
  external_customer_id: string;
  external_subscription_id: string;
  payment_channel: "card" | "mobile_money";
  currency: BillingCurrency;
  updated_at?: string;
}

export interface BillingPlanPricing {
  plan_id: string;
  name: string;
  monthly_base_cents: number;
  prices: Record<string, { amount_minor: number; amount: number }>;
}

export interface BillingProvidersResponse {
  billing_mode: "live" | "stub";
  configured_mode?: string;
  stripe_enabled: boolean;
  mobile_money_enabled: boolean;
  mobile_money_currencies: string[];
  mobile_money_networks: MobileMoneyNetwork[];
  plans: BillingPlanPricing[];
  billing_state: BillingProviderState;
  stripe_customer_exists: boolean;
  portal_available: boolean;
  current_plan_id: string;
  subscription_status?: string;
}

export interface BillingPayment {
  id: string;
  org_id: string;
  provider: BillingProvider;
  payment_channel: "card" | "mobile_money";
  plan_id: string;
  amount_cents: number;
  currency: BillingCurrency;
  status: BillingPaymentStatus;
  external_ref: string;
  checkout_url: string;
  phone_number: string;
  network: string;
  created_at: string;
  updated_at: string;
}

export interface PlanCheckoutRequest {
  plan_id: string;
  provider: BillingProvider;
  currency?: BillingCurrency;
  phone_number?: string;
  network?: string;
  success_url?: string;
  cancel_url?: string;
}

export interface PlanCheckoutResponse {
  billing_mode: "live" | "stub";
  provider: BillingProvider;
  simulated: boolean;
  payment: BillingPayment;
  checkout_url: string;
  status: BillingPaymentStatus;
  tx_ref?: string;
  flw_ref?: string;
  flow?: string;
  message?: string;
}

export interface BillingPortalResponse {
  billing_mode: "live" | "stub";
  portal_url: string;
  available: boolean;
  message?: string;
}

// ---------- Milestone 4: custom domains & branded URLs ----------
export type CustomDomainTargetType = "worker" | "console" | "r2";
export type CustomDomainSSLStatus = "pending" | "active" | "failed";

export interface DNSRecord {
  type: string;
  name: string;
  value: string;
}

export interface CustomDomain {
  id: string;
  project_id: string;
  hostname: string;
  target_type: CustomDomainTargetType;
  verification_token: string;
  cname_target: string;
  dns_verified: boolean;
  ssl_status: CustomDomainSSLStatus;
  cloudflare_hostname_id: string;
  last_error: string;
  last_checked_at?: string | null;
  worker_script_name?: string;
  worker_route_status?: CustomDomainWorkerRouteStatus;
  worker_domain_id?: string;
  worker_routed_at?: string | null;
  worker_route_error?: string;
  created_at: string;
  updated_at: string;
  txt_record: DNSRecord;
  cname_record: DNSRecord;
}

export interface CustomDomainListResponse {
  domains: CustomDomain[];
  custom_domain_mode: "live" | "stub";
  app_domain: string;
  default_cname_target?: string;
}

export interface CustomDomainCreateResponse {
  domain: CustomDomain;
  txt_record: DNSRecord;
  cname_record: DNSRecord;
  custom_domain_mode: "live" | "stub";
}

export interface CustomDomainVerifyResponse {
  domain: CustomDomain;
  verified: boolean;
  txt_matched: boolean;
  cname_matched: boolean;
  observed_txt: string[];
  observed_cname: string;
  ssl_status: CustomDomainSSLStatus;
  message: string;
  txt_record: DNSRecord;
  cname_record: DNSRecord;
}

// ---------- Upgrade 3: Live Worker Logs, Metrics & Custom Domain Routing ----------
export type CustomDomainWorkerRouteStatus = "pending" | "active" | "failed";

export interface CustomDomainBindWorkerResponse {
  domain: CustomDomain;
  worker_routing_mode: "live" | "stub";
}

export type WorkerMetricsWindow = "1h" | "24h" | "7d";

export interface WorkerMetricsBucket {
  timestamp: string;
  requests: number;
  errors: number;
  subrequests: number;
  cpu_time_p50_ms: number;
  cpu_time_p99_ms: number;
  duration_p50_ms: number;
  duration_p99_ms: number;
}

export interface WorkerMetricsTotals {
  requests: number;
  errors: number;
  error_rate: number;
  subrequests: number;
  cpu_time_p50_ms: number;
  cpu_time_p99_ms: number;
  duration_p50_ms: number;
  duration_p99_ms: number;
}

export interface WorkerMetricsResponse {
  project_id: string;
  worker_name: string;
  worker_url: string;
  window: WorkerMetricsWindow;
  source: "cloudflare_live" | "stub";
  warning?: string;
  totals: WorkerMetricsTotals;
  series: WorkerMetricsBucket[];
  generated_at: string;
}

export type WorkerRuntimeLogLevel = "info" | "warn" | "error";
export type WorkerRuntimeLogSource = "cloudflare_edge" | "deployment" | "webhook" | "routing" | "runtime";

export interface WorkerRuntimeLog {
  id: string;
  project_id: string;
  org_id: string;
  worker_name: string;
  level: WorkerRuntimeLogLevel;
  source: WorkerRuntimeLogSource;
  message: string;
  method: string;
  path: string;
  status_code: number;
  duration_ms: number;
  ray_id: string;
  created_at: string;
}

export interface WorkerRuntimeLogsResponse {
  logs: WorkerRuntimeLog[];
  total: number;
  project_id: string;
  worker_name: string;
  worker_url: string;
  mode: "live" | "stub";
  source: "cloudflare_live" | "stub";
}

export interface WorkerProbeResponse {
  log: WorkerRuntimeLog;
  worker_url: string;
  target_url: string;
  mode: "live" | "stub";
}

// ---------- Upgrade 4: Production hardening, auth config & security alerts ----------

export interface OAuthProvidersConfig {
  github: boolean;
  google: boolean;
}

export interface AuthConfig {
  demo_login_enabled: boolean;
  signup_enabled: boolean;
  email_delivery_mode: "resend_live" | "log";
  oauth_providers?: OAuthProvidersConfig;
  turnstile_enabled?: boolean;
  turnstile_site_key?: string;
}

export interface OAuthExchangeResponse extends AuthSessionResponse {
  org?: Organization;
  project?: Project;
  is_new?: boolean;
}

export interface SecurityRateLimits {
  auth_per_min: number;
  api_per_min: number;
  webhook_per_min: number;
}

export interface SecurityPosture {
  demo_login_enabled: boolean;
  quota_enforcement_enabled: boolean;
  rate_limit_enabled: boolean;
  rate_limits: SecurityRateLimits;
  encryption_configured: boolean;
  jwt_secret_strong: boolean;
  cors_restricted: boolean;
  email_delivery_mode: "resend_live" | "log" | string;
  turnstile_enabled?: boolean;
}

export interface SecurityCheck {
  key: string;
  label: string;
  status: "pass" | "warn" | "fail";
  detail: string;
  remediation: string;
}

export interface OrgSecurityPolicy {
  org_id: string;
  alert_email: string;
  alert_webhook_url: string;
  notify_on_rate_limit: boolean;
  notify_on_auth_failures: boolean;
  notify_on_quota_exceeded: boolean;
  require_verified_email: boolean;
  updated_at?: string;
}

export type SecurityAlertSeverity = "info" | "warning" | "critical";
export type SecurityAlertCategory = "rate_limit" | "auth_lockout" | "quota" | "webhook_auth" | "config" | "test";

export interface SecurityAlert {
  id: string;
  org_id: string;
  severity: SecurityAlertSeverity;
  category: SecurityAlertCategory;
  title: string;
  message: string;
  metadata?: Record<string, unknown>;
  acknowledged_at?: string;
  acknowledged_by?: string;
  created_at: string;
}

export interface SecurityOverview {
  score: number;
  grade: string;
  posture: SecurityPosture;
  checks: SecurityCheck[];
  policy: OrgSecurityPolicy;
  unacknowledged_alerts: number;
}

export interface SecurityAlertsListResponse {
  alerts: SecurityAlert[];
  unacknowledged_count: number;
}

export interface SendTestAlertResponse {
  alert: SecurityAlert;
  dispatched: {
    email: boolean;
    webhook: boolean;
  };
}

// ---------- Upgrade 7: Deeply Wired "Migrate from Vercel & Supabase" Engine & Wizard ----------

export type MigrationSourcePlatform = "vercel_supabase" | "vercel" | "supabase";
export type MigrationRunStatus = "in_progress" | "completed";

export interface MigrationRun {
  id: string;
  org_id: string;
  project_id: string;
  source_platform: MigrationSourcePlatform;
  status: MigrationRunStatus;
  steps: Record<string, unknown>;
  target_database_id: string;
  target_bucket_id: string;
  target_domain_id: string;
  imported_env_count: number;
  verified_table_count: number;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface MigrationSnapshot {
  git_connection: {
    connected: boolean;
    provider?: string;
    repo_owner?: string;
    repo_name?: string;
    default_branch?: string;
    production_branch?: string;
    auto_deploy?: boolean;
  };
  env_var_count: number;
  env_vars_by_environment: Record<string, number>;
  databases: Array<{
    id: string;
    name: string;
    engine: string;
    version: string;
    region: string;
    status: string;
    masked_uri: string;
  }>;
  buckets: Array<{
    id: string;
    name: string;
    jurisdiction: string;
    public_access: boolean;
    object_count: number;
    total_size_bytes: number;
  }>;
  latest_deployment: {
    id: string;
    status: string;
    environment: string;
    preview_url: string;
    branch?: string;
    created_at: string;
  } | null;
  domains: Array<{
    id: string;
    hostname: string;
    dns_verified: boolean;
    ssl_status: string;
    worker_route_status: string;
    worker_script_name?: string;
  }>;
}

export interface MigrationReadiness {
  git_connected: boolean;
  env_imported: boolean;
  step1_ready: boolean;
  db_verified: boolean;
  storage_verified: boolean;
  cutover_verified: boolean;
  completed_steps: number;
  total_steps: number;
  percent: number;
}

export interface MigrationStateResponse {
  migration_run: MigrationRun;
  snapshot: MigrationSnapshot;
  readiness: MigrationReadiness;
}

export interface MigrationRemapHint {
  key: string;
  category: "supabase_db" | "supabase_auth" | "supabase_storage" | "vercel_runtime";
  severity: "replace" | "remap" | "info";
  advice: string;
  target_hint?: string;
}

export interface MigrationParsedEnvItem {
  line_number: number;
  key: string;
  masked_value: string;
  value_length: number;
  suggested_secret: boolean;
  remap_hint?: MigrationRemapHint;
}

export interface MigrationSkippedEnvLine {
  line_number: number;
  reason: string;
  preview: string;
}

export interface MigrationEnvImportResponse {
  dry_run: boolean;
  environment: "production" | "preview" | "development";
  items: MigrationParsedEnvItem[];
  skipped: MigrationSkippedEnvLine[];
  remap_hints: MigrationRemapHint[];
  duplicates?: string[];
  imported_count: number;
  updated_count: number;
  unchanged_keys: string[];
  migration_run?: MigrationRun;
}

export interface MigrationTableStat {
  name: string;
  estimated_rows: number;
}

export interface MigrationDBInspection {
  mode: "live" | "simulated";
  reachable: boolean;
  database_name?: string;
  server_version?: string;
  tables: MigrationTableStat[];
  table_count: number;
  total_estimated_rows: number;
  extensions: Array<{ name: string; version: string }>;
  supabase_schemas?: string[];
  warnings?: string[];
  note?: string;
}

export interface MigrationTableParityDiff {
  matched_tables: Array<{
    table: string;
    source_rows: number;
    target_rows: number;
    row_delta: number;
    parity_ok: boolean;
  }>;
  missing_in_target: string[];
  extra_in_target: string[];
  parity_percent: number;
}

export interface MigrationVerifyPostgresResponse {
  target_database: {
    id: string;
    name: string;
    engine: string;
    version: string;
    region: string;
    status: string;
    masked_uri: string;
  };
  target_inspection: MigrationDBInspection;
  source_inspection?: MigrationDBInspection | null;
  parity_diff?: MigrationTableParityDiff | null;
  commands: Record<string, string>;
  migration_run: MigrationRun;
}

export interface MigrationVerifyStorageResponse {
  bucket: {
    id: string;
    name: string;
    jurisdiction: string;
    public_access: boolean;
    object_count: number;
    total_size_bytes: number;
  };
  r2_mode: string;
  sample_keys: string[];
  commands: Record<string, string>;
  migration_run: MigrationRun;
}

export interface MigrationVerifyCutoverResponse {
  cutover_ready: boolean;
  deployment_ready: boolean;
  domain_ready: boolean;
  deployment: {
    id: string;
    status: string;
    environment: string;
    preview_url: string;
    created_at: string;
  } | null;
  domain: {
    id: string;
    hostname: string;
    dns_verified: boolean;
    ssl_status: string;
    worker_route_status: string;
    cname_target: string;
  } | null;
  probe: {
    ran: boolean;
    url: string;
    healthy: boolean;
    status_code: number;
    latency_ms: number;
    error?: string;
  };
  rollback_checklist: string[];
  migration_run: MigrationRun;
}

// Upgrade 12: In-Browser SQL Editor & Table Explorer (SQL Studio)
export interface SQLColumnInfo {
  name: string;
  data_type: string;
  is_nullable: boolean;
  column_default?: string;
  is_primary_key: boolean;
}

export interface SQLTableInfo {
  schema: string;
  name: string;
  type: "BASE TABLE" | "VIEW" | string;
  row_estimate: number;
  columns: SQLColumnInfo[];
}

export interface SQLSchemaResponse {
  database_id: string;
  mode: "live" | "demo";
  schemas: string[];
  tables: SQLTableInfo[];
}

export interface SQLTableRowsResponse {
  database_id: string;
  schema: string;
  table: string;
  columns: string[];
  rows: Record<string, unknown>[];
  row_count: number;
  total_estimate: number;
  limit: number;
  offset: number;
  duration_ms: number;
  mode: "live" | "demo";
}

export interface SQLQueryRequest {
  sql: string;
  read_only?: boolean;
  max_rows?: number;
}

export interface SQLQueryResponse {
  database_id: string;
  mode: "live" | "demo";
  read_only: boolean;
  columns: string[];
  rows: Record<string, unknown>[];
  row_count: number;
  truncated: boolean;
  command_tag: string;
  duration_ms: number;
}

export interface SQLSavedQuery {
  id: string;
  project_id: string;
  database_id: string;
  name: string;
  query_sql: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface SQLQueryHistoryEntry {
  id: string;
  project_id: string;
  database_id: string;
  user_id: string;
  user_email: string;
  query_sql: string;
  read_only: boolean;
  row_count: number;
  duration_ms: number;
  status: "ok" | "error" | string;
  error_message?: string;
  created_at: string;
}

// ==========================================
// Upgrade 13: One-Click Starter Templates
// ==========================================

export type StarterTemplateCategory = "api" | "fullstack" | "storage" | "automation";

export interface StarterTemplate {
  id: string;
  name: string;
  tagline: string;
  description: string;
  category: StarterTemplateCategory | string;
  stack: string[];
  includes_database: boolean;
  includes_bucket: boolean;
  database_name?: string;
  bucket_name?: string;
  bucket_public: boolean;
  env_var_keys: string[];
  estimated_seconds: number;
  highlights?: string[];
  worker_script_preview: string;
}

export interface StarterTemplateCatalogResponse {
  templates: StarterTemplate[];
  count: number;
  deploy_adapter_mode?: string;
  categories?: string[];
}

export interface StarterTemplateDeployRequest {
  template_id: string;
  project_name?: string;
  project_slug?: string;
  environment?: "production" | "preview";
}

export interface StarterTemplateStep {
  key: string;
  label: string;
  status: "completed" | "skipped" | "failed" | string;
  detail?: string;
}

export interface StarterTemplateEnvVarSummary {
  id: string;
  key: string;
  environment: string;
  is_secret: boolean;
  key_version: string;
}

export interface TemplateLaunch {
  id: string;
  org_id: string;
  project_id: string;
  template_id: string;
  template_name: string;
  deployment_id: string;
  database_id: string;
  bucket_id: string;
  live_url: string;
  created_by: string;
  created_at: string;
  project_name?: string;
  project_slug?: string;
}

export interface StarterTemplateDeployResponse {
  template: StarterTemplate;
  project: Project;
  deployment: Deployment;
  database: DatabaseInstance | null;
  bucket: R2Bucket | null;
  env_vars_created: StarterTemplateEnvVarSummary[];
  live_url: string;
  steps: StarterTemplateStep[];
  launch: TemplateLaunch;
  adapter_mode?: string;
  build_logs?: string[];
}

// Upgrade 14: Live Log Streaming (SSE) & Automatic Downtime / 5xx Alerts
export interface LiveLogEvent {
  id: string;
  project_id: string;
  timestamp: string;
  level: "info" | "warn" | "error" | string;
  source: string;
  message: string;
  status_code?: number;
  duration_ms?: number;
  method?: string;
  path?: string;
  request_id?: string;
  fields?: Record<string, unknown>;
}

export interface UptimeMonitor {
  id: string;
  project_id: string;
  name: string;
  target_url: string;
  check_interval_sec: number;
  timeout_ms: number;
  expected_status: number;
  alert_email: string;
  alert_webhook_url: string;
  consecutive_failures_threshold: number;
  consecutive_failures: number;
  enabled: boolean;
  last_status: "pending" | "up" | "down" | string;
  last_http_status: number;
  last_latency_ms: number;
  last_error: string;
  last_checked_at?: string | null;
  last_alerted_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface UptimeIncident {
  id: string;
  monitor_id: string;
  project_id: string;
  monitor_name?: string;
  target_url?: string;
  status: "open" | "resolved" | string;
  reason: "5xx_error" | "unexpected_status" | "network_error" | "timeout" | string;
  http_status: number;
  error_message: string;
  alert_delivered_email: boolean;
  alert_delivered_webhook: boolean;
  opened_at: string;
  resolved_at?: string | null;
}

export interface UptimeMonitorCheckResult {
  monitor_id: string;
  healthy: boolean;
  status: "up" | "down" | string;
  http_status: number;
  latency_ms: number;
  reason?: string;
  error?: string;
  checked_at: string;
}

export interface UptimeMonitorsResponse {
  monitors: UptimeMonitor[];
  total: number;
  project_id: string;
}

export interface UptimeMonitorCheckResponse {
  monitor: UptimeMonitor;
  check: UptimeMonitorCheckResult;
  incident?: UptimeIncident | null;
}

export interface UptimeIncidentsResponse {
  incidents: UptimeIncident[];
  total: number;
  open_count: number;
  project_id: string;
}

// Upgrade 15: Real Git-to-Build Pipeline with Live Build Logs (SSE) & PR Previews
export type BuildFramework =
  | "auto"
  | "nextjs"
  | "vite"
  | "astro"
  | "hono"
  | "cloudflare-worker"
  | "node-api"
  | "static";

export interface ProjectBuildConfig {
  project_id: string;
  framework: BuildFramework | string;
  root_directory: string;
  install_command: string;
  build_command: string;
  output_directory: string;
  entry_file: string;
  node_version: string;
  auto_detect: boolean;
  pr_comments_enabled: boolean;
  updated_at: string;
}

export interface BuildRun {
  id: string;
  project_id: string;
  deployment_id?: string;
  repo_url?: string;
  branch: string;
  commit_sha?: string;
  pr_number?: number;
  trigger_source: string;
  framework: string;
  status: "queued" | "running" | "succeeded" | "failed" | "cancelled" | string;
  install_command?: string;
  build_command?: string;
  output_directory?: string;
  duration_ms: number;
  preview_url?: string;
  pr_comment_url?: string;
  error_message?: string;
  started_at?: string | null;
  finished_at?: string | null;
  created_at: string;
}

export interface BuildRunLog {
  id: number;
  build_id: string;
  seq: number;
  step: "clone" | "detect" | "install" | "build" | "deploy" | "pr-comment" | string;
  stream: "stdout" | "stderr" | "system" | string;
  line: string;
  created_at: string;
}

export interface BuildConfigResponse {
  config: ProjectBuildConfig;
}

export interface BuildRunsResponse {
  builds: BuildRun[];
  count: number;
}

export interface BuildRunDetailResponse {
  build: BuildRun;
  logs: BuildRunLog[];
}

export interface TriggerBuildRequest {
  repo_url?: string;
  branch?: string;
  commit_sha?: string;
  pr_number?: number;
  trigger_source?: string;
  inline_starter?: boolean;
}

export * from "./baas";
export * from "./sites";
export * from "./automation";
