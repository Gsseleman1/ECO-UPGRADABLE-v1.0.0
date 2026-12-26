import { apiClient, getApiBaseUrl, isPopdeployProductionHost } from "./api";
import { fetchWithTimeout } from "./request-policy";


async function liveReq<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: "Bearer " + token } : {}),
  };
  const res = await fetchWithTimeout(getApiBaseUrl() + path, {
    ...init,
    headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) },
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = (json as { error?: { message?: string } })?.error?.message || "HTTP " + res.status;
    throw new Error(msg);
  }
  return json as T;
}

export interface ComponentHealth {
  id: string;
  name: string;
  status: "operational" | "degraded_performance" | "partial_outage" | "major_outage";
  latency_ms: number;
  detail: string;
}

export interface PlatformIncident {
  id: string;
  title: string;
  severity: "minor" | "major" | "critical" | "maintenance";
  status: "investigating" | "identified" | "monitoring" | "resolved" | "scheduled";
  affected_components: string[];
  summary: string;
  postmortem_url?: string;
  started_at: string;
  resolved_at?: string;
  created_by?: string;
}

export interface SubprocessorInfo {
  name: string;
  purpose: string;
  data_flow: string;
  status_url: string;
}

export interface SLOReport {
  generated_at: string;
  slo_target_pct: number;
  availability_pct: number;
  total_requests: number;
  error_5xx_requests: number;
  error_budget_total_pct: number;
  error_budget_remaining_pct: number;
  burn_rate: number;
  burn_status: "healthy" | "warning" | "critical";
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  uptime_seconds: number;
}

export interface RollingSLOWindow {
  window: "1h" | "24h" | "7d" | "30d";
  window_hours: number;
  total_requests: number;
  error_5xx_requests: number;
  availability_pct: number;
  slo_target_pct: number;
  denominator_type: string;
  denominator_definition: string;
  observation_hours: number;
  first_sample_at?: string;
  last_sample_at?: string;
  window_sufficient: boolean;
  burn_rate: number;
  error_budget_remaining_pct: number;
  data_loss_indicator: boolean;
}

export interface RouteLatencySummary {
  route: string;
  region: string;
  sample_count: number;
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  error_5xx_count: number;
  error_rate_pct: number;
  cache_hit_rate_pct: number;
}

export interface SyntheticJourneyProbe {
  id: string;
  journey_name: string;
  plane: "control_plane" | "data_plane";
  region: string;
  status: "pass" | "fail" | "timeout";
  latency_ms: number;
  http_status: number;
  error_detail?: string;
  probed_at: string;
}

export interface JourneyProbeSummary {
  journey_name: string;
  plane: "control_plane" | "data_plane";
  latest_status: string;
  latest_latency_ms: number;
  latest_http_status: number;
  pass_count: number;
  total_count: number;
  pass_rate_pct: number;
  last_probed_at?: string;
}

export interface PlatformStatusResponse {
  status: "operational" | "degraded_performance" | "partial_outage" | "major_outage";
  checked_at: string;
  active_incidents: number;
  components: ComponentHealth[];
  slo: SLOReport;
  rolling_windows: RollingSLOWindow[];
  per_route_latency: RouteLatencySummary[];
  journey_probes: {
    summary: JourneyProbeSummary[];
    recent: SyntheticJourneyProbe[];
  };
  incidents: PlatformIncident[];
  subprocessors: SubprocessorInfo[];
  contacts: {
    security: string;
    incident: string;
    runbooks: string;
  };
}

let demoIncidents: PlatformIncident[] = [];
let demoIncSeq = 1;
let demoProbeSeq = 1;

const DEMO_DENOM =
  "1 - (HTTP 5xx responses / total non-OPTIONS, non-/metrics HTTP requests) over rolling UTC 1-minute buckets persisted in PostgreSQL. Excludes /metrics scrapes, SSE log streams, and CORS preflight OPTIONS.";

let demoProbes: SyntheticJourneyProbe[] = [
  { id: "prb_demo_1", journey_name: "control_plane_health", plane: "control_plane", region: "eu-west", status: "pass", latency_ms: 4, http_status: 200, probed_at: new Date().toISOString() },
  { id: "prb_demo_2", journey_name: "auth_session", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 7, http_status: 200, probed_at: new Date().toISOString() },
  { id: "prb_demo_3", journey_name: "authenticated_db_rw", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 11, http_status: 200, probed_at: new Date().toISOString() },
  { id: "prb_demo_4", journey_name: "private_storage_signed", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 6, http_status: 200, probed_at: new Date().toISOString() },
  { id: "prb_demo_5", journey_name: "realtime_sse", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 3, http_status: 200, probed_at: new Date().toISOString() },
];

function summarizeDemoProbes(probes: SyntheticJourneyProbe[]): JourneyProbeSummary[] {
  const order: Array<{ name: string; plane: "control_plane" | "data_plane" }> = [
    { name: "control_plane_health", plane: "control_plane" },
    { name: "auth_session", plane: "data_plane" },
    { name: "authenticated_db_rw", plane: "data_plane" },
    { name: "private_storage_signed", plane: "data_plane" },
    { name: "realtime_sse", plane: "data_plane" },
  ];
  return order.map(({ name, plane }) => {
    const matching = probes.filter((p) => p.journey_name === name);
    const passed = matching.filter((p) => p.status === "pass").length;
    const latest = matching[0];
    return {
      journey_name: name,
      plane,
      latest_status: latest ? latest.status : "unprobed",
      latest_latency_ms: latest ? latest.latency_ms : 0,
      latest_http_status: latest ? latest.http_status : 0,
      pass_count: passed,
      total_count: matching.length,
      pass_rate_pct: matching.length > 0 ? Math.round((passed / matching.length) * 1000) / 10 : 0,
      last_probed_at: latest?.probed_at,
    };
  });
}

function buildDemoStatus(): PlatformStatusResponse {
  const nowIso = new Date().toISOString();
  const active = demoIncidents.filter((i) => i.status !== "resolved" && i.status !== "scheduled");
  const components: ComponentHealth[] = [
    { id: "control-plane", name: "Control Plane API", status: "operational", latency_ms: 1.1, detail: "Go modular monolith responding" },
    { id: "postgres", name: "PostgreSQL Primary & BaaS RLS", status: "operational", latency_ms: 1.8, detail: "PostgreSQL 17.12 primary reachable (SET LOCAL RLS active)" },
    { id: "edge-router", name: "Edge Router & CDN", status: "operational", latency_ms: 0.9, detail: "Immutable release routing & atomic rollbacks" },
    { id: "storage-r2", name: "R2 Signed Storage & Media Opt", status: "operational", latency_ms: 1.4, detail: "Signed upload/download tokens & transform cache" },
    { id: "realtime-sse", name: "Realtime SSE Broker", status: "operational", latency_ms: 0.6, detail: "Authenticated change streams & jti revocation" },
    { id: "queues-email", name: "Durable Queues & Email Worker", status: "operational", latency_ms: 1.0, detail: "Outbox dispatch, DLQ replay & transactional mail" },
  ];
  let overall: PlatformStatusResponse["status"] = "operational";
  for (const inc of active) {
    const mapped = inc.severity === "critical" ? "major_outage" : inc.severity === "major" ? "partial_outage" : "degraded_performance";
    overall = mapped;
    for (const c of components) {
      if (inc.affected_components.includes(c.id)) {
        c.status = mapped;
        c.detail = inc.title;
      }
    }
  }
  const rolling_windows: RollingSLOWindow[] = [
    { window: "1h", window_hours: 1, total_requests: 540, error_5xx_requests: 0, availability_pct: 100.0, slo_target_pct: 99.9, denominator_type: "request_based", denominator_definition: DEMO_DENOM, observation_hours: 1.0, first_sample_at: nowIso, last_sample_at: nowIso, window_sufficient: true, burn_rate: 0, error_budget_remaining_pct: 100.0, data_loss_indicator: false },
    { window: "24h", window_hours: 24, total_requests: 12480, error_5xx_requests: 2, availability_pct: 99.984, slo_target_pct: 99.9, denominator_type: "request_based", denominator_definition: DEMO_DENOM, observation_hours: 24.0, first_sample_at: nowIso, last_sample_at: nowIso, window_sufficient: true, burn_rate: 0.16, error_budget_remaining_pct: 84.0, data_loss_indicator: false },
    { window: "7d", window_hours: 168, total_requests: 12480, error_5xx_requests: 2, availability_pct: 99.984, slo_target_pct: 99.9, denominator_type: "request_based", denominator_definition: DEMO_DENOM, observation_hours: 24.0, first_sample_at: nowIso, last_sample_at: nowIso, window_sufficient: false, burn_rate: 0.16, error_budget_remaining_pct: 84.0, data_loss_indicator: false },
    { window: "30d", window_hours: 720, total_requests: 12480, error_5xx_requests: 2, availability_pct: 99.984, slo_target_pct: 99.9, denominator_type: "request_based", denominator_definition: DEMO_DENOM, observation_hours: 24.0, first_sample_at: nowIso, last_sample_at: nowIso, window_sufficient: false, burn_rate: 0.16, error_budget_remaining_pct: 84.0, data_loss_indicator: false },
  ];
  const per_route_latency: RouteLatencySummary[] = [
    { route: "GET /api/v1/platform/status", region: "eu-west", sample_count: 4120, p50_ms: 3.1, p95_ms: 9.4, p99_ms: 18.2, error_5xx_count: 0, error_rate_pct: 0, cache_hit_rate_pct: 0 },
    { route: "GET /api/v1/projects/{projectId}/releases", region: "eu-west", sample_count: 2890, p50_ms: 6.4, p95_ms: 19.5, p99_ms: 34.0, error_5xx_count: 0, error_rate_pct: 0, cache_hit_rate_pct: 0 },
    { route: "GET /api/v1/baas/{projectId}/rest/v1/{table}", region: "eu-west", sample_count: 3640, p50_ms: 8.2, p95_ms: 24.8, p99_ms: 48.6, error_5xx_count: 1, error_rate_pct: 0.027, cache_hit_rate_pct: 0 },
    { route: "GET /api/v1/openapi.json", region: "eu-west", sample_count: 1830, p50_ms: 1.9, p95_ms: 5.2, p99_ms: 11.4, error_5xx_count: 0, error_rate_pct: 0, cache_hit_rate_pct: 0 },
  ];

  return {
    status: overall,
    checked_at: nowIso,
    active_incidents: active.length,
    components,
    slo: {
      generated_at: nowIso,
      slo_target_pct: 99.9,
      availability_pct: 99.98,
      total_requests: 12480,
      error_5xx_requests: 2,
      error_budget_total_pct: 0.1,
      error_budget_remaining_pct: 84.0,
      burn_rate: 0.16,
      burn_status: "healthy",
      p50_ms: 4.2,
      p95_ms: 14.8,
      p99_ms: 31.5,
      uptime_seconds: 86400,
    },
    rolling_windows,
    per_route_latency,
    journey_probes: {
      summary: summarizeDemoProbes(demoProbes),
      recent: [...demoProbes],
    },
    incidents: [...demoIncidents],
    subprocessors: [
      { name: "Cloudflare", purpose: "Edge compute (Workers), CDN, R2 object storage, DNS, WAF", data_flow: "HTTP requests, static/SSR artifacts, signed R2 objects", status_url: "https://www.cloudflarestatus.com/" },
      { name: "Neon", purpose: "Managed PostgreSQL 17 databases, pooling & preview branches", data_flow: "Control-plane metadata & tenant PostgreSQL data", status_url: "https://neonstatus.com/" },
      { name: "Railway", purpose: "Control-plane Go API & background job worker compute", data_flow: "API orchestration, release manifests, audit logs", status_url: "https://status.railway.com/" },
      { name: "Upstash", purpose: "Edge rate-limit counters & ephemeral cache", data_flow: "Sliding-window counters (never authoritative registry)", status_url: "https://status.upstash.com/" },
      { name: "Resend", purpose: "Transactional email delivery & studio templates", data_flow: "Recipient email addresses & transactional payloads", status_url: "https://resend-status.com/" },
    ],
    contacts: {
      security: "security@popdeploy.dev",
      incident: "incidents@popdeploy.dev",
      runbooks: "/guide#runbooks",
    },
  };
}

export const statusApi = {
  /**
   * Public status always tries the live API first (initial load and Refresh).
   * The built-in demo snapshot is only used for the offline/local Demo Mode
   * (e.g. Playwright ECO_E2E_DEMO=1 with no API). On popdeploy.dev the demo
   * numbers are never shown: a failed live fetch surfaces as an error instead.
   * apiClient starts in demo mode until ConsoleProvider bootstrap finishes, so
   * deciding on isDemoMode() alone made the first paint show demo figures.
   */
  async getPublicStatus(): Promise<PlatformStatusResponse> {
    try {
      return await liveReq<PlatformStatusResponse>("/api/v1/platform/status", { cache: "no-store" });
    } catch (err) {
      if (!isPopdeployProductionHost() && apiClient.isDemoMode()) {
        return buildDemoStatus();
      }
      throw err;
    }
  },

  async getSLOReport(): Promise<SLOReport> {
    try {
      return await liveReq<SLOReport>("/api/v1/observability/slo");
    } catch (err) {
      if (!isPopdeployProductionHost() && apiClient.isDemoMode()) {
        return buildDemoStatus().slo;
      }
      throw err;
    }
  },

  async runProbeSweep(): Promise<{ probes: SyntheticJourneyProbe[]; summary: JourneyProbeSummary[]; passed: number; total: number }> {
    if (apiClient.isDemoMode()) {
      const nowIso = new Date().toISOString();
      const fresh: SyntheticJourneyProbe[] = [
        { id: "prb_sweep_" + demoProbeSeq++, journey_name: "control_plane_health", plane: "control_plane", region: "eu-west", status: "pass", latency_ms: 3, http_status: 200, probed_at: nowIso },
        { id: "prb_sweep_" + demoProbeSeq++, journey_name: "auth_session", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 6, http_status: 200, probed_at: nowIso },
        { id: "prb_sweep_" + demoProbeSeq++, journey_name: "authenticated_db_rw", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 9, http_status: 200, probed_at: nowIso },
        { id: "prb_sweep_" + demoProbeSeq++, journey_name: "private_storage_signed", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 5, http_status: 200, probed_at: nowIso },
        { id: "prb_sweep_" + demoProbeSeq++, journey_name: "realtime_sse", plane: "data_plane", region: "eu-west", status: "pass", latency_ms: 2, http_status: 200, probed_at: nowIso },
      ];
      demoProbes = [...fresh, ...demoProbes].slice(0, 50);
      return { probes: fresh, summary: summarizeDemoProbes(demoProbes), passed: 5, total: 5 };
    }
    return liveReq<{ probes: SyntheticJourneyProbe[]; summary: JourneyProbeSummary[]; passed: number; total: number }>("/api/v1/platform/probes/run", {
      method: "POST",
    });
  },

  async createIncident(payload: {
    title: string;
    severity: PlatformIncident["severity"];
    status?: PlatformIncident["status"];
    affected_components: string[];
    summary: string;
  }): Promise<PlatformIncident> {
    if (apiClient.isDemoMode()) {
      const inc: PlatformIncident = {
        id: "inc_demo_" + demoIncSeq++,
        title: payload.title,
        severity: payload.severity,
        status: payload.status || "investigating",
        affected_components: payload.affected_components,
        summary: payload.summary,
        started_at: new Date().toISOString(),
        created_by: "demo@popdeploy.dev",
      };
      demoIncidents.unshift(inc);
      return inc;
    }
    const res = await liveReq<{ incident: PlatformIncident }>("/api/v1/platform/incidents", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    return res.incident;
  },

  async resolveIncident(incidentId: string, summary?: string): Promise<PlatformIncident> {
    if (apiClient.isDemoMode()) {
      demoIncidents = demoIncidents.map((i) =>
        i.id === incidentId
          ? { ...i, status: "resolved", summary: summary || i.summary, resolved_at: new Date().toISOString() }
          : i
      );
      return demoIncidents.find((i) => i.id === incidentId)!;
    }
    const res = await liveReq<{ incident: PlatformIncident }>("/api/v1/platform/incidents/" + incidentId, {
      method: "PATCH",
      body: JSON.stringify({ status: "resolved", summary: summary || "Resolved by operator", postmortem_url: "/guide#runbooks" }),
    });
    return res.incident;
  },
};
