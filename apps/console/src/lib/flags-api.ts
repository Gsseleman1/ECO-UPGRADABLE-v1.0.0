import { apiClient } from "./api";

export type FlagType = "boolean" | "multivariate" | "experiment";
export type FlagsRange = "24h" | "7d" | "30d";

export interface FeatureFlagVariant {
  name: string;
  weight: number;
  payload?: unknown;
}

export interface FeatureFlagTargetingRule {
  attribute: "country" | "user_id" | "email_domain" | "device" | string;
  operator: "in" | "equals" | "contains" | string;
  values: string[];
  variant: string;
}

export interface FeatureFlag {
  id: string;
  project_id: string;
  key: string;
  name: string;
  description: string;
  flag_type: FlagType | string;
  enabled: boolean;
  kill_switched: boolean;
  rollout_percent: number;
  default_variant: string;
  variants: FeatureFlagVariant[];
  targeting_rules: FeatureFlagTargetingRule[];
  version: number;
  updated_at: string;
  created_at: string;
}

export interface CreateFeatureFlagInput {
  key: string;
  name: string;
  description?: string;
  flag_type: FlagType;
  enabled?: boolean;
  rollout_percent: number;
  default_variant?: string;
  variants?: FeatureFlagVariant[];
  targeting_rules?: FeatureFlagTargetingRule[];
}

export interface FeatureFlagEvaluation {
  key: string;
  variant: string;
  enabled: boolean;
  payload?: unknown;
  reason: string;
  bucket: number;
  version: number;
  flag_type: string;
}

export interface EvaluateFlagsOutput {
  project_id: string;
  subject_hash: string;
  flags: Record<string, FeatureFlagEvaluation>;
  evaluations: FeatureFlagEvaluation[];
}

export interface FeatureFlagVariantResult {
  variant: string;
  exposures: number;
  conversions: number;
  conversion_rate: number;
  lift_pct: number;
  confidence: string;
  avg_lcp_ms: number;
  lcp_samples: number;
  total_value: number;
}

export interface FeatureFlagResults {
  flag_id: string;
  flag_key: string;
  flag_name: string;
  flag_type: string;
  range: string;
  control_variant: string;
  total_exposures: number;
  total_conversions: number;
  variants: FeatureFlagVariantResult[];
}

const API_BASE = (
  process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080"
).replace(/\/+$/, "");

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
    const msg = (json as { error?: { message?: string } })?.error?.message || ("HTTP " + res.status);
    throw new Error(msg);
  }
  return json as T;
}

export function getFlagsManifestUrl(projectId: string): string {
  return `${API_BASE}/api/v1/flags/${projectId}/manifest.json`;
}

// --- Isolated Demo Mode state (never used in Live Mode) ---
interface DemoFlagEvent {
  flag_key: string;
  variant: string;
  event_type: "exposure" | "conversion";
  lcp_ms?: number;
  conversion_value?: number;
}

const demoFlags: Record<string, FeatureFlag[]> = {};
const demoEvents: Record<string, DemoFlagEvent[]> = {};

function fnvBucket(seed: string): number {
  let h = 2166136261;
  for (let i = 0; i < seed.length; i++) {
    h ^= seed.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0) % 100;
}

function ensureDemoFlags(projectId: string) {
  if (!demoFlags[projectId]) {
    const now = new Date().toISOString();
    demoFlags[projectId] = [
      {
        id: "flg_demo_checkout",
        project_id: projectId,
        key: "checkout_one_click",
        name: "One-Click Checkout Experiment",
        description: "A/B test comparing standard checkout vs instant mobile checkout.",
        flag_type: "experiment",
        enabled: true,
        kill_switched: false,
        rollout_percent: 100,
        default_variant: "control",
        variants: [
          { name: "control", weight: 50, payload: { cta: "Continue to Payment" } },
          { name: "instant_v2", weight: 50, payload: { cta: "Instant Pay" } },
        ],
        targeting_rules: [
          { attribute: "country", operator: "in", values: ["TZ", "KE"], variant: "instant_v2" },
        ],
        version: 3,
        updated_at: now,
        created_at: now,
      },
      {
        id: "flg_demo_ai_assist",
        project_id: projectId,
        key: "ai_edge_copilot",
        name: "AI Edge Copilot Rollout",
        description: "Gradual 40% rollout with instant kill switch protection.",
        flag_type: "boolean",
        enabled: true,
        kill_switched: false,
        rollout_percent: 40,
        default_variant: "off",
        variants: [
          { name: "off", weight: 0 },
          { name: "on", weight: 100 },
        ],
        targeting_rules: [],
        version: 1,
        updated_at: now,
        created_at: now,
      },
    ];
  }
  if (!demoEvents[projectId]) {
    const evs: DemoFlagEvent[] = [];
    for (let i = 0; i < 40; i++) evs.push({ flag_key: "checkout_one_click", variant: "control", event_type: "exposure", lcp_ms: 1980 });
    for (let i = 0; i < 5; i++) evs.push({ flag_key: "checkout_one_click", variant: "control", event_type: "conversion", conversion_value: 29 });
    for (let i = 0; i < 40; i++) evs.push({ flag_key: "checkout_one_click", variant: "instant_v2", event_type: "exposure", lcp_ms: 1340 });
    for (let i = 0; i < 12; i++) evs.push({ flag_key: "checkout_one_click", variant: "instant_v2", event_type: "conversion", conversion_value: 29 });
    demoEvents[projectId] = evs;
  }
}

function evalDemoFlag(flag: FeatureFlag, sub: { subject_id: string; country?: string; device?: string; email?: string }): FeatureFlagEvaluation {
  const bucket = fnvBucket(`${flag.project_id}:${flag.key}:${sub.subject_id || "anon"}`);
  const defVar = flag.default_variant || (flag.flag_type === "boolean" ? "off" : flag.variants[0]?.name || "control");
  if (flag.kill_switched) {
    return { key: flag.key, variant: defVar, enabled: false, reason: "kill_switch", bucket, version: flag.version, flag_type: flag.flag_type };
  }
  if (!flag.enabled) {
    return { key: flag.key, variant: defVar, enabled: false, reason: "disabled", bucket, version: flag.version, flag_type: flag.flag_type };
  }
  for (const r of flag.targeting_rules || []) {
    let val = "";
    if (r.attribute === "country") val = (sub.country || "").toUpperCase();
    else if (r.attribute === "user_id") val = sub.subject_id || "";
    else if (r.attribute === "device") val = (sub.device || "").toLowerCase();
    else if (r.attribute === "email_domain") val = (sub.email || "").split("@")[1]?.toLowerCase() || "";
    const matched = (r.values || []).some((v) =>
      r.operator === "contains" ? val.toLowerCase().includes(v.toLowerCase()) : val.toLowerCase() === v.toLowerCase()
    );
    if (matched && r.variant) {
      return { key: flag.key, variant: r.variant, enabled: r.variant !== "off" && r.variant !== "false", reason: "targeting_rule", bucket, version: flag.version, flag_type: flag.flag_type };
    }
  }
  if (bucket >= flag.rollout_percent) {
    return { key: flag.key, variant: defVar, enabled: false, reason: "rollout_excluded", bucket, version: flag.version, flag_type: flag.flag_type };
  }
  if (flag.flag_type === "boolean" || !flag.variants?.length) {
    return { key: flag.key, variant: "on", enabled: true, reason: "rollout_bucket", bucket, version: flag.version, flag_type: flag.flag_type };
  }
  const totalW = flag.variants.reduce((s, v) => s + Math.max(0, v.weight), 0) || 1;
  const vb = fnvBucket(`${flag.project_id}:${flag.key}#variant:${sub.subject_id || "anon"}`);
  const scaled = Math.floor((vb * totalW) / 100);
  let acc = 0;
  let chosen = flag.variants[flag.variants.length - 1];
  for (const v of flag.variants) {
    acc += Math.max(0, v.weight);
    if (scaled < acc) { chosen = v; break; }
  }
  return { key: flag.key, variant: chosen.name, enabled: chosen.name !== "off", payload: chosen.payload, reason: "rollout_bucket", bucket, version: flag.version, flag_type: flag.flag_type };
}

export async function listFeatureFlags(projectId: string, demoMode: boolean): Promise<FeatureFlag[]> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    return [...demoFlags[projectId]];
  }
  const res = await liveRequest<{ flags: FeatureFlag[] }>(`/api/v1/projects/${projectId}/flags`);
  return res.flags || [];
}

export async function createFeatureFlag(projectId: string, input: CreateFeatureFlagInput, demoMode: boolean): Promise<FeatureFlag> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    const now = new Date().toISOString();
    const flag: FeatureFlag = {
      id: "flg_" + Math.random().toString(36).slice(2, 10),
      project_id: projectId,
      key: input.key.trim().toLowerCase(),
      name: input.name.trim() || input.key.trim(),
      description: input.description?.trim() || "",
      flag_type: input.flag_type,
      enabled: input.enabled ?? true,
      kill_switched: false,
      rollout_percent: input.rollout_percent,
      default_variant: input.default_variant || (input.flag_type === "boolean" ? "off" : input.variants?.[0]?.name || "control"),
      variants: input.variants?.length ? input.variants : input.flag_type === "boolean"
        ? [{ name: "off", weight: 0 }, { name: "on", weight: 100 }]
        : [{ name: "control", weight: 50 }, { name: "variant_b", weight: 50 }],
      targeting_rules: input.targeting_rules || [],
      version: 1,
      updated_at: now,
      created_at: now,
    };
    demoFlags[projectId] = [flag, ...demoFlags[projectId]];
    return flag;
  }
  return liveRequest<FeatureFlag>(`/api/v1/projects/${projectId}/flags`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function updateFeatureFlag(
  projectId: string,
  flagId: string,
  patch: Partial<CreateFeatureFlagInput> & { enabled?: boolean; kill_switched?: boolean },
  demoMode: boolean,
): Promise<FeatureFlag> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    const idx = demoFlags[projectId].findIndex((f) => f.id === flagId);
    if (idx < 0) throw new Error("Feature flag not found");
    const next = { ...demoFlags[projectId][idx], ...patch, version: demoFlags[projectId][idx].version + 1, updated_at: new Date().toISOString() };
    demoFlags[projectId][idx] = next;
    return next;
  }
  return liveRequest<FeatureFlag>(`/api/v1/projects/${projectId}/flags/${flagId}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

export async function deleteFeatureFlag(projectId: string, flagId: string, demoMode: boolean): Promise<void> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    demoFlags[projectId] = demoFlags[projectId].filter((f) => f.id !== flagId);
    return;
  }
  await liveRequest(`/api/v1/projects/${projectId}/flags/${flagId}`, { method: "DELETE" });
}

export async function toggleFlagKillSwitch(projectId: string, flagId: string, killSwitched: boolean, demoMode: boolean): Promise<FeatureFlag> {
  if (demoMode) {
    return updateFeatureFlag(projectId, flagId, { kill_switched: killSwitched }, true);
  }
  return liveRequest<FeatureFlag>(`/api/v1/projects/${projectId}/flags/${flagId}/kill-switch`, {
    method: "POST",
    body: JSON.stringify({ kill_switched: killSwitched, reason: "console_one_click" }),
  });
}

export async function evaluateProjectFlags(
  projectId: string,
  payload: { subject_id: string; country?: string; device?: string; email?: string; keys?: string[]; record_exposure?: boolean; lcp_ms?: number },
  demoMode: boolean,
): Promise<EvaluateFlagsOutput> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    const list = demoFlags[projectId]
      .filter((f) => !payload.keys?.length || payload.keys.includes(f.key))
      .map((f) => evalDemoFlag(f, payload));
    const map: Record<string, FeatureFlagEvaluation> = {};
    for (const ev of list) {
      map[ev.key] = ev;
      if (payload.record_exposure !== false) {
        demoEvents[projectId].push({ flag_key: ev.key, variant: ev.variant, event_type: "exposure", lcp_ms: payload.lcp_ms });
      }
    }
    return { project_id: projectId, subject_hash: "demo_" + fnvBucket(payload.subject_id || "anon"), flags: map, evaluations: list };
  }
  return liveRequest<EvaluateFlagsOutput>(`/api/v1/flags/${projectId}/evaluate`, {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function recordFlagConversion(
  projectId: string,
  payload: { flag_key: string; variant: string; subject_id?: string; lcp_ms?: number; conversion_value?: number },
  demoMode: boolean,
): Promise<void> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    demoEvents[projectId].push({
      flag_key: payload.flag_key,
      variant: payload.variant,
      event_type: "conversion",
      lcp_ms: payload.lcp_ms,
      conversion_value: payload.conversion_value,
    });
    return;
  }
  await liveRequest(`/api/v1/flags/${projectId}/convert`, {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function getFeatureFlagResults(
  projectId: string,
  flagId: string,
  range: FlagsRange,
  demoMode: boolean,
): Promise<FeatureFlagResults> {
  if (demoMode) {
    ensureDemoFlags(projectId);
    const flag = demoFlags[projectId].find((f) => f.id === flagId);
    if (!flag) throw new Error("Flag not found");
    const evs = (demoEvents[projectId] || []).filter((e) => e.flag_key === flag.key);
    const names = Array.from(new Set([...(flag.variants?.map((v) => v.name) || []), ...evs.map((e) => e.variant)]));
    const control = names.find((n) => n === "control" || n === "off" || n === flag.default_variant) || names[0] || "control";
    const map: Record<string, { exp: number; conv: number; lcpSum: number; lcpN: number; val: number }> = {};
    for (const n of names) map[n] = { exp: 0, conv: 0, lcpSum: 0, lcpN: 0, val: 0 };
    for (const e of evs) {
      const m = map[e.variant] || (map[e.variant] = { exp: 0, conv: 0, lcpSum: 0, lcpN: 0, val: 0 });
      if (e.event_type === "exposure") m.exp++;
      else m.conv++;
      if (e.lcp_ms && e.lcp_ms > 0) { m.lcpSum += e.lcp_ms; m.lcpN++; }
      if (e.conversion_value) m.val += e.conversion_value;
    }
    const ctrlRate = map[control]?.exp ? map[control].conv / map[control].exp : 0;
    const variants: FeatureFlagVariantResult[] = names.map((n) => {
      const m = map[n];
      const rate = m.exp ? m.conv / m.exp : 0;
      const lift = n === control ? 0 : ctrlRate > 0 ? ((rate - ctrlRate) / ctrlRate) * 100 : (m.conv > 0 ? 100 : 0);
      return {
        variant: n,
        exposures: m.exp,
        conversions: m.conv,
        conversion_rate: Math.round(rate * 10000) / 100,
        lift_pct: Math.round(lift * 10) / 10,
        confidence: n === control ? "baseline" : m.exp >= 20 ? "high" : "insufficient_data",
        avg_lcp_ms: m.lcpN ? Math.round((m.lcpSum / m.lcpN) * 10) / 10 : 0,
        lcp_samples: m.lcpN,
        total_value: Math.round(m.val * 100) / 100,
      };
    });
    return {
      flag_id: flag.id,
      flag_key: flag.key,
      flag_name: flag.name,
      flag_type: flag.flag_type,
      range,
      control_variant: control,
      total_exposures: variants.reduce((s, v) => s + v.exposures, 0),
      total_conversions: variants.reduce((s, v) => s + v.conversions, 0),
      variants,
    };
  }
  return liveRequest<FeatureFlagResults>(`/api/v1/projects/${projectId}/flags/${flagId}/results?range=${range}`);
}
