import { apiClient, getApiBaseUrl } from "./api";
import { fetchWithTimeout } from "./request-policy";


export interface PreviewDBBranch {
  id: string;
  project_id: string;
  database_id: string;
  pr_number: number;
  git_branch: string;
  branch_name: string;
  provider: "neon_live" | "postgres_schema" | string;
  provider_branch_id?: string;
  parent_branch: string;
  status: "provisioning" | "ready" | "merged" | "destroyed" | "failed" | string;
  preview_url: string;
  connection_uri_masked: string;
  schema_name?: string;
  auto_delete_on_close: boolean;
  last_diff_summary_json: string;
  created_at: string;
  updated_at: string;
  destroyed_at?: string | null;
}

export interface PreviewBranchEvent {
  id: string;
  branch_id: string;
  project_id: string;
  event_type: "created" | "env_injected" | "schema_diffed" | "reseeded" | "destroyed" | string;
  message: string;
  created_at: string;
}

export interface PreviewBranchColumnDiff {
  table: string;
  column: string;
  data_type: string;
  parent_type?: string;
  change_type: "added" | "modified" | string;
}

export interface PreviewBranchSchemaDiff {
  branch_id: string;
  schema_name: string;
  parent_schema: string;
  provider: string;
  added_tables: string[];
  removed_tables: string[];
  added_columns: PreviewBranchColumnDiff[];
  modified_columns: PreviewBranchColumnDiff[];
  promotion_sql: string;
  has_changes: boolean;
  summary: string;
  computed_at: string;
}

export interface CreatePreviewDBBranchInput {
  database_id?: string;
  pr_number: number;
  git_branch: string;
  parent_branch?: string;
  preview_url?: string;
  auto_delete_on_close?: boolean;
}

const demoBranchesByProject: Record<string, PreviewDBBranch[]> = {};
const demoEventsByBranch: Record<string, PreviewBranchEvent[]> = {};

function ensureDemoBranches(projectId: string): PreviewDBBranch[] {
  if (!demoBranchesByProject[projectId]) {
    const t1 = new Date(Date.now() - 18 * 60 * 1000).toISOString();
    const seedId = "prdb_demo_108";
    demoBranchesByProject[projectId] = [
      {
        id: seedId,
        project_id: projectId,
        database_id: "db_demo_main",
        pr_number: 108,
        git_branch: "feat/mobile-money-checkout",
        branch_name: "pr-108-feat-mobile-money",
        provider: "neon_live",
        provider_branch_id: "br-neon-pr108",
        parent_branch: "main",
        status: "ready",
        preview_url: "https://pr-108-storefront.workers.dev",
        connection_uri_masked:
          "postgres://neondb_owner:***@ep-pr-108.aws-us-east-1.neon.tech/neondb?sslmode=require",
        schema_name: "pr_108_a9f2c1",
        auto_delete_on_close: true,
        last_diff_summary_json: JSON.stringify({
          summary: "+1 tables, +2 columns, ~0 modified columns",
          has_changes: true,
        }),
        created_at: t1,
        updated_at: t1,
      },
    ];
    demoEventsByBranch[seedId] = [
      {
        id: "prbe_demo_2",
        branch_id: seedId,
        project_id: projectId,
        event_type: "env_injected",
        message: "Auto-injected DATABASE_URL (PR_108_DATABASE_URL) into preview environment",
        created_at: t1,
      },
      {
        id: "prbe_demo_1",
        branch_id: seedId,
        project_id: projectId,
        event_type: "created",
        message: "Provisioned isolated neon_live branch pr-108-feat-mobile-money for PR #108",
        created_at: t1,
      },
    ];
  }
  return demoBranchesByProject[projectId];
}

function authHeaders(): Record<string, string> {
  const token = apiClient.getToken();
  return token ? { Authorization: "Bearer " + token } : {};
}

export async function listPreviewDBBranches(
  projectId: string,
  demoMode: boolean
): Promise<{ branches: PreviewDBBranch[]; total: number; active_count: number }> {
  if (demoMode) {
    const branches = [...ensureDemoBranches(projectId)];
    const active = branches.filter((b) => b.status === "ready" || b.status === "provisioning").length;
    return { branches, total: branches.length, active_count: active };
  }
  const res = await fetchWithTimeout(getApiBaseUrl() + "/api/v1/projects/" + projectId + "/preview-branches", {
    headers: authHeaders(),
  });
  if (!res.ok) throw new Error("Failed to load preview DB branches (HTTP " + res.status + ")");
  return (await res.json()) as { branches: PreviewDBBranch[]; total: number; active_count: number };
}

export async function createPreviewDBBranch(
  projectId: string,
  input: CreatePreviewDBBranchInput,
  demoMode: boolean
): Promise<PreviewDBBranch> {
  if (demoMode) {
    const list = ensureDemoBranches(projectId);
    const now = new Date().toISOString();
    const id = "prdb_" + Math.random().toString(16).slice(2, 10);
    const clean = (input.git_branch || "pr-" + input.pr_number).toLowerCase().replace(/[^a-z0-9]+/g, "-").slice(0, 22);
    const schemaName = "pr_" + input.pr_number + "_" + Math.random().toString(16).slice(2, 8);
    const created: PreviewDBBranch = {
      id,
      project_id: projectId,
      database_id: input.database_id || "db_demo_main",
      pr_number: input.pr_number,
      git_branch: input.git_branch || "pr-" + input.pr_number,
      branch_name: "pr-" + input.pr_number + "-" + clean,
      provider: "postgres_schema",
      provider_branch_id: "schema:" + schemaName,
      parent_branch: input.parent_branch || "main",
      status: "ready",
      preview_url: input.preview_url || "https://pr-" + input.pr_number + "-app.workers.dev",
      connection_uri_masked:
        "postgres://popdeploy:***@db.popdeploy.internal:5432/popdeploy?options=-c%20search_path%3D" + schemaName,
      schema_name: schemaName,
      auto_delete_on_close: input.auto_delete_on_close ?? true,
      last_diff_summary_json: JSON.stringify({ summary: "In sync with parent branch", has_changes: false }),
      created_at: now,
      updated_at: now,
    };
    list.unshift(created);
    demoEventsByBranch[id] = [
      {
        id: "prbe_" + Math.random().toString(16).slice(2, 8),
        branch_id: id,
        project_id: projectId,
        event_type: "env_injected",
        message: "Auto-injected DATABASE_URL (PR_" + input.pr_number + "_DATABASE_URL) into preview environment",
        created_at: now,
      },
      {
        id: "prbe_" + Math.random().toString(16).slice(2, 8),
        branch_id: id,
        project_id: projectId,
        event_type: "created",
        message: "Provisioned isolated postgres_schema branch " + created.branch_name + " for PR #" + input.pr_number,
        created_at: now,
      },
    ];
    return created;
  }
  const res = await fetchWithTimeout(getApiBaseUrl() + "/api/v1/projects/" + projectId + "/preview-branches", {
    method: "POST",
    headers: { "Content-Type": "application/json", ...authHeaders() },
    body: JSON.stringify(input),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => null);
    throw new Error(err?.error?.message || "Failed to create preview DB branch (HTTP " + res.status + ")");
  }
  const data = (await res.json()) as { branch: PreviewDBBranch };
  return data.branch;
}

export async function fetchPreviewBranchDiff(
  projectId: string,
  branchId: string,
  demoMode: boolean
): Promise<PreviewBranchSchemaDiff> {
  if (demoMode) {
    const list = ensureDemoBranches(projectId);
    const b = list.find((x) => x.id === branchId);
    const schema = b?.schema_name || "pr_preview";
    const now = new Date().toISOString();
    const sql = [
      "-- PopDeploy Promotion SQL from " + schema + " -> public",
      "BEGIN;",
      "CREATE TABLE IF NOT EXISTS public.checkout_sessions_v2 (",
      "  id text,",
      "  amount_cents bigint,",
      "  currency text",
      ");",
      "ALTER TABLE public.orders ADD COLUMN IF NOT EXISTS mobile_money_ref text;",
      "ALTER TABLE public.orders ADD COLUMN IF NOT EXISTS settled_at timestamptz;",
      "COMMIT;",
    ].join("\n");
    const diff: PreviewBranchSchemaDiff = {
      branch_id: branchId,
      schema_name: schema,
      parent_schema: "public",
      provider: b?.provider || "postgres_schema",
      added_tables: ["checkout_sessions_v2"],
      removed_tables: [],
      added_columns: [
        { table: "orders", column: "mobile_money_ref", data_type: "text", change_type: "added" },
        { table: "orders", column: "settled_at", data_type: "timestamptz", change_type: "added" },
      ],
      modified_columns: [],
      promotion_sql: sql,
      has_changes: true,
      summary: "+1 tables, +2 columns, ~0 modified columns",
      computed_at: now,
    };
    demoEventsByBranch[branchId]?.unshift({
      id: "prbe_" + Math.random().toString(16).slice(2, 8),
      branch_id: branchId,
      project_id: projectId,
      event_type: "schema_diffed",
      message: "Computed schema diff: " + diff.summary,
      created_at: now,
    });
    return diff;
  }
  const res = await fetchWithTimeout(
    getApiBaseUrl() + "/api/v1/projects/" + projectId + "/preview-branches/" + branchId + "/diff",
    { headers: authHeaders() }
  );
  if (!res.ok) throw new Error("Failed to compute schema diff (HTTP " + res.status + ")");
  const data = (await res.json()) as { diff: PreviewBranchSchemaDiff };
  return data.diff;
}

export async function reseedPreviewDBBranch(
  projectId: string,
  branchId: string,
  demoMode: boolean
): Promise<PreviewDBBranch> {
  if (demoMode) {
    const list = ensureDemoBranches(projectId);
    const b = list.find((x) => x.id === branchId);
    if (!b) throw new Error("Preview branch not found");
    const now = new Date().toISOString();
    b.status = "ready";
    b.updated_at = now;
    b.last_diff_summary_json = JSON.stringify({ summary: "Reseeded from parent branch", has_changes: false });
    demoEventsByBranch[branchId]?.unshift({
      id: "prbe_" + Math.random().toString(16).slice(2, 8),
      branch_id: branchId,
      project_id: projectId,
      event_type: "reseeded",
      message: "Reseeded preview branch " + b.branch_name + " cleanly from " + b.parent_branch,
      created_at: now,
    });
    return { ...b };
  }
  const res = await fetchWithTimeout(
    getApiBaseUrl() + "/api/v1/projects/" + projectId + "/preview-branches/" + branchId + "/reseed",
    { method: "POST", headers: authHeaders() }
  );
  if (!res.ok) throw new Error("Failed to reseed preview DB branch (HTTP " + res.status + ")");
  const data = (await res.json()) as { branch: PreviewDBBranch };
  return data.branch;
}

export async function destroyPreviewDBBranch(
  projectId: string,
  branchId: string,
  demoMode: boolean
): Promise<PreviewDBBranch> {
  if (demoMode) {
    const list = ensureDemoBranches(projectId);
    const b = list.find((x) => x.id === branchId);
    if (!b) throw new Error("Preview branch not found");
    const now = new Date().toISOString();
    b.status = "destroyed";
    b.destroyed_at = now;
    b.updated_at = now;
    demoEventsByBranch[branchId]?.unshift({
      id: "prbe_" + Math.random().toString(16).slice(2, 8),
      branch_id: branchId,
      project_id: projectId,
      event_type: "destroyed",
      message: "Destroyed manually from PopDeploy Console",
      created_at: now,
    });
    return { ...b };
  }
  const res = await fetchWithTimeout(
    getApiBaseUrl() + "/api/v1/projects/" + projectId + "/preview-branches/" + branchId,
    { method: "DELETE", headers: authHeaders() }
  );
  if (!res.ok) throw new Error("Failed to destroy preview DB branch (HTTP " + res.status + ")");
  const data = (await res.json()) as { branch: PreviewDBBranch };
  return data.branch;
}

export async function listPreviewBranchEvents(
  projectId: string,
  branchId: string,
  demoMode: boolean
): Promise<PreviewBranchEvent[]> {
  if (demoMode) return [...(demoEventsByBranch[branchId] || [])];
  const res = await fetchWithTimeout(
    getApiBaseUrl() + "/api/v1/projects/" + projectId + "/preview-branches/" + branchId + "/events",
    { headers: authHeaders() }
  );
  if (!res.ok) throw new Error("Failed to load branch events (HTTP " + res.status + ")");
  const data = (await res.json()) as { events: PreviewBranchEvent[] };
  return data.events || [];
}
