import { apiClient } from "./api";

const API_BASE = (process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080").replace(/\/+$/, "");

async function liveReq<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: "Bearer " + token } : {}),
  };
  const res = await fetch(API_BASE + path, { ...init, headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) } });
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

export interface PlatformStatusResponse {
  status: "operational" | "degraded_performance" | "partial_outage" | "major_outage";
  checked_at: string;
  active_incidents: number;
  components: ComponentHealth[];
  slo: SLOReport;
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

function buildDemoStatus(): PlatformStatusResponse {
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
  return {
    status: overall,
    checked_at: new Date().toISOString(),
    active_incidents: active.length,
    components,
    slo: {
      generated_at: new Date().toISOString(),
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
  async getPublicStatus(): Promise<PlatformStatusResponse> {
    if (apiClient.isDemoMode()) {
      return buildDemoStatus();
    }
    return liveReq<PlatformStatusResponse>("/api/v1/platform/status", { cache: "no-store" });
  },

  async getSLOReport(): Promise<SLOReport> {
    if (apiClient.isDemoMode()) {
      return buildDemoStatus().slo;
    }
    return liveReq<SLOReport>("/api/v1/observability/slo");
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
        id: `inc_demo_${demoIncSeq++}`,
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
    const res = await liveReq<{ incident: PlatformIncident }>(`/api/v1/platform/incidents/${incidentId}`, {
      method: "PATCH",
      body: JSON.stringify({ status: "resolved", summary: summary || "Resolved by operator", postmortem_url: "/guide#runbooks" }),
    });
    return res.incident;
  },
};
