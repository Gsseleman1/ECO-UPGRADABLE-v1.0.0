import type {
  User,
  UsageEvent,
  UsageSummary,
  ApiErrorEnvelope,
  AuthSessionResponse,
  SignupRequest,
  SignupResponse,
  VerifyEmailResponse,
  ResendVerificationResponse,
  ForgotPasswordResponse,
  ResetPasswordResponse,
  DatabaseConnectionInfo,
  DatabaseProvisionerStatus,
  BillingProvidersResponse,
  BillingPayment,
  BillingProviderState,
  PlanCheckoutRequest,
  PlanCheckoutResponse,
  BillingPortalResponse,
  DatabaseInstance,
  SQLSchemaResponse,
  SQLTableRowsResponse,
  SQLQueryRequest,
  SQLQueryResponse,
  SQLSavedQuery,
  SQLQueryHistoryEntry,
  DatabaseTier,
  Deployment,
  MemberRecord,
  OrgUsageResponse,
  ProjectUsageResponse,
  R2PublicAccessResponse,
  Organization,
  OrgRole,
  PreflightResult,
  PresignResponse,
  Project,
  ProjectUpgradesResponse,
  R2Bucket,
  R2Jurisdiction,
  Job,
  JobSubject,
  PresignGetResponse,
  ProjectJobsResponse,
  R2BucketUsageResponse,
  R2CORSResponse,
  R2CORSRule,
  R2Object,
  UpgradeRelease,
  UpgradeRun,
  UpgradeStrategy,
  Webhook,
  WebhookDelivery,
  WebhookListResponse,
  LogEntry,
  LogLevel,
  LogQuery,
  LogsResponse,
  MetricsSnapshot,
  EnvVar,
  EnvVarEnvironment,
  EnvVarInput,
  EnvVarListResponse,
  EnvVarRevealResponse,
  AuditLogEntry,
  AuditLogQuery,
  AuditLogResponse,
  APIToken,
  CreateAPITokenResponse,
  DatabaseBackup,
  BackupVerifyResponse,
  PlacementDecision,
  PlacementWorkloadType,
  DatabaseBackupsResponse,
  GitConnection,
  GitConnectionResponse,
  GitHubWebhookDelivery,
  GitHubWebhookDeliveriesResponse,
  TestGitWebhookResponse,
  GitProvider,
  BillingPlan,
  OrgSubscriptionResponse,
  Invoice,
  Region,
  ProjectRegionPolicy,
  DeploymentBundle,
  CloudflareStatusReport,
  CloudflareVerifyResult,
  CheckoutSession,
  CheckoutCreateResponse,
  CheckoutCompleteResponse,
  MFAStatus,
  MFAEnrollResponse,
  MFAVerifyResponse,
  MFARegenerateRecoveryCodesResponse,
  BackupRestoreDryRunResult,
  OrgSSOConfig,
  SSOAuthorizeResponse,
  DataResidency,
  PreviewsResponse,
  ObservabilityMetricRollup,
  ObservabilityMetricsHistoryResponse,
  ObservabilityMetricsSnapshotResponse,
  ObservabilityLogPruneResponse,
  ObservabilityRetentionPolicy,
  ObservabilityRetentionPolicyResponse,
  ObservabilityOrgPruneResponse,
  CustomDomain,
  CustomDomainListResponse,
  CustomDomainCreateResponse,
  CustomDomainVerifyResponse,
  CustomDomainTargetType,
  CustomDomainBindWorkerResponse,
  WorkerMetricsWindow,
  WorkerMetricsResponse,
  WorkerRuntimeLog,
  WorkerRuntimeLogsResponse,
  LiveLogEvent,
  UptimeMonitor,
  UptimeIncident,
  UptimeMonitorsResponse,
  UptimeMonitorCheckResponse,
  UptimeIncidentsResponse,
  ProjectBuildConfig,
  BuildRun,
  BuildRunLog,
  BuildConfigResponse,
  BuildRunsResponse,
  BuildRunDetailResponse,
  TriggerBuildRequest,
  WorkerProbeResponse,
  AuthConfig,
  OAuthExchangeResponse,
  OrgSecurityPolicy,
  SecurityAlert,
  SecurityOverview,
  SecurityAlertsListResponse,
  SendTestAlertResponse,
  MigrationRun,
  MigrationStateResponse,
  MigrationEnvImportResponse,
  MigrationVerifyPostgresResponse,
  MigrationVerifyStorageResponse,
  MigrationVerifyCutoverResponse,
  MigrationParsedEnvItem,
  MigrationRemapHint,
  MigrationSkippedEnvLine,
  StarterTemplate,
  StarterTemplateCatalogResponse,
  StarterTemplateDeployRequest,
  StarterTemplateDeployResponse,
  StarterTemplateEnvVarSummary,
  StarterTemplateStep,
  TemplateLaunch,
} from "@eco/shared-types";
import { parseStorageConfirmError } from "@/lib/storage-confirm-errors";
import { DEMO_USERS, hasMinRole, INITIAL_DEMO_STATE } from "./demo-data";
import {
  RequestTimeoutError,
  effectiveRetries,
  fetchWithTimeout,
  isTransientStatus,
  parseRetryAfterMs,
} from "./request-policy";

/**
 * Canonical Console -> API base URL resolution (single source of truth).
 * Order:
 *   1. NEXT_PUBLIC_API_URL (trimmed, trailing slashes stripped)
 *   2. NEXT_PUBLIC_API_BASE_URL (trimmed, trailing slashes stripped)
 *   3. In the browser on popdeploy.dev / *.popdeploy.dev -> https://api.popdeploy.dev
 *      (production never falls back to localhost:8080 even if an env var is missing)
 *   4. http://localhost:8080 (local development)
 * Resolved at call time so the browser hostname fallback is always evaluated client-side.
 */
export function getApiBaseUrl(): string {
  const primary = (process.env.NEXT_PUBLIC_API_URL || "").trim().replace(/\/+$/, "");
  if (primary) return primary;
  const legacy = (process.env.NEXT_PUBLIC_API_BASE_URL || "").trim().replace(/\/+$/, "");
  if (legacy) return legacy;
  if (typeof window !== "undefined") {
    const host = window.location.hostname.toLowerCase();
    if (host === "popdeploy.dev" || host.endsWith(".popdeploy.dev")) {
      return "https://api.popdeploy.dev";
    }
  }
  return "http://localhost:8080";
}

/** True when the Console is served from the public PopDeploy production domain. */
export function isPopdeployProductionHost(): boolean {
  if (typeof window === "undefined") return false;
  const host = window.location.hostname.toLowerCase();
  return host === "popdeploy.dev" || host.endsWith(".popdeploy.dev");
}

export const API_BASE_URL = getApiBaseUrl();

export const NEON_REGIONS = ["aws-us-east-1", "aws-us-east-2", "aws-us-west-2", "aws-eu-central-1", "aws-eu-west-2", "aws-ap-southeast-1", "aws-ap-southeast-2", "azure-eastus2"];

export class ApiClientError extends Error {
  status: number;
  code: string;
  requestId?: string;
  details?: unknown;

  constructor(status: number, code: string, message: string, requestId?: string, details?: unknown) {
    super(message);
    this.name = "ApiClientError";
    this.status = status;
    this.code = code;
    this.requestId = requestId;
    this.details = details;
  }
}


// ---------- Batch 5: persisted console session ----------
export const AUTH_TOKEN_KEY = "eco_auth_token";
export const AUTH_USER_KEY = "eco_auth_user";
export const AUTH_DEMO_KEY = "eco_auth_demo";

export function readStoredToken(): string {
  if (typeof window === "undefined") return "";
  try {
    return window.localStorage.getItem(AUTH_TOKEN_KEY) || "";
  } catch {
    return "";
  }
}

export function readStoredUser(): User | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = window.localStorage.getItem(AUTH_USER_KEY);
    return raw ? (JSON.parse(raw) as User) : null;
  } catch {
    return null;
  }
}

export function storeSession(token: string, user: User, demo: boolean) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(AUTH_TOKEN_KEY, token);
    window.localStorage.setItem(AUTH_USER_KEY, JSON.stringify(user));
    window.localStorage.setItem(AUTH_DEMO_KEY, demo ? "1" : "0");
  } catch {
    /* storage unavailable */
  }
}

export function clearStoredSession() {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.removeItem(AUTH_TOKEN_KEY);
    window.localStorage.removeItem(AUTH_USER_KEY);
    window.localStorage.removeItem(AUTH_DEMO_KEY);
  } catch {
    /* storage unavailable */
  }
}

export function readStoredDemoFlag(): boolean {
  if (typeof window === "undefined") return false;
  try {
    return window.localStorage.getItem(AUTH_DEMO_KEY) === "1";
  } catch {
    return false;
  }
}

/**
 * Upgrade 11: drop a persisted Demo Mode flag (and any stored demo session) so a
 * stale `eco_auth_demo=1` from an earlier visit can never hijack live sign-in or OAuth.
 * A stored demo session (`demo_jwt_*` or demo flag) is removed entirely; a real
 * session only loses the demo flag.
 */
export function clearStoredDemoMode(): void {
  if (typeof window === "undefined") return;
  try {
    const token = window.localStorage.getItem(AUTH_TOKEN_KEY) || "";
    const demo = window.localStorage.getItem(AUTH_DEMO_KEY) === "1";
    if (token.startsWith("demo_jwt_") || (demo && !token)) {
      window.localStorage.removeItem(AUTH_TOKEN_KEY);
      window.localStorage.removeItem(AUTH_USER_KEY);
    }
    window.localStorage.removeItem(AUTH_DEMO_KEY);
  } catch {
    /* storage unavailable */
  }
}

/** Upgrade 11: true when the persisted session is an in-browser demo session. */
export function hasStoredDemoSession(): boolean {
  if (typeof window === "undefined") return false;
  try {
    const token = window.localStorage.getItem(AUTH_TOKEN_KEY) || "";
    return token.startsWith("demo_jwt_") || window.localStorage.getItem(AUTH_DEMO_KEY) === "1";
  } catch {
    return false;
  }
}

type UnauthorizedListener = () => void;
const unauthorizedListeners = new Set<UnauthorizedListener>();
export function onUnauthorized(fn: UnauthorizedListener): () => void {
  unauthorizedListeners.add(fn);
  return () => unauthorizedListeners.delete(fn);
}
function emitUnauthorized() {
  unauthorizedListeners.forEach((fn) => fn());
}

const demoStore = structuredClone(INITIAL_DEMO_STATE);

function uid(prefix: string): string {
  return prefix + "_" + Math.random().toString(16).slice(2, 10);
}

function assertDemoRole(activeRole: OrgRole, minRole: OrgRole) {
  if (!hasMinRole(activeRole, minRole)) {
    throw new ApiClientError(
      403,
      "insufficient_role",
      "This action requires at least the " + minRole + " role (your active role: " + activeRole + ").",
      uid("req_demo")
    );
  }
}

async function sleep(ms: number) {
  return new Promise((r) => setTimeout(r, ms));
}


// ---------------- Demo-mode async simulation (mirrors the Go job bus + staged engine) ----------------

const demoJobs: Job[] = [];
const demoUsage: UsageEvent[] = [];
const DEMO_PRICES: Record<string, number> = {
  "deployment.triggered": 0.5,
  "r2.bucket_created": 0.1,
  "r2.presign_put": 0.045,
  "r2.presign_get": 0.0036,
  "db.provisioned": 2.0,
  "db.branched": 1.0,
  "upgrade.applied": 1.0,
  "deployment.rolled_back": 0.25,
  "r2.cors_updated": 0.01,
  "r2.public_access_updated": 0.01,
  "db.paused": 0.05,
  "db.resumed": 0.1,
  "upgrade.rolled_back": 0.5,
  "env.secret_revealed": 0.001,
  "env.keys_rotated": 0.05,
  "webhook.delivered": 0.002,
};

function demoRecordUsage(projectId: string, meter: string, quantity = 1, unit = "count") {
  const proj = demoStore.projects.find((p) => p.id === projectId);
  demoUsage.push({
    id: uid("use"),
    org_id: proj?.org_id || "org_acme_01",
    project_id: projectId,
    meter,
    quantity,
    unit,
    recorded_at: new Date().toISOString(),
  });
}

function demoSummarize(scope: "project" | "org", scopeId: string): UsageSummary {
  const totals = new Map<string, { events: number; quantity: number; unit: string }>();
  for (const e of demoUsage) {
    if ((scope === "org" ? e.org_id : e.project_id) !== scopeId) continue;
    const t = totals.get(e.meter) || { events: 0, quantity: 0, unit: e.unit };
    t.events++;
    t.quantity += e.quantity;
    totals.set(e.meter, t);
  }
  const r4 = (v: number) => Math.round(v * 10000) / 10000;
  const meters = [...totals.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([meter, t]) => {
    const price = DEMO_PRICES[meter] || 0;
    return { meter, events: t.events, quantity: t.quantity, unit: t.unit, unit_price_usd_cents: price, estimated_usd_cents: r4(price * t.quantity) };
  });
  const cents = r4(meters.reduce((s, m) => s + m.estimated_usd_cents, 0));
  return {
    scope,
    scope_id: scopeId,
    total_events: meters.reduce((s, m) => s + m.events, 0),
    estimated_total_usd_cents: cents,
    estimated_total_usd: r4(cents / 100),
    currency: "USD",
    meters,
    generated_at: new Date().toISOString(),
  };
}

// Seed a little demo history so the Overview card is not empty.
demoRecordUsage("prj_edge_01", "deployment.triggered");
demoRecordUsage("prj_edge_01", "deployment.triggered");
demoRecordUsage("prj_edge_01", "r2.presign_get", 42);
demoRecordUsage("prj_edge_01", "db.provisioned");
demoRecordUsage("prj_pay_02", "upgrade.applied");
demoRecordUsage("prj_edge_01", "r2.cors_updated");
demoRecordUsage("prj_edge_01", "db.paused");
demoRecordUsage("prj_edge_01", "db.resumed");
demoRecordUsage("prj_edge_01", "webhook.delivered", 3);
demoRecordUsage("prj_edge_01", "env.secret_revealed", 2);
const demoCors = new Map<string, R2CORSRule[]>();
const demoControls = new Map<string, { pauseRequested: boolean; advanceCredits: number; rollbackRequested: boolean }>();

interface DemoStage { name: string; traffic: number; gate: boolean; message: string }

function demoStages(strategy: UpgradeStrategy): DemoStage[] {
  const head: DemoStage[] = [
    { name: "preflight", traffic: 0, gate: false, message: "All preflight checks passed" },
    { name: "snapshot", traffic: 0, gate: false, message: "Captured rollback snapshot" },
    { name: "migrate", traffic: 0, gate: false, message: "Applied expand-contract schema migrations" },
  ];
  const tail: DemoStage[] = [{ name: "verify", traffic: 100, gate: false, message: "Edge probes and DB pool checks green" }];
  if (strategy === "canary") {
    return [
      ...head,
      { name: "canary_10", traffic: 10, gate: true, message: "Canary revision receiving 10% of edge traffic" },
      { name: "canary_50", traffic: 50, gate: true, message: "Canary revision receiving 50% of edge traffic" },
      { name: "rollout_100", traffic: 100, gate: false, message: "New revision receiving 100% of edge traffic" },
      ...tail,
    ];
  }
  return [
    ...head,
    { name: "green_deploy", traffic: 0, gate: false, message: "Green revision deployed alongside blue" },
    { name: "health_gate", traffic: 0, gate: true, message: "Green revision health gate passed" },
    { name: "traffic_cutover", traffic: 100, gate: false, message: "Traffic cut over 100% to green revision" },
    ...tail,
  ];
}

function stamp(): string {
  return new Date().toISOString();
}

function demoCreateJob(projectId: string, subject: JobSubject, type: string, resourceId: string): Job {
  const job: Job = {
    id: uid("job"),
    project_id: projectId,
    subject,
    type,
    resource_id: resourceId,
    status: "queued",
    attempts: 0,
    max_attempts: 3,
    logs: [{ at: stamp(), level: "info", message: "queued on " + subject }],
    created_at: stamp(),
  };
  demoJobs.unshift(job);
  return job;
}

function demoJobLog(job: Job | undefined, level: string, message: string) {
  if (job) job.logs.push({ at: stamp(), level, message });
}

function demoControl(runId: string) {
  let c = demoControls.get(runId);
  if (!c) {
    c = { pauseRequested: false, advanceCredits: 0, rollbackRequested: false };
    demoControls.set(runId, c);
  }
  return c;
}

function demoRunLog(run: UpgradeRun, message: string) {
  run.logs = [...(run.logs || []), new Date().toLocaleTimeString() + " " + message];
}

async function demoExecuteUpgrade(projectId: string, runId: string) {
  const run = demoStore.upgradeRuns.find((r) => r.id === runId && r.project_id === projectId);
  if (!run) return;
  const job = demoJobs.find((j) => j.id === run.job_id);
  const ctl = demoControl(runId);
  const stages = demoStages(run.strategy);
  if (job) {
    job.status = "running";
    job.attempts = 1;
    job.started_at = stamp();
    demoJobLog(job, "info", "worker started staged rollout " + runId);
  }
  run.status = "running";
  run.steps = stages.map((s) => ({ name: s.name, status: "pending", duration_ms: 0, message: "Pending", traffic_percent: s.traffic }));
  demoRunLog(run, "worker started staged rollout");
  const stepMs = 900;
  const finishRollback = (reason: string) => {
    run.status = "rolled_back";
    run.awaiting_advance = false;
    run.completed_at = stamp();
    run.steps = run.steps.map((s) => (s.status === "completed" ? s : { ...s, status: s.status === "pending" ? "skipped" : "rolled_back" }));
    run.steps.push({ name: "rollback", status: "rolled_back", duration_ms: 420, message: "Reverted project runtime to " + run.from_version });
    demoRunLog(run, reason + "; rolled back to " + run.from_version);
    const proj = demoStore.projects.find((p) => p.id === projectId);
    if (proj) proj.platform_version = run.from_version;
    if (job) {
      job.status = "completed";
      job.finished_at = stamp();
      demoJobLog(job, "warn", "upgrade rolled back");
    }
  };
  for (let idx = 0; idx < stages.length; idx++) {
    const stage = stages[idx];
    const prevGate = idx > 0 && stages[idx - 1].gate;
    let waited = false;
    for (;;) {
      if (ctl.rollbackRequested) {
        finishRollback("rollback requested before stage " + stage.name);
        return;
      }
      const gateWait = prevGate && run.auto_advance === false;
      if (ctl.pauseRequested || gateWait) {
        if (ctl.advanceCredits > 0) {
          ctl.advanceCredits--;
          ctl.pauseRequested = false;
          break;
        }
        if (run.status !== "paused") {
          run.status = "paused";
          run.awaiting_advance = gateWait && !ctl.pauseRequested;
          if (idx > 0) run.steps[idx - 1] = { ...run.steps[idx - 1], status: gateWait ? "completed" : run.steps[idx - 1].status };
          demoRunLog(
            run,
            (ctl.pauseRequested ? "paused by operator" : "waiting at gate " + stages[idx - 1].name + " (auto_advance=false)") +
              "; next stage " + stage.name
          );
          waited = true;
        }
        await sleep(200);
        continue;
      }
      break;
    }
    if (waited) demoRunLog(run, "resuming at stage " + stage.name);
    run.status = "running";
    run.awaiting_advance = false;
    run.current_stage = stage.name;
    run.steps[idx] = { ...run.steps[idx], status: "running", message: stage.message, started_at: stamp() };
    await sleep(stepMs);
    if (ctl.rollbackRequested) {
      finishRollback("rollback requested during stage " + stage.name);
      return;
    }
    run.steps[idx] = { ...run.steps[idx], status: "completed", duration_ms: stepMs, completed_at: stamp(), logs: [stage.message] };
    run.traffic_percent = stage.traffic;
    run.health = {
      error_rate_pct: Number((0.05 + Math.random() * 0.2).toFixed(2)),
      p95_latency_ms: 38 + Math.round(Math.random() * 14),
      healthy: true,
      sampled_at: stamp(),
    };
    demoRunLog(run, "stage " + stage.name + " completed (traffic " + stage.traffic + "%)");
    demoJobLog(job, "info", "stage " + stage.name + " completed");
  }
  run.status = "completed";
  run.current_stage = "completed";
  run.traffic_percent = 100;
  run.completed_at = stamp();
  demoRunLog(run, "upgrade completed");
  const proj = demoStore.projects.find((p) => p.id === projectId);
  if (proj) proj.platform_version = run.to_version;
  if (job) {
    job.status = "completed";
    job.finished_at = stamp();
    demoJobLog(job, "info", "job completed");
  }
}

function demoSigV4(bucketName: string, key: string, method: "GET" | "PUT"): string {
  const now = new Date();
  const amzDate = now.toISOString().replace(/[-:]/g, "").replace(/\.\d{3}/, "");
  const day = amzDate.slice(0, 8);
  const hex = () => Array.from({ length: 64 }, () => Math.floor(Math.random() * 16).toString(16)).join("");
  return (
    "https://demo-cf-account-001.r2.cloudflarestorage.com/" + bucketName + "/" + key +
    "?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=" + encodeURIComponent("DEMOACCESSKEYID/" + day + "/auto/s3/aws4_request") +
    "&X-Amz-Date=" + amzDate + "&X-Amz-Expires=900&X-Amz-SignedHeaders=host&X-Amz-Signature=" + hex() +
    "&x-amz-meta-method=" + method
  );
}


// ---------------- Batch 4 demo state: webhooks, deliveries, logs, metrics ----------------

function demoSlugify(s: string): string {
  return s.toLowerCase().trim().replace(/\s+/g, "-").replace(/[^a-z0-9-]+/g, "").replace(/^-+|-+$/g, "");
}

const DEMO_EVENT_CATALOG = [
  "deployment.*",
  "upgrade.*",
  "deployment.queued",
  "deployment.ready",
  "deployment.rolled_back",
  "upgrade.started",
  "upgrade.paused",
  "upgrade.completed",
  "upgrade.rolled_back",
];

const demoWebhooks: Webhook[] = [
  {
    id: "wh_demo_ci",
    project_id: "prj_edge_01",
    url: "https://hooks.example.com/eco/ci",
    secret_hint: "whsec_…9f2a",
    events: ["deployment.*", "upgrade.*"],
    enabled: true,
    description: "CI notifications",
    created_at: new Date(Date.now() - 86400000 * 3).toISOString(),
    updated_at: new Date(Date.now() - 86400000 * 3).toISOString(),
  },
];
const demoWebhookSecrets = new Map<string, string>([["wh_demo_ci", "whsec_demo_ci_9f2a"]]);
const demoDeliveries: WebhookDelivery[] = [];

function demoSignature(secret: string, body: string): string {
  // Demo-only deterministic digest (not cryptographic); live API uses HMAC-SHA256.
  let h1 = 0x811c9dc5;
  let h2 = 0x01000193;
  const s = secret + ":" + body;
  for (let i = 0; i < s.length; i++) {
    h1 = Math.imul(h1 ^ s.charCodeAt(i), 16777619) >>> 0;
    h2 = Math.imul(h2 + s.charCodeAt(i) * (i + 7), 2246822519) >>> 0;
  }
  const hex = (n: number) => n.toString(16).padStart(8, "0");
  return "sha256=" + (hex(h1) + hex(h2) + hex(h1 ^ h2) + hex(Math.imul(h1, h2) >>> 0)).repeat(2);
}

function demoMatches(subs: string[], event: string): boolean {
  return subs.some((s) => s === "*" || s === event || (s.endsWith(".*") && event.startsWith(s.slice(0, -1))));
}

function demoDeliver(wh: Webhook, event: string, data: Record<string, unknown>): WebhookDelivery {
  const id = uid("whd");
  const now = stamp();
  const payload = { id, type: event, project_id: wh.project_id, webhook_id: wh.id, created_at: now, api_version: "2026-12-01", data };
  const local = /^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/.test(wh.url);
  const d: WebhookDelivery = {
    id,
    webhook_id: wh.id,
    project_id: wh.project_id,
    event_type: event,
    payload,
    status: local ? "delivered" : "stubbed",
    response_code: 200,
    attempts: 1,
    signature: demoSignature(demoWebhookSecrets.get(wh.id) || "whsec_demo", JSON.stringify(payload)),
    mode: local ? "local" : "stub",
    duration_ms: local ? 14 : 1,
    created_at: now,
    delivered_at: now,
  };
  demoDeliveries.push(d);
  demoPushLog(wh.project_id, "info", "webhooks", "webhook delivery " + event + " for " + wh.url + " -> " + d.status);
  return { ...d };
}

function demoEmit(projectId: string, event: string, data: Record<string, unknown>) {
  for (const wh of demoWebhooks) {
    if (wh.project_id === projectId && wh.enabled && demoMatches(wh.events, event)) demoDeliver(wh, event, data);
  }
}

function demoLSN(): string {
  const off = 0x01000000 + Math.floor((Date.now() - Date.UTC(2026, 0, 1)) * 16);
  return Math.floor(off / 2 ** 32).toString(16).toUpperCase() + "/" + (off % 2 ** 32).toString(16).toUpperCase();
}

const demoLogs: LogEntry[] = [];
const demoSeededLogs = new Set<string>();
let demoLogSeq = 0;

function demoPushLog(projectId: string, level: LogLevel, component: string, message: string, fields?: Record<string, unknown>) {
  demoLogs.push({
    id: "log_demo_" + (++demoLogSeq).toString(16),
    timestamp: new Date().toISOString(),
    level,
    component,
    project_id: projectId,
    request_id: "req_" + Math.random().toString(16).slice(2, 10),
    message,
    fields,
  });
  if (demoLogs.length > 2000) demoLogs.splice(0, demoLogs.length - 2000);
}

function demoSeedLogs(projectId: string) {
  if (demoSeededLogs.has(projectId)) return;
  demoSeededLogs.add(projectId);
  const samples: [LogLevel, string, string][] = [
    ["info", "http", "GET /api/v1/projects/" + projectId + " -> 200"],
    ["info", "deployments", "deployment dep_demo queued (cloudflare-workers, main)"],
    ["info", "jobs", "job running: deployment.build (attempt 1)"],
    ["info", "deployments", "deployment dep_demo ready at https://demo.eco.workers.dev"],
    ["info", "jobs", "job completed: deployment.build"],
    ["info", "databases", "database commerce-primary is running"],
    ["warn", "http", "GET /api/v1/projects/" + projectId + "/missing -> 404"],
    ["info", "upgrades", "upgrade.started: run upg_demo (canary 2.4.0 -> 2.5.0, stage queued, traffic 0%)"],
    ["warn", "upgrades", "upgrade.paused: run upg_demo (canary, stage canary_10, traffic 10%)"],
    ["info", "webhooks", "webhook delivery deployment.ready for https://hooks.example.com/eco/ci -> stubbed"],
  ];
  const base = Date.now() - samples.length * 45000;
  samples.forEach(([level, component, message], i) => {
    demoLogs.push({
      id: "log_seed_" + projectId + "_" + i,
      timestamp: new Date(base + i * 45000).toISOString(),
      level,
      component,
      project_id: projectId,
      request_id: "req_seed" + i,
      message,
      fields: { demo: true },
    });
  });
}

function demoLogQueryString(q: LogQuery): string {
  const p = new URLSearchParams();
  if (q.level) p.set("level", q.level);
  if (q.component) p.set("component", q.component);
  if (q.q) p.set("q", q.q);
  if (q.limit) p.set("limit", String(q.limit));
  if (q.since) p.set("since", q.since);
  const s = p.toString();
  return s ? "?" + s : "";
}

function demoQueryLogs(src: LogEntry[], q: LogQuery, projectId?: string): LogsResponse {
  const rank: Record<string, number> = { info: 1, warn: 2, error: 3 };
  const limit = q.limit && q.limit > 0 ? q.limit : 100;
  const level = (q.level || "").replace(/^=/, "");
  const out = [...src]
    .reverse()
    .filter((l) => !level || (rank[l.level] || 1) >= (rank[level] || 1))
    .filter((l) => !q.component || l.component === q.component)
    .filter((l) => !q.q || l.message.toLowerCase().includes(q.q.toLowerCase()) || l.component.includes(q.q.toLowerCase()))
    .slice(0, limit);
  const by_level = { info: 0, warn: 0, error: 0 } as Record<LogLevel, number>;
  out.forEach((l) => (by_level[l.level] += 1));
  return {
    logs: out,
    count: out.length,
    by_level,
    components: Array.from(new Set(src.map((l) => l.component))).sort(),
    buffered: src.length,
    capacity: 2000,
    project_id: projectId,
  };
}

const demoStartedAt = Date.now();

function demoMetrics(): MetricsSnapshot {
  const deployments = demoStore.deployments.length;
  const total = 180 + demoLogs.length * 3;
  const jobsDone = demoJobs.filter((j) => j.status === "completed").length;
  return {
    generated_at: new Date().toISOString(),
    http: {
      total,
      by_status_class: { "2xx": total - 6, "4xx": 5, "5xx": 1 },
      routes: [
        { method: "GET", route: "/api/v1/projects/{projectId}/deployments", status_class: "2xx", count: 40 + deployments, avg_ms: 3.2 },
        { method: "GET", route: "/api/v1/projects/{projectId}/logs", status_class: "2xx", count: 22, avg_ms: 1.8 },
        { method: "POST", route: "/api/v1/projects/{projectId}/deployments", status_class: "2xx", count: deployments, avg_ms: 6.4 },
      ],
    },
    latency: { count: total, avg_ms: 3.9, p50_ms: 2.4, p95_ms: 11.7, max_ms: 48.2 },
    jobs_by_type: { "deployment.build": { completed: Math.max(jobsDone, deployments) } },
    jobs_by_status: { completed: Math.max(jobsDone, deployments) },
    upgrade_runs_by_status: { completed: 1 },
    webhook_deliveries_by_status: demoDeliveries.reduce<Record<string, number>>((acc, d) => {
      acc[d.status] = (acc[d.status] || 0) + 1;
      return acc;
    }, {}),
    runtime: {
      goroutines: 18,
      heap_alloc_mb: 14.6,
      heap_sys_mb: 32.1,
      gc_cycles: 12,
      go_version: "demo",
      uptime_seconds: Math.round((Date.now() - demoStartedAt) / 1000),
    },
  };
}


// ---------- Batch 5 demo data: env vars & audit logs ----------
const demoEnvVars: EnvVar[] = [
  { id: "env_demo_01", project_id: "prj_edge_01", key: "DATABASE_URL", value: "postgres://eco_app:demo-secret@db.eco.internal:6432/edge_gateway", has_value: true, masked: true, key_version: "local-dev-v1", environment: "production", is_secret: true, description: "Pooled Postgres 17 connection string", created_by: "usr_owner_01", updated_by: "usr_owner_01", created_at: "2026-12-10T09:00:00Z", updated_at: "2026-12-10T09:00:00Z" },
  { id: "env_demo_02", project_id: "prj_edge_01", key: "NEXT_PUBLIC_API_BASE", value: "https://api.acmecloud.dev", has_value: true, masked: false, key_version: "local-dev-v1", environment: "production", is_secret: false, description: "Public API origin", created_by: "usr_admin_02", updated_by: "usr_admin_02", created_at: "2026-12-11T09:00:00Z", updated_at: "2026-12-11T09:00:00Z" },
  { id: "env_demo_03", project_id: "prj_edge_01", key: "LOG_LEVEL", value: "debug", has_value: true, masked: false, key_version: "local-dev-v1", environment: "preview", is_secret: false, description: "Verbose logging for previews", created_by: "usr_dev_03", updated_by: "usr_dev_03", created_at: "2026-12-12T09:00:00Z", updated_at: "2026-12-12T09:00:00Z" },
  { id: "env_demo_04", project_id: "prj_edge_01", key: "STRIPE_WEBHOOK_SECRET", value: "whsec_demo_51Hxyz", has_value: true, masked: true, key_version: "local-dev-v1", environment: "development", is_secret: true, description: "", created_by: "usr_owner_01", updated_by: "usr_owner_01", created_at: "2026-12-13T09:00:00Z", updated_at: "2026-12-13T09:00:00Z" },
  { id: "env_demo_05", project_id: "prj_pay_02", key: "LEDGER_SIGNING_KEY", value: "demo-ledger-signing-key", has_value: true, masked: true, key_version: "local-dev-v1", environment: "production", is_secret: true, description: "Ledger request signing", created_by: "usr_owner_01", updated_by: "usr_owner_01", created_at: "2026-12-13T09:00:00Z", updated_at: "2026-12-13T09:00:00Z" },
];

function demoEnvView(v: EnvVar): EnvVar {
  if (v.is_secret) return { ...v, value: "••••••••", masked: true, has_value: true };
  return { ...v, masked: false };
}

const demoAuditLogs: AuditLogEntry[] = [
  { id: "aud_demo_01", org_id: "org_acme_01", project_id: "prj_edge_01", actor_id: "usr_admin_02", actor_user_id: "usr_admin_02", actor_email: "amara@acmecloud.dev", action: "deployment.created", resource_type: "deployment", resource_id: "dep_demo_01", summary: "deployment.created on deployment dep_demo_01", metadata: { target: "cloudflare-workers", branch: "main" }, request_id: "req_demo01", created_at: "2026-12-17T08:12:00Z" },
  { id: "aud_demo_02", org_id: "org_acme_01", project_id: "prj_edge_01", actor_id: "usr_owner_01", actor_user_id: "usr_owner_01", actor_email: "gidion@acmecloud.dev", action: "env_var.created", resource_type: "env_var", resource_id: "env_demo_01", summary: "env_var.created: DATABASE_URL (production) by gidion@acmecloud.dev", metadata: { key: "DATABASE_URL", environment: "production", is_secret: true }, request_id: "req_demo02", created_at: "2026-12-16T09:00:00Z" },
  { id: "aud_demo_03", org_id: "org_acme_01", actor_id: "usr_owner_01", actor_user_id: "usr_owner_01", actor_email: "gidion@acmecloud.dev", action: "member.role_updated", resource_type: "member", resource_id: "usr_dev_03", summary: "member.role_updated on member usr_dev_03", metadata: { from: "viewer", to: "developer" }, request_id: "req_demo03", created_at: "2026-12-15T14:30:00Z" },
];

function demoAudit(projectId: string, action: string, resourceType: string, resourceId: string, role: OrgRole, metadata: Record<string, unknown>) {
  const u = DEMO_USERS[role];
  const proj = demoStore.projects.find((p) => p.id === projectId);
  const key = typeof metadata.key === "string" ? metadata.key : resourceId;
  demoAuditLogs.unshift({
    id: uid("aud"), org_id: proj?.org_id || "org_acme_01", project_id: projectId, actor_id: u.id, actor_user_id: u.id, actor_email: u.email,
    action, resource_type: resourceType, resource_id: resourceId,
    summary: action + ": " + key + (metadata.environment ? " (" + String(metadata.environment) + ")" : "") + " by " + u.email,
    metadata, request_id: uid("req"), created_at: new Date().toISOString(),
  });
}

function auditQueryString(q: AuditLogQuery): string {
  const p = new URLSearchParams();
  if (q.action) p.set("action", q.action);
  if (q.resource_type) p.set("resource_type", q.resource_type);
  if (q.actor) p.set("actor", q.actor);
  if (q.limit) p.set("limit", String(q.limit));
  const s = p.toString();
  return s ? "?" + s : "";
}

function demoFilterAudit(src: AuditLogEntry[], q: AuditLogQuery): AuditLogEntry[] {
  return src
    .filter((l) => {
      if (q.action) {
        if (q.action.endsWith("*")) {
          if (!l.action.startsWith(q.action.slice(0, -1))) return false;
        } else if (l.action !== q.action) return false;
      }
      if (q.resource_type && l.resource_type !== q.resource_type) return false;
      if (q.actor) {
        const a = q.actor.toLowerCase();
        if (!(l.actor_email || "").toLowerCase().includes(a) && !l.actor_id.toLowerCase().includes(a)) return false;
      }
      return true;
    })
    .sort((a, b) => b.created_at.localeCompare(a.created_at))
    .slice(0, q.limit && q.limit > 0 ? q.limit : 100);
}


const DEMO_RELEASE_META: Record<string, { changelog: string[]; migrations: string[]; compat: string; deprecations: string[] }> = {
  "2.4.0": {
    changelog: ["R2 jurisdiction routing (auto / eu / fedramp) enforced at the binding layer", "PgBouncer transaction pooling enabled by default for new Postgres 17.2 instances", "Zero-downtime Worker binding updates during blue-green cutover"],
    migrations: ["004_storage_r2: r2_buckets.jurisdiction column + index", "Runtime: R2 binding manifest v2 (backward compatible)"],
    compat: "2026-08-01",
    deprecations: [],
  },
  "2.5.0": {
    changelog: ["Workers Smart Placement v2 reduces edge-to-database p95 latency by ~28%", "Automated pre-upgrade Postgres WAL snapshots", "Canary traffic shifting with operator gates (10% -> 50% -> 100%)"],
    migrations: ["006_jobs_and_staged_rollouts: upgrade_runs rollout columns, jobs table", "Runtime: snapshot manifest records WAL LSN for rollback"],
    compat: "2026-09-15",
    deprecations: ["Manual snapshot step is deprecated; snapshots are now automatic"],
  },
  "3.0.0-canary.1": {
    changelog: ["Native Cloudflare Hyperdrive SQL multiplexing", "Strict RBAC v2 with project-scoped roles", "Drops legacy v1 session token format"],
    migrations: ["Contract-phase: remove legacy v1 token columns (irreversible after 24h window)", "Expand-phase: RBAC v2 role grants table", "Runtime: Hyperdrive connection string rewrite"],
    compat: "2026-12-01",
    deprecations: ["Legacy v1 token format removed; clients must re-authenticate", "Direct (unpooled) database connections from Workers are discouraged"],
  },
};

function enrichDemoRelease(r: UpgradeRelease): UpgradeRelease {
  const m = DEMO_RELEASE_META[r.version];
  return {
    ...r,
    channel: r.channel === "canary" ? "candidate" : r.channel,
    changelog: m ? m.changelog : [r.summary],
    migrations_included: m ? m.migrations : [],
    worker_compat_date: m ? m.compat : "2026-09-15",
    min_from_version: r.min_compatible_version,
    deprecation_notes: m ? m.deprecations : [],
  };
}

export 
// Batch 7 Demo Mode in-memory state
const demoTokens: APIToken[] = [
  {
    id: "pat_demo_01",
    user_id: "usr_owner_01",
    org_id: "org_acme_01",
    name: "github-actions-deploy",
    token_prefix: "popd_9f4e2a1b",
    scopes: ["*"],
    last_used_at: new Date(Date.now() - 3600_000).toISOString(),
    created_at: new Date(Date.now() - 86400_000 * 5).toISOString(),
  },
];

const demoBackups: Record<string, DatabaseBackup[]> = {
  db_primary_01: [
    {
      id: "bkp_demo_01",
      database_id: "db_primary_01",
      project_id: "prj_edge_01",
      label: "nightly-20261218",
      status: "completed",
      size_mb: 142.8,
      wal_lsn: "0/1A4F8C20",
      backup_type: "scheduled",
      created_by: "usr_owner_01",
      created_at: new Date(Date.now() - 3600_000 * 6).toISOString(),
      completed_at: new Date(Date.now() - 3600_000 * 6 + 4000).toISOString(),
    },
  ],
};

const demoGitDeliveries: Record<string, GitHubWebhookDelivery[]> = {
  prj_edge_01: [
    {
      id: "gwd_demo_01",
      project_id: "prj_edge_01",
      org_id: "org_acme_01",
      delivery_id: "ghd_9a8b7c6d",
      event_type: "push",
      branch: "main",
      commit_sha: "a1b2c3d4e5f67890",
      commit_message: "feat(edge): optimize checkout worker latency",
      pusher: "gidion@acmecloud.dev",
      status: "processed",
      deployment_id: "dep_edge_01",
      preview_url: "https://edge-commerce-api.popdeployhq.workers.dev",
      created_at: new Date(Date.now() - 18 * 60 * 1000).toISOString(),
    },
  ],
};

const demoGitConns: Record<string, { conn: GitConnection; secret: string }> = {
  prj_edge_01: {
    conn: {
      id: "git_demo_01",
      project_id: "prj_edge_01",
      provider: "github",
      repo_owner: "acme-cloud",
      repo_name: "edge-commerce-api",
      default_branch: "main",
      webhook_secret_prefix: "whsec_git_4d…",
      auto_deploy: true,
      pr_previews: true,
      last_sync_at: new Date(Date.now() - 1800_000).toISOString(),
      created_at: new Date(Date.now() - 86400_000 * 3).toISOString(),
      updated_at: new Date(Date.now() - 1800_000).toISOString(),
    },
    secret: "whsec_git_4d8f2a9c0e1b3f5a7c9d",
  },
};

const demoPreviews: Deployment[] = [
  {
    id: "dep_pr_42",
    project_id: "prj_edge_01",
    target: "cloudflare-pages",
    environment: "preview",
    branch: "feat/mpesa-checkout",
    commit_sha: "a4f9c21",
    commit_message: "PR #42: Add M-Pesa instant checkout flow",
    preview_url: "https://pr-42-edge-commerce-api.pages.dev",
    status: "ready",
    created_by: "git:github",
    created_at: new Date(Date.now() - 1800_000).toISOString(),
    finished_at: new Date(Date.now() - 1785_000).toISOString(),
    pr_number: 42,
    is_preview: true,
  },
];


// Batch 8 Demo Mode state (billing plans, org subscriptions, invoices, regions & residency policies)
const demoPlans: BillingPlan[] = [
  {
    id: "free",
    name: "Free",
    monthly_base_cents: 0,
    included_quotas: { "deployment.triggered": 50, "deployment.preview_created": 10, "db.provisioned": 2, "db.backup_created": 5, "r2.bucket_created": 3, "r2.presign_put": 1000, "webhook.delivered": 500 },
    overage_rates: { "deployment.triggered": 5, "deployment.preview_created": 3, "db.provisioned": 250, "db.backup_created": 15, "r2.bucket_created": 50, "r2.presign_put": 1, "webhook.delivered": 1 },
    features: ["Up to 2 Postgres databases", "50 deployments & 10 PR previews / month", "Global Cloudflare Edge", "Community support"],
    is_public: true,
    created_at: "2026-12-01T00:00:00Z",
  },
  {
    id: "pro",
    name: "Pro",
    monthly_base_cents: 2900,
    included_quotas: { "deployment.triggered": 500, "deployment.preview_created": 150, "db.provisioned": 10, "db.backup_created": 50, "r2.bucket_created": 25, "r2.presign_put": 50000, "webhook.delivered": 25000 },
    overage_rates: { "deployment.triggered": 3, "deployment.preview_created": 2, "db.provisioned": 150, "db.backup_created": 10, "r2.bucket_created": 25, "r2.presign_put": 0.5, "webhook.delivered": 0.5 },
    features: ["10 Postgres databases + PITR backups", "500 deployments & 150 PR previews / month", "Regional data residency policies", "Audit logs & priority support"],
    is_public: true,
    created_at: "2026-12-01T00:00:00Z",
  },
  {
    id: "enterprise",
    name: "Enterprise",
    monthly_base_cents: 29900,
    included_quotas: { "deployment.triggered": 5000, "deployment.preview_created": 1500, "db.provisioned": 100, "db.backup_created": 500, "r2.bucket_created": 250, "r2.presign_put": 1000000, "webhook.delivered": 500000 },
    overage_rates: { "deployment.triggered": 1, "deployment.preview_created": 1, "db.provisioned": 75, "db.backup_created": 5, "r2.bucket_created": 10, "r2.presign_put": 0.2, "webhook.delivered": 0.2 },
    features: ["100 Postgres databases + dedicated hybrid cells", "5,000 deployments & 1,500 PR previews / month", "Strict EU/US/AF/APAC residency enforcement", "Dedicated SLA, BYOC control plane & key rotation"],
    is_public: true,
    created_at: "2026-12-01T00:00:00Z",
  },
];

const demoRegions: Region[] = [
  { code: "global-edge", display_name: "Global Edge (Cloudflare)", provider: "cloudflare", jurisdiction: "GLOBAL", capabilities: ["workers", "pages", "r2"], status: "active", latency_tier: "ultra-low", created_at: "2026-12-01T00:00:00Z" },
  { code: "us-east", display_name: "US East (Ashburn / IAD)", provider: "cloudflare", jurisdiction: "US", capabilities: ["workers", "r2", "postgres"], status: "active", latency_tier: "low", created_at: "2026-12-01T00:00:00Z" },
  { code: "eu-west", display_name: "EU West (Frankfurt / FRA)", provider: "cloudflare", jurisdiction: "EU", capabilities: ["workers", "r2", "postgres"], status: "active", latency_tier: "low", created_at: "2026-12-01T00:00:00Z" },
  { code: "af-south", display_name: "Africa South (Johannesburg / JNB)", provider: "hybrid", jurisdiction: "AF", capabilities: ["workers", "r2", "postgres"], status: "active", latency_tier: "standard", created_at: "2026-12-01T00:00:00Z" },
  { code: "ap-south", display_name: "Asia Pacific South (Singapore / SIN)", provider: "hybrid", jurisdiction: "APAC", capabilities: ["workers", "r2", "postgres"], status: "active", latency_tier: "standard", created_at: "2026-12-01T00:00:00Z" },
];

const demoOrgPlanMap: Record<string, { plan_id: string; billing_email: string }> = {
  org_acme_01: { plan_id: "enterprise", billing_email: "billing@acmecloud.dev" },
};
const demoInvoices: Invoice[] = [];
const demoUptimeMonitors: UptimeMonitor[] = [
  {
    id: "mon_demo_edge_01",
    project_id: "prj_edge_01",
    name: "Edge API Health",
    target_url: "https://edge-commerce-api.popdeploy.workers.dev/healthz",
    check_interval_sec: 60,
    timeout_ms: 5000,
    expected_status: 200,
    alert_email: "ops@acmecloud.dev",
    alert_webhook_url: "",
    consecutive_failures_threshold: 2,
    consecutive_failures: 0,
    enabled: true,
    last_status: "up",
    last_http_status: 200,
    last_latency_ms: 42,
    last_error: "",
    last_checked_at: "2026-12-25T09:30:00Z",
    created_at: "2026-12-20T08:00:00Z",
    updated_at: "2026-12-25T09:30:00Z",
  },
];
const demoUptimeIncidents: UptimeIncident[] = [];
const demoProjectRegionPolicy: Record<string, { primary_region: string; data_residency: DataResidency }> = {
  prj_edge_01: { primary_region: "global-edge", data_residency: "any" },
  prj_pay_02: { primary_region: "eu-west", data_residency: "eu" },
};

class EcoApiClient {
  private token = "";
  private demoMode = true;
  private activeRole: OrgRole = "owner";

  setMode(demoMode: boolean) { this.demoMode = demoMode; }
  isDemoMode(): boolean { return this.demoMode; }
  setToken(token: string) { this.token = token; }
  getToken(): string { return this.token || readStoredToken(); }

  async me(): Promise<AuthSessionResponse> {
    if (this.demoMode) {
      const user = readStoredUser() || DEMO_USERS[this.activeRole];
      const role = (Object.entries(DEMO_USERS).find(([, u]) => u.email === user.email)?.[0] as OrgRole) || this.activeRole;
      return { token: "demo_jwt_" + role, user, memberships: [{ org_id: "org_acme_01", org_name: "Acme Cloud", org_slug: "acme-cloud", role, joined_at: user.created_at }] };
    }
    return this.request<AuthSessionResponse>("/api/v1/auth/me");
  }
  setActiveRole(role: OrgRole) { this.activeRole = role; }

  async checkHealth(): Promise<{ online: boolean; backend: string }> {
    try {
      const ctrl = new AbortController();
      const timer = setTimeout(() => ctrl.abort(), 1500);
      const res = await fetch(getApiBaseUrl() + "/healthz", { signal: ctrl.signal });
      clearTimeout(timer);
      if (!res.ok) return { online: false, backend: "demo" };
      const data = await res.json();
      return { online: true, backend: data.backend || "live" };
    } catch {
      return { online: false, backend: "demo" };
    }
  }

  private async request<T>(path: string, init: RequestInit = {}, retries = 1): Promise<T> {
    // Upgrade 39: never auto-retry non-idempotent POST/PATCH unless an Idempotency-Key is present.
    const maxAttempts = effectiveRetries(init, retries);
    let lastErr: unknown;
    let retryDelayMs: number | null = null;
    for (let attempt = 0; attempt <= maxAttempts; attempt++) {
      retryDelayMs = null;
      try {
        const headers: Record<string, string> = {
          "Content-Type": "application/json",
          ...(init.headers as Record<string, string> | undefined),
        };
        const bearer = this.token || readStoredToken();
        if (bearer && !bearer.startsWith("demo_jwt_")) headers["Authorization"] = "Bearer " + bearer;
        const res = await fetchWithTimeout(getApiBaseUrl() + path, { ...init, headers });
        const text = await res.text();
        const isConfirmUpload = path.endsWith("/objects/confirm");
        let json: unknown;
        if (isConfirmUpload && !res.ok) {
          // Preserve the HTTP error even when a proxy returns a non-JSON body.
          json = {};
        } else {
          json = text ? JSON.parse(text) : {};
        }
        if (!res.ok) {
          if (res.status === 401 && !path.startsWith("/api/v1/auth/login")) {
            clearStoredSession();
            this.token = "";
            emitUnauthorized();
          }
          if (isTransientStatus(res.status)) retryDelayMs = parseRetryAfterMs(res.headers.get("retry-after"));
          if (isConfirmUpload) {
            const parsed = parseStorageConfirmError(res.status, text);
            throw new ApiClientError(res.status, parsed.code, parsed.message, parsed.requestId, parsed.details);
          }
          const env = json as ApiErrorEnvelope;
          throw new ApiClientError(
            res.status,
            env?.error?.code || "api_error",
            env?.error?.message || "Request failed with status " + res.status,
            env?.error?.request_id,
            env?.error?.details
          );
        }
        return json as T;
      } catch (err) {
        // Upgrade 39: only transient failures (429/502/503/504, network errors, timeouts) are retried.
        if (err instanceof ApiClientError && !isTransientStatus(err.status)) throw err;
        lastErr = err;
        if (attempt < maxAttempts) {
          const backoff = Math.round(125 * 2 ** attempt + Math.random() * 125 * 2 ** attempt);
          await sleep(retryDelayMs ?? Math.min(5000, backoff));
        }
      }
    }
    throw lastErr instanceof ApiClientError
      ? lastErr
      : lastErr instanceof RequestTimeoutError
        ? new ApiClientError(0, "request_timeout", lastErr.message + ". Retry or use Demo Mode.")
        : new ApiClientError(0, "network_error", "Could not reach PopDeploy Control Plane API. Retry or use Demo Mode.");
  }

  async login(
    email: string,
    name?: string,
    opts?: { password?: string; mfa_code?: string; sso_assertion?: string; turnstile_token?: string }
  ): Promise<AuthSessionResponse> {
    if (this.demoMode) {
      const matched = Object.entries(DEMO_USERS).find(([, u]) => u.email === email);
      const role = (matched?.[0] as OrgRole) || this.activeRole;
      const user = matched?.[1] || DEMO_USERS[role];
      this.activeRole = role;
      return {
        token: "demo_jwt_" + role,
        user,
        memberships: [{ org_id: "org_acme_01", org_name: "Acme Cloud", org_slug: "acme-cloud", role, joined_at: user.created_at }],
      };
    }
    const res = await this.request<AuthSessionResponse>("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({
        email,
        name,
        ...(opts?.password ? { password: opts.password } : {}),
        ...(opts?.mfa_code ? { mfa_code: opts.mfa_code } : {}),
        ...(opts?.sso_assertion ? { sso_assertion: opts.sso_assertion } : {}),
        ...(opts?.turnstile_token ? { turnstile_token: opts.turnstile_token } : {}),
      }),
    });
    this.token = res.token;
    return res;
  }

  async listOrgs(): Promise<Organization[]> {
    if (this.demoMode) return demoStore.orgs.map((o) => ({ ...o, role: this.activeRole }));
    const res = await this.request<{ organizations: Organization[] }>("/api/v1/orgs");
    return res.organizations;
  }

  async listProjects(orgId: string): Promise<Project[]> {
    if (this.demoMode) return demoStore.projects.filter((p) => p.org_id === orgId);
    const res = await this.request<{ projects: Project[] }>("/api/v1/orgs/" + orgId + "/projects");
    return res.projects;
  }

  async createProject(orgId: string, input: { name: string; slug?: string; region?: string }): Promise<Project> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      const name = input.name.trim();
      if (!name) throw new ApiClientError(400, "validation_error", "project name is required");
      const slug = (input.slug || name).toLowerCase().trim().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
      if (!slug) throw new ApiClientError(400, "invalid_slug", "slug must contain lowercase letters, digits or hyphens");
      if (demoStore.projects.some((p) => p.org_id === orgId && p.slug === slug)) {
        throw new ApiClientError(409, "project_slug_exists", "a project with that slug already exists in this organization");
      }
      const now = new Date().toISOString();
      const project: Project = {
        id: uid("prj"),
        org_id: orgId,
        name,
        slug,
        region: input.region || "auto",
        platform_version: "2.4.0",
        status: "active",
        created_at: now,
        updated_at: now,
      };
      demoStore.projects.push(project);
      return project;
    }
    return this.request<Project>("/api/v1/orgs/" + orgId + "/projects", {
      method: "POST",
      body: JSON.stringify({ name: input.name, slug: input.slug || "", region: input.region || "auto" }),
    }, 0);
  }

  async listDeployments(projectId: string): Promise<Deployment[]> {
    if (this.demoMode) return demoStore.deployments.filter((d) => d.project_id === projectId);
    const res = await this.request<{ deployments: Deployment[] }>("/api/v1/projects/" + projectId + "/deployments");
    return res.deployments;
  }

  async createDeployment(projectId: string, input: { target: "cloudflare-workers" | "cloudflare-pages"; environment: "production" | "preview"; branch: string; commit_message: string; repo_url?: string; root_dir?: string; entrypoint?: string }): Promise<Deployment> {
    if (this.demoMode) {
      await sleep(220);
      assertDemoRole(this.activeRole, "developer");
      const proj = demoStore.projects.find((p) => p.id === projectId);
      const sha = Math.random().toString(16).slice(2, 9);
      const now = new Date().toISOString();
      const safeBranch = (input.branch || "main").replaceAll("/", "-");
      const dep: Deployment = {
        id: uid("dep"),
        project_id: projectId,
        target: input.target,
        environment: input.environment,
        branch: input.branch || "main",
        commit_sha: sha,
        commit_message: input.commit_message || "Manual deployment from PopDeploy Console",
        preview_url:
          input.target === "cloudflare-pages"
            ? "https://" + safeBranch + "." + (proj?.slug || "app") + ".pages.dev"
            : "https://" + (proj?.slug || "app") + ".eco.workers.dev",
        status: "ready",
        created_by: DEMO_USERS[this.activeRole].id,
        created_at: now,
        finished_at: now,
      };
      demoStore.deployments.unshift(dep);
      demoRecordUsage(projectId, "deployment.triggered");
      dep.status = "queued";
      demoPushLog(projectId, "info", "deployments", "deployment " + dep.id + " queued (" + dep.target + ", " + dep.branch + ")");
      demoEmit(projectId, "deployment.queued", { deployment_id: dep.id, status: "queued", branch: dep.branch, preview_url: dep.preview_url });
      dep.finished_at = undefined;
      const job = demoCreateJob(projectId, "eco.jobs.deployments", "deployment.build", dep.id);
      const resId = dep.id;
      setTimeout(() => {
        job.status = "running";
        job.attempts = 1;
        job.started_at = stamp();
        demoJobLog(job, "info", "worker picked up job");
      }, 600);
      setTimeout(() => {
        const d = demoStore.deployments.find((x) => x.id === resId);
        if (d && d.status !== "rolled_back") {
          d.status = "ready";
          d.finished_at = stamp();
          demoPushLog(projectId, "info", "deployments", "deployment " + d.id + " ready at " + d.preview_url);
          demoEmit(projectId, "deployment.ready", { deployment_id: d.id, status: "ready", branch: d.branch, preview_url: d.preview_url });
        }
        job.status = "completed";
        job.finished_at = stamp();
        demoJobLog(job, "info", "job completed");
      }, 2400);
      return { ...dep, job_id: job.id } as Deployment;
    }
    return this.request<Deployment>("/api/v1/projects/" + projectId + "/deployments", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async rollbackDeployment(projectId: string, deploymentId: string): Promise<Deployment> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "developer");
      const dep = demoStore.deployments.find((d) => d.id === deploymentId && d.project_id === projectId);
      if (!dep) throw new ApiClientError(404, "deployment_not_found", "Deployment not found");
      dep.status = "rolled_back";
      dep.finished_at = new Date().toISOString();
      demoPushLog(projectId, "warn", "deployments", "deployment " + dep.id + " rolled back");
      demoEmit(projectId, "deployment.rolled_back", { deployment_id: dep.id, status: "rolled_back" });
      return { ...dep };
    }
    return this.request<Deployment>("/api/v1/projects/" + projectId + "/deployments/" + deploymentId + "/rollback", { method: "POST" }, 0);
  }

  async listBuckets(projectId: string): Promise<R2Bucket[]> {
    if (this.demoMode) return demoStore.buckets.filter((b) => b.project_id === projectId);
    const res = await this.request<{ buckets: R2Bucket[] }>("/api/v1/projects/" + projectId + "/storage/buckets");
    return res.buckets;
  }

  async createBucket(projectId: string, input: { name: string; jurisdiction: R2Jurisdiction; public_access: boolean; custom_domain?: string }): Promise<R2Bucket> {
    if (this.demoMode) {
      await sleep(200);
      assertDemoRole(this.activeRole, "admin");
      if (demoStore.buckets.some((b) => b.project_id === projectId && b.name === input.name)) {
        throw new ApiClientError(409, "bucket_exists", "An R2 bucket with that name already exists in this project.");
      }
      const bucket: R2Bucket = {
        id: uid("bkt"),
        project_id: projectId,
        name: input.name,
        jurisdiction: input.jurisdiction,
        public_access: input.public_access,
        custom_domain: input.custom_domain || "",
        object_count: 0,
        total_size_bytes: 0,
        created_at: new Date().toISOString(),
      };
      demoStore.buckets.push(bucket);
      demoRecordUsage(projectId, "r2.bucket_created");
      return bucket;
    }
    return this.request<R2Bucket>("/api/v1/projects/" + projectId + "/storage/buckets", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async deleteBucket(projectId: string, bucketId: string): Promise<void> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      demoStore.buckets = demoStore.buckets.filter((b) => !(b.project_id === projectId && b.id === bucketId));
      demoStore.objects = demoStore.objects.filter((o) => o.bucket_id !== bucketId);
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId, { method: "DELETE" }, 0);
  }

  async listObjects(projectId: string, bucketId: string): Promise<{ bucket: R2Bucket; objects: R2Object[] }> {
    if (this.demoMode) {
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      return { bucket: { ...bucket }, objects: demoStore.objects.filter((o) => o.bucket_id === bucketId) };
    }
    return this.request<{ bucket: R2Bucket; objects: R2Object[] }>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/objects");
  }

  async confirmObjectUpload(projectId: string, bucketId: string, input: { object_key: string; content_type?: string; size_bytes?: number }): Promise<{ recorded: boolean }> {
    if (this.demoMode) {
      await sleep(120);
      return { recorded: true };
    }
    return this.request<{ recorded: boolean }>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/objects/confirm", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async presignObject(projectId: string, bucketId: string, input: { object_key: string; content_type: string; size_bytes: number }): Promise<PresignResponse> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "developer");
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      const obj: R2Object = {
        id: uid("obj"),
        bucket_id: bucketId,
        object_key: input.object_key,
        content_type: input.content_type || "application/octet-stream",
        size_bytes: input.size_bytes || 4096,
        etag: '"' + Math.random().toString(16).slice(2, 12) + '"',
        uploaded_by: DEMO_USERS[this.activeRole].id,
        uploaded_at: new Date().toISOString(),
      };
      demoStore.objects = demoStore.objects.filter((o) => !(o.bucket_id === bucketId && o.object_key === input.object_key));
      demoStore.objects.push(obj);
      demoRecordUsage(projectId, "r2.presign_put");
      const bObjs = demoStore.objects.filter((o) => o.bucket_id === bucketId);
      bucket.object_count = bObjs.length;
      bucket.total_size_bytes = bObjs.reduce((s, o) => s + o.size_bytes, 0);
      return {
        upload_url: "https://demo-cf-account-001.r2.cloudflarestorage.com/" + bucket.name + "/" + input.object_key + "?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Expires=900&X-Amz-Signature=" + uid("sig"),
        method: "PUT",
        expires_at: new Date(Date.now() + 15 * 60000).toISOString(),
        object: obj,
      };
    }
    return this.request<PresignResponse>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/objects/presign", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async deleteObject(projectId: string, bucketId: string, objectKey: string): Promise<void> {
    if (this.demoMode) {
      await sleep(150);
      assertDemoRole(this.activeRole, "developer");
      demoStore.objects = demoStore.objects.filter((o) => !(o.bucket_id === bucketId && o.object_key === objectKey));
      const bucket = demoStore.buckets.find((b) => b.id === bucketId);
      if (bucket) {
        const bObjs = demoStore.objects.filter((o) => o.bucket_id === bucketId);
        bucket.object_count = bObjs.length;
        bucket.total_size_bytes = bObjs.reduce((s, o) => s + o.size_bytes, 0);
      }
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/objects/" + encodeURIComponent(objectKey), { method: "DELETE" }, 0);
  }

  async getDatabaseProvisionerStatus(): Promise<DatabaseProvisionerStatus> {
    if (this.demoMode) {
      return { mode: "stub", requested_mode: "stub", provider: "stub", live: false, api_key_set: false, default_region: "aws-us-east-1", regions: NEON_REGIONS, org_id_set: false };
    }
    return this.request<DatabaseProvisionerStatus>("/api/v1/system/databases/provisioner");
  }

  async getDatabaseConnection(projectId: string, dbId: string, reveal = false): Promise<DatabaseConnectionInfo> {
    if (this.demoMode) {
      const db = demoStore.databases.find((d) => d.id === dbId && d.project_id === projectId);
      if (!db) throw new ApiClientError(404, "database_not_found", "database instance not found");
      const direct = db.connection_uri.replace(/(@[^/:?]+):\d+/, "$1:5432");
      const pooled = db.connection_uri.replace(/(@[^/:?]+):\d+/, "$1:6432");
      const mask = (u: string) => u.replace(/(:\/\/[^:/@]+:)([^@]+)(@)/, "$1••••••••$3");
      return {
        database_id: db.id, name: db.name, provider: db.provider || db.provision_mode || "stub", pooled_uri: reveal ? pooled : mask(pooled),
        direct_uri: reveal ? direct : mask(direct), masked_pooled_uri: mask(pooled), masked_direct_uri: mask(direct), revealed: reveal, pooling_enabled: db.pooling_enabled,
      };
    }
    return this.request<DatabaseConnectionInfo>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/connection" + (reveal ? "?reveal=true" : ""));
  }


  // Upgrade 12: SQL Studio (Schema Explorer, Table Browser, Query Runner, Saved Queries & History)
  async getSQLSchema(projectId: string, dbId: string): Promise<SQLSchemaResponse> {
    if (this.demoMode) {
      await sleep(100);
      return {
        database_id: dbId,
        mode: "demo",
        schemas: ["public"],
        tables: DEMO_SQL_TABLES.map(({ rows: _r, ...meta }) => meta),
      };
    }
    return this.request<SQLSchemaResponse>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/schema");
  }

  async getSQLTableRows(
    projectId: string,
    dbId: string,
    schema: string,
    table: string,
    opts?: { limit?: number; offset?: number; order_by?: string; order_dir?: "asc" | "desc" }
  ): Promise<SQLTableRowsResponse> {
    const limit = opts?.limit ?? 50;
    const offset = opts?.offset ?? 0;
    const orderBy = opts?.order_by ?? "";
    const orderDir = opts?.order_dir ?? "asc";
    if (this.demoMode) {
      await sleep(80);
      const t = DEMO_SQL_TABLES.find((x) => x.schema === schema && x.name === table);
      if (!t) throw new ApiClientError(404, "table_not_found", "table not found in schema");
      const cols = t.columns.map((c) => c.name);
      if (orderBy && !cols.includes(orderBy)) {
        throw new ApiClientError(400, "invalid_order_by", "order_by must match an existing column on the table");
      }
      const sorted = [...t.rows];
      if (orderBy) {
        sorted.sort((a, b) => {
          const sa = String((a as Record<string, unknown>)[orderBy] ?? "");
          const sb = String((b as Record<string, unknown>)[orderBy] ?? "");
          return orderDir === "desc" ? sb.localeCompare(sa) : sa.localeCompare(sb);
        });
      }
      const pageRows = sorted.slice(offset, offset + limit);
      return {
        database_id: dbId,
        schema,
        table,
        columns: cols,
        rows: pageRows,
        row_count: pageRows.length,
        total_estimate: sorted.length,
        limit,
        offset,
        duration_ms: 4,
        mode: "demo",
      };
    }
    const qs = new URLSearchParams();
    qs.set("limit", String(limit));
    qs.set("offset", String(offset));
    if (orderBy) qs.set("order_by", orderBy);
    if (orderDir) qs.set("order_dir", orderDir);
    return this.request<SQLTableRowsResponse>(
      "/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/tables/" + encodeURIComponent(schema) + "/" + encodeURIComponent(table) + "/rows?" + qs.toString()
    );
  }

  async runSQLQuery(projectId: string, dbId: string, input: SQLQueryRequest): Promise<SQLQueryResponse> {
    if (this.demoMode) {
      await sleep(110);
      const sql = (input.sql || "").trim();
      if (!sql) throw new ApiClientError(400, "empty_sql", "sql query is required");
      const readOnly = input.read_only !== false;
      if (!readOnly) assertDemoRole(this.activeRole, "developer");
      const upper = sql.replace(/^--.*\n/gm, "").trim().toUpperCase();
      const isWrite = /^(INSERT|UPDATE|DELETE|CREATE|ALTER|DROP|TRUNCATE|GRANT|REVOKE)\b/.test(upper);
      const pushHist = (status: "ok" | "error", rowCount: number, errMsg = "") => {
        const list = demoSqlHistoryByDb[dbId] || [];
        list.unshift({
          id: uid("sqlh"),
          project_id: projectId,
          database_id: dbId,
          user_id: "usr_demo",
          user_email: "owner@acmecloud.dev",
          query_sql: sql,
          read_only: readOnly,
          row_count: rowCount,
          duration_ms: 5,
          status,
          error_message: errMsg || undefined,
          created_at: new Date().toISOString(),
        });
        demoSqlHistoryByDb[dbId] = list.slice(0, 50);
      };
      if (isWrite && readOnly) {
        const msg = "cannot execute write statement in a read-only transaction";
        pushHist("error", 0, msg);
        throw new ApiClientError(422, "sql_execution_error", msg);
      }
      if (isWrite) {
        pushHist("ok", 1);
        return {
          database_id: dbId,
          mode: "demo",
          read_only: false,
          columns: ["status"],
          rows: [{ status: "ok (demo write simulated)" }],
          row_count: 1,
          truncated: false,
          command_tag: upper.split(/\s+/)[0] + " 1",
          duration_ms: 5,
        };
      }
      if (upper.startsWith("SHOW TABLES") || upper.includes("INFORMATION_SCHEMA.TABLES")) {
        const rows = DEMO_SQL_TABLES.map((t) => ({ table_schema: t.schema, table_name: t.name, table_type: t.type, row_estimate: t.row_estimate }));
        pushHist("ok", rows.length);
        return {
          database_id: dbId,
          mode: "demo",
          read_only: readOnly,
          columns: ["table_schema", "table_name", "table_type", "row_estimate"],
          rows,
          row_count: rows.length,
          truncated: false,
          command_tag: "SELECT " + rows.length,
          duration_ms: 4,
        };
      }
      if (upper.includes("VERSION()") || upper.includes("NOW()")) {
        pushHist("ok", 1);
        return {
          database_id: dbId,
          mode: "demo",
          read_only: readOnly,
          columns: ["now", "version"],
          rows: [{ now: new Date().toISOString(), version: "PostgreSQL 17.2 (PopDeploy SQL Studio Demo)" }],
          row_count: 1,
          truncated: false,
          command_tag: "SELECT 1",
          duration_ms: 3,
        };
      }
      const matched = DEMO_SQL_TABLES.find((t) => sql.toLowerCase().includes(t.name));
      if (matched) {
        const cols = matched.columns.map((c) => c.name);
        pushHist("ok", matched.rows.length);
        return {
          database_id: dbId,
          mode: "demo",
          read_only: readOnly,
          columns: cols,
          rows: matched.rows,
          row_count: matched.rows.length,
          truncated: false,
          command_tag: "SELECT " + matched.rows.length,
          duration_ms: 4,
        };
      }
      pushHist("ok", 1);
      return {
        database_id: dbId,
        mode: "demo",
        read_only: readOnly,
        columns: ["result"],
        rows: [{ result: 1 }],
        row_count: 1,
        truncated: false,
        command_tag: "SELECT 1",
        duration_ms: 3,
      };
    }
    return this.request<SQLQueryResponse>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/query", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async listSQLSavedQueries(projectId: string, dbId: string): Promise<SQLSavedQuery[]> {
    if (this.demoMode) {
      await sleep(60);
      if (!demoSqlSavedByDb[dbId]) {
        demoSqlSavedByDb[dbId] = [
          {
            id: "sqlq_demo_1",
            project_id: projectId,
            database_id: dbId,
            name: "Active Users by Plan",
            query_sql: 'SELECT id, email, plan, country, created_at FROM "public"."users" LIMIT 50;',
            created_by: "usr_demo",
            created_at: "2026-12-24T09:00:00Z",
            updated_at: "2026-12-24T09:00:00Z",
          },
        ];
      }
      return [...demoSqlSavedByDb[dbId]];
    }
    const res = await this.request<{ queries: SQLSavedQuery[] }>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/saved");
    return res.queries || [];
  }

  async saveSQLQuery(projectId: string, dbId: string, input: { id?: string; name: string; query_sql: string }): Promise<SQLSavedQuery> {
    if (this.demoMode) {
      await sleep(80);
      assertDemoRole(this.activeRole, "developer");
      const now = new Date().toISOString();
      const list = demoSqlSavedByDb[dbId] || [];
      const existingIdx = input.id ? list.findIndex((q) => q.id === input.id) : -1;
      const saved: SQLSavedQuery =
        existingIdx >= 0
          ? { ...list[existingIdx], name: input.name, query_sql: input.query_sql, updated_at: now }
          : {
              id: uid("sqlq"),
              project_id: projectId,
              database_id: dbId,
              name: input.name,
              query_sql: input.query_sql,
              created_by: "usr_demo",
              created_at: now,
              updated_at: now,
            };
      if (existingIdx >= 0) {
        list[existingIdx] = saved;
      } else {
        list.unshift(saved);
      }
      demoSqlSavedByDb[dbId] = list;
      return saved;
    }
    const res = await this.request<{ query: SQLSavedQuery }>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/saved", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
    return res.query;
  }

  async deleteSQLSavedQuery(projectId: string, dbId: string, queryId: string): Promise<void> {
    if (this.demoMode) {
      await sleep(60);
      assertDemoRole(this.activeRole, "developer");
      demoSqlSavedByDb[dbId] = (demoSqlSavedByDb[dbId] || []).filter((q) => q.id !== queryId);
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/saved/" + encodeURIComponent(queryId), {
      method: "DELETE",
    }, 0);
  }

  async listSQLHistory(projectId: string, dbId: string): Promise<SQLQueryHistoryEntry[]> {
    if (this.demoMode) {
      await sleep(60);
      return [...(demoSqlHistoryByDb[dbId] || [])];
    }
    const res = await this.request<{ history: SQLQueryHistoryEntry[] }>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/sql/history");
    return res.history || [];
  }

  async listDatabases(projectId: string): Promise<DatabaseInstance[]> {
    if (this.demoMode) return demoStore.databases.filter((d) => d.project_id === projectId);
    const res = await this.request<{ databases: DatabaseInstance[] }>("/api/v1/projects/" + projectId + "/databases");
    return res.databases;
  }

  async createDatabase(projectId: string, input: { name: string; tier: DatabaseTier; region: string; pooling_enabled: boolean; neon_region?: string }): Promise<DatabaseInstance> {
    if (this.demoMode) {
      await sleep(240);
      assertDemoRole(this.activeRole, "admin");
      const storageMap: Record<DatabaseTier, number> = { nano: 10, micro: 20, small: 50, medium: 100 };
      const port = input.pooling_enabled ? 6432 : 5432;
      const secret = uid("ecopg");
      const uri = "postgres://eco_app:" + secret + "@" + input.name + ".db.eco-upgradable.internal:" + port + "/" + input.name.replaceAll("-", "_") + "?sslmode=require";
      const db: DatabaseInstance = {
        id: uid("db"),
        project_id: projectId,
        name: input.name,
        engine: "postgres",
        version: "17.2",
        tier: input.tier,
        region: input.region,
        status: "running",
        pooling_enabled: input.pooling_enabled,
        storage_gb: storageMap[input.tier],
        connection_uri: uri,
        masked_uri: uri.replace(secret, "••••••••"),
        created_at: new Date().toISOString(),
      };
      demoStore.databases.push(db);
      demoRecordUsage(projectId, "db.provisioned");
      db.status = "provisioning";
      const job = demoCreateJob(projectId, "eco.jobs.databases", "database.provision", db.id);
      const resId = db.id;
      setTimeout(() => {
        job.status = "running";
        job.attempts = 1;
        job.started_at = stamp();
        demoJobLog(job, "info", "worker picked up job");
      }, 600);
      setTimeout(() => {
        const d = demoStore.databases.find((x) => x.id === resId);
        if (d) d.status = "running";
        job.status = "completed";
        job.finished_at = stamp();
        demoJobLog(job, "info", "job completed");
      }, 2400);
      return { ...db, job_id: job.id } as DatabaseInstance;
    }
    return this.request<DatabaseInstance>("/api/v1/projects/" + projectId + "/databases", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async pauseDatabase(projectId: string, dbId: string): Promise<DatabaseInstance> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      const db = demoStore.databases.find((d) => d.id === dbId && d.project_id === projectId);
      if (!db) throw new ApiClientError(404, "database_not_found", "Database not found");
      if (db.status !== "running" && db.status !== "ready") {
        throw new ApiClientError(409, "invalid_database_state", 'cannot pause database in status "' + db.status + '"' + (db.status === "paused" ? ": database is already paused" : ""));
      }
      db.status = "pausing";
      demoPushLog(projectId, "info", "databases", "database " + db.name + " -> pausing");
      const pid = db.id;
      setTimeout(() => {
        const d = demoStore.databases.find((x) => x.id === pid);
        if (d && d.status === "pausing") {
          d.status = "paused";
          d.paused_at = stamp();
          d.wal_lsn = demoLSN();
          demoPushLog(projectId, "info", "databases", "database " + d.name + " paused at LSN " + d.wal_lsn);
        }
      }, 1500);
      return { ...db, job_id: uid("job") };
    }
    return this.request<DatabaseInstance>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/pause", { method: "POST" }, 0);
  }

  async resumeDatabase(projectId: string, dbId: string): Promise<DatabaseInstance> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      const db = demoStore.databases.find((d) => d.id === dbId && d.project_id === projectId);
      if (!db) throw new ApiClientError(404, "database_not_found", "Database not found");
      if (db.status !== "paused") {
        throw new ApiClientError(409, "invalid_database_state", 'cannot resume database in status "' + db.status + '"' + (db.status === "running" ? ": database is already running" : ""));
      }
      db.status = "resuming";
      demoPushLog(projectId, "info", "databases", "database " + db.name + " -> resuming");
      const rid = db.id;
      setTimeout(() => {
        const d = demoStore.databases.find((x) => x.id === rid);
        if (d && d.status === "resuming") {
          d.status = "running";
          d.resumed_at = stamp();
          demoPushLog(projectId, "info", "databases", "database " + d.name + " resumed");
        }
      }, 1800);
      return { ...db, job_id: uid("job") };
    }
    return this.request<DatabaseInstance>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/resume", { method: "POST" }, 0);
  }

  async branchDatabase(projectId: string, dbId: string, name: string, pointInTime?: string): Promise<DatabaseInstance> {
    if (this.demoMode) {
      await sleep(220);
      assertDemoRole(this.activeRole, "developer");
      const parent = demoStore.databases.find((d) => d.id === dbId && d.project_id === projectId);
      if (!parent) throw new ApiClientError(404, "database_not_found", "Source database not found");
      if (parent.status !== "running" && parent.status !== "ready") {
        throw new ApiClientError(409, "invalid_database_state", 'cannot branch database in status "' + parent.status + '": branches can only be created from a running database');
      }
      if (demoStore.databases.some((d) => d.project_id === projectId && d.name === name)) {
        throw new ApiClientError(409, "database_exists", "A database instance with that branch name already exists");
      }
      const secret = uid("ecopg");
      const uri = "postgres://eco_app:" + secret + "@" + name + ".db.eco-upgradable.internal:6432/" + name.replaceAll("-", "_") + "?sslmode=require";
      const branch: DatabaseInstance = {
        ...parent,
        id: uid("db"),
        name,
        status: "running",
        parent_db_id: parent.id,
        parent_id: parent.id,
        branch_name: name,
        branch_point_lsn: demoLSN(),
        branch_point_in_time: pointInTime || stamp(),
        paused_at: undefined,
        resumed_at: undefined,
        connection_uri: uri,
        masked_uri: uri.replace(secret, "••••••••"),
        created_at: new Date().toISOString(),
      };
      demoStore.databases.push(branch);
      demoRecordUsage(projectId, "db.branched");
      branch.status = "branching";
      const job = demoCreateJob(projectId, "eco.jobs.databases", "database.branch", branch.id);
      const resId = branch.id;
      setTimeout(() => {
        job.status = "running";
        job.attempts = 1;
        job.started_at = stamp();
        demoJobLog(job, "info", "worker picked up job");
      }, 600);
      setTimeout(() => {
        const d = demoStore.databases.find((x) => x.id === resId);
        if (d) d.status = "running";
        job.status = "completed";
        job.finished_at = stamp();
        demoJobLog(job, "info", "job completed");
      }, 2400);
      return { ...branch, job_id: job.id } as DatabaseInstance;
    }
    return this.request<DatabaseInstance>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/branch", {
      method: "POST",
      body: JSON.stringify(pointInTime ? { branch_name: name, point_in_time: pointInTime } : { branch_name: name }),
    }, 0);
  }

  async deleteDatabase(projectId: string, dbId: string): Promise<void> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      demoStore.databases = demoStore.databases.filter((d) => !(d.id === dbId && d.project_id === projectId));
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/databases/" + dbId, { method: "DELETE" }, 0);
  }

  async listUpgradeReleases(): Promise<UpgradeRelease[]> {
    if (this.demoMode) return demoStore.releases.map((r) => enrichDemoRelease(r));
    const res = await this.request<{ releases: UpgradeRelease[] }>("/api/v1/upgrades/releases");
    return res.releases;
  }

  async listProjectUpgrades(projectId: string): Promise<ProjectUpgradesResponse> {
    if (this.demoMode) {
      const proj = demoStore.projects.find((p) => p.id === projectId);
      return {
        project_id: projectId,
        current_version: proj?.platform_version || "2.4.0",
        runs: demoStore.upgradeRuns.filter((r) => r.project_id === projectId),
      };
    }
    return this.request<ProjectUpgradesResponse>("/api/v1/projects/" + projectId + "/upgrades");
  }

  async runUpgradePreflight(projectId: string, targetVersion: string): Promise<PreflightResult> {
    if (this.demoMode) {
      await sleep(260);
      assertDemoRole(this.activeRole, "developer");
      const proj = demoStore.projects.find((p) => p.id === projectId);
      const rel = demoStore.releases.find((r) => r.version === targetVersion);
      if (!proj || !rel) throw new ApiClientError(404, "release_not_found", "Release not found");
      const compatible = proj.platform_version >= rel.min_compatible_version && proj.platform_version <= rel.version &&
        !demoStore.upgradeRuns.some((r) => r.project_id === projectId && ["pending", "running", "paused"].includes(r.status)) &&
        !demoStore.databases.some((d) => d.project_id === projectId && d.status !== "running");
      const bucketCount = demoStore.buckets.filter((b) => b.project_id === projectId).length;
      const dbCount = demoStore.databases.filter((d) => d.project_id === projectId).length;
      const result: PreflightResult = {
        project_id: projectId,
        current_version: proj.platform_version,
        target_version: targetVersion,
        compatible,
        checked_at: new Date().toISOString(),
        checks: (() => {
          const activeRun = demoStore.upgradeRuns.some((r) => r.project_id === projectId && ["pending", "running", "paused"].includes(r.status));
          const dbs = demoStore.databases.filter((d) => d.project_id === projectId);
          const unhealthy = dbs.filter((d) => d.status !== "running");
          const noPool = dbs.filter((d) => !d.pooling_enabled);
          const downgrade = proj.platform_version > rel.version;
          const blocked = !compatible || downgrade;
          return [
            {
              name: "version_path",
              status: blocked ? "failed" : "passed",
              severity: "blocker",
              duration_ms: 3,
              detail: blocked
                ? downgrade
                  ? "Downgrades are not supported (" + proj.platform_version + " -> " + targetVersion + ")"
                  : "Project version " + proj.platform_version + " is below minimum compatible " + rel.min_compatible_version
                : "Upgrade path " + proj.platform_version + " -> " + targetVersion + " is supported (min " + rel.min_compatible_version + ")",
              remediation: blocked ? "Choose a newer release whose minimum compatible version is satisfied." : undefined,
              evidence: { current: proj.platform_version, target: targetVersion, min_compatible: rel.min_compatible_version },
            },
            {
              name: "schema_migrations",
              status: "passed",
              severity: "blocker",
              duration_ms: 6,
              detail: "Pending SQL migrations are expand-contract safe across " + dbCount + " Postgres 17 instance(s)",
              evidence: { pending_migrations: 0, contract_phase: false },
            },
            {
              name: "worker_runtime_compat",
              status: rel.breaking ? "warning" : "passed",
              severity: rel.breaking ? "warning" : "info",
              duration_ms: 4,
              detail: rel.breaking ? targetVersion + " includes breaking runtime changes" : "Workers compatibility_date and nodejs_compat flags verified",
              remediation: rel.breaking ? "Test on a preview deployment and prefer a canary rollout with manual gates." : undefined,
              evidence: { compatibility_date: "2026-12-01", nodejs_compat: true },
            },
            {
              name: "r2_bindings",
              status: bucketCount > 0 ? "passed" : "warning",
              severity: bucketCount > 0 ? "info" : "warning",
              duration_ms: 5,
              detail: bucketCount > 0 ? "Verified " + bucketCount + " Cloudflare R2 bucket binding(s) and CORS policies" : "No R2 buckets bound to this project",
              remediation: bucketCount > 0 ? undefined : "Create or bind an R2 bucket if the release depends on object storage.",
              evidence: { buckets: bucketCount },
            },
            {
              name: "database_health",
              status: unhealthy.length > 0 ? "failed" : noPool.length > 0 ? "warning" : "passed",
              severity: unhealthy.length > 0 ? "blocker" : noPool.length > 0 ? "warning" : "info",
              duration_ms: 8,
              detail:
                unhealthy.length > 0
                  ? unhealthy.length + " database instance(s) not ready (paused/provisioning)"
                  : noPool.length > 0
                    ? noPool.length + " instance(s) without connection pooling"
                    : dbs.length + " Postgres 17 instance(s) ready with pooling enabled",
              remediation: unhealthy.length > 0 ? "Resume paused databases and wait for provisioning to finish." : noPool.length > 0 ? "Enable connection pooling before upgrading." : undefined,
              evidence: { total: dbs.length, not_ready: unhealthy.length, pooling_disabled: noPool.length },
            },
            {
              name: "active_deployments",
              status: activeRun ? "failed" : "passed",
              severity: "blocker",
              duration_ms: 2,
              detail: activeRun ? "Another upgrade run is in progress" : "No conflicting deployment or upgrade run in progress",
              remediation: activeRun ? "Wait for the active run to finish or roll it back." : undefined,
            },
            {
              name: "rollback_snapshot",
              status: "passed",
              severity: "info",
              duration_ms: 3,
              detail: "Snapshot target ready; rollback window 7 days to " + proj.platform_version,
              evidence: { rollback_window_hours: 168, target: proj.platform_version },
            },
          ] as PreflightResult["checks"];
        })(),
      };
      const enrichedRel = enrichDemoRelease(rel);
      result.checks = result.checks.map((c) => ({
        ...c,
        evidence: {
          ...(c.evidence || {}),
          current_version: proj.platform_version,
          target_version: targetVersion,
          pending_migrations: rel.breaking ? 3 : 1,
          migrations_included: enrichedRel.migrations_included,
          r2_buckets_checked: bucketCount,
          db_instances_checked: dbCount,
          active_deployments_count: demoStore.deployments.filter((d) => d.project_id === projectId && ["queued", "building"].includes(d.status)).length,
          compat_date: enrichedRel.worker_compat_date,
          snapshot_target: "snap_" + projectId + "_" + proj.platform_version.replace(/\./g, "_"),
          estimated_downtime_ms: rel.breaking ? 4500 : 0,
          release_channel: enrichedRel.channel,
        },
      }));
      demoAudit(projectId, "upgrade.preflight", "upgrade_preflight", projectId, this.activeRole, { from: proj.platform_version, to: targetVersion, compatible: result.compatible });
      return result;
    }
    return this.request<PreflightResult>("/api/v1/projects/" + projectId + "/upgrades/preflight", {
      method: "POST",
      body: JSON.stringify({ target_version: targetVersion }),
    }, 0);
  }

  async applyUpgrade(projectId: string, targetVersion: string, strategy: UpgradeStrategy, autoAdvance = true): Promise<UpgradeRun> {
    if (this.demoMode) {
      await sleep(200);
      assertDemoRole(this.activeRole, "admin");
      const proj = demoStore.projects.find((p) => p.id === projectId);
      if (!proj) throw new ApiClientError(404, "project_not_found", "Project not found");
      if (demoStore.upgradeRuns.some((r) => r.project_id === projectId && ["pending", "running", "paused"].includes(r.status))) {
        throw new ApiClientError(409, "upgrade_run_active", "Another upgrade run is already in progress for this project.");
      }
      const pre = await this.runUpgradePreflight(projectId, targetVersion);
      if (!pre.compatible) {
        throw new ApiClientError(422, "preflight_failed", "Preflight checks failed for " + targetVersion, undefined, pre);
      }
      const run: UpgradeRun = {
        id: uid("upg"),
        project_id: projectId,
        from_version: proj.platform_version,
        to_version: targetVersion,
        strategy,
        status: "pending",
        initiated_by: DEMO_USERS[this.activeRole].id,
        started_at: stamp(),
        auto_advance: autoAdvance,
        current_stage: "queued",
        traffic_percent: 0,
        awaiting_advance: false,
        steps: demoStages(strategy).map((st) => ({ name: st.name, status: "pending", duration_ms: 0, message: "Pending", traffic_percent: st.traffic })),
        logs: [new Date().toLocaleTimeString() + " run created and queued on eco.jobs.upgrades"],
      };
      const job = demoCreateJob(projectId, "eco.jobs.upgrades", "upgrade.apply", run.id);
      run.job_id = job.id;
      demoStore.upgradeRuns.unshift(run);
      demoRecordUsage(projectId, "upgrade.applied");
      void demoExecuteUpgrade(projectId, run.id);
      return structuredClone(run);
    }
    return this.request<UpgradeRun>("/api/v1/projects/" + projectId + "/upgrades/apply", {
      method: "POST",
      body: JSON.stringify({ target_version: targetVersion, strategy, auto_advance: autoAdvance }),
    }, 0);
  }

  async rollbackUpgrade(projectId: string, runId: string): Promise<UpgradeRun> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      const run = demoStore.upgradeRuns.find((r) => r.id === runId && r.project_id === projectId);
      if (!run) throw new ApiClientError(404, "upgrade_run_not_found", "Upgrade run not found");
      if (run.status === "rolled_back") {
        throw new ApiClientError(409, "already_rolled_back", "This upgrade run was already rolled back.");
      }
      if (run.status === "pending" || run.status === "running" || run.status === "paused") {
        demoControl(runId).rollbackRequested = true;
        demoRunLog(run, "rollback requested by operator");
        await sleep(400);
        return structuredClone(run);
      }
      run.status = "rolled_back";
      run.traffic_percent = 0;
      run.steps = [
        ...run.steps,
        { name: "rollback", status: "rolled_back", duration_ms: 580, message: "Reverted project runtime to " + run.from_version },
      ];
      demoRunLog(run, "rolled back to " + run.from_version);
      const proj = demoStore.projects.find((p) => p.id === projectId);
      if (proj) proj.platform_version = run.from_version;
      return structuredClone(run);
    }
    return this.request<UpgradeRun>("/api/v1/projects/" + projectId + "/upgrades/" + runId + "/rollback", { method: "POST" }, 0);
  }

  // ---------------- Batch 2: background jobs ----------------

  async listProjectJobs(projectId: string): Promise<ProjectJobsResponse> {
    if (this.demoMode) {
      return {
        project_id: projectId,
        bus: "demo",
        subjects: ["eco.jobs.deployments", "eco.jobs.upgrades", "eco.jobs.databases"],
        jobs: demoJobs.filter((j) => j.project_id === projectId).map((j) => ({ ...j, logs: [...j.logs] })),
      };
    }
    return this.request<ProjectJobsResponse>("/api/v1/projects/" + projectId + "/jobs");
  }

  async getJob(jobId: string): Promise<Job> {
    if (this.demoMode) {
      const job = demoJobs.find((j) => j.id === jobId);
      if (!job) throw new ApiClientError(404, "job_not_found", "Job not found");
      return { ...job, logs: [...job.logs] };
    }
    return this.request<Job>("/api/v1/jobs/" + jobId);
  }

  // ---------------- Batch 2: R2 bucket configuration ----------------

  async getBucketCORS(projectId: string, bucketId: string): Promise<R2CORSResponse> {
    if (this.demoMode) {
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      if (!demoCors.has(bucketId)) {
        demoCors.set(bucketId, [
          { id: "default", allowed_origins: ["https://acmecloud.dev"], allowed_methods: ["GET", "PUT", "HEAD"], allowed_headers: ["*"], max_age_seconds: 3600 },
        ]);
      }
      return { bucket_id: bucketId, bucket: bucket.name, rules: demoCors.get(bucketId) || [], r2_mode: "stub" };
    }
    return this.request<R2CORSResponse>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/cors");
  }

  async updateBucketCORS(projectId: string, bucketId: string, rules: R2CORSRule[]): Promise<R2CORSResponse> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "admin");
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      const allowed = new Set(["GET", "PUT", "POST", "DELETE", "HEAD"]);
      for (const rule of rules) {
        if (!rule.allowed_origins.length) throw new ApiClientError(400, "invalid_cors", "Each CORS rule needs at least one allowed origin.");
        if (!rule.allowed_methods.length || rule.allowed_methods.some((m) => !allowed.has(m.toUpperCase()))) {
          throw new ApiClientError(400, "invalid_cors", "CORS methods must be one of GET, PUT, POST, DELETE, HEAD.");
        }
      }
      const normalized = rules.map((r) => ({ ...r, allowed_methods: r.allowed_methods.map((m) => m.toUpperCase()) }));
      demoCors.set(bucketId, normalized);
      return { bucket_id: bucketId, bucket: bucket.name, rules: normalized, r2_mode: "stub" };
    }
    return this.request<R2CORSResponse>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/cors", {
      method: "PUT",
      body: JSON.stringify({ rules }),
    }, 0);
  }

  async getBucketUsage(projectId: string, bucketId: string): Promise<R2BucketUsageResponse> {
    if (this.demoMode) {
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      const objs = demoStore.objects.filter((o) => o.bucket_id === bucketId);
      const payload = objs.reduce((sum, o) => sum + o.size_bytes, 0) || bucket.total_size_bytes;
      const count = objs.length || bucket.object_count;
      return {
        bucket_id: bucketId,
        jurisdiction: bucket.jurisdiction,
        r2_mode: "stub",
        public_access: {
          r2_dev_enabled: bucket.public_access,
          r2_dev_domain: bucket.public_access ? "pub-" + bucket.id.replace(/[^a-z0-9]/g, "") + ".r2.dev" : undefined,
          custom_domains: bucket.custom_domain ? [bucket.custom_domain] : [],
        },
        usage: {
          bucket_name: bucket.name,
          object_count: count,
          payload_bytes: payload,
          metadata_bytes: count * 256,
          storage_class: "Standard",
          class_a_ops_estimate: count * 2 + 12,
          class_b_ops_estimate: count * 40 + 180,
          measured_at: stamp(),
        },
      };
    }
    return this.request<R2BucketUsageResponse>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/usage");
  }

  async presignGetObject(projectId: string, bucketId: string, objectKey: string, expiresIn = 900): Promise<PresignGetResponse> {
    if (this.demoMode) {
      await sleep(140);
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      if (!demoStore.objects.some((o) => o.bucket_id === bucketId && o.object_key === objectKey)) {
        throw new ApiClientError(404, "object_not_found", "R2 object not found");
      }
      demoRecordUsage(projectId, "r2.presign_get");
      return {
        download_url: demoSigV4(bucket.name, objectKey, "GET"),
        method: "GET",
        expires_at: new Date(Date.now() + expiresIn * 1000).toISOString(),
        signed_headers: "host",
        object_key: objectKey,
        r2_mode: "stub",
      };
    }
    return this.request<PresignGetResponse>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/objects/presign-get", {
      method: "POST",
      body: JSON.stringify({ object_key: objectKey, expires_in_seconds: expiresIn }),
    }, 0);
  }

  // ---------------- Batch 2: staged upgrade controls ----------------

  async getUpgradeRun(projectId: string, runId: string): Promise<UpgradeRun> {
    if (this.demoMode) {
      const run = demoStore.upgradeRuns.find((r) => r.id === runId && r.project_id === projectId);
      if (!run) throw new ApiClientError(404, "upgrade_run_not_found", "Upgrade run not found");
      return structuredClone(run);
    }
    return this.request<UpgradeRun>("/api/v1/projects/" + projectId + "/upgrades/" + runId);
  }

  async pauseUpgrade(projectId: string, runId: string): Promise<UpgradeRun> {
    if (this.demoMode) {
      await sleep(120);
      assertDemoRole(this.activeRole, "admin");
      const run = demoStore.upgradeRuns.find((r) => r.id === runId && r.project_id === projectId);
      if (!run) throw new ApiClientError(404, "upgrade_run_not_found", "Upgrade run not found");
      if (run.status !== "running" && run.status !== "pending") {
        throw new ApiClientError(409, "invalid_run_state", "Only a running rollout can be paused (status: " + run.status + ").");
      }
      demoControl(runId).pauseRequested = true;
      demoRunLog(run, "pause requested by operator");
      return structuredClone(run);
    }
    return this.request<UpgradeRun>("/api/v1/projects/" + projectId + "/upgrades/" + runId + "/pause", { method: "POST" }, 0);
  }

  async advanceUpgrade(projectId: string, runId: string): Promise<UpgradeRun> {
    if (this.demoMode) {
      await sleep(120);
      assertDemoRole(this.activeRole, "admin");
      const run = demoStore.upgradeRuns.find((r) => r.id === runId && r.project_id === projectId);
      if (!run) throw new ApiClientError(404, "upgrade_run_not_found", "Upgrade run not found");
      if (run.status !== "paused") {
        throw new ApiClientError(409, "invalid_run_state", "Only a paused rollout can be advanced (status: " + run.status + ").");
      }
      const c = demoControl(runId);
      c.advanceCredits++;
      demoRunLog(run, "advance requested by operator");
      return structuredClone(run);
    }
    return this.request<UpgradeRun>("/api/v1/projects/" + projectId + "/upgrades/" + runId + "/advance", { method: "POST" }, 0);
  }


  // ---------------- Batch 3: usage metering & public access ----------------

  async getProjectUsage(projectId: string, query: { meter?: string; limit?: number } = {}): Promise<ProjectUsageResponse> {
    const limit = query.limit && query.limit > 0 ? query.limit : 25;
    if (this.demoMode) {
      let events = demoUsage.filter((e) => e.project_id === projectId);
      const summary = demoSummarize("project", projectId);
      if (query.meter) {
        events = events.filter((e) => e.meter === query.meter);
        summary.meters = summary.meters.filter((m) => m.meter === query.meter);
        summary.total_events = summary.meters.reduce((s, m) => s + m.events, 0);
        summary.estimated_total_usd_cents = summary.meters.reduce((s, m) => s + m.estimated_usd_cents, 0);
        summary.estimated_total_usd = summary.estimated_total_usd_cents / 100;
      }
      return {
        project_id: projectId,
        summary,
        recent_events: events.slice(-limit).reverse(),
        stub_pricing_usd_cents: DEMO_PRICES,
      };
    }
    const qs = new URLSearchParams();
    if (query.meter) qs.set("meter", query.meter);
    qs.set("limit", String(limit));
    return this.request<ProjectUsageResponse>("/api/v1/projects/" + projectId + "/usage?" + qs.toString());
  }

  async getOrgUsage(orgId: string): Promise<OrgUsageResponse> {
    if (this.demoMode) {
      return { org_id: orgId, summary: demoSummarize("org", orgId), stub_pricing_usd_cents: DEMO_PRICES };
    }
    return this.request<OrgUsageResponse>("/api/v1/orgs/" + orgId + "/usage");
  }

  async recordUsageEvent(projectId: string, input: { meter: string; quantity?: number; unit?: string }): Promise<UsageEvent> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      demoRecordUsage(projectId, input.meter, input.quantity || 1, input.unit || "count");
      return demoUsage[demoUsage.length - 1];
    }
    return this.request<UsageEvent>("/api/v1/projects/" + projectId + "/usage/events", { method: "POST", body: JSON.stringify(input) }, 0);
  }

  async updateBucketPublicAccess(projectId: string, bucketId: string, input: { public_access?: boolean; custom_domain?: string }): Promise<R2PublicAccessResponse> {
    if (this.demoMode) {
      await sleep(150);
      assertDemoRole(this.activeRole, "admin");
      const bucket = demoStore.buckets.find((b) => b.id === bucketId && b.project_id === projectId);
      if (!bucket) throw new ApiClientError(404, "bucket_not_found", "Bucket not found");
      if (input.public_access !== undefined) bucket.public_access = input.public_access;
      if (input.custom_domain !== undefined) bucket.custom_domain = input.custom_domain;
      return {
        bucket_id: bucketId,
        bucket: bucket.name,
        public_access: bucket.public_access,
        custom_domain: bucket.custom_domain,
        r2_public_access: { r2_dev_enabled: bucket.public_access, custom_domains: bucket.custom_domain ? [bucket.custom_domain] : [] },
        config: {
          bucket_id: bucketId,
          location_hint: "",
          storage_class: "Standard",
          jurisdiction: bucket.jurisdiction,
          cors_rules: demoCors.get(bucketId) || [],
          public_access: bucket.public_access,
          r2_dev_enabled: bucket.public_access,
          custom_domain: bucket.custom_domain,
          updated_at: new Date().toISOString(),
        },
        r2_mode: "stub",
      };
    }
    return this.request<R2PublicAccessResponse>("/api/v1/projects/" + projectId + "/storage/buckets/" + bucketId + "/public-access", {
      method: "PATCH",
      body: JSON.stringify(input),
    }, 0);
  }

  async listMembers(orgId: string): Promise<MemberRecord[]> {
    if (this.demoMode) return demoStore.members.filter((m) => m.org_id === orgId);
    const res = await this.request<{ members: MemberRecord[] }>("/api/v1/orgs/" + orgId + "/members");
    return res.members;
  }

  async addMember(orgId: string, input: { email: string; name: string; role: OrgRole }): Promise<MemberRecord> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "admin");
      if (input.role === "owner" && this.activeRole !== "owner") {
        throw new ApiClientError(403, "owner_only", "Only an organization owner can assign the owner role.");
      }
      const existing = demoStore.members.find((m) => m.org_id === orgId && m.email.toLowerCase() === input.email.toLowerCase());
      if (existing) {
        existing.role = input.role;
        return { ...existing };
      }
      const rec: MemberRecord = {
        org_id: orgId,
        user_id: uid("usr"),
        email: input.email.toLowerCase(),
        name: input.name || input.email.split("@")[0],
        role: input.role,
        joined_at: new Date().toISOString(),
      };
      demoStore.members.push(rec);
      return rec;
    }
    return this.request<MemberRecord>("/api/v1/orgs/" + orgId + "/members", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async updateMemberRole(orgId: string, userId: string, role: OrgRole): Promise<MemberRecord> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      const m = demoStore.members.find((x) => x.org_id === orgId && x.user_id === userId);
      if (!m) throw new ApiClientError(404, "member_not_found", "Member not found");
      if ((m.role === "owner" || role === "owner") && this.activeRole !== "owner") {
        throw new ApiClientError(403, "owner_only", "Only an organization owner can modify owner roles.");
      }
      if (m.role === "owner" && role !== "owner" && demoStore.members.filter((x) => x.org_id === orgId && x.role === "owner").length <= 1) {
        throw new ApiClientError(409, "last_owner", "Cannot demote the last remaining owner of an organization.");
      }
      m.role = role;
      return { ...m };
    }
    return this.request<MemberRecord>("/api/v1/orgs/" + orgId + "/members/" + userId, {
      method: "PATCH",
      body: JSON.stringify({ role }),
    }, 0);
  }

  async removeMember(orgId: string, userId: string): Promise<void> {
    if (this.demoMode) {
      await sleep(160);
      assertDemoRole(this.activeRole, "admin");
      const m = demoStore.members.find((x) => x.org_id === orgId && x.user_id === userId);
      if (!m) throw new ApiClientError(404, "member_not_found", "Member not found");
      if (m.role === "owner") throw new ApiClientError(409, "last_owner", "Cannot remove the organization owner.");
      demoStore.members = demoStore.members.filter((x) => !(x.org_id === orgId && x.user_id === userId));
      return;
    }
    await this.request("/api/v1/orgs/" + orgId + "/members/" + userId, { method: "DELETE" }, 0);
  }

  // ---------------- Batch 4: settings, webhooks, observability, DB lifecycle ----------------

  async updateOrg(orgId: string, input: { name?: string; slug?: string; plan?: string }): Promise<Organization> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "admin");
      const org = demoStore.orgs.find((o) => o.id === orgId);
      if (!org) throw new ApiClientError(404, "org_not_found", "Organization not found");
      if (input.slug) {
        const slug = demoSlugify(input.slug);
        if (demoStore.orgs.some((o) => o.id !== orgId && o.slug === slug)) throw new ApiClientError(409, "org_slug_exists", "An organization with that slug already exists");
        org.slug = slug;
      }
      if (input.name) org.name = input.name;
      if (input.plan) org.plan = input.plan;
      org.updated_at = stamp();
      return { ...org, role: this.activeRole };
    }
    return this.request<Organization>("/api/v1/orgs/" + orgId, { method: "PATCH", body: JSON.stringify(input) }, 0);
  }

  async getProject(projectId: string): Promise<Project> {
    if (this.demoMode) {
      const p = demoStore.projects.find((x) => x.id === projectId);
      if (!p) throw new ApiClientError(404, "project_not_found", "Project not found");
      return { ...p };
    }
    return this.request<Project>("/api/v1/projects/" + projectId);
  }

  async updateProject(projectId: string, input: { name?: string; slug?: string; region?: string; metadata?: Record<string, unknown> }): Promise<Project> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "admin");
      const p = demoStore.projects.find((x) => x.id === projectId);
      if (!p) throw new ApiClientError(404, "project_not_found", "Project not found");
      if (input.slug) {
        const slug = demoSlugify(input.slug);
        if (demoStore.projects.some((x) => x.id !== projectId && x.org_id === p.org_id && x.slug === slug)) {
          throw new ApiClientError(409, "project_slug_exists", "A project with that slug already exists in this organization");
        }
        p.slug = slug;
      }
      if (input.name) p.name = input.name;
      if (input.region) p.region = input.region;
      if (input.metadata) p.metadata = { ...input.metadata };
      p.updated_at = stamp();
      return { ...p };
    }
    return this.request<Project>("/api/v1/projects/" + projectId, { method: "PATCH", body: JSON.stringify(input) }, 0);
  }

  async listWebhooks(projectId: string): Promise<WebhookListResponse> {
    if (this.demoMode) {
      return {
        project_id: projectId,
        webhooks: demoWebhooks.filter((w) => w.project_id === projectId).map((w) => ({ ...w })),
        event_catalog: [...DEMO_EVENT_CATALOG],
        delivery_mode: "stub",
        recent_deliveries: demoDeliveries.filter((d) => d.project_id === projectId).slice(-25).reverse().map((d) => ({ ...d })),
      };
    }
    return this.request<WebhookListResponse>("/api/v1/projects/" + projectId + "/webhooks");
  }

  async createWebhook(projectId: string, input: { url: string; secret?: string; events: string[]; description?: string }): Promise<Webhook> {
    if (this.demoMode) {
      await sleep(200);
      assertDemoRole(this.activeRole, "admin");
      if (!/^https?:\/\/[^\s/]+/.test(input.url)) throw new ApiClientError(400, "invalid_webhook_url", "url must be an absolute http(s) URL");
      if (demoWebhooks.some((w) => w.project_id === projectId && w.url.toLowerCase() === input.url.toLowerCase())) {
        throw new ApiClientError(409, "webhook_exists", "A webhook with that URL already exists in this project");
      }
      const secret = input.secret || "whsec_" + Math.random().toString(16).slice(2, 14) + Math.random().toString(16).slice(2, 14);
      const wh: Webhook = {
        id: uid("wh"),
        project_id: projectId,
        url: input.url,
        secret_hint: "whsec_…" + secret.slice(-4),
        events: input.events.length ? input.events : ["deployment.*", "upgrade.*"],
        enabled: true,
        description: input.description,
        created_at: stamp(),
        updated_at: stamp(),
      };
      demoWebhooks.push(wh);
      demoWebhookSecrets.set(wh.id, secret);
      demoPushLog(projectId, "info", "webhooks", "webhook created for " + wh.url);
      return input.secret ? { ...wh } : { ...wh, secret };
    }
    return this.request<Webhook>("/api/v1/projects/" + projectId + "/webhooks", { method: "POST", body: JSON.stringify(input) }, 0);
  }

  async updateWebhook(projectId: string, webhookId: string, input: { url?: string; events?: string[]; enabled?: boolean; description?: string }): Promise<Webhook> {
    if (this.demoMode) {
      await sleep(140);
      assertDemoRole(this.activeRole, "admin");
      const wh = demoWebhooks.find((w) => w.id === webhookId && w.project_id === projectId);
      if (!wh) throw new ApiClientError(404, "webhook_not_found", "Webhook not found");
      if (input.url !== undefined) wh.url = input.url;
      if (input.events !== undefined) wh.events = input.events;
      if (input.enabled !== undefined) wh.enabled = input.enabled;
      if (input.description !== undefined) wh.description = input.description;
      wh.updated_at = stamp();
      return { ...wh };
    }
    return this.request<Webhook>("/api/v1/projects/" + projectId + "/webhooks/" + webhookId, { method: "PATCH", body: JSON.stringify(input) }, 0);
  }

  async deleteWebhook(projectId: string, webhookId: string): Promise<void> {
    if (this.demoMode) {
      await sleep(140);
      assertDemoRole(this.activeRole, "admin");
      const idx = demoWebhooks.findIndex((w) => w.id === webhookId && w.project_id === projectId);
      if (idx < 0) throw new ApiClientError(404, "webhook_not_found", "Webhook not found");
      demoWebhooks.splice(idx, 1);
      for (let i = demoDeliveries.length - 1; i >= 0; i--) if (demoDeliveries[i].webhook_id === webhookId) demoDeliveries.splice(i, 1);
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/webhooks/" + webhookId, { method: "DELETE" }, 0);
  }

  async listWebhookDeliveries(projectId: string, webhookId: string): Promise<WebhookDelivery[]> {
    if (this.demoMode) {
      return demoDeliveries.filter((d) => d.project_id === projectId && d.webhook_id === webhookId).slice(-50).reverse().map((d) => ({ ...d }));
    }
    const res = await this.request<{ deliveries: WebhookDelivery[] }>("/api/v1/projects/" + projectId + "/webhooks/" + webhookId + "/deliveries");
    return res.deliveries;
  }

  async testWebhook(projectId: string, webhookId: string): Promise<WebhookDelivery> {
    if (this.demoMode) {
      await sleep(260);
      assertDemoRole(this.activeRole, "admin");
      const wh = demoWebhooks.find((w) => w.id === webhookId && w.project_id === projectId);
      if (!wh) throw new ApiClientError(404, "webhook_not_found", "Webhook not found");
      return demoDeliver(wh, "webhook.test", { message: "PopDeploy test delivery", webhook_id: wh.id });
    }
    return this.request<WebhookDelivery>("/api/v1/projects/" + projectId + "/webhooks/" + webhookId + "/test", { method: "POST" }, 0);
  }

  async getProjectLogs(projectId: string, query: LogQuery = {}): Promise<LogsResponse> {
    if (this.demoMode) {
      demoSeedLogs(projectId);
      return demoQueryLogs(demoLogs.filter((l) => l.project_id === projectId), query, projectId);
    }
    return this.request<LogsResponse>("/api/v1/projects/" + projectId + "/logs" + demoLogQueryString(query));
  }

  async getGlobalLogs(query: LogQuery = {}): Promise<LogsResponse> {
    if (this.demoMode) {
      for (const p of demoStore.projects) demoSeedLogs(p.id);
      return demoQueryLogs(demoLogs, query);
    }
    return this.request<LogsResponse>("/api/v1/observability/logs" + demoLogQueryString(query));
  }

  async getMetrics(): Promise<MetricsSnapshot> {
    if (this.demoMode) return demoMetrics();
    return this.request<MetricsSnapshot>("/api/v1/observability/metrics");
  }

  async getLogsHistory(query: LogQuery & { project_id?: string; org_id?: string } = {}): Promise<LogsResponse & { source?: string; backend?: string }> {
    if (this.demoMode) {
      for (const p of demoStore.projects) demoSeedLogs(p.id);
      const filtered = query.project_id ? demoLogs.filter((l) => l.project_id === query.project_id) : demoLogs;
      return { ...demoQueryLogs(filtered, query, query.project_id), source: "durable", backend: "demo" };
    }
    const p = new URLSearchParams();
    if (query.project_id) p.set("project_id", query.project_id);
    if (query.org_id) p.set("org_id", query.org_id);
    if (query.level) p.set("level", query.level);
    if (query.component) p.set("component", query.component);
    if (query.q) p.set("q", query.q);
    if (query.limit) p.set("limit", String(query.limit));
    const qs = p.toString() ? "?" + p.toString() : "";
    return this.request<LogsResponse & { source?: string; backend?: string }>("/api/v1/observability/logs/history" + qs);
  }

  async getMetricsHistory(limit = 24): Promise<ObservabilityMetricsHistoryResponse> {
    if (this.demoMode) {
      const m = demoMetrics();
      const now = new Date();
      now.setUTCMinutes(0, 0, 0);
      const rollup: ObservabilityMetricRollup = {
        id: "mrup_demo_01",
        bucket_start: now.toISOString(),
        window_minutes: 60,
        total_requests: m.http.total,
        status_2xx: m.http.by_status_class["2xx"] || 0,
        status_4xx: m.http.by_status_class["4xx"] || 0,
        status_5xx: m.http.by_status_class["5xx"] || 0,
        p95_latency_ms: m.latency.p95_ms,
        jobs_completed: 2,
        jobs_failed: 0,
        jobs_dead_lettered: 0,
        created_at: now.toISOString(),
      };
      return { rollups: [rollup], count: 1, backend: "demo" };
    }
    return this.request<ObservabilityMetricsHistoryResponse>("/api/v1/observability/metrics/history?limit=" + encodeURIComponent(String(limit)));
  }

  async snapshotMetrics(): Promise<ObservabilityMetricsSnapshotResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const hist = await this.getMetricsHistory(1);
      return { rollup: hist.rollups[0], backend: "demo" };
    }
    return this.request<ObservabilityMetricsSnapshotResponse>("/api/v1/observability/metrics/snapshot", { method: "POST" }, 0);
  }

  async pruneLogs(retentionDays = 30): Promise<ObservabilityLogPruneResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      return { deleted_count: 0, retention_days: retentionDays, cutoff: new Date(Date.now() - retentionDays * 86400_000).toISOString() };
    }
    return this.request<ObservabilityLogPruneResponse>("/api/v1/observability/logs/prune", {
      method: "POST",
      body: JSON.stringify({ retention_days: retentionDays }),
    }, 0);
  }


  private demoRetentionPolicies: Record<string, ObservabilityRetentionPolicy> = {};

  async getObservabilityRetention(orgId: string): Promise<ObservabilityRetentionPolicyResponse> {
    if (this.demoMode) {
      const policy: ObservabilityRetentionPolicy = this.demoRetentionPolicies[orgId] || {
        org_id: orgId,
        log_retention_days: 30,
        metric_retention_days: 90,
        auto_prune_enabled: true,
        prune_interval_minutes: 60,
        last_pruned_at: null,
        updated_at: new Date().toISOString(),
      };
      this.demoRetentionPolicies[orgId] = policy;
      return { policy, backend: "demo" };
    }
    return this.request<ObservabilityRetentionPolicyResponse>(
      "/api/v1/orgs/" + encodeURIComponent(orgId) + "/observability/retention"
    );
  }

  async updateObservabilityRetention(
    orgId: string,
    payload: {
      log_retention_days?: number;
      metric_retention_days?: number;
      auto_prune_enabled?: boolean;
      prune_interval_minutes?: number;
    }
  ): Promise<ObservabilityRetentionPolicyResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const current = (await this.getObservabilityRetention(orgId)).policy;
      const updated: ObservabilityRetentionPolicy = {
        ...current,
        ...payload,
        org_id: orgId,
        updated_at: new Date().toISOString(),
      };
      this.demoRetentionPolicies[orgId] = updated;
      return { policy: updated, backend: "demo" };
    }
    return this.request<ObservabilityRetentionPolicyResponse>(
      "/api/v1/orgs/" + encodeURIComponent(orgId) + "/observability/retention",
      { method: "PUT", body: JSON.stringify(payload) },
      0
    );
  }

  async pruneOrgObservability(
    orgId: string,
    payload?: { log_retention_days?: number; metric_retention_days?: number }
  ): Promise<ObservabilityOrgPruneResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const current = (await this.getObservabilityRetention(orgId)).policy;
      const now = new Date();
      const logDays = payload?.log_retention_days ?? current.log_retention_days;
      const metricDays = payload?.metric_retention_days ?? current.metric_retention_days;
      const updated: ObservabilityRetentionPolicy = {
        ...current,
        last_pruned_at: now.toISOString(),
        updated_at: now.toISOString(),
      };
      this.demoRetentionPolicies[orgId] = updated;
      return {
        org_id: orgId,
        pruned_logs: 0,
        pruned_metrics: 0,
        log_retention_days: logDays,
        metric_retention_days: metricDays,
        log_cutoff: new Date(now.getTime() - logDays * 86400_000).toISOString(),
        metric_cutoff: new Date(now.getTime() - metricDays * 86400_000).toISOString(),
        pruned_at: now.toISOString(),
        policy: updated,
      };
    }
    return this.request<ObservabilityOrgPruneResponse>(
      "/api/v1/orgs/" + encodeURIComponent(orgId) + "/observability/prune",
      { method: "POST", body: JSON.stringify(payload || {}) },
      0
    );
  }

  // ---------- Batch 5: environment variables ----------
  async listEnvVars(projectId: string, environment: EnvVarEnvironment | "all" = "all"): Promise<EnvVarListResponse> {
    if (this.demoMode) {
      const list = demoEnvVars
        .filter((v) => v.project_id === projectId && (environment === "all" || v.environment === environment))
        .map((v) => demoEnvView(v))
        .sort((a, b) => a.environment.localeCompare(b.environment) || a.key.localeCompare(b.key));
      return { env_vars: list, environment: environment === "all" ? "" : environment, encryption: { algorithm: "AES-256-GCM", key_version: "local-dev-v1" } };
    }
    return this.request<EnvVarListResponse>("/api/v1/projects/" + projectId + "/env-vars?environment=" + encodeURIComponent(environment));
  }

  async saveEnvVar(projectId: string, input: EnvVarInput): Promise<EnvVar> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const environment = input.environment || "production";
      const key = (input.key || "").trim();
      if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) throw new ApiClientError(400, "invalid_key", "key must match ^[A-Za-z_][A-Za-z0-9_]*$");
      const now = new Date().toISOString();
      let rec = demoEnvVars.find((v) => v.project_id === projectId && v.environment === environment && v.key === key);
      const action = rec ? "env_var.updated" : "env_var.created";
      if (rec) {
        rec.value = input.value ?? rec.value;
        if (input.is_secret !== undefined) rec.is_secret = input.is_secret;
        if (input.description !== undefined) rec.description = input.description;
        rec.updated_at = now;
      } else {
        rec = {
          id: uid("env"), project_id: projectId, key, value: input.value ?? "", has_value: true, masked: false, key_version: "local-dev-v1",
          environment, is_secret: input.is_secret ?? true, description: input.description || "", created_by: DEMO_USERS[this.activeRole].id,
          updated_by: DEMO_USERS[this.activeRole].id, created_at: now, updated_at: now,
        };
        demoEnvVars.push(rec);
      }
      demoAudit(projectId, action, "env_var", rec.id, this.activeRole, { key, environment, is_secret: rec.is_secret });
      return demoEnvView(rec);
    }
    return this.request<EnvVar>("/api/v1/projects/" + projectId + "/env-vars", { method: "POST", body: JSON.stringify(input) }, 0);
  }

  async updateEnvVar(projectId: string, envVarId: string, input: EnvVarInput): Promise<EnvVar> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const rec = demoEnvVars.find((v) => v.project_id === projectId && v.id === envVarId);
      if (!rec) throw new ApiClientError(404, "env_var_not_found", "environment variable not found");
      if (input.value !== undefined) rec.value = input.value;
      if (input.is_secret !== undefined) rec.is_secret = input.is_secret;
      if (input.description !== undefined) rec.description = input.description;
      rec.updated_at = new Date().toISOString();
      demoAudit(projectId, "env_var.updated", "env_var", rec.id, this.activeRole, { key: rec.key, environment: rec.environment });
      return demoEnvView(rec);
    }
    return this.request<EnvVar>("/api/v1/projects/" + projectId + "/env-vars/" + envVarId, { method: "PATCH", body: JSON.stringify(input) }, 0);
  }

  async deleteEnvVar(projectId: string, envVarId: string): Promise<void> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const idx = demoEnvVars.findIndex((v) => v.project_id === projectId && v.id === envVarId);
      if (idx < 0) throw new ApiClientError(404, "env_var_not_found", "environment variable not found");
      const [rec] = demoEnvVars.splice(idx, 1);
      demoAudit(projectId, "env_var.deleted", "env_var", rec.id, this.activeRole, { key: rec.key, environment: rec.environment });
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/env-vars/" + envVarId, { method: "DELETE" }, 0);
  }

  async revealEnvVar(projectId: string, envVarId: string): Promise<EnvVarRevealResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const rec = demoEnvVars.find((v) => v.project_id === projectId && v.id === envVarId);
      if (!rec) throw new ApiClientError(404, "env_var_not_found", "environment variable not found");
      demoAudit(projectId, "env_var.revealed", "env_var", rec.id, this.activeRole, { key: rec.key, environment: rec.environment });
      return { id: rec.id, key: rec.key, environment: rec.environment, is_secret: rec.is_secret, value: rec.value, key_version: rec.key_version };
    }
    return this.request<EnvVarRevealResponse>("/api/v1/projects/" + projectId + "/env-vars/" + envVarId + "/reveal", { method: "POST" }, 0);
  }

  // ---------- Batch 5: audit logs ----------
  async listOrgAuditLogs(orgId: string, q: AuditLogQuery = {}): Promise<AuditLogResponse> {
    if (this.demoMode) {
      const logs = demoFilterAudit(demoAuditLogs.filter((l) => l.org_id === orgId), q);
      return { audit_logs: logs, count: logs.length, scope: "org", scope_id: orgId };
    }
    return this.request<AuditLogResponse>("/api/v1/orgs/" + orgId + "/audit-logs" + auditQueryString(q));
  }

  async listProjectAuditLogs(projectId: string, q: AuditLogQuery = {}): Promise<AuditLogResponse> {
    if (this.demoMode) {
      const logs = demoFilterAudit(demoAuditLogs.filter((l) => l.project_id === projectId), q);
      return { audit_logs: logs, count: logs.length, scope: "project", scope_id: projectId };
    }
    return this.request<AuditLogResponse>("/api/v1/projects/" + projectId + "/audit-logs" + auditQueryString(q));
  }

  // ---------- Batch 7: Personal Access Tokens ----------
  async listApiTokens(): Promise<{ tokens: APIToken[]; count: number }> {
    if (this.demoMode) {
      return { tokens: [...demoTokens], count: demoTokens.length };
    }
    return this.request<{ tokens: APIToken[]; count: number }>("/api/v1/auth/tokens");
  }

  async createApiToken(input: { name: string; expires_in_days?: number; scopes?: string[] }): Promise<CreateAPITokenResponse> {
    if (this.demoMode) {
      const rand = Math.random().toString(16).slice(2) + Math.random().toString(16).slice(2);
      const plaintext = "popd_" + rand.slice(0, 32).padEnd(32, "a");
      const now = new Date().toISOString();
      const tok: APIToken = {
        id: uid("pat"),
        user_id: DEMO_USERS[this.activeRole].id,
        org_id: "org_acme_01",
        name: input.name.trim(),
        token_prefix: plaintext.slice(0, 16),
        scopes: input.scopes && input.scopes.length > 0 ? input.scopes : ["*"],
        expires_at: input.expires_in_days ? new Date(Date.now() + input.expires_in_days * 86400_000).toISOString() : undefined,
        created_at: now,
      };
      demoTokens.unshift(tok);
      return { token: tok, plaintext_token: plaintext };
    }
    return this.request<CreateAPITokenResponse>("/api/v1/auth/tokens", { method: "POST", body: JSON.stringify(input) }, 0);
  }

  async revokeApiToken(tokenId: string): Promise<{ revoked: boolean; token: APIToken }> {
    if (this.demoMode) {
      const t = demoTokens.find((x) => x.id === tokenId);
      if (!t) throw new ApiClientError(404, "token_not_found", "API token not found");
      t.revoked_at = new Date().toISOString();
      return { revoked: true, token: t };
    }
    return this.request<{ revoked: boolean; token: APIToken }>("/api/v1/auth/tokens/" + tokenId, { method: "DELETE" }, 0);
  }

  // ---------- Batch 7: Database Backups & Restore ----------
  async listDatabaseBackups(projectId: string, dbId: string): Promise<DatabaseBackupsResponse> {
    if (this.demoMode) {
      const list = demoBackups[dbId] || [];
      return { database_id: dbId, last_backup_at: list[0]?.created_at, backups: [...list], count: list.length };
    }
    return this.request<DatabaseBackupsResponse>("/api/v1/projects/" + projectId + "/databases/" + dbId + "/backups");
  }

  async createDatabaseBackup(projectId: string, dbId: string, input: { label?: string; backup_type?: "manual" | "scheduled" | "pre_upgrade" } = {}): Promise<{ backup: DatabaseBackup; database_id: string; last_backup_at?: string }> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const now = new Date().toISOString();
      const bkp: DatabaseBackup = {
        id: uid("bkp"),
        database_id: dbId,
        project_id: projectId,
        label: input.label?.trim() || "manual-" + now.slice(0, 10),
        status: "completed",
        size_mb: Math.round((80 + Math.random() * 120) * 10) / 10,
        wal_lsn: "0/" + Math.floor(Math.random() * 0xffffffff).toString(16).toUpperCase().padStart(8, "0"),
        wal_start_lsn: "0/" + Math.floor(Math.random() * 0x7fffffff).toString(16).toUpperCase().padStart(8, "0"),
        wal_end_lsn: "0/" + Math.floor(Math.random() * 0xffffffff).toString(16).toUpperCase().padStart(8, "0"),
        archive_uri: "r2://eco-wal-archives/" + projectId + "/" + dbId + "/demo.tar.gz",
        checksum_sha256: "a1b2c3d4e5f60718293a4b5c6d7e8f90123456789abcdef0123456789abcdef0",
        storage_mode: "stub",
        backup_type: input.backup_type || "manual",
        created_by: DEMO_USERS[this.activeRole].id,
        created_at: now,
        completed_at: now,
      };
      demoBackups[dbId] = [bkp, ...(demoBackups[dbId] || [])];
      return { backup: bkp, database_id: dbId, last_backup_at: now };
    }
    return this.request<{ backup: DatabaseBackup; database_id: string; last_backup_at?: string }>(
      "/api/v1/projects/" + projectId + "/databases/" + dbId + "/backups",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }

  async verifyDatabaseBackup(projectId: string, dbId: string, backupId: string): Promise<BackupVerifyResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const list = demoBackups[dbId] || [];
      const idx = list.findIndex((x) => x.id === backupId);
      if (idx === -1) throw new ApiClientError(404, "backup_not_found", "database backup not found");
      const verified: DatabaseBackup = { ...list[idx], verified_at: new Date().toISOString() };
      demoBackups[dbId] = list.map((x, i) => (i === idx ? verified : x));
      return { backup: verified, verified: true, checksum_match: true, details: "demo WAL checksum verified" };
    }
    return this.request<BackupVerifyResponse>(
      "/api/v1/projects/" + projectId + "/databases/" + dbId + "/backups/" + backupId + "/verify",
      { method: "POST" },
      0
    );
  }

  async restoreDatabaseBackup(projectId: string, dbId: string, backupId: string): Promise<{ restored: boolean; restored_at: string; backup: DatabaseBackup }> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "admin");
      const b = (demoBackups[dbId] || []).find((x) => x.id === backupId);
      if (!b) throw new ApiClientError(404, "backup_not_found", "database backup not found");
      return { restored: true, restored_at: new Date().toISOString(), backup: b };
    }
    return this.request<{ restored: boolean; restored_at: string; backup: DatabaseBackup }>(
      "/api/v1/projects/" + projectId + "/databases/" + dbId + "/backups/" + backupId + "/restore",
      { method: "POST" },
      0
    );
  }

  // ---------- Batch 7 & Upgrade 2: Git Auto-Deploy, Webhooks & Branch/PR Previews ----------
  async getGitConnection(projectId: string): Promise<GitConnectionResponse> {
    if (this.demoMode) {
      const entry = demoGitConns[projectId];
      return {
        connected: !!entry,
        connection: entry
          ? {
              ...entry.conn,
              production_branch: entry.conn.production_branch || entry.conn.default_branch || "main",
              auto_deploy_enabled: entry.conn.auto_deploy_enabled ?? entry.conn.auto_deploy,
              preview_deploys_enabled: entry.conn.preview_deploys_enabled ?? entry.conn.pr_previews,
              webhook_secret_masked: entry.conn.webhook_secret_masked || entry.conn.webhook_secret_prefix || "whsec_git_••••••••",
            }
          : null,
        webhook_url: "https://api.popdeploy.dev/api/v1/webhooks/github/" + projectId,
      };
    }
    return this.request<GitConnectionResponse>("/api/v1/projects/" + projectId + "/git");
  }

  async saveGitConnection(
    projectId: string,
    input: {
      provider?: GitProvider;
      repo_owner: string;
      repo_name: string;
      default_branch?: string;
      production_branch?: string;
      auto_deploy?: boolean;
      auto_deploy_enabled?: boolean;
      pr_previews?: boolean;
      preview_deploys_enabled?: boolean;
      webhook_secret?: string;
    }
  ): Promise<GitConnectionResponse> {
    const branch = (input.production_branch || input.default_branch || "main").trim() || "main";
    const autoDeploy = input.auto_deploy_enabled ?? input.auto_deploy ?? true;
    const previewDeploys = input.preview_deploys_enabled ?? input.pr_previews ?? true;
    const provider: GitProvider = input.provider || "github";
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      const now = new Date().toISOString();
      const existing = demoGitConns[projectId];
      const secret = input.webhook_secret?.trim() || existing?.secret || "whsec_git_" + Math.random().toString(16).slice(2) + Math.random().toString(16).slice(2);
      const prefix = secret.slice(0, 12);
      const conn: GitConnection = {
        id: existing?.conn.id || uid("git"),
        project_id: projectId,
        provider,
        repo_owner: input.repo_owner.trim(),
        repo_name: input.repo_name.trim(),
        default_branch: branch,
        production_branch: branch,
        webhook_secret_prefix: prefix,
        webhook_secret_masked: prefix + "••••••••",
        auto_deploy: autoDeploy,
        auto_deploy_enabled: autoDeploy,
        pr_previews: previewDeploys,
        preview_deploys_enabled: previewDeploys,
        last_sync_at: existing?.conn.last_sync_at,
        last_pushed_at: existing?.conn.last_pushed_at,
        last_delivery_id: existing?.conn.last_delivery_id,
        last_delivery_status: existing?.conn.last_delivery_status,
        last_commit_sha: existing?.conn.last_commit_sha,
        last_commit_message: existing?.conn.last_commit_message,
        last_branch: existing?.conn.last_branch,
        created_at: existing?.conn.created_at || now,
        updated_at: now,
      };
      demoGitConns[projectId] = { conn, secret };
      return {
        connected: true,
        connection: conn,
        webhook_url: "https://api.popdeploy.dev/api/v1/webhooks/github/" + projectId,
        webhook_secret: !existing || input.webhook_secret ? secret : undefined,
      };
    }
    return this.request<GitConnectionResponse>(
      "/api/v1/projects/" + projectId + "/git",
      {
        method: "PUT",
        body: JSON.stringify({
          provider,
          repo_owner: input.repo_owner.trim(),
          repo_name: input.repo_name.trim(),
          default_branch: branch,
          production_branch: branch,
          auto_deploy: autoDeploy,
          auto_deploy_enabled: autoDeploy,
          pr_previews: previewDeploys,
          preview_deploys_enabled: previewDeploys,
          webhook_secret: input.webhook_secret,
        }),
      },
      0
    );
  }

  async rotateGitWebhookSecret(projectId: string): Promise<GitConnectionResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      const existing = demoGitConns[projectId];
      if (!existing) throw new ApiClientError(404, "git_not_connected", "No git repository connected");
      const newSecret = "whsec_git_" + Math.random().toString(16).slice(2) + Math.random().toString(16).slice(2);
      const prefix = newSecret.slice(0, 12);
      const updated: GitConnection = {
        ...existing.conn,
        webhook_secret_prefix: prefix,
        webhook_secret_masked: prefix + "••••••••",
        updated_at: new Date().toISOString(),
      };
      demoGitConns[projectId] = { conn: updated, secret: newSecret };
      return {
        connected: true,
        connection: updated,
        webhook_url: "https://api.popdeploy.dev/api/v1/webhooks/github/" + projectId,
        webhook_secret: newSecret,
      };
    }
    return this.request<GitConnectionResponse>("/api/v1/projects/" + projectId + "/git/rotate-secret", { method: "POST" }, 0);
  }

  async deleteGitConnection(projectId: string): Promise<void> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      delete demoGitConns[projectId];
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/git", { method: "DELETE" }, 0);
  }

  async listGitWebhookDeliveries(projectId: string, limit = 25): Promise<GitHubWebhookDeliveriesResponse> {
    if (this.demoMode) {
      const list = (demoGitDeliveries[projectId] || []).slice(0, limit);
      return { deliveries: list, count: list.length };
    }
    return this.request<GitHubWebhookDeliveriesResponse>("/api/v1/projects/" + projectId + "/git/deliveries?limit=" + limit);
  }

  async testGitWebhook(
    projectId: string,
    input: { branch?: string; commit_message?: string; commit_sha?: string } = {}
  ): Promise<TestGitWebhookResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      const entry = demoGitConns[projectId];
      if (!entry) throw new ApiClientError(404, "git_not_connected", "Connect a GitHub repository first");
      const prodBranch = entry.conn.production_branch || entry.conn.default_branch || "main";
      const branch = (input.branch || prodBranch).trim() || prodBranch;
      const sha = (input.commit_sha || Math.random().toString(16).slice(2, 10) + Math.random().toString(16).slice(2, 10)).slice(0, 40);
      const msg = (input.commit_message || "Simulated git push to " + branch).trim();
      const now = new Date().toISOString();
      const isProd = branch === prodBranch;
      const project = demoStore.projects.find((p) => p.id === projectId);
      const slug = project?.slug || "edge-commerce-api";
      const branchSlug = branch.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 32) || "preview";
      const autoDeploy = entry.conn.auto_deploy_enabled ?? entry.conn.auto_deploy;
      const previewDeploys = entry.conn.preview_deploys_enabled ?? entry.conn.pr_previews;
      const deliveryId = "sim_" + Math.random().toString(16).slice(2, 10);

      if (!autoDeploy || (!isProd && !previewDeploys)) {
        const reason = !autoDeploy ? "auto_deploy_enabled is false" : "preview_deploys_enabled is false";
        const delivery: GitHubWebhookDelivery = {
          id: uid("gwd"),
          project_id: projectId,
          org_id: project?.org_id || "org_acme_01",
          delivery_id: deliveryId,
          event_type: "push",
          branch,
          commit_sha: sha,
          commit_message: msg,
          pusher: "gidion@acmecloud.dev",
          status: "ignored",
          error_message: reason,
          created_at: now,
        };
        demoGitDeliveries[projectId] = [delivery, ...(demoGitDeliveries[projectId] || [])];
        return { ok: true, status: "ignored", reason, delivery };
      }

      const previewUrl = isProd
        ? "https://" + slug + ".popdeployhq.workers.dev"
        : "https://" + slug + "-pr-" + branchSlug + ".popdeployhq.workers.dev";
      const triggerSource = isProd ? "github_push" : "github_preview";
      const dep: Deployment = {
        id: uid("dep"),
        project_id: projectId,
        target: "cloudflare-workers",
        environment: isProd ? "production" : "preview",
        branch,
        commit_sha: sha,
        commit_message: msg,
        git_branch: branch,
        git_commit_sha: sha,
        git_commit_message: msg,
        trigger_source: triggerSource,
        preview_url: previewUrl,
        status: "ready",
        created_by: "git:github",
        created_at: now,
        finished_at: now,
        is_preview: !isProd,
      };
      demoStore.deployments.unshift(dep);
      if (!isProd) {
        demoPreviews.unshift(dep);
      }
      const delivery: GitHubWebhookDelivery = {
        id: uid("gwd"),
        project_id: projectId,
        org_id: project?.org_id || "org_acme_01",
        delivery_id: deliveryId,
        event_type: "push",
        branch,
        commit_sha: sha,
        commit_message: msg,
        pusher: "gidion@acmecloud.dev",
        status: "processed",
        deployment_id: dep.id,
        preview_url: previewUrl,
        created_at: now,
      };
      demoGitDeliveries[projectId] = [delivery, ...(demoGitDeliveries[projectId] || [])];
      entry.conn = {
        ...entry.conn,
        last_delivery_id: deliveryId,
        last_delivery_status: "processed",
        last_commit_sha: sha,
        last_commit_message: msg,
        last_branch: branch,
        last_pushed_at: now,
        last_sync_at: now,
        updated_at: now,
      };
      return { ok: true, status: "processed", delivery, deployment: dep };
    }
    return this.request<TestGitWebhookResponse>(
      "/api/v1/projects/" + projectId + "/git/test-webhook",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }

  async listPreviews(projectId: string): Promise<PreviewsResponse> {
    if (this.demoMode) {
      const list = demoPreviews.filter((p) => p.project_id === projectId);
      const active = list.filter((p) => p.status !== "archived").length;
      return { previews: list, count: list.length, active_count: active, archived_count: list.length - active };
    }
    return this.request<PreviewsResponse>("/api/v1/projects/" + projectId + "/previews");
  }

  async simulateGitPRWebhook(projectId: string, prNumber: number, action: "opened" | "closed", webhookSecret?: string): Promise<Record<string, unknown>> {
    if (this.demoMode) {
      const now = new Date().toISOString();
      if (action === "opened") {
        const dep: Deployment = {
          id: uid("dep"),
          project_id: projectId,
          target: "cloudflare-pages",
          environment: "preview",
          branch: "pr-" + prNumber,
          commit_sha: Math.random().toString(16).slice(2, 9),
          commit_message: "Simulated PR #" + prNumber + " preview",
          preview_url: "https://pr-" + prNumber + "-edge-commerce-api.pages.dev",
          status: "ready",
          created_by: "git:github",
          created_at: now,
          finished_at: now,
          pr_number: prNumber,
          is_preview: true,
        };
        demoPreviews.unshift(dep);
        return { handled: true, event: "pull_request", action: "preview_created", deployment: dep };
      }
      let archived = 0;
      for (const p of demoPreviews) {
        if (p.project_id === projectId && p.pr_number === prNumber && p.status !== "archived") {
          p.status = "archived";
          p.archived_at = now;
          archived++;
        }
      }
      return { handled: true, event: "pull_request", action: "archived", pr_number: prNumber, archived_count: archived };
    }
    // Live mode: sign with Web Crypto HMAC-SHA256 if secret is supplied
    const body = JSON.stringify({
      action,
      pr_number: prNumber,
      branch: "feat/pr-" + prNumber,
      commit_sha: Math.random().toString(16).slice(2, 9),
      commit_message: "Simulated PR #" + prNumber + " webhook from Console",
    });
    const headers: Record<string, string> = {
      "Content-Type": "application/json",
      "X-GitHub-Event": "pull_request",
    };
    if (webhookSecret && typeof crypto !== "undefined" && crypto.subtle) {
      const enc = new TextEncoder();
      const key = await crypto.subtle.importKey("raw", enc.encode(webhookSecret), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
      const sigBuf = await crypto.subtle.sign("HMAC", key, enc.encode(body));
      const hex = Array.from(new Uint8Array(sigBuf)).map((b) => b.toString(16).padStart(2, "0")).join("");
      headers["X-Hub-Signature-256"] = "sha256=" + hex;
    }
    const resp = await fetch(getApiBaseUrl() + "/api/v1/webhooks/git/" + projectId, { method: "POST", headers, body });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      throw new ApiClientError(resp.status, data?.error?.code || "webhook_error", data?.error?.message || "Git webhook failed");
    }
    return data;
  }

  // ---------- Batch 8: Billing & Multi-Region ----------

  async listBillingPlans(): Promise<{ plans: BillingPlan[] }> {
    if (this.demoMode) return { plans: demoPlans };
    return this.request("/api/v1/billing/plans");
  }

  async getOrgSubscription(orgId: string): Promise<OrgSubscriptionResponse> {
    if (this.demoMode) {
      const cfg = demoOrgPlanMap[orgId] || { plan_id: "free", billing_email: "" };
      const plan = demoPlans.find((p) => p.id === cfg.plan_id) || demoPlans[0];
      const used: Record<string, number> = {
        "deployment.triggered": 14,
        "deployment.preview_created": 4,
        "db.provisioned": 3,
        "db.backup_created": 2,
        "r2.bucket_created": 3,
        "r2.presign_put": 120,
        "webhook.delivered": 42,
      };
      const quotas = Object.keys(plan.included_quotas).sort().map((meter) => {
        const inc = plan.included_quotas[meter] || 0;
        const u = used[meter] || 0;
        const ov = Math.max(0, u - inc);
        const rate = plan.overage_rates[meter] || 0;
        const pct = inc > 0 ? Math.round((u / inc) * 1000) / 10 : u > 0 ? 100 : 0;
        return {
          meter,
          included: inc,
          used: u,
          overage: ov,
          utilization_pct: pct,
          overage_rate_cents: rate,
          overage_cost_cents: Math.round(ov * rate * 100) / 100,
          status: (ov > 0 ? "exceeded" : pct >= 80 ? "warning" : "ok") as "ok" | "warning" | "exceeded",
        };
      });
      const overageCents = quotas.reduce((acc, q) => acc + Math.round(q.overage * q.overage_rate_cents), 0);
      return {
        subscription: {
          id: "sub_demo_" + orgId,
          org_id: orgId,
          plan_id: plan.id,
          status: "active",
          billing_email: cfg.billing_email,
          current_period_start: "2026-12-01T00:00:00Z",
          current_period_end: "2027-01-01T00:00:00Z",
          created_at: "2026-12-01T00:00:00Z",
          updated_at: new Date().toISOString(),
        },
        plan,
        quotas,
        estimated_overage_cents: overageCents,
        estimated_total_cents: plan.monthly_base_cents + overageCents,
        warnings: quotas.filter((q) => q.status !== "ok").map((q) => q.meter + " at " + q.utilization_pct + "%"),
      };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/subscription");
  }

  async updateOrgSubscription(orgId: string, body: { plan_id: string; billing_email?: string }): Promise<OrgSubscriptionResponse> {
    if (this.demoMode) {
      const prev = demoOrgPlanMap[orgId] || { plan_id: "free", billing_email: "" };
      demoOrgPlanMap[orgId] = { plan_id: body.plan_id, billing_email: body.billing_email ?? prev.billing_email };
      return this.getOrgSubscription(orgId);
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/subscription", { method: "PUT", body: JSON.stringify(body) });
  }

  async listInvoices(orgId: string): Promise<{ invoices: Invoice[] }> {
    if (this.demoMode) {
      return { invoices: demoInvoices.filter((i) => i.org_id === orgId) };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/invoices");
  }

  async generateInvoice(orgId: string): Promise<Invoice> {
    if (this.demoMode) {
      const sub = await this.getOrgSubscription(orgId);
      const now = new Date().toISOString();
      const seq = String(demoInvoices.filter((i) => i.org_id === orgId).length + 1).padStart(4, "0");
      const items = [
        {
          code: "plan." + sub.plan.id,
          description: sub.plan.name + " Plan — Monthly Base (Dec 2026)",
          quantity: 1,
          billable_units: 1,
          unit_price_cents: sub.plan.monthly_base_cents,
          amount_cents: sub.plan.monthly_base_cents,
        },
        ...sub.quotas.filter((q) => q.overage > 0).map((q) => ({
          code: "overage." + q.meter,
          description: "Usage overage: " + q.meter,
          meter: q.meter,
          quantity: q.used,
          included: q.included,
          billable_units: q.overage,
          unit_price_cents: q.overage_rate_cents,
          amount_cents: Math.round(q.overage * q.overage_rate_cents),
        })),
      ];
      const inv: Invoice = {
        id: "inv_demo_" + Math.random().toString(36).slice(2, 8),
        org_id: orgId,
        subscription_id: sub.subscription.id,
        invoice_number: "INV-202612-" + seq,
        period_start: sub.subscription.current_period_start,
        period_end: sub.subscription.current_period_end,
        status: "issued",
        subtotal_cents: sub.plan.monthly_base_cents,
        overage_cents: sub.estimated_overage_cents,
        total_cents: sub.estimated_total_cents,
        currency: "USD",
        line_items: items,
        issued_at: now,
        created_at: now,
      };
      demoInvoices.unshift(inv);
      return inv;
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/invoices/generate", { method: "POST", body: JSON.stringify({}) });
  }

  async markInvoicePaid(orgId: string, invoiceId: string): Promise<Invoice> {
    if (this.demoMode) {
      const inv = demoInvoices.find((i) => i.org_id === orgId && i.id === invoiceId);
      if (!inv) throw new ApiClientError(404, "invoice_not_found", "invoice not found");
      inv.status = "paid";
      inv.paid_at = new Date().toISOString();
      return { ...inv };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/invoices/" + invoiceId + "/mark-paid", { method: "POST" });
  }

  async listRegions(filters?: { capability?: string; jurisdiction?: string }): Promise<{ regions: Region[] }> {
    if (this.demoMode) {
      let list = [...demoRegions];
      if (filters?.capability) list = list.filter((r) => r.capabilities.includes(filters.capability!));
      if (filters?.jurisdiction) list = list.filter((r) => r.jurisdiction.toLowerCase() === filters.jurisdiction!.toLowerCase());
      return { regions: list };
    }
    const qs = new URLSearchParams();
    if (filters?.capability) qs.set("capability", filters.capability);
    if (filters?.jurisdiction) qs.set("jurisdiction", filters.jurisdiction);
    const suffix = qs.toString() ? "?" + qs.toString() : "";
    return this.request("/api/v1/regions" + suffix);
  }

  async getProjectRegionPolicy(projectId: string): Promise<ProjectRegionPolicy> {
    if (this.demoMode) {
      const pol = demoProjectRegionPolicy[projectId] || { primary_region: "global-edge", data_residency: "any" as DataResidency };
      const allowed = pol.data_residency === "any"
        ? demoRegions
        : demoRegions.filter((r) => r.jurisdiction.toLowerCase() === pol.data_residency);
      return {
        project_id: projectId,
        primary_region: pol.primary_region,
        data_residency: pol.data_residency,
        allowed_regions: allowed,
        placement: [
          { kind: "database", id: "db_demo_01", name: "primary-pg", location: pol.primary_region === "global-edge" ? "iad-us-east" : pol.primary_region, compliant: true },
          { kind: "r2_bucket", id: "bkt_demo_01", name: "assets", location: pol.data_residency === "eu" ? "eu" : "auto", compliant: true },
        ],
      };
    }
    return this.request("/api/v1/projects/" + projectId + "/region-policy");
  }

  async recommendPlacement(projectId: string, body: { workload_type: PlacementWorkloadType; preferred_region?: string }): Promise<PlacementDecision> {
    if (this.demoMode) {
      const pol = demoProjectRegionPolicy[projectId] || { primary_region: "global-edge", data_residency: "any" as DataResidency };
      const candidates = demoRegions.map((r) => {
        const resOk = pol.data_residency === "any" || r.jurisdiction.toLowerCase() === pol.data_residency;
        const capOk = r.capabilities.includes(body.workload_type);
        const eligible = resOk && capOk;
        let score = 0;
        if (eligible) {
          score = 50 + (r.status === "active" ? 20 : 5) + (r.latency_tier === "ultra-low" ? 15 : r.latency_tier === "low" ? 12 : 8);
          if (body.preferred_region && r.code === body.preferred_region) score = Math.min(100, score + 15);
          else if (r.code === pol.primary_region) score = Math.min(100, score + 12);
        }
        return {
          region_code: r.code,
          display_name: r.display_name,
          provider: r.provider,
          jurisdiction: r.jurisdiction,
          status: r.status,
          latency_tier: r.latency_tier,
          capabilities: r.capabilities,
          score,
          eligible,
          reason: eligible ? "supports " + body.workload_type + ", " + r.status + ", " + r.latency_tier + " latency" : !resOk ? "excluded by residency" : "missing capability",
        };
      }).sort((a, b) => (a.eligible === b.eligible ? b.score - a.score || a.region_code.localeCompare(b.region_code) : a.eligible ? -1 : 1));
      const top = candidates.find((c) => c.eligible);
      const failover = candidates.find((c) => c.eligible && c.region_code !== top?.region_code);
      return {
        project_id: projectId,
        workload_type: body.workload_type,
        data_residency: pol.data_residency,
        primary_region: pol.primary_region,
        selected_region: top?.region_code || "us-east",
        failover_region: failover?.region_code || "",
        score: top?.score || 0,
        reason: top ? "selected " + top.region_code + " (score " + top.score + "/100)" : "no eligible region",
        candidates,
      };
    }
    return this.request<PlacementDecision>("/api/v1/projects/" + projectId + "/placement/recommend", {
      method: "POST",
      body: JSON.stringify(body),
    });
  }

  async updateProjectRegionPolicy(projectId: string, body: { primary_region: string; data_residency: DataResidency }): Promise<ProjectRegionPolicy> {
    if (this.demoMode) {
      const reg = demoRegions.find((r) => r.code === body.primary_region);
      if (!reg) throw new ApiClientError(400, "invalid_region", "unknown region code: " + body.primary_region);
      if (body.data_residency !== "any" && reg.jurisdiction.toLowerCase() !== body.data_residency) {
        throw new ApiClientError(400, "residency_violation", "primary_region " + reg.code + " violates data_residency " + body.data_residency);
      }
      demoProjectRegionPolicy[projectId] = body;
      return this.getProjectRegionPolicy(projectId);
    }
    return this.request("/api/v1/projects/" + projectId + "/region-policy", { method: "PUT", body: JSON.stringify(body) });
  }

  async getDeploymentBundle(projectId: string, deploymentId: string): Promise<DeploymentBundle> {
    if (this.demoMode) {
      return {
        id: "bnd_demo_01",
        deployment_id: deploymentId,
        project_id: projectId,
        filename: "hello-eco-worker.tar.gz",
        content_type: "application/gzip",
        size_bytes: 2048,
        sha256_checksum: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
        manifest_json: {
          name: "hello-eco-worker",
          target: "workers",
          region: "global-edge",
          entry: "src/index.ts",
          env_required: ["API_GREETING"],
        },
        warnings: [],
        created_by: "usr_owner_01",
        created_at: new Date().toISOString(),
      };
    }
    return this.request("/api/v1/projects/" + projectId + "/deployments/" + deploymentId + "/bundle");
  }

  async getCloudflareStatus(): Promise<CloudflareStatusReport> {
    if (this.demoMode) {
      return {
        status: "stub_ready",
        r2_mode: "stub",
        deploy_mode: "stub",
        configured: false,
        account_id_masked: "demo-c...",
        api_token_configured: false,
        r2_s3_keys_configured: false,
        missing_env_vars: [],
        checks: [
          { name: "r2_adapter", status: "stub", message: "R2 adapter running in safe local stub mode (no external calls)" },
          { name: "deploy_adapter", status: "stub", message: "Workers/Pages deploy adapter running in safe local stub mode (no external calls)" },
        ],
        checked_at: new Date().toISOString(),
      };
    }
    return this.request("/api/v1/system/cloudflare/status");
  }

  async verifyCloudflare(): Promise<CloudflareVerifyResult> {
    if (this.demoMode) {
      const base = await this.getCloudflareStatus();
      return {
        ...base,
        verified: true,
        token_status: "stub_skipped",
        checks: [
          ...base.checks,
          { name: "token_verify", status: "stub", message: "Skipped external token verification because both R2 and deploy adapters are in stub mode" },
        ],
      };
    }
    return this.request("/api/v1/system/cloudflare/verify", { method: "POST" });
  }

  private demoMfa: MFAStatus = { enabled: false, enrolled: false, recovery_codes_remaining: 0 };
  private demoMfaSecret = "";
  private demoSso: Record<string, OrgSSOConfig> = {};
  private demoCheckouts: Record<string, CheckoutSession> = {};

  async createCheckoutSession(orgId: string, input: { invoice_id?: string; plan_id?: string }): Promise<CheckoutCreateResponse> {
    if (this.demoMode) {
      const inv = demoInvoices.find((i) => i.org_id === orgId && i.id === input.invoice_id) || demoInvoices.find((i) => i.org_id === orgId);
      const extId = "cs_stub_" + Math.random().toString(16).slice(2, 12);
      const sess: CheckoutSession = {
        id: uid("chk"),
        org_id: orgId,
        invoice_id: inv ? inv.id : (input.invoice_id || "inv_demo"),
        provider: "stripe_stub",
        external_session_id: extId,
        status: "open",
        amount_cents: inv ? inv.total_cents : 2900,
        currency: inv ? inv.currency : "USD",
        checkout_url: "https://checkout.eco-stub.local/pay/" + extId,
        created_at: new Date().toISOString(),
      };
      this.demoCheckouts[sess.id] = sess;
      return {
        session: sess,
        customer: {
          id: "pcus_demo_01",
          org_id: orgId,
          provider: "stripe_stub",
          external_customer_id: "cus_stub_demo01",
          email: "billing@acmecloud.dev",
          default_payment_method: "pm_card_visa_stub",
          created_at: new Date().toISOString(),
          updated_at: new Date().toISOString(),
        },
      };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/checkout", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  async getCheckoutSession(orgId: string, sessionId: string): Promise<CheckoutSession> {
    if (this.demoMode && this.demoCheckouts[sessionId]) {
      return this.demoCheckouts[sessionId];
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/checkout/" + sessionId);
  }

  async completeStubCheckout(orgId: string, sessionId: string): Promise<CheckoutCompleteResponse> {
    if (this.demoMode) {
      const now = new Date().toISOString();
      const sess = this.demoCheckouts[sessionId] || {
        id: sessionId,
        org_id: orgId,
        invoice_id: "inv_demo",
        provider: "stripe_stub",
        external_session_id: "cs_stub_demo",
        status: "open" as const,
        amount_cents: 2900,
        currency: "USD",
        checkout_url: "https://checkout.eco-stub.local/pay/cs_stub_demo",
        created_at: now,
      };
      sess.status = "completed";
      sess.completed_at = now;
      this.demoCheckouts[sess.id] = sess;
      let inv = demoInvoices.find((i) => i.org_id === orgId && i.id === sess.invoice_id);
      if (inv) {
        inv.status = "paid";
        inv.paid_at = now;
      } else {
        inv = {
          id: sess.invoice_id,
          org_id: orgId,
          invoice_number: "INV-DEMO-001",
          period_start: now,
          period_end: now,
          status: "paid",
          subtotal_cents: sess.amount_cents,
          overage_cents: 0,
          total_cents: sess.amount_cents,
          currency: sess.currency,
          line_items: [],
          paid_at: now,
          created_at: now,
        };
      }
      return { session: sess, invoice: inv, stub_mode: true };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/checkout/" + sessionId + "/complete-stub", {
      method: "POST",
      body: JSON.stringify({}),
    });
  }

  // ---------- Milestone 3: Real Billing & Payments ----------

  async getBillingProviders(orgId: string): Promise<BillingProvidersResponse> {
    if (this.demoMode) {
      const cfg = demoOrgPlanMap[orgId] || { plan_id: "free", billing_email: "" };
      const state = demoBillingState[orgId] || {
        org_id: orgId, billing_provider: "stub", external_customer_id: "", external_subscription_id: "",
        payment_channel: "card", currency: "USD",
      };
      const fx: Record<string, number> = { USD: 1, TZS: 2600, KES: 130, UGX: 3700 };
      return {
        billing_mode: "stub", configured_mode: "stub", stripe_enabled: false, mobile_money_enabled: false,
        mobile_money_currencies: ["TZS", "KES", "UGX"],
        mobile_money_networks: [
          { country: "TZ", currency: "TZS", network: "MPESA", label: "M-Pesa (Vodacom Tanzania)" },
          { country: "TZ", currency: "TZS", network: "TIGOPESA", label: "Tigo Pesa (Mixx by Yas)" },
          { country: "TZ", currency: "TZS", network: "AIRTEL", label: "Airtel Money Tanzania" },
          { country: "TZ", currency: "TZS", network: "HALOPESA", label: "Halopesa" },
          { country: "KE", currency: "KES", network: "MPESA", label: "M-Pesa Kenya" },
          { country: "UG", currency: "UGX", network: "MTN", label: "MTN Mobile Money Uganda" },
          { country: "UG", currency: "UGX", network: "AIRTEL", label: "Airtel Money Uganda" },
        ],
        plans: demoPlans.map((p) => {
          const prices: Record<string, { amount_minor: number; amount: number }> = {};
          for (const cur of ["USD", "TZS", "KES", "UGX"]) {
            const major = cur === "USD" ? p.monthly_base_cents / 100 : Math.round((p.monthly_base_cents / 100) * fx[cur]);
            prices[cur] = { amount_minor: cur === "USD" ? p.monthly_base_cents : major * 100, amount: major };
          }
          return { plan_id: p.id, name: p.name, monthly_base_cents: p.monthly_base_cents, prices };
        }),
        billing_state: state,
        stripe_customer_exists: false,
        portal_available: false,
        current_plan_id: cfg.plan_id,
      };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/providers");
  }

  async createPlanCheckout(orgId: string, body: PlanCheckoutRequest): Promise<PlanCheckoutResponse> {
    if (this.demoMode) {
      const plan = demoPlans.find((p) => p.id === body.plan_id) || demoPlans[0];
      const currency = body.provider === "flutterwave" ? body.currency || "TZS" : "USD";
      const fx: Record<string, number> = { USD: 1, TZS: 2600, KES: 130, UGX: 3700 };
      const amount = currency === "USD" ? plan.monthly_base_cents : Math.round((plan.monthly_base_cents / 100) * fx[currency]) * 100;
      const now = new Date().toISOString();
      const payment: BillingPayment = {
        id: uid("bpay"), org_id: orgId, provider: "stub", payment_channel: currency === "USD" ? "card" : "mobile_money",
        plan_id: plan.id, amount_cents: amount, currency, status: "succeeded", external_ref: uid("stub"),
        checkout_url: "", phone_number: body.phone_number || "", network: body.network || "", created_at: now, updated_at: now,
      };
      demoBillingPayments[orgId] = [payment, ...(demoBillingPayments[orgId] || [])];
      demoBillingState[orgId] = {
        org_id: orgId, billing_provider: "stub", external_customer_id: "", external_subscription_id: "",
        payment_channel: payment.payment_channel, currency,
      };
      const prev = demoOrgPlanMap[orgId] || { plan_id: "free", billing_email: "" };
      demoOrgPlanMap[orgId] = { plan_id: plan.id, billing_email: prev.billing_email };
      return {
        billing_mode: "stub", provider: "stub", simulated: true, payment, checkout_url: "", status: "succeeded",
        message: "Simulated checkout completed; organization is now on the " + plan.name + " plan.",
      };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/checkout", { method: "POST", body: JSON.stringify(body) });
  }

  async createBillingPortal(orgId: string): Promise<BillingPortalResponse> {
    if (this.demoMode) {
      return {
        billing_mode: "stub", portal_url: "", available: false,
        message: "Stripe Customer Portal is available after a live Stripe card subscription checkout.",
      };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/portal", { method: "POST", body: JSON.stringify({}) });
  }

  async listBillingPayments(orgId: string): Promise<{ payments: BillingPayment[]; billing_state: BillingProviderState; billing_mode: string }> {
    if (this.demoMode) {
      return {
        payments: demoBillingPayments[orgId] || [],
        billing_state: demoBillingState[orgId] || {
          org_id: orgId, billing_provider: "stub", external_customer_id: "", external_subscription_id: "", payment_channel: "card", currency: "USD",
        },
        billing_mode: "stub",
      };
    }
    return this.request("/api/v1/orgs/" + orgId + "/billing/payments");
  }

  async getMFAStatus(): Promise<MFAStatus> {
    if (this.demoMode) {
      return { ...this.demoMfa };
    }
    return this.request("/api/v1/auth/mfa/status");
  }

  async enrollMFA(): Promise<MFAEnrollResponse> {
    if (this.demoMode) {
      const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP";
      this.demoMfaSecret = secret;
      this.demoMfa = { enabled: false, enrolled: true, recovery_codes_remaining: 8, enrolled_at: new Date().toISOString() };
      return {
        secret,
        otpauth_uri: "otpauth://totp/PopDeploy:gidion%40acmecloud.dev?secret=" + secret + "&issuer=PopDeploy&algorithm=SHA1&digits=6&period=30",
        recovery_codes: ["A1B2-C3D4", "E5F6-7890", "11AA-22BB", "33CC-44DD", "55EE-66FF", "77AA-88BB", "99CC-00DD", "ABCD-EF12"],
        enabled: false,
      };
    }
    return this.request("/api/v1/auth/mfa/enroll", { method: "POST", body: JSON.stringify({}) });
  }

  async verifyMFA(code: string): Promise<MFAVerifyResponse> {
    if (this.demoMode) {
      if (!code.trim() || !this.demoMfaSecret) throw new Error("Enter a 6-digit code or recovery code");
      const now = new Date().toISOString();
      this.demoMfa = { enabled: true, enrolled: true, recovery_codes_remaining: 8, verified_at: now };
      return { enabled: true, enrolled: true, verified_at: now, recovery_codes_remaining: 8 };
    }
    return this.request("/api/v1/auth/mfa/verify", { method: "POST", body: JSON.stringify({ code }) });
  }

  async verifyMFAChallenge(mfaChallengeToken: string, code: string): Promise<AuthSessionResponse> {
    const res = await this.request<AuthSessionResponse>("/api/v1/auth/mfa/challenge", {
      method: "POST",
      body: JSON.stringify({ mfa_challenge_token: mfaChallengeToken, code }),
    }, 0);
    this.token = res.token;
    return res;
  }

  async disableMFA(code?: string): Promise<{ disabled: boolean; enabled: boolean }> {
    if (this.demoMode) {
      this.demoMfa = { enabled: false, enrolled: false, recovery_codes_remaining: 0 };
      this.demoMfaSecret = "";
      return { disabled: true, enabled: false };
    }
    return this.request("/api/v1/auth/mfa", {
      method: "DELETE",
      body: JSON.stringify(code ? { code } : {}),
    });
  }

  async regenerateMFARecoveryCodes(code?: string): Promise<MFARegenerateRecoveryCodesResponse> {
    if (this.demoMode) {
      const codes = ["R1A2-B3C4", "R5D6-E7F8", "R9A0-B1C2", "R3D4-E5F6", "R7A8-B9C0", "R1D2-E3F4", "R5A6-B7C8", "R9D0-E1F2"];
      this.demoMfa = { ...this.demoMfa, recovery_codes_remaining: codes.length };
      return { recovery_codes: codes, recovery_codes_remaining: codes.length };
    }
    return this.request("/api/v1/auth/mfa/recovery-codes/regenerate", {
      method: "POST",
      body: JSON.stringify(code ? { code } : {}),
    });
  }

  async restoreDatabaseBackupDryRun(projectId: string, dbId: string, backupId: string): Promise<BackupRestoreDryRunResult> {
    if (this.demoMode) {
      return {
        safe_to_restore: true,
        backup_id: backupId,
        database_id: dbId,
        backup_format: "logical_sql",
        isolation_level: "schema",
        wal_start_lsn: "0/1A4F000",
        wal_end_lsn: "0/1A4F2C0",
        estimated_rto_seconds: 12,
        checks: [
          { name: "backup_status", status: "pass", detail: "backup status is completed" },
          { name: "archive_integrity", status: "pass", detail: "stub checksum verified" },
          { name: "wal_lsn_continuity", status: "pass", detail: "WAL LSN range present" },
          { name: "target_database_readiness", status: "pass", detail: "target database is ready" },
        ],
      };
    }
    return this.request("/api/v1/projects/" + projectId + "/databases/" + dbId + "/backups/" + backupId + "/restore-dry-run", {
      method: "POST",
      body: JSON.stringify({}),
    });
  }

  async getOrgSSO(orgId: string): Promise<OrgSSOConfig> {
    if (this.demoMode) {
      return (
        this.demoSso[orgId] || {
          configured: false,
          org_id: orgId,
          client_secret_configured: false,
          sso_domains: [],
          enforced: false,
          enabled: false,
        }
      );
    }
    return this.request("/api/v1/orgs/" + orgId + "/sso");
  }

  async updateOrgSSO(
    orgId: string,
    input: {
      provider: "oidc" | "saml";
      issuer_url: string;
      client_id: string;
      client_secret?: string;
      sso_domains: string[];
      enforced: boolean;
      enabled: boolean;
    }
  ): Promise<OrgSSOConfig> {
    if (this.demoMode) {
      const cfg: OrgSSOConfig = {
        configured: true,
        id: "sso_demo_01",
        org_id: orgId,
        provider: input.provider,
        issuer_url: input.issuer_url,
        client_id: input.client_id,
        client_secret_configured: !!input.client_secret || !!this.demoSso[orgId]?.client_secret_configured,
        sso_domains: input.sso_domains,
        enforced: input.enforced,
        enabled: input.enabled,
        updated_at: new Date().toISOString(),
      };
      this.demoSso[orgId] = cfg;
      return cfg;
    }
    return this.request("/api/v1/orgs/" + orgId + "/sso", {
      method: "PUT",
      body: JSON.stringify(input),
    });
  }

  async authorizeSSO(input: { org_id?: string; email?: string }): Promise<SSOAuthorizeResponse> {
    if (this.demoMode) {
      const orgId = input.org_id || "org_acme_01";
      const cfg = this.demoSso[orgId];
      if (!cfg || !cfg.enabled) throw new Error("SSO is not enabled for this organization");
      const state = Math.random().toString(16).slice(2, 18);
      return {
        redirect_url: (cfg.issuer_url || "https://idp.example.com") + "/authorize?client_id=" + encodeURIComponent(cfg.client_id || "") + "&state=" + state,
        state,
        provider: cfg.provider || "oidc",
        org_id: orgId,
        issuer_url: cfg.issuer_url || "https://idp.example.com",
        stub_mode: true,
      };
    }
    return this.request("/api/v1/auth/sso/authorize", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  // ---------- Milestone 1: real sign-up, email verification & password reset ----------
  async signup(input: SignupRequest): Promise<SignupResponse> {
    if (this.demoMode) {
      throw new ApiClientError(0, "demo_mode", "Creating an account requires the live PopDeploy API.");
    }
    const res = await this.request<SignupResponse>(
      "/api/v1/auth/signup",
      {
        method: "POST",
        body: JSON.stringify({
          email: input.email,
          name: input.name,
          password: input.password,
          ...(input.org_name ? { org_name: input.org_name } : {}),
          ...(input.turnstile_token ? { turnstile_token: input.turnstile_token } : {}),
        }),
      },
      0
    );
    this.token = res.token;
    return res;
  }

  async verifyEmail(token: string): Promise<VerifyEmailResponse> {
    if (this.demoMode) return { verified: true, user: readStoredUser() || DEMO_USERS.owner };
    return this.request<VerifyEmailResponse>("/api/v1/auth/verify-email", { method: "POST", body: JSON.stringify({ token }) }, 0);
  }

  async resendVerification(): Promise<ResendVerificationResponse> {
    if (this.demoMode) return { verification_sent: false, already_verified: true };
    return this.request<ResendVerificationResponse>("/api/v1/auth/resend-verification", { method: "POST", body: JSON.stringify({}) }, 0);
  }

  async forgotPassword(email: string, turnstileToken?: string): Promise<ForgotPasswordResponse> {
    if (this.demoMode) return { ok: true, message: "If an account exists for that email, a password reset link has been sent." };
    return this.request<ForgotPasswordResponse>("/api/v1/auth/forgot-password", { method: "POST", body: JSON.stringify({ email, ...(turnstileToken ? { turnstile_token: turnstileToken } : {}) }) }, 0);
  }

  async resetPassword(token: string, newPassword: string): Promise<ResetPasswordResponse> {
    if (this.demoMode) throw new ApiClientError(0, "demo_mode", "Password reset requires the live PopDeploy API.");
    return this.request<ResetPasswordResponse>(
      "/api/v1/auth/reset-password",
      { method: "POST", body: JSON.stringify({ token, new_password: newPassword }) },
      0
    );
  }


  // ---------- Milestone 4: custom domains ----------
  async listCustomDomains(projectId: string): Promise<CustomDomainListResponse> {
    if (this.demoMode) {
      return {
        domains: demoCustomDomains.filter((d) => d.project_id === projectId).map((d) => ({ ...d })),
        custom_domain_mode: "stub",
        app_domain: "popdeploy.dev",
        default_cname_target: "edge.popdeploy.dev",
      };
    }
    const res = await this.request<CustomDomainListResponse>("/api/v1/projects/" + projectId + "/domains");
    return { ...res, domains: res.domains || [] };
  }

  async createCustomDomain(projectId: string, input: { hostname: string; target_type: CustomDomainTargetType }): Promise<CustomDomainCreateResponse> {
    if (this.demoMode) {
      await sleep(200);
      assertDemoRole(this.activeRole, "developer");
      const hostname = input.hostname.trim().toLowerCase().replace(/\.$/, "");
      if (!/^(?=.{4,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$/.test(hostname) || hostname === "localhost" || hostname.endsWith(".localhost")) {
        throw new ApiClientError(400, "invalid_hostname", "Enter a valid hostname such as app.example.com (no protocol, path, IP or localhost).");
      }
      if (demoCustomDomains.some((d) => d.hostname === hostname)) {
        throw new ApiClientError(409, "domain_exists", "hostname " + hostname + " is already registered");
      }
      const now = new Date().toISOString();
      const token = "popdeploy-verify=" + Math.random().toString(16).slice(2, 12) + Math.random().toString(16).slice(2, 12);
      const d: CustomDomain = {
        id: uid("dom_demo"),
        project_id: projectId,
        hostname,
        target_type: input.target_type || "worker",
        verification_token: token,
        cname_target: "edge.popdeploy.dev",
        dns_verified: false,
        ssl_status: "pending",
        cloudflare_hostname_id: "",
        last_error: "",
        last_checked_at: null,
        worker_script_name: "",
        worker_route_status: "pending",
        worker_domain_id: "",
        worker_routed_at: null,
        worker_route_error: "",
        created_at: now,
        updated_at: now,
        txt_record: { type: "TXT", name: "_popdeploy-verify." + hostname, value: token },
        cname_record: { type: "CNAME", name: hostname, value: "edge.popdeploy.dev" },
      };
      demoCustomDomains.push(d);
      return { domain: d, txt_record: d.txt_record, cname_record: d.cname_record, custom_domain_mode: "stub" };
    }
    return this.request<CustomDomainCreateResponse>(
      "/api/v1/projects/" + projectId + "/domains",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }

  async verifyCustomDomain(projectId: string, domainId: string): Promise<CustomDomainVerifyResponse> {
    if (this.demoMode) {
      await sleep(300);
      assertDemoRole(this.activeRole, "developer");
      const d = demoCustomDomains.find((x) => x.id === domainId && x.project_id === projectId);
      if (!d) throw new ApiClientError(404, "domain_not_found", "custom domain not found");
      // Demo mode simulates DNS propagation: the second check succeeds.
      const attempts = (demoCustomDomainChecks.get(domainId) || 0) + 1;
      demoCustomDomainChecks.set(domainId, attempts);
      const ok = attempts >= 2 || d.dns_verified;
      d.last_checked_at = new Date().toISOString();
      if (ok) {
        d.dns_verified = true;
        d.ssl_status = "active";
        d.last_error = "";
      } else {
        d.last_error = "TXT record _popdeploy-verify." + d.hostname + " not found";
      }
      return {
        domain: { ...d },
        verified: ok,
        txt_matched: ok,
        cname_matched: ok,
        observed_txt: ok ? [d.verification_token] : [],
        observed_cname: ok ? d.cname_target : "",
        ssl_status: d.ssl_status,
        message: ok ? "DNS verified (demo simulation)" : "DNS not verified yet; DNS changes can take a few minutes to propagate (demo simulation)",
        txt_record: d.txt_record,
        cname_record: d.cname_record,
      };
    }
    return this.request<CustomDomainVerifyResponse>(
      "/api/v1/projects/" + projectId + "/domains/" + domainId + "/verify",
      { method: "POST", body: JSON.stringify({}) },
      0
    );
  }

  async deleteCustomDomain(projectId: string, domainId: string): Promise<void> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      const idx = demoCustomDomains.findIndex((x) => x.id === domainId && x.project_id === projectId);
      if (idx < 0) throw new ApiClientError(404, "domain_not_found", "custom domain not found");
      demoCustomDomains.splice(idx, 1);
      return;
    }
    await this.request("/api/v1/projects/" + projectId + "/domains/" + domainId, { method: "DELETE" }, 0);
  }

  // ---------- Upgrade 3: Worker Routing, Metrics & Live Edge Logs ----------
  async bindDomainToWorker(projectId: string, domainId: string, workerScriptName?: string): Promise<CustomDomainBindWorkerResponse> {
    if (this.demoMode) {
      await sleep(220);
      assertDemoRole(this.activeRole, "developer");
      const d = demoCustomDomains.find((x) => x.id === domainId && x.project_id === projectId);
      if (!d) throw new ApiClientError(404, "domain_not_found", "custom domain not found");
      if (!d.dns_verified) {
        throw new ApiClientError(400, "domain_not_verified", "verify DNS ownership before binding this domain to a Worker");
      }
      const proj = demoStore.projects.find((p) => p.id === projectId);
      const script = (workerScriptName || proj?.slug || "edge-worker").toLowerCase().replace(/[^a-z0-9-]/g, "-");
      const now = new Date().toISOString();
      d.worker_script_name = script;
      d.worker_route_status = "active";
      d.worker_domain_id = d.worker_domain_id || "stub_wdom_" + Math.random().toString(16).slice(2, 10);
      d.worker_routed_at = now;
      d.worker_route_error = "";
      d.updated_at = now;
      demoWorkerLogs.unshift({
        id: uid("wlog_demo"),
        project_id: projectId,
        org_id: proj?.org_id || "org_acme_01",
        worker_name: script,
        level: "info",
        source: "routing",
        message: "Bound custom domain " + d.hostname + " -> Worker " + script + " (stub)",
        method: "",
        path: "",
        status_code: 0,
        duration_ms: 0,
        ray_id: "",
        created_at: now,
      });
      return { domain: { ...d }, worker_routing_mode: "stub" };
    }
    return this.request<CustomDomainBindWorkerResponse>(
      "/api/v1/projects/" + projectId + "/domains/" + domainId + "/bind-worker",
      { method: "POST", body: JSON.stringify(workerScriptName ? { worker_script_name: workerScriptName } : {}) },
      0
    );
  }

  async getWorkerMetrics(projectId: string, window: WorkerMetricsWindow = "24h"): Promise<WorkerMetricsResponse> {
    if (this.demoMode) {
      const proj = demoStore.projects.find((p) => p.id === projectId);
      const workerName = (proj?.slug || "edge-commerce-api").toLowerCase().replace(/[^a-z0-9-]/g, "-");
      const workerURL = "https://" + workerName + ".popdeploy.workers.dev";
      const count = window === "1h" ? 12 : window === "7d" ? 14 : 24;
      const stepMs = window === "1h" ? 5 * 60_000 : window === "7d" ? 12 * 3_600_000 : 3_600_000;
      const baseReqs = window === "1h" ? 55 : window === "7d" ? 1450 : 210;
      const now = Date.now();
      const series = Array.from({ length: count }, (_, i) => {
        const reqs = baseReqs + ((i * 31 + 19) % 85);
        const errs = i % 5 === 0 ? 1 + (i % 2) : 0;
        return {
          timestamp: new Date(now - (count - 1 - i) * stepMs).toISOString(),
          requests: reqs,
          errors: errs,
          subrequests: Math.floor(reqs / 3),
          cpu_time_p50_ms: Number((1.1 + (i % 5) * 0.2).toFixed(2)),
          cpu_time_p99_ms: Number((4.8 + (i % 4) * 0.9).toFixed(2)),
          duration_p50_ms: Number((16 + (i % 7) * 2).toFixed(1)),
          duration_p99_ms: Number((52 + (i % 6) * 5).toFixed(1)),
        };
      });
      const requests = series.reduce((a, b) => a + b.requests, 0);
      const errors = series.reduce((a, b) => a + b.errors, 0);
      const subrequests = series.reduce((a, b) => a + b.subrequests, 0);
      return {
        project_id: projectId,
        worker_name: workerName,
        worker_url: workerURL,
        window,
        source: "stub",
        totals: {
          requests,
          errors,
          error_rate: requests > 0 ? Number(((errors / requests) * 100).toFixed(2)) : 0,
          subrequests,
          cpu_time_p50_ms: 1.5,
          cpu_time_p99_ms: Math.max(...series.map((s) => s.cpu_time_p99_ms)),
          duration_p50_ms: 22.0,
          duration_p99_ms: Math.max(...series.map((s) => s.duration_p99_ms)),
        },
        series,
        generated_at: new Date().toISOString(),
      };
    }
    return this.request<WorkerMetricsResponse>(
      "/api/v1/projects/" + projectId + "/workers/metrics?window=" + encodeURIComponent(window)
    );
  }

  async listWorkerLogs(
    projectId: string,
    opts?: { level?: "all" | "info" | "warn" | "error"; q?: string; limit?: number }
  ): Promise<WorkerRuntimeLogsResponse> {
    if (this.demoMode) {
      const proj = demoStore.projects.find((p) => p.id === projectId);
      const workerName = (proj?.slug || "edge-commerce-api").toLowerCase().replace(/[^a-z0-9-]/g, "-");
      const workerURL = "https://" + workerName + ".popdeploy.workers.dev";
      if (!demoWorkerLogs.some((l) => l.project_id === projectId)) {
        const now = Date.now();
        demoWorkerLogs.push(
          {
            id: uid("wlog_seed"),
            project_id: projectId,
            org_id: proj?.org_id || "org_acme_01",
            worker_name: workerName,
            level: "info",
            source: "deployment",
            message: "Worker bundle deployed to production edge (global PoPs)",
            method: "POST",
            path: "/_deploy",
            status_code: 200,
            duration_ms: 142.3,
            ray_id: "stub-seed01-DAR",
            created_at: new Date(now - 120_000).toISOString(),
          },
          {
            id: uid("wlog_seed"),
            project_id: projectId,
            org_id: proj?.org_id || "org_acme_01",
            worker_name: workerName,
            level: "warn",
            source: "runtime",
            message: "Cache miss on /api/catalog — fetched upstream Neon origin",
            method: "GET",
            path: "/api/catalog",
            status_code: 200,
            duration_ms: 88.4,
            ray_id: "stub-seed02-DAR",
            created_at: new Date(now - 60_000).toISOString(),
          }
        );
      }
      const lvl = opts?.level && opts.level !== "all" ? opts.level : "";
      const q = (opts?.q || "").trim().toLowerCase();
      const limit = opts?.limit || 50;
      const filtered = demoWorkerLogs
        .filter((l) => l.project_id === projectId)
        .filter((l) => !lvl || l.level === lvl)
        .filter((l) => !q || (l.message + " " + l.path + " " + l.ray_id + " " + l.source + " " + l.worker_name).toLowerCase().includes(q))
        .slice(0, limit);
      return {
        logs: filtered,
        total: filtered.length,
        project_id: projectId,
        worker_name: workerName,
        worker_url: workerURL,
        mode: "stub",
        source: "stub",
      };
    }
    const qs = new URLSearchParams();
    if (opts?.level && opts.level !== "all") qs.set("level", opts.level);
    if (opts?.q) qs.set("q", opts.q);
    if (opts?.limit) qs.set("limit", String(opts.limit));
    const suffix = qs.toString() ? "?" + qs.toString() : "";
    return this.request<WorkerRuntimeLogsResponse>("/api/v1/projects/" + projectId + "/workers/logs" + suffix);
  }

  async probeWorker(projectId: string, path = "/"): Promise<WorkerProbeResponse> {
    if (this.demoMode) {
      await sleep(180);
      assertDemoRole(this.activeRole, "developer");
      const proj = demoStore.projects.find((p) => p.id === projectId);
      const workerName = (proj?.slug || "edge-commerce-api").toLowerCase().replace(/[^a-z0-9-]/g, "-");
      const workerURL = "https://" + workerName + ".popdeploy.workers.dev";
      const cleanPath = path.startsWith("/") ? path : "/" + path;
      const duration = Number((19.5 + Math.random() * 24).toFixed(1));
      const log: WorkerRuntimeLog = {
        id: uid("wlog_probe"),
        project_id: projectId,
        org_id: proj?.org_id || "org_acme_01",
        worker_name: workerName,
        level: "info",
        source: "runtime",
        message: "Simulated edge probe GET " + cleanPath + " -> 200 OK (" + duration + "ms)",
        method: "GET",
        path: cleanPath,
        status_code: 200,
        duration_ms: duration,
        ray_id: "stub-" + Math.random().toString(16).slice(2, 10) + "-DAR",
        created_at: new Date().toISOString(),
      };
      demoWorkerLogs.unshift(log);
      return { log, worker_url: workerURL, target_url: workerURL + cleanPath, mode: "stub" };
    }
    return this.request<WorkerProbeResponse>(
      "/api/v1/projects/" + projectId + "/workers/logs/probe",
      { method: "POST", body: JSON.stringify({ path }) },
      0
    );
  }


  // Upgrade 1: org plan quotas & guardrails
  async getOrgQuotas(orgId: string): Promise<OrgQuotasResponse> {
    if (this.demoMode) {
      const cfg = demoOrgPlanMap[orgId] || { plan_id: "free", billing_email: "" };
      const plan = QUOTA_LIMITS[cfg.plan_id] ? cfg.plan_id : "free";
      const limits = QUOTA_LIMITS[plan];
      const projects = demoStore.projects.filter((p) => p.org_id === orgId);
      const ids = new Set(projects.map((p) => p.id));
      const today = new Date().toISOString().slice(0, 10);
      const used: Record<QuotaResourceKey, number> = {
        projects: projects.length,
        databases: demoStore.databases.filter((d) => ids.has(d.project_id)).length,
        buckets: demoStore.buckets.filter((b) => ids.has(b.project_id)).length,
        custom_domains: demoCustomDomains.filter((d) => ids.has(d.project_id)).length,
        deployments_today: demoStore.deployments.filter((d) => ids.has(d.project_id) && String(d.created_at || "").slice(0, 10) === today).length,
      };
      return {
        org_id: orgId,
        plan,
        enforcement_enabled: true,
        resources: QUOTA_LABELS.map(([key, label]) => {
          const limit = limits[key];
          const u = used[key];
          return { key, label, used: u, limit, percent: limit > 0 ? Math.round((u / limit) * 1000) / 10 : 0, exceeded: limit > 0 && u >= limit };
        }),
        upgrade_path: "/billing",
      };
    }
    return this.request<OrgQuotasResponse>("/api/v1/orgs/" + orgId + "/quotas");
  }

  // ---------- Upgrade 4: Production hardening, auth config & security alerts ----------

  async getAuthConfig(opts?: { forceLive?: boolean; retries?: number }): Promise<AuthConfig> {
    // Upgrade 11: `forceLive` bypasses the in-browser demo shortcut so /login can always
    // read the real server auth config (demo_login_enabled, OAuth providers, Turnstile)
    // even when the client was previously switched into Demo Mode.
    if (this.demoMode && !opts?.forceLive) {
      return {
        demo_login_enabled: true,
        signup_enabled: true,
        email_delivery_mode: "log",
        oauth_providers: { github: true, google: true },
        turnstile_enabled: false,
        turnstile_site_key: "",
      };
    }
    return this.request<AuthConfig>("/api/v1/auth/config", {}, opts?.retries ?? 1);
  }

  // ---------- Upgrade 6: OAuth 2.0 sign-in (GitHub & Google) ----------

  oauthStartUrl(provider: "github" | "google"): string {
    return getApiBaseUrl() + "/api/v1/auth/oauth/" + provider + "/start";
  }

  async exchangeOAuthCode(code: string, isNew?: boolean): Promise<OAuthExchangeResponse> {
    if (this.demoMode || code.startsWith("demo_oauth_")) {
      const user = DEMO_USERS.owner;
      return {
        token: "demo_jwt_owner",
        user,
        memberships: [
          {
            org_id: "org_acme_01",
            org_name: "Acme Cloud",
            org_slug: "acme-cloud",
            role: "owner",
            joined_at: user.created_at,
          },
        ],
        is_new: Boolean(isNew),
      };
    }
    const res = await this.request<OAuthExchangeResponse>(
      "/api/v1/auth/oauth/exchange",
      {
        method: "POST",
        body: JSON.stringify({ code, is_new: Boolean(isNew) }),
      },
      0
    );
    this.token = res.token;
    return res;
  }

  async getSecurityOverview(orgId: string): Promise<SecurityOverview> {
    if (this.demoMode) {
      const policy = demoSecurityPolicies.get(orgId) || {
        org_id: orgId,
        alert_email: "",
        alert_webhook_url: "",
        notify_on_rate_limit: true,
        notify_on_auth_failures: true,
        notify_on_quota_exceeded: true,
        require_verified_email: false,
        updated_at: stamp(),
      };
      const alerts = demoSecurityAlerts.get(orgId) || [];
      const unack = alerts.filter((a) => !a.acknowledged_at).length;
      return {
        score: 76,
        grade: "C",
        posture: {
          demo_login_enabled: true,
          quota_enforcement_enabled: true,
          rate_limit_enabled: true,
          rate_limits: { auth_per_min: 30, api_per_min: 300, webhook_per_min: 120 },
          encryption_configured: true,
          jwt_secret_strong: true,
          cors_restricted: false,
          email_delivery_mode: "log",
        },
        checks: [
          {
            key: "demo_login",
            label: "Demo Login Disabled",
            status: "warn",
            detail: "Passwordless demo login is currently enabled (recommended for local dev only).",
            remediation: "Set AUTH_ALLOW_DEMO_LOGIN=false on Railway to lock down production sign-in.",
          },
          {
            key: "rate_limiting",
            label: "Per-Route Rate Limiting",
            status: "pass",
            detail: "Active limits: Auth 30/min, API 300/min, Webhooks 120/min.",
            remediation: "Tune RATE_LIMIT_AUTH_PER_MIN, RATE_LIMIT_API_PER_MIN, RATE_LIMIT_WEBHOOK_PER_MIN as needed.",
          },
          {
            key: "quota_enforcement",
            label: "Plan Quota Guardrails",
            status: "pass",
            detail: "Free-tier resource caps are enforced across projects, databases, buckets, domains, and daily deploys.",
            remediation: "Keep QUOTA_ENFORCEMENT_ENABLED=true.",
          },
          {
            key: "encryption_keys",
            label: "Secret Encryption Key Ring",
            status: "pass",
            detail: "AES-256-GCM encryption key is configured for env vars, webhook secrets, and DB credentials.",
            remediation: "Rotate via ECO_ENCRYPTION_KEYS when needed.",
          },
          {
            key: "jwt_secret",
            label: "Strong JWT Signing Secret",
            status: "pass",
            detail: "Custom 32+ character HMAC signing secret is configured.",
            remediation: "Rotate JWT_SECRET periodically with planned session expiry.",
          },
          {
            key: "cors_origins",
            label: "Restricted CORS Origins",
            status: "warn",
            detail: "CORS allows localhost origins in demo mode.",
            remediation: "Set CORS_ALLOWED_ORIGINS=https://popdeploy.dev on Railway.",
          },
          {
            key: "email_delivery",
            label: "Transactional Email (Resend)",
            status: "warn",
            detail: "Emails are currently logged to stdout (dev log mode).",
            remediation: "Set RESEND_API_KEY and EMAIL_FROM on Railway for live delivery.",
          },
          {
            key: "ssrf_guard",
            label: "SSRF Outbound IP Guard",
            status: "pass",
            detail: "Private, loopback, link-local, and cloud metadata IPs (169.254.169.254) are blocked across webhooks, probes, and DB migration checks.",
            remediation: "Keep ALLOW_PRIVATE_NETWORK_PROBES=false in production.",
          },
          {
            key: "brute_force_lockout",
            label: "Login Brute-Force Lockout",
            status: "pass",
            detail: "Per-email + per-IP login lockout active (8 failed attempts / 15 min -> HTTP 429 + security alert), plus 72-byte bcrypt bounds and strict HS256 JWT validation.",
            remediation: "Enabled by default across all auth endpoints.",
          },
          {
            key: "request_size_limits",
            label: "Request Body Size Limits & Headers",
            status: "pass",
            detail: "Global 2 MB API / 25 MB upload body limits, HSTS, strict CSP, and sanitized 5xx errors are active.",
            remediation: "Enabled by default in control-plane middleware.",
          },
        ],
        policy,
        unacknowledged_alerts: unack,
      };
    }
    return this.request<SecurityOverview>("/api/v1/orgs/" + orgId + "/security/overview");
  }

  async getSecurityPolicy(orgId: string): Promise<OrgSecurityPolicy> {
    if (this.demoMode) {
      return (
        demoSecurityPolicies.get(orgId) || {
          org_id: orgId,
          alert_email: "",
          alert_webhook_url: "",
          notify_on_rate_limit: true,
          notify_on_auth_failures: true,
          notify_on_quota_exceeded: true,
          require_verified_email: false,
          updated_at: stamp(),
        }
      );
    }
    return this.request<OrgSecurityPolicy>("/api/v1/orgs/" + orgId + "/security/policy");
  }

  async updateSecurityPolicy(
    orgId: string,
    input: Partial<Omit<OrgSecurityPolicy, "org_id" | "updated_at">>
  ): Promise<OrgSecurityPolicy> {
    if (this.demoMode) {
      await sleep(120);
      const cur = await this.getSecurityPolicy(orgId);
      const next: OrgSecurityPolicy = {
        ...cur,
        ...input,
        org_id: orgId,
        updated_at: stamp(),
      };
      demoSecurityPolicies.set(orgId, next);
      return next;
    }
    return this.request<OrgSecurityPolicy>(
      "/api/v1/orgs/" + orgId + "/security/policy",
      { method: "PUT", body: JSON.stringify(input) },
      0
    );
  }

  async listSecurityAlerts(orgId: string): Promise<SecurityAlertsListResponse> {
    if (this.demoMode) {
      const alerts = [...(demoSecurityAlerts.get(orgId) || [])].sort((a, b) =>
        b.created_at.localeCompare(a.created_at)
      );
      return { alerts, unacknowledged_count: alerts.filter((a) => !a.acknowledged_at).length };
    }
    return this.request<SecurityAlertsListResponse>("/api/v1/orgs/" + orgId + "/security/alerts");
  }

  async sendTestSecurityAlert(orgId: string): Promise<SendTestAlertResponse> {
    if (this.demoMode) {
      await sleep(140);
      const pol = await this.getSecurityPolicy(orgId);
      const alert: SecurityAlert = {
        id: "salert_demo_" + Math.random().toString(16).slice(2, 10),
        org_id: orgId,
        severity: "info",
        category: "test",
        title: "Test Security Alert",
        message: "Synthetic security alert triggered to verify alert routing.",
        metadata: { test: true, demo: true },
        created_at: stamp(),
      };
      const cur = demoSecurityAlerts.get(orgId) || [];
      demoSecurityAlerts.set(orgId, [alert, ...cur]);
      return {
        alert,
        dispatched: {
          email: Boolean(pol.alert_email),
          webhook: Boolean(pol.alert_webhook_url),
        },
      };
    }
    return this.request<SendTestAlertResponse>(
      "/api/v1/orgs/" + orgId + "/security/alerts/test",
      { method: "POST" },
      0
    );
  }

  async acknowledgeSecurityAlert(orgId: string, alertId: string): Promise<SecurityAlert> {
    if (this.demoMode) {
      await sleep(100);
      const cur = demoSecurityAlerts.get(orgId) || [];
      const idx = cur.findIndex((a) => a.id === alertId);
      if (idx < 0) throw new ApiClientError(404, "alert_not_found", "Security alert not found");
      const updated: SecurityAlert = {
        ...cur[idx],
        acknowledged_at: stamp(),
        acknowledged_by: "gidion@acmecloud.dev",
      };
      cur[idx] = updated;
      demoSecurityAlerts.set(orgId, [...cur]);
      return updated;
    }
    return this.request<SecurityAlert>(
      "/api/v1/orgs/" + orgId + "/security/alerts/" + alertId + "/ack",
      { method: "POST" },
      0
    );
  }

  // ---------- Upgrade 7: Deeply Wired "Migrate from Vercel & Supabase" Engine ----------

  async getMigrationState(orgId: string, projectId: string): Promise<MigrationStateResponse> {
    if (this.demoMode) {
      await sleep(90);
      const run = demoMigrationRuns.get(projectId) || {
        id: "mig_demo_" + projectId,
        org_id: orgId,
        project_id: projectId,
        source_platform: "vercel_supabase" as const,
        status: "in_progress" as const,
        steps: {},
        target_database_id: "",
        target_bucket_id: "",
        target_domain_id: "",
        imported_env_count: 0,
        verified_table_count: 0,
        created_by: "usr_owner_01",
        created_at: stamp(),
        updated_at: stamp(),
      };
      const gc = demoGitConns[projectId]?.conn;
      const envVars = demoEnvVars.filter((v) => v.project_id === projectId);
      const envByStage: Record<string, number> = { production: 0, preview: 0, development: 0 };
      for (const v of envVars) envByStage[v.environment] = (envByStage[v.environment] || 0) + 1;
      const dbs = demoStore.databases.filter((d) => d.project_id === projectId);
      const buckets = demoStore.buckets.filter((b) => b.project_id === projectId);
      const deploys = demoStore.deployments.filter((d) => d.project_id === projectId);
      const domains = demoCustomDomains.filter((d) => d.project_id === projectId);
      const gitConnected = Boolean(gc && gc.repo_owner && gc.repo_name);
      const envImported = envVars.length > 0 || Boolean((run.steps as Record<string, { done?: boolean }>).env_imported?.done);
      const step1Ready = gitConnected && envImported;
      const dbVerified = Boolean((run.steps as Record<string, { done?: boolean }>).db_verified?.done);
      const storageVerified = Boolean((run.steps as Record<string, { done?: boolean }>).storage_verified?.done);
      const cutoverVerified = Boolean((run.steps as Record<string, { done?: boolean }>).cutover_verified?.done);
      const completed = [step1Ready, dbVerified, storageVerified, cutoverVerified].filter(Boolean).length;
      return {
        migration_run: run,
        snapshot: {
          git_connection: gitConnected
            ? {
                connected: true,
                provider: gc.provider,
                repo_owner: gc.repo_owner,
                repo_name: gc.repo_name,
                default_branch: gc.default_branch,
                production_branch: gc.production_branch || gc.default_branch,
                auto_deploy: Boolean(gc.auto_deploy_enabled ?? gc.auto_deploy),
              }
            : { connected: false },
          env_var_count: envVars.length,
          env_vars_by_environment: envByStage,
          databases: dbs.map((d) => ({
            id: d.id,
            name: d.name,
            engine: d.engine,
            version: d.version,
            region: d.region,
            status: d.status,
            masked_uri: d.masked_uri,
          })),
          buckets: buckets.map((b) => ({
            id: b.id,
            name: b.name,
            jurisdiction: b.jurisdiction,
            public_access: b.public_access,
            object_count: b.object_count,
            total_size_bytes: b.total_size_bytes,
          })),
          latest_deployment: deploys[0]
            ? {
                id: deploys[0].id,
                status: deploys[0].status,
                environment: deploys[0].environment,
                preview_url: deploys[0].preview_url,
                branch: deploys[0].branch,
                created_at: deploys[0].created_at,
              }
            : null,
          domains: domains.map((d) => ({
            id: d.id,
            hostname: d.hostname,
            dns_verified: d.dns_verified,
            ssl_status: d.ssl_status,
            worker_route_status: d.worker_route_status || "unrouted",
            worker_script_name: d.worker_script_name,
          })),
        },
        readiness: {
          git_connected: gitConnected,
          env_imported: envImported,
          step1_ready: step1Ready,
          db_verified: dbVerified,
          storage_verified: storageVerified,
          cutover_verified: cutoverVerified,
          completed_steps: completed,
          total_steps: 4,
          percent: Math.round((completed / 4) * 100),
        },
      };
    }
    return this.request<MigrationStateResponse>(
      "/api/v1/orgs/" + orgId + "/projects/" + projectId + "/migrations/state"
    );
  }

  async importMigrationEnv(
    orgId: string,
    projectId: string,
    input: {
      raw_env: string;
      environment?: "production" | "preview" | "development";
      overwrite?: boolean;
      dry_run?: boolean;
    }
  ): Promise<MigrationEnvImportResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      await sleep(120);
      const env = input.environment || "production";
      const parsed = parseDemoDotEnv(input.raw_env);
      if (input.dry_run) {
        return {
          dry_run: true,
          environment: env,
          items: parsed.items,
          skipped: parsed.skipped,
          remap_hints: parsed.remap_hints,
          duplicates: parsed.duplicates,
          imported_count: 0,
          updated_count: 0,
          unchanged_keys: [],
        };
      }
      let imported = 0;
      let updated = 0;
      for (const it of parsed.items) {
        const idx = demoEnvVars.findIndex(
          (v) => v.project_id === projectId && v.environment === env && v.key === it.key
        );
        if (idx >= 0) {
          if (input.overwrite === false) continue;
          demoEnvVars[idx] = { ...demoEnvVars[idx], updated_at: stamp(), is_secret: it.suggested_secret };
          updated++;
          imported++;
        } else {
          demoEnvVars.push({
            id: "env_mig_" + Math.random().toString(16).slice(2, 8),
            project_id: projectId,
            key: it.key,
            value: it.suggested_secret ? "••••••••" : it.masked_value,
            has_value: true,
            masked: it.suggested_secret,
            key_version: "v1",
            environment: env,
            is_secret: it.suggested_secret,
            description: "Imported via Vercel & Supabase Migration Wizard",
            created_by: "usr_owner_01",
            updated_by: "usr_owner_01",
            created_at: stamp(),
            updated_at: stamp(),
          });
          imported++;
        }
      }
      const prev = (await this.getMigrationState(orgId, projectId)).migration_run;
      const saved: MigrationRun = {
        ...prev,
        imported_env_count: prev.imported_env_count + imported,
        steps: {
          ...prev.steps,
          env_imported: { done: imported > 0, environment: env, imported_count: imported, verified_at: stamp() },
        },
        updated_at: stamp(),
      };
      demoMigrationRuns.set(projectId, saved);
      return {
        dry_run: false,
        environment: env,
        items: parsed.items,
        skipped: parsed.skipped,
        remap_hints: parsed.remap_hints,
        duplicates: parsed.duplicates,
        imported_count: imported,
        updated_count: updated,
        unchanged_keys: [],
        migration_run: saved,
      };
    }
    return this.request<MigrationEnvImportResponse>(
      "/api/v1/orgs/" + orgId + "/projects/" + projectId + "/migrations/env-import",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }

  async verifyMigrationPostgres(
    orgId: string,
    projectId: string,
    input: { target_database_id: string; source_connection_url?: string }
  ): Promise<MigrationVerifyPostgresResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      await sleep(160);
      const db = demoStore.databases.find((d) => d.project_id === projectId && d.id === input.target_database_id);
      if (!db) throw new ApiClientError(404, "database_not_found", "Target database not found");
      const targetTables = [
        { name: "users", estimated_rows: 420 },
        { name: "orders", estimated_rows: 1850 },
        { name: "products", estimated_rows: 94 },
      ];
      const hasSource = Boolean(input.source_connection_url && input.source_connection_url.trim());
      const prev = (await this.getMigrationState(orgId, projectId)).migration_run;
      const saved: MigrationRun = {
        ...prev,
        target_database_id: db.id,
        verified_table_count: targetTables.length,
        steps: {
          ...prev.steps,
          db_verified: { done: true, target_database_id: db.id, table_count: targetTables.length, verified_at: stamp() },
        },
        updated_at: stamp(),
      };
      demoMigrationRuns.set(projectId, saved);
      const cmdUri = db.masked_uri.replace("••••••••", "<POPDEPLOY_DB_PASSWORD>");
      return {
        target_database: {
          id: db.id,
          name: db.name,
          engine: db.engine,
          version: db.version,
          region: db.region,
          status: db.status,
          masked_uri: db.masked_uri,
        },
        target_inspection: {
          mode: "simulated",
          reachable: true,
          database_name: db.name,
          server_version: "17.12",
          tables: targetTables,
          table_count: targetTables.length,
          total_estimated_rows: 2364,
          extensions: [
            { name: "pgcrypto", version: "1.3" },
            { name: "uuid-ossp", version: "1.1" },
          ],
          note: "Demo sandbox inspection; live mode connects read-only with a 5s timeout.",
        },
        source_inspection: hasSource
          ? {
              mode: "simulated",
              reachable: true,
              database_name: "postgres",
              server_version: "15.8",
              tables: [...targetTables, { name: "legacy_sessions", estimated_rows: 12 }],
              table_count: 4,
              total_estimated_rows: 2376,
              extensions: [{ name: "pgcrypto", version: "1.3" }],
              supabase_schemas: ["auth", "storage", "realtime"],
              warnings: [
                "Detected Supabase internal schemas (auth, storage, realtime). Use --schema=public --no-owner --no-acl with pg_dump so internal Supabase roles/triggers are not copied into PopDeploy Postgres.",
              ],
            }
          : null,
        parity_diff: hasSource
          ? {
              matched_tables: targetTables.map((t) => ({
                table: t.name,
                source_rows: t.estimated_rows,
                target_rows: t.estimated_rows,
                row_delta: 0,
                parity_ok: true,
              })),
              missing_in_target: ["legacy_sessions"],
              extra_in_target: [],
              parity_percent: 75,
            }
          : null,
        commands: {
          export_and_import: `pg_dump "$SUPABASE_DIRECT_URL" --schema=public --no-owner --no-acl --clean --if-exists | psql "${cmdUri}"`,
          export_to_file: `pg_dump "$SUPABASE_DIRECT_URL" --schema=public --no-owner --no-acl -F c -f supabase-public.dump`,
          restore_file: `pg_restore --no-owner --no-acl --clean --if-exists -d "${cmdUri}" supabase-public.dump`,
        },
        migration_run: saved,
      };
    }
    return this.request<MigrationVerifyPostgresResponse>(
      "/api/v1/orgs/" + orgId + "/projects/" + projectId + "/migrations/verify-postgres",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }

  async verifyMigrationStorage(
    orgId: string,
    projectId: string,
    input: { target_bucket_id: string; source_bucket_name?: string }
  ): Promise<MigrationVerifyStorageResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      await sleep(140);
      const b = demoStore.buckets.find((x) => x.project_id === projectId && x.id === input.target_bucket_id);
      if (!b) throw new ApiClientError(404, "bucket_not_found", "Target R2 bucket not found");
      const src = input.source_bucket_name?.trim() || "avatars";
      const prev = (await this.getMigrationState(orgId, projectId)).migration_run;
      const saved: MigrationRun = {
        ...prev,
        target_bucket_id: b.id,
        steps: {
          ...prev.steps,
          storage_verified: { done: true, target_bucket_id: b.id, object_count: b.object_count, verified_at: stamp() },
        },
        updated_at: stamp(),
      };
      demoMigrationRuns.set(projectId, saved);
      return {
        bucket: {
          id: b.id,
          name: b.name,
          jurisdiction: b.jurisdiction,
          public_access: b.public_access,
          object_count: b.object_count,
          total_size_bytes: b.total_size_bytes,
        },
        r2_mode: "stub",
        sample_keys: ["uploads/logo.png", "receipts/2026-01.pdf"],
        commands: {
          rclone_copy: `rclone copy supabase-s3:${src} popdeploy-r2:${b.name} --progress --transfers=16 --checkers=32`,
          aws_s3_sync: `aws s3 sync s3://${src} ./supabase-mirror --endpoint-url https://<SUPABASE_PROJECT_REF>.supabase.co/storage/v1/s3 && aws s3 sync ./supabase-mirror s3://${b.name} --endpoint-url https://<CLOUDFLARE_ACCOUNT_ID>.r2.cloudflarestorage.com`,
        },
        migration_run: saved,
      };
    }
    return this.request<MigrationVerifyStorageResponse>(
      "/api/v1/orgs/" + orgId + "/projects/" + projectId + "/migrations/verify-storage",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }

  async verifyMigrationCutover(
    orgId: string,
    projectId: string,
    input: { target_domain_id?: string; run_probe?: boolean }
  ): Promise<MigrationVerifyCutoverResponse> {
    if (this.demoMode) {
      assertDemoRole(this.activeRole, "developer");
      await sleep(160);
      const deploys = demoStore.deployments.filter((d) => d.project_id === projectId);
      const latest = deploys[0] || null;
      const dom = input.target_domain_id
        ? demoCustomDomains.find((d) => d.project_id === projectId && d.id === input.target_domain_id) || null
        : null;
      const deploymentReady = Boolean(latest && ["ready", "succeeded", "live", "active"].includes(latest.status.toLowerCase()));
      const domainReady = Boolean(dom && dom.dns_verified && dom.worker_route_status === "active");
      const cutoverReady = deploymentReady && (!dom || domainReady);
      const prev = (await this.getMigrationState(orgId, projectId)).migration_run;
      const saved: MigrationRun = {
        ...prev,
        target_domain_id: dom?.id || prev.target_domain_id,
        status: cutoverReady ? "completed" : prev.status,
        steps: {
          ...prev.steps,
          cutover_verified: { done: cutoverReady, deployment_ready: deploymentReady, domain_ready: domainReady, verified_at: stamp() },
        },
        updated_at: stamp(),
      };
      demoMigrationRuns.set(projectId, saved);
      return {
        cutover_ready: cutoverReady,
        deployment_ready: deploymentReady,
        domain_ready: domainReady,
        deployment: latest
          ? {
              id: latest.id,
              status: latest.status,
              environment: latest.environment,
              preview_url: latest.preview_url,
              created_at: latest.created_at,
            }
          : null,
        domain: dom
          ? {
              id: dom.id,
              hostname: dom.hostname,
              dns_verified: dom.dns_verified,
              ssl_status: dom.ssl_status,
              worker_route_status: dom.worker_route_status || "unrouted",
              cname_target: dom.cname_target,
            }
          : null,
        probe: {
          ran: input.run_probe !== false && Boolean(latest?.preview_url),
          url: latest?.preview_url || "",
          healthy: deploymentReady,
          status_code: deploymentReady ? 200 : 0,
          latency_ms: deploymentReady ? 42 : 0,
        },
        rollback_checklist: [
          "Keep your Vercel project and Supabase database running in read-only standby for 24-48 hours after DNS cutover.",
          "Lower your custom domain DNS TTL to 60 seconds before flipping the CNAME record to PopDeploy.",
          "If any issue appears, restore the previous Vercel CNAME target — DNS rollback takes under 60 seconds.",
          "Once traffic is steady on PopDeploy, revoke old Supabase service keys and pause the old Vercel deployment.",
        ],
        migration_run: saved,
      };
    }
    return this.request<MigrationVerifyCutoverResponse>(
      "/api/v1/orgs/" + orgId + "/projects/" + projectId + "/migrations/verify-cutover",
      { method: "POST", body: JSON.stringify(input) },
      0
    );
  }


  // Upgrade 13: One-Click Starter Templates
  async listStarterTemplates(): Promise<StarterTemplate[]> {
    if (this.demoMode) {
      await sleep(120);
      return DEMO_STARTER_TEMPLATES.map((t) => ({ ...t }));
    }
    const res = await this.request<StarterTemplateCatalogResponse>("/api/v1/templates");
    return res.templates || [];
  }

  async listTemplateLaunches(orgId: string): Promise<TemplateLaunch[]> {
    if (this.demoMode) return demoTemplateLaunches.filter((l) => l.org_id === orgId).map((l) => ({ ...l }));
    const res = await this.request<{ launches: TemplateLaunch[] }>("/api/v1/orgs/" + orgId + "/templates/launches");
    return res.launches || [];
  }

  async deployStarterTemplate(orgId: string, input: StarterTemplateDeployRequest): Promise<StarterTemplateDeployResponse> {
    if (this.demoMode) {
      await sleep(900);
      assertDemoRole(this.activeRole, "developer");
      const tpl = DEMO_STARTER_TEMPLATES.find((t) => t.id === input.template_id);
      if (!tpl) throw new ApiClientError(400, "unknown_template", "Unknown starter template.");
      const env = input.environment === "preview" ? "preview" : "production";
      const name = (input.project_name || "").trim() || tpl.name;
      const slugify = (v: string) => v.toLowerCase().trim().replace(/\s+/g, "-").replace(/[^a-z0-9-]+/g, "").replace(/^-+|-+$/g, "").slice(0, 50);
      const base = slugify(input.project_slug || "") || slugify(name) || tpl.id;
      const orgProjects = demoStore.projects.filter((p) => p.org_id === orgId);
      let slug = base;
      for (let i = 2; orgProjects.some((p) => p.slug === slug); i++) slug = base + "-" + i;
      const now = new Date().toISOString();
      const actor = DEMO_USERS[this.activeRole].id;
      const project: Project = {
        id: uid("prj"), org_id: orgId, name, slug, region: "auto", platform_version: "1.0.0", status: "active",
        created_at: now, updated_at: now, metadata: { starter_template: tpl.id },
      };
      demoStore.projects.push(project);
      const steps: StarterTemplateStep[] = [{ key: "project", label: "Project", status: "completed", detail: name + " (" + slug + ")" }];
      let database: DatabaseInstance | null = null;
      if (tpl.includes_database) {
        const dbName = tpl.database_name || "starter-db";
        const uri = "postgres://eco_app:" + uid("ecopg") + "@" + dbName + ".db.eco-upgradable.internal:6432/" + dbName.replaceAll("-", "_") + "?sslmode=require";
        database = {
          id: uid("db"), project_id: project.id, name: dbName, engine: "postgres", version: "17.2", tier: "micro", region: "eu-west",
          status: "running", pooling_enabled: true, storage_gb: 20, connection_uri: uri.replace(/(:\/\/[^:/@]+:)([^@]+)(@)/, "$1••••••••$3"),
          masked_uri: uri.replace(/(:\/\/[^:/@]+:)([^@]+)(@)/, "$1••••••••$3"), created_at: now,
        };
        demoStore.databases.push(database);
        steps.push({ key: "database", label: "Postgres DB", status: "completed", detail: dbName + " (stub, running)" });
      } else {
        steps.push({ key: "database", label: "Postgres DB", status: "skipped", detail: "not included in this template" });
      }
      let bucket: R2Bucket | null = null;
      if (tpl.includes_bucket) {
        bucket = {
          id: uid("bkt"), project_id: project.id, name: slug + "-" + (tpl.bucket_name || "assets"), jurisdiction: "auto" as R2Jurisdiction,
          public_access: true, custom_domain: "", object_count: 0, total_size_bytes: 0, created_at: now,
        };
        demoStore.buckets.push(bucket);
        steps.push({ key: "bucket", label: "R2 Bucket", status: "completed", detail: bucket.name + " (public)" });
      } else {
        steps.push({ key: "bucket", label: "R2 Bucket", status: "skipped", detail: "not included in this template" });
      }
      const envVars: StarterTemplateEnvVarSummary[] = tpl.env_var_keys
        .filter((k) => !(k === "DATABASE_URL" && !database) && !(k === "R2_BUCKET" && !bucket))
        .map((k) => {
          const isSecret = k === "DATABASE_URL" || k === "WEBHOOK_SECRET";
          const id = uid("env");
          demoEnvVars.push({
            id, project_id: project.id, key: k, value: isSecret ? "demo-sealed-" + k.toLowerCase() : k === "APP_NAME" ? name : k === "R2_BUCKET" ? bucket?.name || "" : "v1",
            has_value: true, masked: isSecret, key_version: "local-dev-v1", environment: env, is_secret: isSecret,
            description: "Starter template " + tpl.name, created_by: actor, updated_by: actor, created_at: now, updated_at: now,
          });
          return { id, key: k, environment: env, is_secret: isSecret, key_version: "local-dev-v1" };
        });
      steps.push({ key: "env_vars", label: "Encrypted Secrets", status: "completed", detail: envVars.length + " variable(s) sealed with AES-256-GCM: " + envVars.map((e) => e.key).join(", ") });
      const deployment: Deployment = {
        id: uid("dep"), project_id: project.id, target: "cloudflare-workers", environment: env, branch: env === "preview" ? "preview" : "main",
        commit_sha: Math.random().toString(16).slice(2, 9), commit_message: "Starter template: " + tpl.name,
        preview_url: "https://" + slug + ".eco.workers.dev", status: "ready", created_by: actor, created_at: now, finished_at: now,
      };
      demoStore.deployments.unshift(deployment);
      steps.push({ key: "deployment", label: "Edge Worker Deploy", status: "completed", detail: deployment.preview_url });
      const launch: TemplateLaunch = {
        id: uid("tpl"), org_id: orgId, project_id: project.id, template_id: tpl.id, template_name: tpl.name, deployment_id: deployment.id,
        database_id: database?.id || "", bucket_id: bucket?.id || "", live_url: deployment.preview_url, created_by: actor, created_at: now,
        project_name: project.name, project_slug: project.slug,
      };
      demoTemplateLaunches.unshift(launch);
      demoPushLog(project.id, "info", "templates", "starter template " + tpl.id + " deployed to " + deployment.preview_url);
      return {
        template: { ...tpl }, project, deployment, database, bucket, env_vars_created: envVars, live_url: deployment.preview_url, steps, launch,
        adapter_mode: "demo", build_logs: ["[template] " + tpl.name + ": bundled ES-module Worker script", "[live] " + deployment.preview_url],
      };
    }
    return this.request<StarterTemplateDeployResponse>("/api/v1/orgs/" + orgId + "/templates/deploy", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  // ---------------- Upgrade 14: Live Log Streaming (SSE) & Uptime/5xx Monitors ----------------

  getLiveLogStreamUrl(
    projectId: string,
    opts?: { level?: string; source?: string; search?: string }
  ): string {
    const params = new URLSearchParams();
    const tok = this.getToken();
    if (tok) params.set("token", tok);
    if (opts?.level && opts.level !== "all") params.set("level", opts.level);
    if (opts?.source && opts.source !== "all") params.set("source", opts.source);
    if (opts?.search) params.set("search", opts.search);
    const qs = params.toString();
    return getApiBaseUrl() + "/api/v1/projects/" + encodeURIComponent(projectId) + "/logs/stream" + (qs ? "?" + qs : "");
  }

  async listUptimeMonitors(projectId: string): Promise<UptimeMonitorsResponse> {
    if (this.demoMode) {
      const monitors = demoUptimeMonitors.filter((m) => m.project_id === projectId).map((m) => ({ ...m }));
      return { monitors, total: monitors.length, project_id: projectId };
    }
    return this.request<UptimeMonitorsResponse>("/api/v1/projects/" + projectId + "/monitors");
  }

  async createUptimeMonitor(
    projectId: string,
    input: {
      name: string;
      target_url: string;
      check_interval_sec?: number;
      timeout_ms?: number;
      expected_status?: number;
      alert_email?: string;
      alert_webhook_url?: string;
      consecutive_failures_threshold?: number;
      enabled?: boolean;
    }
  ): Promise<UptimeMonitor> {
    if (this.demoMode) {
      await sleep(120);
      const now = stamp();
      const created: UptimeMonitor = {
        id: uid("mon"),
        project_id: projectId,
        name: input.name.trim(),
        target_url: input.target_url.trim(),
        check_interval_sec: Math.max(15, Math.min(3600, input.check_interval_sec || 60)),
        timeout_ms: Math.max(1000, Math.min(15000, input.timeout_ms || 5000)),
        expected_status: input.expected_status || 200,
        alert_email: (input.alert_email || "").trim(),
        alert_webhook_url: (input.alert_webhook_url || "").trim(),
        consecutive_failures_threshold: Math.max(1, Math.min(10, input.consecutive_failures_threshold || 2)),
        consecutive_failures: 0,
        enabled: input.enabled ?? true,
        last_status: "pending",
        last_http_status: 0,
        last_latency_ms: 0,
        last_error: "",
        created_at: now,
        updated_at: now,
      };
      demoUptimeMonitors.unshift(created);
      return { ...created };
    }
    return this.request<UptimeMonitor>("/api/v1/projects/" + projectId + "/monitors", {
      method: "POST",
      body: JSON.stringify(input),
    }, 0);
  }

  async updateUptimeMonitor(
    projectId: string,
    monitorId: string,
    input: Partial<{
      name: string;
      target_url: string;
      check_interval_sec: number;
      timeout_ms: number;
      expected_status: number;
      alert_email: string;
      alert_webhook_url: string;
      consecutive_failures_threshold: number;
      enabled: boolean;
    }>
  ): Promise<UptimeMonitor> {
    if (this.demoMode) {
      await sleep(80);
      const idx = demoUptimeMonitors.findIndex((m) => m.id === monitorId && m.project_id === projectId);
      if (idx < 0) throw new Error("Monitor not found");
      const next: UptimeMonitor = { ...demoUptimeMonitors[idx], ...input, updated_at: stamp() };
      demoUptimeMonitors[idx] = next;
      return { ...next };
    }
    return this.request<UptimeMonitor>("/api/v1/projects/" + projectId + "/monitors/" + monitorId, {
      method: "PATCH",
      body: JSON.stringify(input),
    }, 0);
  }

  async deleteUptimeMonitor(projectId: string, monitorId: string): Promise<{ deleted: boolean; id: string }> {
    if (this.demoMode) {
      await sleep(80);
      const idx = demoUptimeMonitors.findIndex((m) => m.id === monitorId && m.project_id === projectId);
      if (idx >= 0) demoUptimeMonitors.splice(idx, 1);
      for (let i = demoUptimeIncidents.length - 1; i >= 0; i--) {
        if (demoUptimeIncidents[i].monitor_id === monitorId) demoUptimeIncidents.splice(i, 1);
      }
      return { deleted: true, id: monitorId };
    }
    return this.request<{ deleted: boolean; id: string }>("/api/v1/projects/" + projectId + "/monitors/" + monitorId, {
      method: "DELETE",
    }, 0);
  }

  async runUptimeMonitorCheck(projectId: string, monitorId: string): Promise<UptimeMonitorCheckResponse> {
    if (this.demoMode) {
      await sleep(140);
      const idx = demoUptimeMonitors.findIndex((m) => m.id === monitorId && m.project_id === projectId);
      if (idx < 0) throw new Error("Monitor not found");
      const m = { ...demoUptimeMonitors[idx] };
      const now = stamp();
      const simulate5xx = /500|5xx|fail|down/i.test(m.target_url);
      const latency = 28 + Math.floor(Math.random() * 45);
      m.last_checked_at = now;
      m.last_latency_ms = latency;
      m.updated_at = now;
      let incident: UptimeIncident | null = null;
      if (simulate5xx) {
        m.last_status = "down";
        m.last_http_status = 500;
        m.last_error = "endpoint returned HTTP 500 (5xx server error)";
        m.consecutive_failures += 1;
        if (m.consecutive_failures >= m.consecutive_failures_threshold) {
          const existing = demoUptimeIncidents.find((i) => i.monitor_id === m.id && i.status === "open");
          if (existing) {
            incident = { ...existing };
          } else {
            incident = {
              id: uid("inc"),
              monitor_id: m.id,
              project_id: projectId,
              monitor_name: m.name,
              target_url: m.target_url,
              status: "open",
              reason: "5xx_error",
              http_status: 500,
              error_message: m.last_error,
              alert_delivered_email: Boolean(m.alert_email),
              alert_delivered_webhook: Boolean(m.alert_webhook_url),
              opened_at: now,
            };
            demoUptimeIncidents.unshift(incident);
            m.last_alerted_at = now;
          }
        }
      } else {
        m.last_status = "up";
        m.last_http_status = 200;
        m.last_error = "";
        m.consecutive_failures = 0;
        const existing = demoUptimeIncidents.find((i) => i.monitor_id === m.id && i.status === "open");
        if (existing) {
          existing.status = "resolved";
          existing.resolved_at = now;
          incident = { ...existing };
        }
      }
      demoUptimeMonitors[idx] = m;
      return {
        monitor: { ...m },
        check: {
          monitor_id: m.id,
          healthy: !simulate5xx,
          status: m.last_status,
          http_status: m.last_http_status,
          latency_ms: latency,
          reason: simulate5xx ? "5xx_error" : undefined,
          error: simulate5xx ? m.last_error : undefined,
          checked_at: now,
        },
        incident,
      };
    }
    return this.request<UptimeMonitorCheckResponse>("/api/v1/projects/" + projectId + "/monitors/" + monitorId + "/check", {
      method: "POST",
    }, 0);
  }

  async listUptimeIncidents(projectId: string): Promise<UptimeIncidentsResponse> {
    if (this.demoMode) {
      const incidents = demoUptimeIncidents.filter((i) => i.project_id === projectId).map((i) => ({ ...i }));
      const openCount = incidents.filter((i) => i.status === "open").length;
      return { incidents, total: incidents.length, open_count: openCount, project_id: projectId };
    }
    return this.request<UptimeIncidentsResponse>("/api/v1/projects/" + projectId + "/monitors/incidents");
  }

  // ---------- Upgrade 15: Real Git-to-Build Pipeline & Live Build Logs (SSE) ----------

  async getBuildConfig(projectId: string): Promise<BuildConfigResponse> {
    if (this.demoMode) {
      const existing = demoBuildConfigs[projectId] || {
        project_id: projectId,
        framework: "auto",
        root_directory: "",
        install_command: "npm ci",
        build_command: "npm run build",
        output_directory: "dist",
        entry_file: "",
        node_version: "20",
        auto_detect: true,
        pr_comments_enabled: true,
        updated_at: new Date().toISOString(),
      };
      demoBuildConfigs[projectId] = existing;
      return { config: { ...existing } };
    }
    return this.request<BuildConfigResponse>("/api/v1/projects/" + projectId + "/build-config");
  }

  async updateBuildConfig(
    projectId: string,
    payload: Partial<ProjectBuildConfig>
  ): Promise<BuildConfigResponse> {
    if (this.demoMode) {
      const prev = (await this.getBuildConfig(projectId)).config;
      const saved: ProjectBuildConfig = {
        ...prev,
        ...payload,
        project_id: projectId,
        updated_at: new Date().toISOString(),
      };
      demoBuildConfigs[projectId] = saved;
      return { config: { ...saved } };
    }
    return this.request<BuildConfigResponse>("/api/v1/projects/" + projectId + "/build-config", {
      method: "PUT",
      body: JSON.stringify(payload),
    });
  }

  async listBuilds(projectId: string): Promise<BuildRunsResponse> {
    if (this.demoMode) {
      const runs = (demoBuildRuns[projectId] || []).map((r) => ({ ...r }));
      return { builds: runs, count: runs.length };
    }
    return this.request<BuildRunsResponse>("/api/v1/projects/" + projectId + "/builds");
  }

  async triggerBuild(projectId: string, req: TriggerBuildRequest = {}): Promise<{ build: BuildRun }> {
    if (this.demoMode) {
      const cfg = (await this.getBuildConfig(projectId)).config;
      const id = "bld_" + Math.random().toString(16).slice(2, 10);
      const branch = (req.branch || "main").trim() || "main";
      const prNum = req.pr_number && req.pr_number > 0 ? req.pr_number : 0;
      const detectedFw = cfg.framework && cfg.framework !== "auto" ? cfg.framework : "vite";
      const slug = projectId.replace(/^prj_/, "").replace(/[^a-z0-9-]/gi, "-").toLowerCase();
      const previewUrl = prNum > 0
        ? "https://" + slug + "-pr-" + prNum + ".popdeployhq.workers.dev"
        : "https://" + slug + ".popdeployhq.workers.dev";
      const now = new Date().toISOString();
      const run: BuildRun = {
        id,
        project_id: projectId,
        deployment_id: "dep_" + id.slice(4),
        repo_url: req.repo_url || "",
        branch,
        commit_sha: req.commit_sha || Math.random().toString(16).slice(2, 10),
        pr_number: prNum,
        trigger_source: req.trigger_source || "manual",
        framework: detectedFw,
        status: "running",
        install_command: cfg.install_command,
        build_command: cfg.build_command,
        output_directory: cfg.output_directory,
        duration_ms: 0,
        preview_url: "",
        started_at: now,
        created_at: now,
      };
      demoBuildRuns[projectId] = [run, ...(demoBuildRuns[projectId] || [])];
      demoBuildLogs[id] = [
        { id: 1, build_id: id, seq: 1, step: "clone", stream: "system", line: "Cloning repository (branch " + branch + ")...", created_at: now },
        { id: 2, build_id: id, seq: 2, step: "detect", stream: "stdout", line: "Framework: " + detectedFw + " (auto-detected)", created_at: now },
        { id: 3, build_id: id, seq: 3, step: "install", stream: "stdout", line: "$ " + (cfg.install_command || "npm ci") + " — installed packages in 1.2s", created_at: now },
        { id: 4, build_id: id, seq: 4, step: "build", stream: "stdout", line: "$ " + (cfg.build_command || "npm run build") + " — built " + (cfg.output_directory || "dist") + "/index.html", created_at: now },
        { id: 5, build_id: id, seq: 5, step: "deploy", stream: "stdout", line: "Deployed Cloudflare Worker bundle to " + previewUrl, created_at: now },
      ];
      if (prNum > 0 && cfg.pr_comments_enabled) {
        demoBuildLogs[id].push({
          id: 6, build_id: id, seq: 6, step: "pr-comment", stream: "stdout",
          line: "Posted PopDeploy PR #" + prNum + " preview comment with " + previewUrl,
          created_at: now,
        });
      }
      // Mark succeeded shortly so demo UI shows smooth streaming -> completion
      setTimeout(() => {
        run.status = "succeeded";
        run.duration_ms = 1480;
        run.preview_url = previewUrl;
        run.finished_at = new Date().toISOString();
      }, 450);
      return { build: { ...run } };
    }
    return this.request<{ build: BuildRun }>("/api/v1/projects/" + projectId + "/builds", {
      method: "POST",
      body: JSON.stringify(req),
    });
  }

  async getBuild(projectId: string, buildId: string): Promise<BuildRunDetailResponse> {
    if (this.demoMode) {
      const run = (demoBuildRuns[projectId] || []).find((r) => r.id === buildId);
      if (!run) {
        throw new Error("Build run not found");
      }
      return {
        build: { ...run },
        logs: (demoBuildLogs[buildId] || []).map((l) => ({ ...l })),
      };
    }
    return this.request<BuildRunDetailResponse>("/api/v1/projects/" + projectId + "/builds/" + buildId);
  }

  getBuildLogsStreamUrl(projectId: string, buildId: string): string {
    const tok = this.getToken();
    const qs = tok ? "?token=" + encodeURIComponent(tok) : "";
    return getApiBaseUrl() + "/api/v1/projects/" + encodeURIComponent(projectId) + "/builds/" + encodeURIComponent(buildId) + "/logs/stream" + qs;
  }
}


// ---------- Upgrade 1: Plan quotas & guardrails ----------

export type QuotaResourceKey = "projects" | "databases" | "buckets" | "custom_domains" | "deployments_today";

export interface QuotaResource {
  key: QuotaResourceKey;
  label: string;
  used: number;
  limit: number;
  percent: number;
  exceeded: boolean;
}

export interface OrgQuotasResponse {
  org_id: string;
  plan: string;
  enforcement_enabled: boolean;
  resources: QuotaResource[];
  upgrade_path?: string;
}

const QUOTA_LIMITS: Record<string, Record<QuotaResourceKey, number>> = {
  free: { projects: 3, databases: 2, buckets: 3, custom_domains: 2, deployments_today: 20 },
  pro: { projects: 20, databases: 10, buckets: 25, custom_domains: 25, deployments_today: 500 },
  enterprise: { projects: 200, databases: 100, buckets: 250, custom_domains: 250, deployments_today: 10000 },
};

const QUOTA_LABELS: [QuotaResourceKey, string][] = [
  ["projects", "Projects"],
  ["databases", "Postgres Databases"],
  ["buckets", "R2 Buckets"],
  ["custom_domains", "Custom Domains"],
  ["deployments_today", "Daily Deploys"],
];

export const apiClient = new EcoApiClient();


// Upgrade 15 demo-mode Git-to-Build state
const demoBuildConfigs: Record<string, ProjectBuildConfig> = {};
const demoBuildRuns: Record<string, BuildRun[]> = {};
const demoBuildLogs: Record<string, BuildRunLog[]> = {};

// Milestone 3 demo-mode billing state
const demoBillingPayments: Record<string, BillingPayment[]> = {};
const demoBillingState: Record<string, BillingProviderState> = {};

// Milestone 4 demo-mode custom domains
const demoCustomDomains: CustomDomain[] = [];
const demoCustomDomainChecks = new Map<string, number>();

// Upgrade 3 demo-mode worker runtime logs
const demoWorkerLogs: WorkerRuntimeLog[] = [];

// Upgrade 4 demo-mode security state
const demoSecurityPolicies = new Map<string, OrgSecurityPolicy>();
const demoSecurityAlerts = new Map<string, SecurityAlert[]>();

// Upgrade 7 demo-mode migration runs + .env parser
const demoMigrationRuns = new Map<string, MigrationRun>();

function parseDemoDotEnv(raw: string): {
  items: MigrationParsedEnvItem[];
  skipped: MigrationSkippedEnvLine[];
  remap_hints: MigrationRemapHint[];
  duplicates: string[];
} {
  const items: MigrationParsedEnvItem[] = [];
  const skipped: MigrationSkippedEnvLine[] = [];
  const seen = new Map<string, number>();
  const duplicates: string[] = [];
  const keyRe = /^[A-Za-z_][A-Za-z0-9_]*$/;
  const lines = raw.replace(/\r\n/g, "\n").split("\n");
  lines.forEach((line, idx) => {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) return;
    const clean = trimmed.startsWith("export ") ? trimmed.slice(7).trim() : trimmed;
    const eq = clean.indexOf("=");
    if (eq <= 0) {
      skipped.push({ line_number: idx + 1, reason: "missing '=' assignment", preview: clean.slice(0, 32) });
      return;
    }
    const key = clean.slice(0, eq).trim();
    if (!keyRe.test(key)) {
      skipped.push({ line_number: idx + 1, reason: "invalid key name", preview: key.slice(0, 32) });
      return;
    }
    let val = clean.slice(eq + 1).trim();
    if ((val.startsWith('"') && val.endsWith('"')) || (val.startsWith("'") && val.endsWith("'"))) {
      val = val.slice(1, -1);
    } else {
      const hashIdx = val.search(/\s#/);
      if (hashIdx > 0) val = val.slice(0, hashIdx).trim();
    }
    const u = key.toUpperCase();
    let hint: MigrationRemapHint | undefined;
    if (["DATABASE_URL", "DIRECT_URL", "POSTGRES_URL", "POSTGRES_PRISMA_URL", "POSTGRES_URL_NON_POOLING", "SUPABASE_DB_URL"].includes(u)) {
      hint = { key, category: "supabase_db", severity: "replace", advice: "Replace with your PopDeploy Postgres 17 connection URI after Step 2.", target_hint: "PopDeploy Databases" };
    } else if (u.includes("SUPABASE")) {
      hint = { key, category: "supabase_auth", severity: "remap", advice: "Remap Supabase URL/keys to PopDeploy API, Identity PATs, or R2 Storage.", target_hint: "Identity & Storage" };
    } else if (u.startsWith("VERCEL_")) {
      hint = { key, category: "vercel_runtime", severity: u === "VERCEL_URL" ? "remap" : "info", advice: "Vercel runtime variable — replace VERCEL_URL with your PopDeploy preview or custom domain.", target_hint: "Domains" };
    }
    const masked = val.length <= 4 ? "••••••••" : val.slice(0, 2) + "••••••" + val.slice(-2);
    const item: MigrationParsedEnvItem = {
      line_number: idx + 1,
      key,
      masked_value: masked,
      value_length: val.length,
      suggested_secret: !u.startsWith("NEXT_PUBLIC_") || u.includes("KEY"),
      remap_hint: hint,
    };
    const prevIdx = seen.get(key);
    if (prevIdx !== undefined) {
      items[prevIdx] = item;
      if (!duplicates.includes(key)) duplicates.push(key);
    } else {
      seen.set(key, items.length);
      items.push(item);
    }
  });
  const remap_hints = items.map((i) => i.remap_hint).filter((h): h is MigrationRemapHint => Boolean(h));
  return { items, skipped, remap_hints, duplicates };
}

const demoSqlSavedByDb: Record<string, SQLSavedQuery[]> = {};
const demoSqlHistoryByDb: Record<string, SQLQueryHistoryEntry[]> = {};

const DEMO_SQL_TABLES = [
  {
    schema: "public",
    name: "users",
    type: "BASE TABLE" as const,
    row_estimate: 4,
    columns: [
      { name: "id", data_type: "text", is_nullable: false, is_primary_key: true },
      { name: "email", data_type: "text", is_nullable: false, is_primary_key: false },
      { name: "plan", data_type: "text", is_nullable: false, column_default: "'free'", is_primary_key: false },
      { name: "country", data_type: "text", is_nullable: true, is_primary_key: false },
      { name: "created_at", data_type: "timestamp with time zone", is_nullable: false, column_default: "now()", is_primary_key: false },
    ],
    rows: [
      { id: "usr_01", email: "asha@popdeploy.dev", plan: "pro", country: "TZ", created_at: "2026-12-20T09:14:00Z" },
      { id: "usr_02", email: "juma@kilipay.co.tz", plan: "enterprise", country: "TZ", created_at: "2026-12-21T11:30:00Z" },
      { id: "usr_03", email: "neema@edgeapps.io", plan: "pro", country: "KE", created_at: "2026-12-22T15:45:00Z" },
      { id: "usr_04", email: "dev@swiftcart.dev", plan: "free", country: "UG", created_at: "2026-12-24T08:10:00Z" },
    ],
  },
  {
    schema: "public",
    name: "orders",
    type: "BASE TABLE" as const,
    row_estimate: 3,
    columns: [
      { name: "id", data_type: "text", is_nullable: false, is_primary_key: true },
      { name: "user_id", data_type: "text", is_nullable: false, is_primary_key: false },
      { name: "amount_cents", data_type: "integer", is_nullable: false, is_primary_key: false },
      { name: "currency", data_type: "text", is_nullable: false, column_default: "'USD'", is_primary_key: false },
      { name: "status", data_type: "text", is_nullable: false, is_primary_key: false },
      { name: "created_at", data_type: "timestamp with time zone", is_nullable: false, is_primary_key: false },
    ],
    rows: [
      { id: "ord_901", user_id: "usr_01", amount_cents: 2900, currency: "USD", status: "paid", created_at: "2026-12-22T10:00:00Z" },
      { id: "ord_902", user_id: "usr_02", amount_cents: 19900, currency: "USD", status: "paid", created_at: "2026-12-23T14:22:00Z" },
      { id: "ord_903", user_id: "usr_03", amount_cents: 2900, currency: "USD", status: "pending", created_at: "2026-12-25T07:05:00Z" },
    ],
  },
  {
    schema: "public",
    name: "events",
    type: "BASE TABLE" as const,
    row_estimate: 3,
    columns: [
      { name: "id", data_type: "bigint", is_nullable: false, is_primary_key: true },
      { name: "event_type", data_type: "text", is_nullable: false, is_primary_key: false },
      { name: "region", data_type: "text", is_nullable: false, is_primary_key: false },
      { name: "latency_ms", data_type: "integer", is_nullable: false, is_primary_key: false },
      { name: "created_at", data_type: "timestamp with time zone", is_nullable: false, is_primary_key: false },
    ],
    rows: [
      { id: 1001, event_type: "worker.deploy", region: "jnb-af-south", latency_ms: 42, created_at: "2026-12-25T08:01:00Z" },
      { id: 1002, event_type: "db.query", region: "fra-eu-central", latency_ms: 9, created_at: "2026-12-25T08:05:12Z" },
      { id: 1003, event_type: "r2.upload", region: "iad-us-east", latency_ms: 64, created_at: "2026-12-25T08:11:40Z" },
    ],
  },
];

// Upgrade 13: demo-mode starter template catalog (mirrors GET /api/v1/templates) and launch history.
const demoTemplateLaunches: TemplateLaunch[] = [];

const DEMO_STARTER_TEMPLATES: StarterTemplate[] = [
  {"id": "edge-api-postgres", "name": "Edge API + Postgres", "tagline": "A JSON REST API on Cloudflare Workers backed by Postgres", "description": "Deploy a real ES-module Cloudflare Worker REST API (/, /health, /api/items with CORS) and auto-provision a Postgres database (starter-db). APP_NAME, API_VERSION and DATABASE_URL are sealed into encrypted project env vars and bound to the Worker.", "category": "api", "stack": ["Cloudflare Workers", "Neon Postgres", "AES-256 Secrets"], "includes_database": true, "includes_bucket": false, "database_name": "starter-db", "bucket_public": false, "env_var_keys": ["APP_NAME", "API_VERSION", "DATABASE_URL"], "estimated_seconds": 15, "highlights": ["JSON REST endpoints with CORS", "Auto-provisioned Postgres (starter-db)", "DATABASE_URL sealed with AES-256-GCM"], "worker_script_preview": "// PopDeploy Starter: Edge API + Postgres\nconst CORS = {\n  \"Access-Control-Allow-Origin\": \"*\",\n  \"Access-Control-Allow-Methods\": \"GET,POST,OPTIONS\",\n  \"Access-Control-Allow-Headers\": \"Content-Type, Authorization\",\n};\n\nfunction json(data, status = 200) {\n  return new Response(JSON.stringify(data, null, 2), {\n    status,\n    headers: { \"Content-Type\": \"application/json; charset=utf-8\", ...CORS },\n  });\n}\n\nconst ITEMS = [\n  { id: 1, name: \"Edge Worker\", region: \"global\" },\n  { id: 2, name: \"Neon Postgres\", region: \"nearest\" },\n  { id: 3, name: \"R2 Storage\", region: \"auto\" },\n];\n\nexport default {\n  async fetch(request, env) {\n    const url = new URL(request.url);\n    const appName = env.APP_NAME || \"PopDeploy Edge API\";\n    const version = env.API_VERSION || \"v1\";\n    if (request.method === \"OPTIONS\") {\n      return new Response(null, { status: 204, headers: CORS });\n    }\n    if (url.pathname === \"/\" ) {\n      return json({\n        app: appName,\n        version,\n        message: \"Your Edge API is live on PopDeploy.\",\n        endpoints: [\"/\", \"/health\", \"/api/items\"],\n        database_bound: Boolean(env.DATABASE_URL),\n      });\n    }\n    if (url.pathname === \"/health\") {\n      return json({ status: \"ok\", app: appName, version, time: new Date().toISOString() });\n    }\n    if (url.pathname === \"/api/items\") {\n      if (request.method === \"GET\") {\n        return json({ app: appName, version, count: ITEMS.length, items: ITEMS });\n      }\n      if (request.method === \"POST\") {\n        let body = {};\n        try { body = await request.json(); } catch (_) { return json({ error: \"invalid_json\" }, 400); }\n        if (!body || typeof body.name !== \"string\" || !body.name.trim()) {\n          return json({ error: \"name_required\" }, 400);\n        }\n        return json({ created: { id: ITEMS.length + 1, name: body.name.trim() } }, 201);\n      }\n      return json({ error: \"method_not_allowed\" }, 405);\n    }\n    return json({ error: \"not_found\", path: url.pathname }, 404);\n  },\n};"},
  {"id": "saas-starter", "name": "Full-Stack SaaS Starter", "tagline": "Black/Red/White landing page with Postgres and R2 assets", "description": "Deploy a Cloudflare Worker serving a crisp Black/Red/White SaaS landing page at / plus /api/status and /api/health, auto-provision a Postgres database (saas-db) and a public R2 bucket (saas-assets), and seal starter env vars.", "category": "fullstack", "stack": ["Cloudflare Workers", "Neon Postgres", "Cloudflare R2", "AES-256 Secrets"], "includes_database": true, "includes_bucket": true, "database_name": "saas-db", "bucket_name": "saas-assets", "bucket_public": true, "env_var_keys": ["APP_NAME", "SAAS_PLAN", "DATABASE_URL", "R2_BUCKET"], "estimated_seconds": 20, "highlights": ["Branded HTML landing page", "Postgres (saas-db) + public R2 bucket (saas-assets)", "/api/status reports bound services"], "worker_script_preview": "// PopDeploy Starter: Full-Stack SaaS\nconst PAGE = '<!doctype html>\\n' +\n'<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\\n' +\n'<title>{{APP}}</title>\\n' +\n'<style>\\n' +\n'  :root{color-scheme:dark}body{margin:0;background:#050506;color:#fff;font-family:ui-sans-serif,system-ui,sans-serif}\\n' +\n'  header{display:flex;justify-content:space-between;align-items:center;padding:20px 32px;border-bottom:1px solid #1f1f23}\\n' +\n'  .logo{font-weight:800;letter-spacing:-.02em}.logo span{color:#EF4444}\\n' +\n'  main{max-width:960px;margin:0 auto;padding:80px 24px;text-align:center}\\n' +\n'  h1{font-size:52px;line-height:1.05;margin:0 0 16px}h1 em{color:#EF4444;font-style:normal}\\n' +\n'  p{color:#a1a1aa;font-size:18px}\\n' +\n'  .cta{display:inline-block;margin-top:24px;background:#DC2626;color:#fff;padding:12px 22px;border-radius:10px;text-decoration:none;font-weight:600}\\n' +\n'  .grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:16px;margin-top:64px;text-align:left}\\n' +\n'  .card{background:#0a0a0c;border:1px solid #27272a;border-radius:14px;padding:20px}.card b{color:#fff}.card small{color:#a1a1aa}\\n' +\n'</style></head>\\n' +\n'<body><header><div class=\"logo\">{{APP}}<span>.</span></div><a href=\"/api/status\" style=\"color:#a1a1aa;text-decoration:none\">API status</a></header>\\n' +\n'<main><h1>Launch your SaaS on the <em>edge</em>.</h1>\\n' +\n'<p>Deployed in one click with PopDeploy: Cloudflare Workers, Neon Postgres and R2 storage.</p>\\n' +\n'<a class=\"cta\" href=\"/api/health\">Check health</a>\\n' +\n'<div class=\"grid\">\\n' +\n'  <div class=\"card\"><b>Edge runtime</b><br><small>Served from 300+ Cloudflare PoPs.</small></div>\\n' +\n'  <div class=\"card\"><b>Postgres database</b><br><small>{{DB}}</small></div>\\n' +\n'  <div class=\"card\"><b>Asset storage</b><br><small>{{BUCKET}}</small></div>\\n' +\n'</div></main></body></html>';\n\nfunction escapeHtml(s) {\n  return String(s).replace(/[&<>\"']/g, (c) => ({ \"&\": \"&amp;\", \"<\": \"&lt;\", \">\": \"&gt;\", '\"': \"&quot;\", \"'\": \"&#39;\" }[c]));\n}\n\nexport default {\n  async fetch(request, env) {\n    const url = new URL(request.url);\n    const app = env.APP_NAME || \"PopDeploy SaaS\";\n    if (url.pathname === \"/\") {\n      const html = PAGE.replaceAll(\"{{APP}}\", escapeHtml(app))\n        .replace(\"{{DB}}\", env.DATABASE_URL ? \"DATABASE_URL is configured.\" : \"Connect your database via DATABASE_URL.\")\n        .replace(\"{{BUCKET}}\", env.R2_BUCKET ? \"Bucket: \" + escapeHtml(env.R2_BUCKET) : \"Attach an R2 bucket.\");\n      return new Response(html, { headers: { \"Content-Type\": \"text/html; charset=utf-8\" } });\n    }\n    if (url.pathname === \"/api/status\") {\n      return Response.json({\n        app,\n        plan: env.SAAS_PLAN || \"starter\",\n        services: { worker: \"ok\", database: env.DATABASE_URL ? \"configured\" : \"not_configured\", bucket: env.R2_BUCKET || null },\n      });\n    }\n    if (url.pathname === \"/api/health\" || url.pathname === \"/health\") {\n      return Response.json({ status: \"ok\", app, time: new Date().toISOString() });\n    }\n    return Response.json({ error: \"not_found\", path: url.pathname }, { status: 404 });\n  },\n};"},
  {"id": "r2-media-uploader", "name": "R2 Media & Asset CDN", "tagline": "Upload-ready asset metadata API on a public R2 bucket", "description": "Deploy a Cloudflare Worker implementing /, /health and /api/assets (metadata + upload-ready validation for images, video and PDFs) and auto-provision a public R2 bucket (media-cdn).", "category": "storage", "stack": ["Cloudflare Workers", "Cloudflare R2", "AES-256 Secrets"], "includes_database": false, "includes_bucket": true, "bucket_name": "media-cdn", "bucket_public": true, "env_var_keys": ["APP_NAME", "R2_BUCKET", "MAX_UPLOAD_MB"], "estimated_seconds": 12, "highlights": ["Validates filename, content type and size", "Public R2 bucket (media-cdn)", "Returns upload-ready object keys"], "worker_script_preview": "// PopDeploy Starter: R2 Media & Asset CDN\nconst CORS = {\n  \"Access-Control-Allow-Origin\": \"*\",\n  \"Access-Control-Allow-Methods\": \"GET,POST,OPTIONS\",\n  \"Access-Control-Allow-Headers\": \"Content-Type\",\n};\nconst ALLOWED = [\"image/png\", \"image/jpeg\", \"image/webp\", \"image/gif\", \"image/svg+xml\", \"video/mp4\", \"application/pdf\"];\n\nfunction json(data, status = 200) {\n  return new Response(JSON.stringify(data, null, 2), { status, headers: { \"Content-Type\": \"application/json; charset=utf-8\", ...CORS } });\n}\n\nexport default {\n  async fetch(request, env) {\n    const url = new URL(request.url);\n    const app = env.APP_NAME || \"PopDeploy Media CDN\";\n    const bucket = env.R2_BUCKET || \"media-cdn\";\n    if (request.method === \"OPTIONS\") return new Response(null, { status: 204, headers: CORS });\n    if (url.pathname === \"/\") {\n      return json({ app, bucket, public_base_url: env.PUBLIC_ASSET_BASE_URL || null, endpoints: [\"/\", \"/health\", \"/api/assets\"] });\n    }\n    if (url.pathname === \"/health\") {\n      return json({ status: \"ok\", app, bucket, time: new Date().toISOString() });\n    }\n    if (url.pathname === \"/api/assets\") {\n      if (request.method === \"GET\") {\n        return json({ bucket, upload: { method: \"POST\", body: { filename: \"logo.png\", content_type: \"image/png\", size_bytes: 1024 } }, allowed_content_types: ALLOWED });\n      }\n      if (request.method === \"POST\") {\n        let body = {};\n        try { body = await request.json(); } catch (_) { return json({ error: \"invalid_json\" }, 400); }\n        const filename = String(body.filename || \"\").trim();\n        const contentType = String(body.content_type || \"\").toLowerCase();\n        const size = Number(body.size_bytes || 0);\n        const maxBytes = Number(env.MAX_UPLOAD_MB || 25) * 1024 * 1024;\n        if (!/^[A-Za-z0-9._-]{1,200}$/.test(filename)) return json({ error: \"invalid_filename\" }, 400);\n        if (!ALLOWED.includes(contentType)) return json({ error: \"unsupported_content_type\", allowed: ALLOWED }, 415);\n        if (!(size > 0) || size > maxBytes) return json({ error: \"invalid_size\", max_bytes: maxBytes }, 413);\n        const key = \"uploads/\" + Date.now() + \"-\" + filename;\n        const base = (env.PUBLIC_ASSET_BASE_URL || \"\").replace(/\\/$/, \"\");\n        return json({ bucket, key, content_type: contentType, size_bytes: size, public_url: base ? base + \"/\" + key : null, status: \"ready_for_upload\" }, 201);\n      }\n      return json({ error: \"method_not_allowed\" }, 405);\n    }\n    return json({ error: \"not_found\", path: url.pathname }, 404);\n  },\n};"},
  {"id": "webhook-worker", "name": "Webhook & Event Processor", "tagline": "HMAC-SHA256 verified webhook receiver at the edge", "description": "Deploy a Cloudflare Worker that verifies HMAC-SHA256 signatures with crypto.subtle on POST /webhook (X-PopDeploy-Signature or X-Hub-Signature-256) and answers /health. A random 32-byte WEBHOOK_SECRET is generated and sealed with AES-256-GCM.", "category": "automation", "stack": ["Cloudflare Workers", "AES-256 Secrets"], "includes_database": false, "includes_bucket": false, "bucket_public": false, "env_var_keys": ["APP_NAME", "WEBHOOK_SECRET"], "estimated_seconds": 10, "highlights": ["Constant-time HMAC-SHA256 verification", "Auto-generated 32-byte WEBHOOK_SECRET", "Structured event logging"], "worker_script_preview": "// PopDeploy Starter: Webhook & Event Processor\nconst enc = new TextEncoder();\n\nfunction hexToBytes(hex) {\n  if (!/^[0-9a-f]+$/i.test(hex) || hex.length % 2) return null;\n  const out = new Uint8Array(hex.length / 2);\n  for (let i = 0; i < out.length; i++) out[i] = parseInt(hex.substr(i * 2, 2), 16);\n  return out;\n}\n\nasync function verifySignature(secret, payload, header) {\n  if (!secret || !header) return false;\n  const sig = hexToBytes(header.replace(/^sha256=/i, \"\").trim());\n  if (!sig) return false;\n  const key = await crypto.subtle.importKey(\"raw\", enc.encode(secret), { name: \"HMAC\", hash: \"SHA-256\" }, false, [\"verify\"]);\n  // crypto.subtle.verify is constant-time.\n  return crypto.subtle.verify(\"HMAC\", key, sig, payload);\n}\n\nexport default {\n  async fetch(request, env) {\n    const url = new URL(request.url);\n    if (url.pathname === \"/health\" || url.pathname === \"/\") {\n      return Response.json({ status: \"ok\", service: env.APP_NAME || \"PopDeploy Webhook Processor\", secret_configured: Boolean(env.WEBHOOK_SECRET), endpoint: \"POST /webhook\" });\n    }\n    if (url.pathname === \"/webhook\") {\n      if (request.method !== \"POST\") return Response.json({ error: \"method_not_allowed\" }, { status: 405 });\n      if (!env.WEBHOOK_SECRET) return Response.json({ error: \"webhook_secret_not_configured\" }, { status: 503 });\n      const payload = await request.arrayBuffer();\n      if (payload.byteLength > 1024 * 1024) return Response.json({ error: \"payload_too_large\" }, { status: 413 });\n      const header = request.headers.get(\"X-PopDeploy-Signature\") || request.headers.get(\"X-Hub-Signature-256\") || \"\";\n      if (!(await verifySignature(env.WEBHOOK_SECRET, payload, header))) {\n        return Response.json({ error: \"invalid_signature\" }, { status: 401 });\n      }\n      let event = {};\n      try { event = JSON.parse(new TextDecoder().decode(payload)); } catch (_) { return Response.json({ error: \"invalid_json\" }, { status: 400 }); }\n      const type = event.type || request.headers.get(\"X-Event-Type\") || \"unknown\";\n      console.log(JSON.stringify({ msg: \"webhook_received\", type, bytes: payload.byteLength }));\n      return Response.json({ received: true, verified: true, type, processed_at: new Date().toISOString() });\n    }\n    return Response.json({ error: \"not_found\", path: url.pathname }, { status: 404 });\n  },\n};"},
];
