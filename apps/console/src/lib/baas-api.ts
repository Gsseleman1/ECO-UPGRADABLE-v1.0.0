import type {
  BaaSRestResponse,
  ProjectAPIKey,
  ProjectAPIKeyRole,
  ProjectEndUser,
  ProjectRLSPolicy,
  ProjectRealtimeEvent,
  RLSPolicyCommand,
} from "@eco/shared-types";
import { apiClient } from "./api";

export const BAAS_API_BASE = (
  process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080"
).replace(/\/+$/, "");

// Realistic Demo Mode state for offline / E2E Demo runs
let demoSeq = 100;
const demoKeys: Record<string, ProjectAPIKey[]> = {};
const demoRawKeys: Record<string, string> = {};
const demoUsers: Record<string, ProjectEndUser[]> = {};
const demoPolicies: Record<string, ProjectRLSPolicy[]> = {};
const demoEvents: Record<string, ProjectRealtimeEvent[]> = {};
const demoTables: Record<string, Record<string, Record<string, unknown>[]>> = {};

function ensureDemoProject(projectId: string) {
  if (!demoKeys[projectId]) {
    const now = new Date().toISOString();
    demoKeys[projectId] = [
      {
        id: "pak_demo_anon",
        project_id: projectId,
        name: "Public Web Key (anon)",
        role: "anon",
        key_prefix: "pk_live_demo7a2c",
        created_by: "usr_demo",
        created_at: now,
      },
      {
        id: "pak_demo_svc",
        project_id: projectId,
        name: "Backend Admin Key (service_role)",
        role: "service_role",
        key_prefix: "sk_live_demo9f4e",
        created_by: "usr_demo",
        created_at: now,
      },
    ];
    demoRawKeys[projectId] = "pk_live_demo7a2c99441122aabb";
  }
  if (!demoUsers[projectId]) {
    const now = new Date().toISOString();
    demoUsers[projectId] = [
      {
        id: "eu_demo_01",
        project_id: projectId,
        email: "amina@darshop.tz",
        name: "Amina Hassan",
        role: "authenticated",
        email_confirmed: true,
        banned: false,
        last_sign_in_at: now,
        created_at: now,
      },
      {
        id: "eu_demo_02",
        project_id: projectId,
        email: "kelvin@kilipay.co.tz",
        name: "Kelvin Mwangi",
        role: "authenticated",
        email_confirmed: true,
        banned: false,
        last_sign_in_at: now,
        created_at: now,
      },
    ];
  }
  if (!demoPolicies[projectId]) {
    const now = new Date().toISOString();
    demoPolicies[projectId] = [
      {
        id: "rls_demo_01",
        project_id: projectId,
        schema_name: "public",
        table_name: "orders",
        policy_name: "owners_select_orders",
        command: "SELECT",
        using_expr: "auth.uid() = user_id",
        check_expr: "",
        roles: ["authenticated"],
        enabled: true,
        applied_sql:
          'ALTER TABLE "public"."orders" ENABLE ROW LEVEL SECURITY;\nCREATE POLICY "owners_select_orders" ON "public"."orders" FOR SELECT TO authenticated USING (auth.uid() = user_id);',
        created_at: now,
      },
    ];
  }
  if (!demoTables[projectId]) {
    demoTables[projectId] = {
      orders: [
        { id: 1, item: "Pro Edge Plan", total: 29000, status: "paid", user_id: "eu_demo_01", created_at: new Date().toISOString() },
        { id: 2, item: "R2 Storage Pack", total: 12500, status: "pending", user_id: "eu_demo_02", created_at: new Date().toISOString() },
      ],
    };
  }
  if (!demoEvents[projectId]) {
    demoEvents[projectId] = [
      {
        id: 1,
        project_id: projectId,
        schema_name: "public",
        table_name: "orders",
        event_type: "INSERT",
        record: { id: 1, item: "Pro Edge Plan", total: 29000, status: "paid" },
        old_record: {},
        created_at: new Date().toISOString(),
      },
    ];
  }
}

async function mgmtFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const tok = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(tok ? { Authorization: `Bearer ${tok}` } : {}),
  };
  const res = await fetch(`${BAAS_API_BASE}${path}`, { ...init, headers });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = (json as { error?: { message?: string } })?.error?.message || res.statusText;
    throw new Error(msg);
  }
  return json as T;
}

export const baasApi = {
  getBaaSBaseUrl(projectId: string): string {
    return `${BAAS_API_BASE}/api/v1/baas/${projectId}`;
  },

  getDemoRawKey(projectId: string): string {
    ensureDemoProject(projectId);
    return demoRawKeys[projectId];
  },

  async listKeys(orgId: string, projectId: string): Promise<ProjectAPIKey[]> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      return [...demoKeys[projectId]];
    }
    const res = await mgmtFetch<{ keys: ProjectAPIKey[] }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/keys`
    );
    return res.keys || [];
  },

  async createKey(
    orgId: string,
    projectId: string,
    name: string,
    role: ProjectAPIKeyRole
  ): Promise<{ key: ProjectAPIKey; raw_key: string }> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      const id = `pak_demo_${++demoSeq}`;
      const prefix = role === "service_role" ? `sk_live_${demoSeq}a8f` : `pk_live_${demoSeq}c3e`;
      const raw = `${prefix}9988776655443322`;
      const key: ProjectAPIKey = {
        id,
        project_id: projectId,
        name,
        role,
        key_prefix: prefix,
        created_by: "usr_demo",
        created_at: new Date().toISOString(),
      };
      demoKeys[projectId].unshift(key);
      if (role === "anon") demoRawKeys[projectId] = raw;
      return { key, raw_key: raw };
    }
    return mgmtFetch<{ key: ProjectAPIKey; raw_key: string }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/keys`,
      { method: "POST", body: JSON.stringify({ name, role }) }
    );
  },

  async rotateKey(
    orgId: string,
    projectId: string,
    keyId: string,
    gracePeriodSeconds = 86400
  ): Promise<{ key: ProjectAPIKey; raw_key: string; old_key_expires_at: string; grace_period_seconds: number }> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      const old = demoKeys[projectId].find((k) => k.id === keyId);
      const role: ProjectAPIKeyRole = old?.role || "anon";
      const id = `pak_demo_${++demoSeq}`;
      const prefix = role === "service_role" ? `sk_live_${demoSeq}r9e` : `pk_live_${demoSeq}r4a`;
      const raw = `${prefix}1122334455667788`;
      const now = new Date();
      const expiresAt = new Date(now.getTime() + gracePeriodSeconds * 1000).toISOString();
      const key: ProjectAPIKey = {
        id,
        project_id: projectId,
        name: `${(old?.name || "API Key").replace(/ \(rotated\)$/, "")} (rotated)`,
        role,
        key_prefix: prefix,
        rotated_from_key_id: keyId,
        created_by: "usr_demo",
        created_at: now.toISOString(),
      };
      demoKeys[projectId] = demoKeys[projectId].map((k) =>
        k.id === keyId
          ? gracePeriodSeconds === 0
            ? { ...k, revoked_at: now.toISOString() }
            : { ...k, expires_at: expiresAt }
          : k
      );
      demoKeys[projectId].unshift(key);
      if (role === "anon") demoRawKeys[projectId] = raw;
      return { key, raw_key: raw, old_key_expires_at: expiresAt, grace_period_seconds: gracePeriodSeconds };
    }
    return mgmtFetch<{ key: ProjectAPIKey; raw_key: string; old_key_expires_at: string; grace_period_seconds: number }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/keys/${keyId}/rotate`,
      { method: "POST", body: JSON.stringify({ grace_period_seconds: gracePeriodSeconds }) }
    );
  },

  async revokeKey(orgId: string, projectId: string, keyId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      demoKeys[projectId] = demoKeys[projectId].map((k) =>
        k.id === keyId ? { ...k, revoked_at: new Date().toISOString() } : k
      );
      return;
    }
    await mgmtFetch(`/api/v1/orgs/${orgId}/projects/${projectId}/baas/keys/${keyId}`, {
      method: "DELETE",
    });
  },

  async listEndUsers(orgId: string, projectId: string): Promise<ProjectEndUser[]> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      return [...demoUsers[projectId]];
    }
    const res = await mgmtFetch<{ users: ProjectEndUser[] }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/users`
    );
    return res.users || [];
  },

  async testEndUserSignUp(
    projectId: string,
    apiKey: string,
    email: string,
    password: string,
    name: string
  ): Promise<{ access_token: string; user: ProjectEndUser }> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      const u: ProjectEndUser = {
        id: `eu_demo_${++demoSeq}`,
        project_id: projectId,
        email,
        name,
        role: "authenticated",
        email_confirmed: true,
        banned: false,
        last_sign_in_at: new Date().toISOString(),
        created_at: new Date().toISOString(),
      };
      demoUsers[projectId].unshift(u);
      return { access_token: `demo_eu_jwt_${demoSeq}`, user: u };
    }
    const res = await fetch(`${BAAS_API_BASE}/api/v1/baas/${projectId}/auth/signup`, {
      method: "POST",
      headers: { "Content-Type": "application/json", apikey: apiKey },
      body: JSON.stringify({ email, password, name }),
    });
    const json = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error((json as { error?: { message?: string } })?.error?.message || res.statusText);
    }
    return json as { access_token: string; user: ProjectEndUser };
  },

  async toggleBanEndUser(
    orgId: string,
    projectId: string,
    userId: string,
    banned: boolean
  ): Promise<ProjectEndUser> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      let updated!: ProjectEndUser;
      demoUsers[projectId] = demoUsers[projectId].map((u) => {
        if (u.id === userId) {
          updated = { ...u, banned };
          return updated;
        }
        return u;
      });
      return updated;
    }
    const res = await mgmtFetch<{ user: ProjectEndUser }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/users/${userId}/ban`,
      { method: "PATCH", body: JSON.stringify({ banned }) }
    );
    return res.user;
  },

  async deleteEndUser(orgId: string, projectId: string, userId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      demoUsers[projectId] = demoUsers[projectId].filter((u) => u.id !== userId);
      return;
    }
    await mgmtFetch(`/api/v1/orgs/${orgId}/projects/${projectId}/baas/users/${userId}`, {
      method: "DELETE",
    });
  },

  async listRLSPolicies(orgId: string, projectId: string): Promise<ProjectRLSPolicy[]> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      return [...demoPolicies[projectId]];
    }
    const res = await mgmtFetch<{ policies: ProjectRLSPolicy[] }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/rls`
    );
    return res.policies || [];
  },

  async createRLSPolicy(
    orgId: string,
    projectId: string,
    input: {
      table_name: string;
      policy_name: string;
      command: RLSPolicyCommand;
      using_expr: string;
      check_expr?: string;
      roles: string[];
      apply_now?: boolean;
    }
  ): Promise<{ policy: ProjectRLSPolicy; applied_live: boolean; apply_note?: string }> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      const sql = `ALTER TABLE "public"."${input.table_name}" ENABLE ROW LEVEL SECURITY;\nCREATE POLICY "${input.policy_name}" ON "public"."${input.table_name}" FOR ${input.command} TO ${input.roles.join(", ")} USING (${input.using_expr || "true"});`;
      const policy: ProjectRLSPolicy = {
        id: `rls_demo_${++demoSeq}`,
        project_id: projectId,
        schema_name: "public",
        table_name: input.table_name,
        policy_name: input.policy_name,
        command: input.command,
        using_expr: input.using_expr,
        check_expr: input.check_expr || "",
        roles: input.roles,
        enabled: true,
        applied_sql: sql,
        created_at: new Date().toISOString(),
      };
      demoPolicies[projectId].unshift(policy);
      return { policy, applied_live: false, apply_note: "Saved in Demo Mode" };
    }
    return mgmtFetch(`/api/v1/orgs/${orgId}/projects/${projectId}/baas/rls`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },

  async deleteRLSPolicy(orgId: string, projectId: string, policyId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      demoPolicies[projectId] = demoPolicies[projectId].filter((p) => p.id !== policyId);
      return;
    }
    await mgmtFetch(`/api/v1/orgs/${orgId}/projects/${projectId}/baas/rls/${policyId}`, {
      method: "DELETE",
    });
  },

  async listRealtimeEvents(
    orgId: string,
    projectId: string,
    table?: string
  ): Promise<ProjectRealtimeEvent[]> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      const list = demoEvents[projectId];
      return table ? list.filter((e) => e.table_name === table) : [...list];
    }
    const qs = table ? `?table=${encodeURIComponent(table)}` : "";
    const res = await mgmtFetch<{ events: ProjectRealtimeEvent[] }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/baas/realtime/events${qs}`
    );
    return res.events || [];
  },

  async runRestPlayground(
    projectId: string,
    apiKey: string,
    method: "GET" | "POST" | "DELETE",
    table: string,
    query: string,
    body?: Record<string, unknown>,
    endUserToken?: string
  ): Promise<BaaSRestResponse> {
    if (apiClient.isDemoMode()) {
      ensureDemoProject(projectId);
      if (!demoTables[projectId][table]) demoTables[projectId][table] = [];
      const rows = demoTables[projectId][table];
      if (method === "GET") {
        return { table, mode: "demo", count: rows.length, data: [...rows] };
      }
      if (method === "POST") {
        const row = { id: ++demoSeq, ...(body || {}), created_at: new Date().toISOString() };
        rows.unshift(row);
        demoEvents[projectId].unshift({
          id: ++demoSeq,
          project_id: projectId,
          schema_name: "public",
          table_name: table,
          event_type: "INSERT",
          record: row,
          old_record: {},
          created_at: new Date().toISOString(),
        });
        return { table, mode: "demo", count: 1, data: [row] };
      }
      const removed = rows.splice(0, 1);
      if (removed.length > 0) {
        demoEvents[projectId].unshift({
          id: ++demoSeq,
          project_id: projectId,
          schema_name: "public",
          table_name: table,
          event_type: "DELETE",
          record: {},
          old_record: removed[0],
          created_at: new Date().toISOString(),
        });
      }
      return { table, mode: "demo", count: removed.length, data: removed };
    }

    const qs = query.trim() ? (query.startsWith("?") ? query : `?${query}`) : "";
    const headers: Record<string, string> = {
      "Content-Type": "application/json",
      apikey: apiKey,
      ...(endUserToken ? { Authorization: `Bearer ${endUserToken}` } : {}),
    };
    const res = await fetch(
      `${BAAS_API_BASE}/api/v1/baas/${projectId}/rest/${encodeURIComponent(table)}${qs}`,
      {
        method,
        headers,
        body: method === "POST" ? JSON.stringify(body || {}) : undefined,
      }
    );
    const json = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error((json as { error?: { message?: string } })?.error?.message || res.statusText);
    }
    return json as BaaSRestResponse;
  },
};
