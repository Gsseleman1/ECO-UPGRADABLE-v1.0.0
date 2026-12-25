import { apiClient } from "./api";
import {
  createDemoWafRule,
  deleteDemoWafRule,
  ensureDemoWafEvents,
  ensureDemoWafPolicy,
  ensureDemoWafRules,
  getDemoWafSummary,
  saveDemoWafPolicy,
  simulateDemoWaf,
  updateDemoWafRule,
} from "./waf-demo";

export type WafMode = "enforce" | "monitor";
export type WafMatchField = "path" | "ip" | "country" | "user_agent" | "method" | "header";
export type WafMatchOp = "equals" | "prefix" | "contains" | "regex" | "in_cidr";
export type WafRuleAction = "block" | "challenge" | "rate_limit" | "allow" | "log";
export type WafEventAction = "blocked" | "challenged" | "rate_limited" | "allowed" | "logged";

export interface WafPolicy {
  project_id: string;
  org_id: string;
  enabled: boolean;
  mode: WafMode;
  rate_limit_requests: number;
  rate_limit_window_seconds: number;
  turnstile_challenge_enabled: boolean;
  block_known_bots: boolean;
  blocked_countries: string[];
  blocked_ips: string[];
  allowed_ips: string[];
  updated_at: string;
}

export interface WafRule {
  id: string;
  org_id: string;
  project_id: string;
  name: string;
  priority: number;
  match_field: WafMatchField;
  match_op: WafMatchOp;
  match_value: string;
  action: WafRuleAction;
  rate_limit_rpm: number;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface WafEvent {
  id: string;
  org_id: string;
  project_id: string;
  client_ip: string;
  country: string;
  method: string;
  path: string;
  user_agent: string;
  action: WafEventAction;
  rule_id: string;
  rule_name: string;
  status_code: number;
  latency_ms: number;
  created_at: string;
}

export interface WafSummary {
  project_id: string;
  total_requests: number;
  blocked: number;
  challenged: number;
  rate_limited: number;
  allowed: number;
  logged: number;
  block_rate_pct: number;
  top_countries: Array<{ key: string; count: number }>;
  top_paths: Array<{ key: string; count: number }>;
}

export interface WafDecision {
  action: WafEventAction;
  would_have_action?: string;
  status_code: number;
  rule_id?: string;
  rule_name?: string;
  reason: string;
  challenge?: {
    provider: string;
    mode: string;
    site_key: string;
    reason: string;
  };
  rate_limit: {
    allowed: boolean;
    remaining: number;
    limit: number;
    reset_seconds: number;
  };
  latency_ms: number;
}

export interface WafSimulateInput {
  ip: string;
  country?: string;
  method?: string;
  path: string;
  user_agent?: string;
  headers?: Record<string, string>;
  record?: boolean;
  burst?: number;
}

export interface WafSimulateResult {
  decision: WafDecision;
  decisions: WafDecision[];
  headers: Record<string, string>;
  event?: WafEvent | null;
}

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

export async function getWafPolicy(orgId: string, projectId: string): Promise<WafPolicy> {
  if (apiClient.isDemoMode()) return ensureDemoWafPolicy(orgId, projectId);
  const res = await liveRequest<{ policy: WafPolicy }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/policy`);
  return res.policy;
}

export async function updateWafPolicy(orgId: string, projectId: string, patch: Partial<WafPolicy>): Promise<WafPolicy> {
  if (apiClient.isDemoMode()) return saveDemoWafPolicy(orgId, projectId, patch);
  const res = await liveRequest<{ policy: WafPolicy }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/policy`, {
    method: "PUT",
    body: JSON.stringify(patch),
  });
  return res.policy;
}

export async function listWafRules(orgId: string, projectId: string): Promise<WafRule[]> {
  if (apiClient.isDemoMode()) return ensureDemoWafRules(orgId, projectId);
  const res = await liveRequest<{ rules: WafRule[] }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/rules`);
  return res.rules || [];
}

export async function createWafRule(
  orgId: string,
  projectId: string,
  input: Omit<WafRule, "id" | "org_id" | "project_id" | "created_at" | "updated_at">
): Promise<WafRule> {
  if (apiClient.isDemoMode()) return createDemoWafRule(orgId, projectId, input);
  const res = await liveRequest<{ rule: WafRule }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/rules`, {
    method: "POST",
    body: JSON.stringify(input),
  });
  return res.rule;
}

export async function updateWafRule(
  orgId: string,
  projectId: string,
  ruleId: string,
  patch: Partial<WafRule>
): Promise<WafRule> {
  if (apiClient.isDemoMode()) return updateDemoWafRule(orgId, projectId, ruleId, patch);
  const res = await liveRequest<{ rule: WafRule }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/rules/${ruleId}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
  return res.rule;
}

export async function deleteWafRule(orgId: string, projectId: string, ruleId: string): Promise<void> {
  if (apiClient.isDemoMode()) {
    deleteDemoWafRule(orgId, projectId, ruleId);
    return;
  }
  await liveRequest(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/rules/${ruleId}`, { method: "DELETE" });
}

export async function simulateWafRequest(
  orgId: string,
  projectId: string,
  input: WafSimulateInput
): Promise<WafSimulateResult> {
  if (apiClient.isDemoMode()) return simulateDemoWaf(orgId, projectId, input);
  return liveRequest<WafSimulateResult>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/simulate`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function listWafEvents(orgId: string, projectId: string, action = "", limit = 50): Promise<WafEvent[]> {
  if (apiClient.isDemoMode()) {
    const all = ensureDemoWafEvents(orgId, projectId);
    return (action ? all.filter((e) => e.action === action) : all).slice(0, limit);
  }
  const qs = new URLSearchParams({ limit: String(limit) });
  if (action) qs.set("action", action);
  const res = await liveRequest<{ events: WafEvent[] }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/events?${qs.toString()}`);
  return res.events || [];
}

export async function getWafSummary(orgId: string, projectId: string): Promise<WafSummary> {
  if (apiClient.isDemoMode()) return getDemoWafSummary(orgId, projectId);
  const res = await liveRequest<{ summary: WafSummary }>(`/api/v1/orgs/${orgId}/projects/${projectId}/waf/summary`);
  return res.summary;
}
