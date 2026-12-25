import { apiClient } from "./api";

export const API_BASE = (process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080").replace(/\/+$/, "");

async function liveRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: "Bearer " + token } : {}),
  };
  const res = await fetch(API_BASE + path, {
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

export type SourceMode =
  | "popdeploy_hosting_existing_supabase"
  | "supabase_plus_vercel"
  | "supabase"
  | "vercel";

export interface MigrationSafetyRun {
  id: string;
  org_id: string;
  project_id: string;
  source_mode: SourceMode;
  stage: "discover" | "plan" | "rehearse" | "cutover_approved" | "cutover_live" | "rolled_back" | "exported";
  source_summary: Record<string, unknown>;
  plan: Record<string, unknown>;
  rehearsal_report: Record<string, unknown>;
  parity_passed: boolean;
  cutover_approved_by: string;
  cutover_approved_at?: string;
  cutover_at?: string;
  rollback_reason: string;
  export_manifest: Record<string, unknown>;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface PortableExportBundle {
  run_id: string;
  project_id: string;
  source_mode: string;
  schema_sql: string;
  rls_policies_sql: string;
  env_keys_template: string;
  release_manifest_json: string;
  checksum_sha256: string;
  lock_in_free: boolean;
}

export interface ProjectBudget {
  id: string;
  org_id: string;
  project_id: string;
  monthly_limit_cents: number;
  current_spend_cents: number;
  alert_thresholds: number[];
  enforcement_mode: "warn_only" | "throttle_non_critical" | "block_paid_overages";
  hard_cap_triggered: boolean;
  last_alert_threshold: number;
  updated_by: string;
  created_at: string;
  updated_at: string;
}

export interface ProjectBudgetEvent {
  id: string;
  org_id: string;
  project_id: string;
  event_type: "threshold_alert" | "hard_cap_triggered" | "hard_cap_cleared" | "spend_recorded";
  threshold_pct: number;
  spend_cents: number;
  limit_cents: number;
  message: string;
  created_at: string;
}

export interface BudgetSummary {
  configured: boolean;
  budget: ProjectBudget;
  utilization_pct: number;
  status: string;
  events: ProjectBudgetEvent[];
}

export interface CompatibilityItem {
  id: string;
  name: string;
  status: "GA" | "Beta" | "Experimental" | "Planned";
  vercel_supabase_equivalent: string;
  tested_limit: string;
  honest_notes: string;
}

export interface CompatibilityCategory {
  category: string;
  items: CompatibilityItem[];
}

export interface CompatibilityMatrix {
  version: string;
  updated_at: string;
  policy: string;
  categories: CompatibilityCategory[];
}

const demoRuns = new Map<string, MigrationSafetyRun[]>();
const demoBudgets = new Map<string, BudgetSummary>();

function getDemoRuns(projectId: string): MigrationSafetyRun[] {
  if (!demoRuns.has(projectId)) demoRuns.set(projectId, []);
  return demoRuns.get(projectId)!;
}

function getDemoBudget(projectId: string): BudgetSummary {
  if (!demoBudgets.has(projectId)) {
    const now = new Date().toISOString();
    demoBudgets.set(projectId, {
      configured: false,
      utilization_pct: 0,
      status: "unconfigured",
      budget: {
        id: "bdg_demo",
        org_id: "org_demo",
        project_id: projectId,
        monthly_limit_cents: 0,
        current_spend_cents: 0,
        alert_thresholds: [50, 80, 100],
        enforcement_mode: "warn_only",
        hard_cap_triggered: false,
        last_alert_threshold: 0,
        updated_by: "demo@popdeploy.io",
        created_at: now,
        updated_at: now,
      },
      events: [],
    });
  }
  return demoBudgets.get(projectId)!;
}

export const FALLBACK_COMPATIBILITY: CompatibilityMatrix = {
  version: "1.0.0",
  updated_at: "2026-12-25",
  policy:
    "PopDeploy only marks a capability GA when backed by automated integration tests and verified runtime behavior. Beta and Planned items state their exact boundaries transparently.",
  categories: [
    {
      category: "Hosting & Edge",
      items: [
        {
          id: "static-ssr-edge",
          name: "Static & Next.js / Vite Edge Deployments",
          status: "GA",
          vercel_supabase_equivalent: "Vercel Deployments & Edge Network",
          tested_limit: "Immutable release manifests, 100% promote & instant rollback verified",
          honest_notes: "Static/Vite/Next.js artifacts and Cloudflare Worker routing are production-tested. Multi-region ISR edge caches remain Beta.",
        },
      ],
    },
    {
      category: "Postgres & BaaS",
      items: [
        {
          id: "postgres-rls-autorest",
          name: "PostgreSQL 17 BaaS Auto-REST & Transaction-Scoped RLS",
          status: "GA",
          vercel_supabase_equivalent: "Supabase PostgREST + Postgres RLS",
          tested_limit: "Verified by 2x2 cross-org & cross-project isolation matrix on Postgres 17.12",
          honest_notes: "Uses SET LOCAL transaction-scoped claims so pooled connections never leak tenant identity. Embedded PostgREST joins are Beta.",
        },
      ],
    },
    {
      category: "Auth & Security",
      items: [
        {
          id: "end-user-auth-revocation",
          name: "End-User JWT Auth, MFA/SSO & Immediate Token Revocation",
          status: "GA",
          vercel_supabase_equivalent: "Supabase Auth (GoTrue)",
          tested_limit: "Per-project jti revocation list + org RBAC verified in integration tests",
          honest_notes: "Email/password, OAuth, MFA, and instant revocation are GA. SAML 2.0 enterprise federation is Beta.",
        },
      ],
    },
    {
      category: "Storage & Media",
      items: [
        {
          id: "r2-signed-mediaopt",
          name: "R2 Object Storage, Signed URLs & Edge Image Optimization",
          status: "GA",
          vercel_supabase_equivalent: "Supabase Storage + Vercel Image Optimization",
          tested_limit: "Single-use signed R2 tokens and transform cache HIT/MISS verified",
          honest_notes: "$0 egress on Cloudflare R2; live R2 bucket provisioning requires configured R2 credentials.",
        },
      ],
    },
    {
      category: "Observability & Ops",
      items: [
        {
          id: "budget-guardrails",
          name: "Per-Project Budget Alerts & Hard Spend Caps",
          status: "GA",
          vercel_supabase_equivalent: "Vercel Spend Management",
          tested_limit: "50%/80%/100% non-duplicating threshold alerts + 402 hard cap enforcement",
          honest_notes: "Budget enforcement is GA. Live Stripe/Selcom billing keys remain paused pending business certs.",
        },
        {
          id: "sdk-cli-openapi",
          name: "Live OpenAPI 3.1 Spec, TypeScript SDK & CLI",
          status: "Beta",
          vercel_supabase_equivalent: "Vercel CLI + Supabase JS SDK",
          tested_limit: "Live ETag-cached /api/v1/openapi.json spec is GA; monorepo SDK & CLI tested locally",
          honest_notes: "Public npm publish of @popdeploy/sdk and @popdeploy/cli is pending final registry release.",
        },
      ],
    },
    {
      category: "Migration & Portability",
      items: [
        {
          id: "migration-safety-system",
          name: "6-Step Migration Safety System & Keep-Existing-Supabase Wedge",
          status: "GA",
          vercel_supabase_equivalent: "Zero-downtime Vercel/Supabase Migration & Exit",
          tested_limit: "Discover -> Plan -> SHA-256 Parity Rehearsal -> Cutover Gate -> Rollback -> Portable Exit Bundle",
          honest_notes: "Parity mismatch strictly blocks cutover (409 parity_not_passed). Portable Exit Bundle guarantees zero lock-in.",
        },
        {
          id: "cdc-live-replication",
          name: "Logical Replication / Live CDC Streaming",
          status: "Planned",
          vercel_supabase_equivalent: "Sub-second continuous DB replication",
          tested_limit: "Roadmap item for zero-second multi-GB database cutovers",
          honest_notes: "Currently supported via snapshot + read-only drain or the Keep-Existing-Supabase hosting wedge.",
        },
      ],
    },
  ],
};

export const upgrade30Api = {
  openApiSpecUrl(): string {
    return API_BASE + "/api/v1/openapi.json";
  },

  async getCompatibilityMatrix(): Promise<CompatibilityMatrix> {
    try {
      const res = await fetch(API_BASE + "/api/v1/platform/compatibility");
      if (!res.ok) return FALLBACK_COMPATIBILITY;
      return (await res.json()) as CompatibilityMatrix;
    } catch {
      return FALLBACK_COMPATIBILITY;
    }
  },

  async listMigrationRuns(projectId: string, demoMode: boolean): Promise<MigrationSafetyRun[]> {
    if (demoMode) return [...getDemoRuns(projectId)];
    const res = await liveRequest<{ runs: MigrationSafetyRun[] }>("/api/v1/projects/" + projectId + "/migrations");
    return res.runs || [];
  },

  async startMigrationRun(
    projectId: string,
    body: {
      source_mode: SourceMode;
      existing_supabase_url?: string;
      source_tables?: { name: string; row_count: number; has_rls: boolean }[];
      source_env_keys?: string[];
    },
    demoMode: boolean
  ): Promise<MigrationSafetyRun> {
    if (demoMode) {
      const now = new Date().toISOString();
      const tables = body.source_tables || [
        { name: "users", row_count: 180, has_rls: true },
        { name: "projects", row_count: 42, has_rls: true },
      ];
      const run: MigrationSafetyRun = {
        id: "mrun_demo_" + Math.floor(1000 + Math.random() * 8999),
        org_id: "org_demo",
        project_id: projectId,
        source_mode: body.source_mode,
        stage: "discover",
        source_summary: {
          source_mode: body.source_mode,
          existing_supabase_url: body.existing_supabase_url || "",
          table_count: tables.length,
          total_rows: tables.reduce((a, b) => a + b.row_count, 0),
          tables,
          env_keys: body.source_env_keys || ["NEXT_PUBLIC_SUPABASE_URL", "NEXT_PUBLIC_SUPABASE_ANON_KEY"],
          inventory_sha256: "demo-sha256-" + Date.now().toString(16),
        },
        plan: {},
        rehearsal_report: {},
        parity_passed: false,
        cutover_approved_by: "",
        rollback_reason: "",
        export_manifest: {},
        created_by: "demo@popdeploy.io",
        created_at: now,
        updated_at: now,
      };
      getDemoRuns(projectId).unshift(run);
      return run;
    }
    return liveRequest<MigrationSafetyRun>("/api/v1/projects/" + projectId + "/migrations", {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async planRun(projectId: string, runId: string, demoMode: boolean): Promise<MigrationSafetyRun> {
    if (demoMode) {
      const run = getDemoRuns(projectId).find((r) => r.id === runId);
      if (!run) throw new Error("Run not found");
      run.stage = "plan";
      run.plan = {
        source_mode: run.source_mode,
        estimated_cutover_window: run.source_mode === "popdeploy_hosting_existing_supabase" ? "< 15 seconds (zero database downtime)" : "< 30 seconds",
        wedge_recommended: run.source_mode === "popdeploy_hosting_existing_supabase",
        compatible_items: [
          "Static & SSR frontend hosting on Cloudflare Edge",
          "Encrypted project secrets & env vars",
          run.source_mode === "popdeploy_hosting_existing_supabase"
            ? "Keep Existing Supabase Auth, Postgres & Realtime untouched"
            : "PostgreSQL 17 schemas & transaction-scoped RLS policies",
        ],
        zero_downtime_sequence: [
          "1. Import frontend env vars & build immutable release artifact",
          "2. Run deterministic row-count + SHA-256 checksum parity rehearsal",
          "3. Operator approves cutover gate with instant rollback standby",
        ],
      };
      run.updated_at = new Date().toISOString();
      return { ...run };
    }
    return liveRequest<MigrationSafetyRun>("/api/v1/projects/" + projectId + "/migrations/" + runId + "/plan", {
      method: "POST",
    });
  },

  async rehearseRun(projectId: string, runId: string, simulateMismatch: boolean, demoMode: boolean): Promise<MigrationSafetyRun> {
    if (demoMode) {
      const run = getDemoRuns(projectId).find((r) => r.id === runId);
      if (!run) throw new Error("Run not found");
      run.stage = "rehearse";
      run.parity_passed = !simulateMismatch;
      run.rehearsal_report = {
        parity_passed: !simulateMismatch,
        tables_checked: 2,
        tables_matched: simulateMismatch ? 0 : 2,
        rehearsed_at: new Date().toISOString(),
      };
      run.updated_at = new Date().toISOString();
      return { ...run };
    }
    return liveRequest<MigrationSafetyRun>("/api/v1/projects/" + projectId + "/migrations/" + runId + "/rehearse", {
      method: "POST",
      body: JSON.stringify({ simulate_mismatch: simulateMismatch }),
    });
  },

  async approveCutover(projectId: string, runId: string, demoMode: boolean): Promise<MigrationSafetyRun> {
    if (demoMode) {
      const run = getDemoRuns(projectId).find((r) => r.id === runId);
      if (!run) throw new Error("Run not found");
      if (!run.parity_passed) throw new Error("migration rehearsal parity check has not passed");
      run.stage = "cutover_approved";
      run.cutover_approved_by = "demo@popdeploy.io";
      run.cutover_approved_at = new Date().toISOString();
      run.updated_at = run.cutover_approved_at;
      return { ...run };
    }
    return liveRequest<MigrationSafetyRun>("/api/v1/projects/" + projectId + "/migrations/" + runId + "/approve-cutover", {
      method: "POST",
    });
  },

  async cutover(projectId: string, runId: string, demoMode: boolean): Promise<MigrationSafetyRun> {
    if (demoMode) {
      const run = getDemoRuns(projectId).find((r) => r.id === runId);
      if (!run) throw new Error("Run not found");
      if (run.stage !== "cutover_approved") throw new Error("cutover has not been approved");
      run.stage = "cutover_live";
      run.cutover_at = new Date().toISOString();
      run.updated_at = run.cutover_at;
      return { ...run };
    }
    return liveRequest<MigrationSafetyRun>("/api/v1/projects/" + projectId + "/migrations/" + runId + "/cutover", {
      method: "POST",
    });
  },

  async rollback(projectId: string, runId: string, reason: string, demoMode: boolean): Promise<MigrationSafetyRun> {
    if (demoMode) {
      const run = getDemoRuns(projectId).find((r) => r.id === runId);
      if (!run) throw new Error("Run not found");
      run.stage = "rolled_back";
      run.rollback_reason = reason || "Operator instant rollback";
      run.updated_at = new Date().toISOString();
      return { ...run };
    }
    return liveRequest<MigrationSafetyRun>("/api/v1/projects/" + projectId + "/migrations/" + runId + "/rollback", {
      method: "POST",
      body: JSON.stringify({ reason }),
    });
  },

  async exportBundle(projectId: string, runId: string, demoMode: boolean): Promise<PortableExportBundle> {
    if (demoMode) {
      return {
        run_id: runId,
        project_id: projectId,
        source_mode: "popdeploy_hosting_existing_supabase",
        schema_sql: "-- PopDeploy Portable Exit Bundle (Standard PostgreSQL 17, Zero Lock-In)\nCREATE TABLE IF NOT EXISTS users (id TEXT PRIMARY KEY);\n",
        rls_policies_sql: "ALTER TABLE users ENABLE ROW LEVEL SECURITY;\n",
        env_keys_template: "NEXT_PUBLIC_SUPABASE_URL=\nNEXT_PUBLIC_SUPABASE_ANON_KEY=\n",
        release_manifest_json: JSON.stringify({ format: "popdeploy.portable-exit.v1", run_id: runId, lock_in_free: true }, null, 2),
        checksum_sha256: "demo-export-sha256-" + runId,
        lock_in_free: true,
      };
    }
    return liveRequest<PortableExportBundle>("/api/v1/projects/" + projectId + "/migrations/" + runId + "/export");
  },

  async getBudget(projectId: string, demoMode: boolean): Promise<BudgetSummary> {
    if (demoMode) return { ...getDemoBudget(projectId) };
    return liveRequest<BudgetSummary>("/api/v1/projects/" + projectId + "/budget");
  },

  async upsertBudget(
    projectId: string,
    body: { monthly_limit_cents: number; alert_thresholds: number[]; enforcement_mode: ProjectBudget["enforcement_mode"] },
    demoMode: boolean
  ): Promise<BudgetSummary> {
    if (demoMode) {
      const s = getDemoBudget(projectId);
      s.configured = true;
      s.budget.monthly_limit_cents = body.monthly_limit_cents;
      s.budget.alert_thresholds = body.alert_thresholds;
      s.budget.enforcement_mode = body.enforcement_mode;
      s.utilization_pct = body.monthly_limit_cents > 0 ? Math.round((s.budget.current_spend_cents / body.monthly_limit_cents) * 10000) / 100 : 0;
      s.budget.hard_cap_triggered = body.monthly_limit_cents > 0 && s.budget.current_spend_cents >= body.monthly_limit_cents && body.enforcement_mode !== "warn_only";
      s.status = s.budget.hard_cap_triggered ? "hard_cap_triggered" : "healthy";
      return { ...s, budget: { ...s.budget }, events: [...s.events] };
    }
    return liveRequest<BudgetSummary>("/api/v1/projects/" + projectId + "/budget", {
      method: "PUT",
      body: JSON.stringify(body),
    });
  },

  async recordSpend(
    projectId: string,
    body: { delta_cents: number; source: string; note?: string },
    demoMode: boolean
  ): Promise<BudgetSummary> {
    if (demoMode) {
      const s = getDemoBudget(projectId);
      const now = new Date().toISOString();
      s.budget.current_spend_cents += body.delta_cents;
      const pct = s.budget.monthly_limit_cents > 0 ? Math.round((s.budget.current_spend_cents / s.budget.monthly_limit_cents) * 10000) / 100 : 0;
      s.utilization_pct = pct;
      for (const th of s.budget.alert_thresholds) {
        if (pct >= th && th > s.budget.last_alert_threshold) {
          s.budget.last_alert_threshold = th;
          s.events.unshift({
            id: "bev_" + Date.now() + "_" + th,
            org_id: "org_demo",
            project_id: projectId,
            event_type: "threshold_alert",
            threshold_pct: th,
            spend_cents: s.budget.current_spend_cents,
            limit_cents: s.budget.monthly_limit_cents,
            message: "Budget alert: spend reached " + pct + "% (threshold " + th + "%)",
            created_at: now,
          });
        }
      }
      if (s.budget.monthly_limit_cents > 0 && s.budget.current_spend_cents >= s.budget.monthly_limit_cents && s.budget.enforcement_mode !== "warn_only") {
        s.budget.hard_cap_triggered = true;
        s.status = "hard_cap_triggered";
        s.events.unshift({
          id: "bev_cap_" + Date.now(),
          org_id: "org_demo",
          project_id: projectId,
          event_type: "hard_cap_triggered",
          threshold_pct: 100,
          spend_cents: s.budget.current_spend_cents,
          limit_cents: s.budget.monthly_limit_cents,
          message: "Hard spend cap triggered (" + s.budget.enforcement_mode + ")",
          created_at: now,
        });
      }
      return { ...s, budget: { ...s.budget }, events: [...s.events] };
    }
    return liveRequest<BudgetSummary>("/api/v1/projects/" + projectId + "/budget/record-spend", {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async resetBudget(projectId: string, demoMode: boolean): Promise<BudgetSummary> {
    if (demoMode) {
      const s = getDemoBudget(projectId);
      s.budget.current_spend_cents = 0;
      s.budget.hard_cap_triggered = false;
      s.budget.last_alert_threshold = 0;
      s.utilization_pct = 0;
      s.status = "healthy";
      s.events.unshift({
        id: "bev_clr_" + Date.now(),
        org_id: "org_demo",
        project_id: projectId,
        event_type: "hard_cap_cleared",
        threshold_pct: 0,
        spend_cents: 0,
        limit_cents: s.budget.monthly_limit_cents,
        message: "Monthly spend reset and hard cap cleared",
        created_at: new Date().toISOString(),
      });
      return { ...s, budget: { ...s.budget }, events: [...s.events] };
    }
    return liveRequest<BudgetSummary>("/api/v1/projects/" + projectId + "/budget/reset", {
      method: "POST",
    });
  },
};
