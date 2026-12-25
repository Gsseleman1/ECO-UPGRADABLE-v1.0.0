import { apiClient } from "./api";

const API_BASE = (process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080").replace(/\/+$/, "");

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

export interface ReleasePreflightCheck {
  name: string;
  status: "passed" | "warn" | "failed";
  message: string;
  blocking: boolean;
}

export interface ReleasePreflightReport {
  evaluated_at?: string;
  passed?: boolean;
  checks?: ReleasePreflightCheck[];
}

export interface ReleaseManifest {
  id: string;
  org_id: string;
  project_id: string;
  environment: string;
  version_number: number;
  artifact_digest: string;
  commit_sha: string;
  framework_adapter: string;
  runtime_compat_date: string;
  schema_version: string;
  env_config_digest: string;
  flag_snapshot_digest: string;
  preflight_status: "pending" | "passed" | "failed";
  preflight_report: ReleasePreflightReport;
  rollout_percent: number;
  status: "candidate" | "canary" | "live" | "superseded" | "rolled_back" | "aborted";
  previous_release_id: string;
  promoted_at?: string;
  rolled_back_at?: string;
  rollback_duration_ms: number;
  created_by: string;
  created_at: string;
}

const DEMO_STORE_KEY = "popdeploy_demo_release_manifests_v1";

function isDemoMode(): boolean {
  return apiClient.isDemoMode();
}

function demoSeed(projectId: string): ReleaseManifest[] {
  const now = new Date().toISOString();
  return [
    {
      id: "rel_demo_002",
      org_id: "org_demo",
      project_id: projectId,
      environment: "production",
      version_number: 2,
      artifact_digest: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      commit_sha: "9f3c2a1",
      framework_adapter: "cloudflare-workers",
      runtime_compat_date: "2026-12-01",
      schema_version: "043_release_manifests",
      env_config_digest: "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a",
      flag_snapshot_digest: "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35",
      preflight_status: "passed",
      preflight_report: {
        evaluated_at: now,
        passed: true,
        checks: [
          { name: "artifact_digest", status: "passed", blocking: true, message: "immutable SHA-256 artifact digest verified" },
          { name: "schema_safety", status: "passed", blocking: true, message: "no destructive DDL detected" },
          { name: "waf_policy", status: "passed", blocking: false, message: "edge WAF policy active in enforce mode" },
        ],
      },
      rollout_percent: 100,
      status: "live",
      previous_release_id: "rel_demo_001",
      promoted_at: now,
      rollback_duration_ms: 0,
      created_by: "gidion@popdeploy.dev",
      created_at: now,
    },
    {
      id: "rel_demo_001",
      org_id: "org_demo",
      project_id: projectId,
      environment: "production",
      version_number: 1,
      artifact_digest: "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3",
      commit_sha: "4d1e8b0",
      framework_adapter: "cloudflare-workers",
      runtime_compat_date: "2026-12-01",
      schema_version: "042_edge_waf",
      env_config_digest: "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a",
      flag_snapshot_digest: "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35",
      preflight_status: "passed",
      preflight_report: { evaluated_at: now, passed: true, checks: [] },
      rollout_percent: 0,
      status: "superseded",
      previous_release_id: "",
      promoted_at: now,
      rollback_duration_ms: 0,
      created_by: "gidion@popdeploy.dev",
      created_at: now,
    },
  ];
}

function loadDemo(projectId: string): ReleaseManifest[] {
  try {
    const raw = localStorage.getItem(DEMO_STORE_KEY + "_" + projectId);
    if (raw) return JSON.parse(raw) as ReleaseManifest[];
  } catch {}
  const seeded = demoSeed(projectId);
  try {
    localStorage.setItem(DEMO_STORE_KEY + "_" + projectId, JSON.stringify(seeded));
  } catch {}
  return seeded;
}

function saveDemo(projectId: string, items: ReleaseManifest[]) {
  try {
    localStorage.setItem(DEMO_STORE_KEY + "_" + projectId, JSON.stringify(items));
  } catch {}
}

export async function listReleaseManifests(projectId: string): Promise<ReleaseManifest[]> {
  if (isDemoMode()) return loadDemo(projectId);
  const res = await liveRequest<{ releases: ReleaseManifest[] }>(`/api/v1/projects/${projectId}/releases`);
  return res.releases ?? [];
}

export async function createReleaseManifest(
  projectId: string,
  payload: {
    environment?: string;
    artifact_digest: string;
    commit_sha?: string;
    schema_version?: string;
    framework_adapter?: string;
    runtime_compat_date?: string;
  },
): Promise<ReleaseManifest> {
  if (isDemoMode()) {
    const items = loadDemo(projectId);
    const maxV = items.reduce((m, r) => Math.max(m, r.version_number), 0);
    const now = new Date().toISOString();
    const created: ReleaseManifest = {
      id: "rel_demo_" + Date.now(),
      org_id: "org_demo",
      project_id: projectId,
      environment: payload.environment || "production",
      version_number: maxV + 1,
      artifact_digest: payload.artifact_digest.replace(/^sha256:/i, "").toLowerCase(),
      commit_sha: payload.commit_sha || "head",
      framework_adapter: payload.framework_adapter || "cloudflare-workers",
      runtime_compat_date: payload.runtime_compat_date || "2026-12-01",
      schema_version: payload.schema_version || "043",
      env_config_digest: "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a",
      flag_snapshot_digest: "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35",
      preflight_status: "pending",
      preflight_report: {},
      rollout_percent: 0,
      status: "candidate",
      previous_release_id: "",
      rollback_duration_ms: 0,
      created_by: "demo@popdeploy.dev",
      created_at: now,
    };
    saveDemo(projectId, [created, ...items]);
    return created;
  }
  const res = await liveRequest<{ release: ReleaseManifest }>(`/api/v1/projects/${projectId}/releases`, {
    method: "POST",
    body: JSON.stringify(payload),
  });
  return res.release;
}

export async function runReleasePreflight(
  projectId: string,
  releaseId: string,
  payload?: { migration_sql?: string; required_env_keys?: string[] },
): Promise<ReleaseManifest> {
  if (isDemoMode()) {
    const items = loadDemo(projectId);
    const destructive = /\b(DROP\s+TABLE|DROP\s+COLUMN|TRUNCATE\s+TABLE)\b/i.test(payload?.migration_sql || "");
    const updated = items.map((r) =>
      r.id === releaseId
        ? {
            ...r,
            preflight_status: (destructive ? "failed" : "passed") as "passed" | "failed",
            preflight_report: {
              evaluated_at: new Date().toISOString(),
              passed: !destructive,
              checks: [
                { name: "artifact_digest", status: "passed" as const, blocking: true, message: "immutable SHA-256 digest verified" },
                {
                  name: "schema_safety",
                  status: (destructive ? "failed" : "passed") as "passed" | "failed",
                  blocking: true,
                  message: destructive ? "destructive DDL detected; use expand-contract migration" : "no destructive DDL detected",
                },
              ],
            },
          }
        : r,
    );
    saveDemo(projectId, updated);
    return updated.find((r) => r.id === releaseId)!;
  }
  const res = await liveRequest<{ release: ReleaseManifest }>(
    `/api/v1/projects/${projectId}/releases/${releaseId}/preflight`,
    { method: "POST", body: JSON.stringify(payload ?? {}) },
  );
  return res.release;
}

export async function promoteReleaseManifest(
  projectId: string,
  releaseId: string,
  rolloutPercent: 5 | 25 | 100,
): Promise<ReleaseManifest> {
  if (isDemoMode()) {
    const items = loadDemo(projectId);
    const target = items.find((r) => r.id === releaseId);
    if (!target || target.preflight_status !== "passed") {
      throw new Error("release cannot be promoted until preflight_status is passed");
    }
    const prevLive = items.find((r) => r.status === "live" && r.id !== releaseId);
    const now = new Date().toISOString();
    const updated = items.map((r) => {
      if (r.id === releaseId) {
        return {
          ...r,
          status: (rolloutPercent === 100 ? "live" : "canary") as ReleaseManifest["status"],
          rollout_percent: rolloutPercent,
          previous_release_id: rolloutPercent === 100 && prevLive ? prevLive.id : r.previous_release_id,
          promoted_at: now,
        };
      }
      if (rolloutPercent === 100 && prevLive && r.id === prevLive.id) {
        return { ...r, status: "superseded" as const, rollout_percent: 0 };
      }
      return r;
    });
    saveDemo(projectId, updated);
    return updated.find((r) => r.id === releaseId)!;
  }
  const res = await liveRequest<{ release: ReleaseManifest }>(
    `/api/v1/projects/${projectId}/releases/${releaseId}/promote`,
    { method: "POST", body: JSON.stringify({ rollout_percent: rolloutPercent }) },
  );
  return res.release;
}

export async function rollbackReleaseManifest(
  projectId: string,
  releaseId: string,
): Promise<{ rolled_back_release: ReleaseManifest; restored_release: ReleaseManifest; rollback_duration_ms: number }> {
  if (isDemoMode()) {
    const items = loadDemo(projectId);
    const cur = items.find((r) => r.id === releaseId);
    const prev = items.find((r) => r.id === cur?.previous_release_id);
    if (!cur || !prev) throw new Error("no previous release available to roll back to");
    const now = new Date().toISOString();
    const dur = 12;
    const updated = items.map((r) => {
      if (r.id === cur.id) {
        return { ...r, status: "rolled_back" as const, rollout_percent: 0, rolled_back_at: now, rollback_duration_ms: dur };
      }
      if (r.id === prev.id) {
        return { ...r, status: "live" as const, rollout_percent: 100, promoted_at: now };
      }
      return r;
    });
    saveDemo(projectId, updated);
    return {
      rolled_back_release: updated.find((r) => r.id === cur.id)!,
      restored_release: updated.find((r) => r.id === prev.id)!,
      rollback_duration_ms: dur,
    };
  }
  return liveRequest(
    `/api/v1/projects/${projectId}/releases/${releaseId}/rollback`,
    { method: "POST", body: JSON.stringify({}) },
  );
}
