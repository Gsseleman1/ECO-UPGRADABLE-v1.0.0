import type {
  WafDecision,
  WafEvent,
  WafPolicy,
  WafRule,
  WafSimulateInput,
  WafSimulateResult,
  WafSummary,
} from "./waf-api";

const DEMO_POLICIES = new Map<string, WafPolicy>();
const DEMO_RULES = new Map<string, WafRule[]>();
const DEMO_EVENTS = new Map<string, WafEvent[]>();
const DEMO_RL_BUCKETS = new Map<string, number[]>();

const BAD_BOT_SIGS = [
  "sqlmap",
  "nikto",
  "masscan",
  "python-requests",
  "scrapy",
  "curl/",
  "zgrab",
  "nmap",
  "headlesschrome",
];

function nowIso(): string {
  return new Date().toISOString();
}

export function ensureDemoWafPolicy(orgId: string, projectId: string): WafPolicy {
  const existing = DEMO_POLICIES.get(projectId);
  if (existing) return { ...existing };
  const def: WafPolicy = {
    project_id: projectId,
    org_id: orgId,
    enabled: true,
    mode: "enforce",
    rate_limit_requests: 120,
    rate_limit_window_seconds: 60,
    turnstile_challenge_enabled: false,
    block_known_bots: true,
    blocked_countries: [],
    blocked_ips: [],
    allowed_ips: [],
    updated_at: nowIso(),
  };
  DEMO_POLICIES.set(projectId, def);
  return { ...def };
}

export function saveDemoWafPolicy(
  orgId: string,
  projectId: string,
  patch: Partial<WafPolicy>
): WafPolicy {
  const cur = ensureDemoWafPolicy(orgId, projectId);
  const next: WafPolicy = {
    ...cur,
    ...patch,
    project_id: projectId,
    org_id: orgId || cur.org_id,
    blocked_countries: (patch.blocked_countries ?? cur.blocked_countries).map((c) => c.trim().toUpperCase()).filter(Boolean),
    blocked_ips: (patch.blocked_ips ?? cur.blocked_ips).map((s) => s.trim()).filter(Boolean),
    allowed_ips: (patch.allowed_ips ?? cur.allowed_ips).map((s) => s.trim()).filter(Boolean),
    updated_at: nowIso(),
  };
  DEMO_POLICIES.set(projectId, next);
  return { ...next };
}

export function ensureDemoWafRules(orgId: string, projectId: string): WafRule[] {
  if (!DEMO_RULES.has(projectId)) {
    const seed: WafRule[] = [
      {
        id: "wafr_demo_wp",
        org_id: orgId,
        project_id: projectId,
        name: "Block WordPress Scanner Probes",
        priority: 20,
        match_field: "path",
        match_op: "prefix",
        match_value: "/wp-login",
        action: "block",
        rate_limit_rpm: 0,
        enabled: true,
        created_at: nowIso(),
        updated_at: nowIso(),
      },
    ];
    DEMO_RULES.set(projectId, seed);
  }
  return [...(DEMO_RULES.get(projectId) || [])].sort((a, b) => a.priority - b.priority);
}

export function createDemoWafRule(
  orgId: string,
  projectId: string,
  input: Omit<WafRule, "id" | "org_id" | "project_id" | "created_at" | "updated_at">
): WafRule {
  const list = ensureDemoWafRules(orgId, projectId);
  const created: WafRule = {
    ...input,
    id: "wafr_" + Math.random().toString(36).slice(2, 10),
    org_id: orgId,
    project_id: projectId,
    created_at: nowIso(),
    updated_at: nowIso(),
  };
  list.push(created);
  DEMO_RULES.set(projectId, list);
  return created;
}

export function updateDemoWafRule(
  orgId: string,
  projectId: string,
  ruleId: string,
  patch: Partial<WafRule>
): WafRule {
  const list = ensureDemoWafRules(orgId, projectId);
  const idx = list.findIndex((r) => r.id === ruleId);
  if (idx < 0) throw new Error("WAF rule not found");
  const updated: WafRule = { ...list[idx], ...patch, updated_at: nowIso() };
  list[idx] = updated;
  DEMO_RULES.set(projectId, list);
  return updated;
}

export function deleteDemoWafRule(orgId: string, projectId: string, ruleId: string): void {
  const list = ensureDemoWafRules(orgId, projectId).filter((r) => r.id !== ruleId);
  DEMO_RULES.set(projectId, list);
}

export function ensureDemoWafEvents(orgId: string, projectId: string): WafEvent[] {
  if (!DEMO_EVENTS.has(projectId)) {
    const seed: WafEvent[] = [
      {
        id: "wafe_demo_1",
        org_id: orgId,
        project_id: projectId,
        client_ip: "198.51.100.14",
        country: "TZ",
        method: "GET",
        path: "/api/products",
        user_agent: "Mozilla/5.0",
        action: "allowed",
        rule_id: "",
        rule_name: "default-allow",
        status_code: 200,
        latency_ms: 1,
        created_at: nowIso(),
      },
      {
        id: "wafe_demo_2",
        org_id: orgId,
        project_id: projectId,
        client_ip: "203.0.113.88",
        country: "RU",
        method: "POST",
        path: "/wp-login.php",
        user_agent: "sqlmap/1.7",
        action: "blocked",
        rule_id: "",
        rule_name: "bot-shield",
        status_code: 403,
        latency_ms: 1,
        created_at: nowIso(),
      },
    ];
    DEMO_EVENTS.set(projectId, seed);
  }
  return [...(DEMO_EVENTS.get(projectId) || [])];
}

function checkDemoSlidingWindow(key: string, limit: number, windowSec: number) {
  const now = Date.now();
  const cutoff = now - windowSec * 1000;
  const ts = (DEMO_RL_BUCKETS.get(key) || []).filter((t) => t > cutoff);
  if (ts.length >= limit) {
    DEMO_RL_BUCKETS.set(key, ts);
    const reset = Math.max(1, Math.ceil((ts[0] + windowSec * 1000 - now) / 1000));
    return { allowed: false, remaining: 0, limit, reset_seconds: reset };
  }
  ts.push(now);
  DEMO_RL_BUCKETS.set(key, ts);
  return { allowed: true, remaining: Math.max(0, limit - ts.length), limit, reset_seconds: windowSec };
}

function matchDemoRule(r: WafRule, ip: string, country: string, method: string, path: string, ua: string): boolean {
  let target = path;
  if (r.match_field === "ip") target = ip;
  else if (r.match_field === "country") target = country;
  else if (r.match_field === "method") target = method;
  else if (r.match_field === "user_agent") target = ua;
  const val = r.match_value;
  if (r.match_op === "equals") return target === val;
  if (r.match_op === "prefix") return target.startsWith(val);
  if (r.match_op === "contains") return target.toLowerCase().includes(val.toLowerCase());
  if (r.match_op === "regex") {
    try {
      return new RegExp(val).test(target);
    } catch {
      return false;
    }
  }
  if (r.match_op === "in_cidr") return target === val || target.startsWith(val.split("/")[0].replace(/.0$/, "."));
  return false;
}

export function simulateDemoWaf(
  orgId: string,
  projectId: string,
  input: WafSimulateInput
): WafSimulateResult {
  const policy = ensureDemoWafPolicy(orgId, projectId);
  const rules = ensureDemoWafRules(orgId, projectId).filter((r) => r.enabled);
  const burst = Math.min(25, Math.max(1, input.burst || 1));
  const ip = (input.ip || "198.51.100.42").trim();
  const country = (input.country || "TZ").trim().toUpperCase();
  const method = (input.method || "GET").trim().toUpperCase();
  const path = (input.path || "/").trim();
  const ua = (input.user_agent || "Mozilla/5.0").trim();
  const record = input.record !== false;

  const decisions: WafDecision[] = [];
  let lastEvent: WafEvent | null = null;

  for (let i = 0; i < burst; i++) {
    const defRL = {
      allowed: true,
      remaining: policy.rate_limit_requests,
      limit: policy.rate_limit_requests,
      reset_seconds: policy.rate_limit_window_seconds,
    };
    let dec: WafDecision = {
      action: "allowed",
      status_code: 200,
      rule_name: "default-allow",
      reason: "request passed all Edge WAF checks",
      rate_limit: defRL,
      latency_ms: 1,
    };

    if (!policy.enabled) {
      dec = { ...dec, rule_name: "policy-disabled", reason: "WAF policy is disabled" };
    } else if (policy.allowed_ips.includes(ip)) {
      dec = { ...dec, rule_name: "ip-allowlist", reason: "client IP matched project allowlist" };
    } else if (policy.blocked_ips.some((b) => b === ip || (b.includes("/") && ip.startsWith(b.split("/")[0].replace(/.0$/, "."))))) {
      dec = { ...dec, action: "blocked", status_code: 403, rule_name: "ip-blocklist", reason: "client IP matched project blocklist" };
    } else if (policy.blocked_countries.includes(country)) {
      dec = { ...dec, action: "blocked", status_code: 403, rule_name: "geo-shield", reason: `country ${country} is blocked by Geo Shield` };
    } else if (policy.block_known_bots && BAD_BOT_SIGS.some((s) => ua.toLowerCase().includes(s))) {
      if (policy.turnstile_challenge_enabled) {
        dec = {
          ...dec,
          action: "challenged",
          status_code: 403,
          rule_name: "bot-shield",
          reason: "automated bot signature detected; Turnstile challenge required",
          challenge: { provider: "cloudflare-turnstile", mode: "managed", site_key: "popdeploy-edge-turnstile-" + projectId, reason: "bot-shield" },
        };
      } else {
        dec = { ...dec, action: "blocked", status_code: 403, rule_name: "bot-shield", reason: "automated bot signature blocked by Bot Shield" };
      }
    } else {
      let matchedCustom = false;
      for (const r of rules) {
        if (!matchDemoRule(r, ip, country, method, path, ua)) continue;
        matchedCustom = true;
        if (r.action === "allow") {
          dec = { ...dec, action: "allowed", status_code: 200, rule_id: r.id, rule_name: r.name, reason: `allowed by custom rule "${r.name}"` };
        } else if (r.action === "block") {
          dec = { ...dec, action: "blocked", status_code: 403, rule_id: r.id, rule_name: r.name, reason: `blocked by custom rule "${r.name}"` };
        } else if (r.action === "challenge") {
          dec = {
            ...dec,
            action: "challenged",
            status_code: 403,
            rule_id: r.id,
            rule_name: r.name,
            reason: `challenged by custom rule "${r.name}"`,
            challenge: { provider: "cloudflare-turnstile", mode: "managed", site_key: "popdeploy-edge-turnstile-" + projectId, reason: r.name },
          };
        } else if (r.action === "log") {
          dec = { ...dec, action: "logged", status_code: 200, rule_id: r.id, rule_name: r.name, reason: `logged by custom rule "${r.name}"` };
        } else if (r.action === "rate_limit") {
          const rl = checkDemoSlidingWindow(`rule:${projectId}:${r.id}:${ip}`, r.rate_limit_rpm || policy.rate_limit_requests, 60);
          if (!rl.allowed) {
            dec = { ...dec, action: "rate_limited", status_code: 429, rule_id: r.id, rule_name: r.name, reason: `rate limit exceeded on rule "${r.name}"`, rate_limit: rl };
          } else {
            dec.rate_limit = rl;
            matchedCustom = false;
          }
        }
        break;
      }
      if (!matchedCustom) {
        const rl = checkDemoSlidingWindow(`global:${projectId}:${ip}`, policy.rate_limit_requests, policy.rate_limit_window_seconds);
        if (!rl.allowed) {
          dec = {
            ...dec,
            action: "rate_limited",
            status_code: 429,
            rule_name: "sliding-window-rate-limit",
            reason: `project rate limit (${policy.rate_limit_requests} req / ${policy.rate_limit_window_seconds}s) exceeded`,
            rate_limit: rl,
          };
        } else {
          dec.rate_limit = rl;
        }
      }
    }

    if (policy.mode === "monitor" && (dec.action === "blocked" || dec.action === "challenged" || dec.action === "rate_limited")) {
      dec = { ...dec, would_have_action: dec.action, action: "logged", status_code: 200 };
    }
    decisions.push(dec);

    if (record) {
      const ev: WafEvent = {
        id: "wafe_" + Math.random().toString(36).slice(2, 10),
        org_id: orgId,
        project_id: projectId,
        client_ip: ip,
        country,
        method,
        path,
        user_agent: ua,
        action: dec.action,
        rule_id: dec.rule_id || "",
        rule_name: dec.rule_name || "",
        status_code: dec.status_code,
        latency_ms: dec.latency_ms,
        created_at: nowIso(),
      };
      const evList = ensureDemoWafEvents(orgId, projectId);
      evList.unshift(ev);
      DEMO_EVENTS.set(projectId, evList.slice(0, 200));
      lastEvent = ev;
    }
  }

  const last = decisions[decisions.length - 1];
  const headers: Record<string, string> = {
    "X-PopDeploy-WAF-Action": last.action,
    "X-RateLimit-Limit": String(last.rate_limit.limit),
    "X-RateLimit-Remaining": String(last.rate_limit.remaining),
  };
  if (last.action === "rate_limited") {
    headers["Retry-After"] = String(last.rate_limit.reset_seconds);
  }
  return { decision: last, decisions, headers, event: lastEvent };
}

export function getDemoWafSummary(orgId: string, projectId: string): WafSummary {
  const events = ensureDemoWafEvents(orgId, projectId);
  let blocked = 0;
  let challenged = 0;
  let rate_limited = 0;
  let allowed = 0;
  let logged = 0;
  const countries = new Map<string, number>();
  const paths = new Map<string, number>();
  for (const ev of events) {
    if (ev.action === "blocked") blocked++;
    else if (ev.action === "challenged") challenged++;
    else if (ev.action === "rate_limited") rate_limited++;
    else if (ev.action === "logged") logged++;
    else allowed++;
    countries.set(ev.country, (countries.get(ev.country) || 0) + 1);
    paths.set(ev.path, (paths.get(ev.path) || 0) + 1);
  }
  const total = events.length;
  const blockRate = total > 0 ? Math.round(((blocked + challenged + rate_limited) / total) * 1000) / 10 : 0;
  return {
    project_id: projectId,
    total_requests: total,
    blocked,
    challenged,
    rate_limited,
    allowed,
    logged,
    block_rate_pct: blockRate,
    top_countries: [...countries.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5).map(([key, count]) => ({ key, count })),
    top_paths: [...paths.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5).map(([key, count]) => ({ key, count })),
  };
}
