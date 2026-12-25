import type {
  CreateSiteRoutingRuleInput,
  PromoteManifestResponse,
  SiteAssetManifest,
  SiteRoutingRule,
} from "@eco/shared-types";
import { apiClient } from "./api";

const API_BASE = (
  process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080"
).replace(/\/+$/, "");

let demoRuleSeq = 10;
const demoManifests: Record<string, SiteAssetManifest[]> = {};
const demoRules: Record<string, SiteRoutingRule[]> = {};

function ensureDemoSite(projectId: string) {
  if (!demoManifests[projectId]) {
    const now = Date.now();
    demoManifests[projectId] = [
      {
        id: "man_demo_v2",
        project_id: projectId,
        deployment_id: "dep_demo_02",
        build_id: "bld_demo_02",
        framework: "vite",
        spa_fallback: true,
        file_count: 4,
        total_bytes: 148240,
        r2_prefix: `sites/${projectId}/man_demo_v2`,
        preview_url: "https://edge-commerce.popdeploy.app",
        is_active: true,
        created_at: new Date(now - 5 * 60_000).toISOString(),
        files: [
          {
            path: "/index.html",
            sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
            size_bytes: 2840,
            content_type: "text/html; charset=utf-8",
            cache_control: "public, max-age=0, must-revalidate",
            immutable: false,
          },
          {
            path: "/assets/index-9f3a8c12.js",
            sha256: "8b7df143d91c716ecfa5fc1730022f6b421b05cedee8fd52b1fc65a96030ad52",
            size_bytes: 112400,
            content_type: "application/javascript; charset=utf-8",
            cache_control: "public, max-age=31536000, immutable",
            immutable: true,
          },
          {
            path: "/assets/styles-4c21e7b0.css",
            sha256: "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
            size_bytes: 24800,
            content_type: "text/css; charset=utf-8",
            cache_control: "public, max-age=31536000, immutable",
            immutable: true,
          },
          {
            path: "/assets/logo-1a2b3c4d.svg",
            sha256: "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce",
            size_bytes: 8200,
            content_type: "image/svg+xml",
            cache_control: "public, max-age=31536000, immutable",
            immutable: true,
          },
        ],
      },
      {
        id: "man_demo_v1",
        project_id: projectId,
        deployment_id: "dep_demo_01",
        build_id: "bld_demo_01",
        framework: "vite",
        spa_fallback: true,
        file_count: 3,
        total_bytes: 131900,
        r2_prefix: `sites/${projectId}/man_demo_v1`,
        preview_url: "https://edge-commerce-v1.popdeploy.app",
        is_active: false,
        created_at: new Date(now - 90 * 60_000).toISOString(),
        files: [
          {
            path: "/index.html",
            sha256: "a1b2c3d498fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
            size_bytes: 2600,
            content_type: "text/html; charset=utf-8",
            cache_control: "public, max-age=0, must-revalidate",
            immutable: false,
          },
          {
            path: "/assets/index-1a00b2c3.js",
            sha256: "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
            size_bytes: 105100,
            content_type: "application/javascript; charset=utf-8",
            cache_control: "public, max-age=31536000, immutable",
            immutable: true,
          },
          {
            path: "/assets/styles-001122aa.css",
            sha256: "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b",
            size_bytes: 24200,
            content_type: "text/css; charset=utf-8",
            cache_control: "public, max-age=31536000, immutable",
            immutable: true,
          },
        ],
      },
    ];
  }
  if (!demoRules[projectId]) {
    const now = new Date().toISOString();
    demoRules[projectId] = [
      {
        id: "srl_demo_01",
        project_id: projectId,
        rule_type: "redirect",
        source_pattern: "/blog/*",
        destination: "/articles/$1",
        status_code: 301,
        header_name: "",
        header_value: "",
        priority: 10,
        enabled: true,
        created_at: now,
      },
      {
        id: "srl_demo_02",
        project_id: projectId,
        rule_type: "header",
        source_pattern: "/*",
        destination: "",
        status_code: 0,
        header_name: "X-Frame-Options",
        header_value: "DENY",
        priority: 20,
        enabled: true,
        created_at: now,
      },
    ];
  }
}

async function liveFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
  };
  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = data?.error?.message || data?.message || `Request failed (${res.status})`;
    throw new Error(msg);
  }
  return data as T;
}

export const sitesApi = {
  async listManifests(projectId: string): Promise<SiteAssetManifest[]> {
    if (apiClient.isDemoMode()) {
      ensureDemoSite(projectId);
      return [...demoManifests[projectId]];
    }
    const res = await liveFetch<{ manifests: SiteAssetManifest[] }>(
      `/api/v1/projects/${projectId}/sites/manifests`
    );
    return res.manifests || [];
  },

  async promoteManifest(projectId: string, manifestId: string): Promise<PromoteManifestResponse> {
    if (apiClient.isDemoMode()) {
      ensureDemoSite(projectId);
      const list = demoManifests[projectId];
      let target: SiteAssetManifest | undefined;
      for (const m of list) {
        m.is_active = m.id === manifestId;
        if (m.id === manifestId) target = m;
      }
      if (!target) throw new Error("Manifest not found");
      return {
        manifest: { ...target },
        deployment: { id: `dep_rb_${Date.now().toString(36)}`, preview_url: target.preview_url, status: "ready" },
        worker_bytes: 4820,
      };
    }
    return liveFetch<PromoteManifestResponse>(
      `/api/v1/projects/${projectId}/sites/manifests/${manifestId}/promote`,
      { method: "POST" }
    );
  },

  async listRules(projectId: string): Promise<SiteRoutingRule[]> {
    if (apiClient.isDemoMode()) {
      ensureDemoSite(projectId);
      return [...demoRules[projectId]];
    }
    const res = await liveFetch<{ rules: SiteRoutingRule[] }>(
      `/api/v1/projects/${projectId}/sites/rules`
    );
    return res.rules || [];
  },

  async createRule(projectId: string, input: CreateSiteRoutingRuleInput): Promise<SiteRoutingRule> {
    if (apiClient.isDemoMode()) {
      ensureDemoSite(projectId);
      const rule: SiteRoutingRule = {
        id: `srl_demo_${++demoRuleSeq}`,
        project_id: projectId,
        rule_type: input.rule_type,
        source_pattern: input.source_pattern,
        destination: input.destination || "",
        status_code: input.rule_type === "redirect" ? input.status_code || 301 : input.rule_type === "rewrite" ? 200 : 0,
        header_name: input.header_name || "",
        header_value: input.header_value || "",
        priority: input.priority || 100,
        enabled: input.enabled ?? true,
        created_at: new Date().toISOString(),
      };
      demoRules[projectId] = [...demoRules[projectId], rule];
      return rule;
    }
    const res = await liveFetch<{ rule: SiteRoutingRule }>(
      `/api/v1/projects/${projectId}/sites/rules`,
      { method: "POST", body: JSON.stringify(input) }
    );
    return res.rule;
  },

  async deleteRule(projectId: string, ruleId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemoSite(projectId);
      demoRules[projectId] = demoRules[projectId].filter((r) => r.id !== ruleId);
      return;
    }
    await liveFetch<{ deleted: boolean }>(
      `/api/v1/projects/${projectId}/sites/rules/${ruleId}`,
      { method: "DELETE" }
    );
  },
};
