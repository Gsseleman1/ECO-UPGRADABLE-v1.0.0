// @popdeploy/sdk — Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield

export type WafAction = "blocked" | "challenged" | "rate_limited" | "allowed" | "logged";
export type WafMode = "enforce" | "monitor";
export type WafMatchField = "path" | "ip" | "country" | "user_agent" | "method" | "header";
export type WafMatchOp = "equals" | "prefix" | "contains" | "regex" | "in_cidr";
export type WafRuleAction = "block" | "challenge" | "rate_limit" | "allow" | "log";

export interface WafEvaluateInput {
  ip: string;
  country?: string;
  method?: string;
  path: string;
  userAgent?: string;
  headers?: Record<string, string>;
  record?: boolean;
  burst?: number;
}

export interface WafRateLimitInfo {
  allowed: boolean;
  remaining: number;
  limit: number;
  reset_seconds: number;
}

export interface WafTurnstileChallenge {
  provider: string;
  mode: string;
  site_key: string;
  reason: string;
}

export interface WafEvaluateDecision {
  action: WafAction;
  would_have_action?: string;
  status_code: number;
  rule_id?: string;
  rule_name?: string;
  reason: string;
  challenge?: WafTurnstileChallenge;
  rate_limit: WafRateLimitInfo;
  latency_ms: number;
}

export interface WafEvaluateResponse {
  decision: WafEvaluateDecision;
  decisions: WafEvaluateDecision[];
  headers: Record<string, string>;
}

export interface WafPolicyManifest {
  project_id: string;
  generated_at: string;
  policy: {
    enabled: boolean;
    mode: WafMode;
    rate_limit_requests: number;
    rate_limit_window_seconds: number;
    turnstile_challenge_enabled: boolean;
    block_known_bots: boolean;
    blocked_countries: string[];
    blocked_ips: string[];
    allowed_ips: string[];
  };
  rules: Array<{
    id: string;
    name: string;
    priority: number;
    match_field: WafMatchField;
    match_op: WafMatchOp;
    match_value: string;
    action: WafRuleAction;
    rate_limit_rpm: number;
    enabled: boolean;
  }>;
}

export interface WafClient {
  evaluate(input: WafEvaluateInput): Promise<WafEvaluateResponse>;
  getPolicyManifest(): Promise<WafPolicyManifest>;
}

export function createWafClient(
  baseUrl: string,
  projectId: string,
  apiKey: string,
  fetcher: typeof fetch
): WafClient {
  const cleanBase = baseUrl.replace(/\/+$/, "");
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  if (apiKey) {
    headers["X-PopDeploy-Key"] = apiKey;
    headers["Authorization"] = `Bearer ${apiKey}`;
  }

  return {
    async evaluate(input: WafEvaluateInput): Promise<WafEvaluateResponse> {
      const res = await fetcher(`${cleanBase}/api/v1/waf/${encodeURIComponent(projectId)}/evaluate`, {
        method: "POST",
        headers,
        body: JSON.stringify({
          ip: input.ip,
          country: input.country,
          method: input.method || "GET",
          path: input.path,
          user_agent: input.userAgent || "",
          headers: input.headers,
          record: input.record,
          burst: input.burst,
        }),
      });
      if (!res.ok) {
        const text = await res.text().catch(() => res.statusText);
        throw new Error(`PopDeploy WAF evaluate failed (${res.status}): ${text}`);
      }
      return (await res.json()) as WafEvaluateResponse;
    },

    async getPolicyManifest(): Promise<WafPolicyManifest> {
      const res = await fetcher(`${cleanBase}/api/v1/waf/${encodeURIComponent(projectId)}/manifest.json`, {
        method: "GET",
        headers: apiKey ? { "X-PopDeploy-Key": apiKey } : undefined,
      });
      if (!res.ok) {
        const text = await res.text().catch(() => res.statusText);
        throw new Error(`PopDeploy WAF manifest failed (${res.status}): ${text}`);
      }
      return (await res.json()) as WafPolicyManifest;
    },
  };
}
