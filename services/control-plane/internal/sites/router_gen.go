package sites

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/eco-upgradable/control-plane/internal/analytics"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/waf"
)

type embeddedAsset struct {
	ContentType  string `json:"ct"`
	CacheControl string `json:"cc"`
	ETag         string `json:"etag"`
	SizeBytes    int64  `json:"size"`
	Encoding     string `json:"enc,omitempty"` // "utf8" | "base64" | "" (R2-backed)
	Body         string `json:"body,omitempty"`
}

type workerRule struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination,omitempty"`
	StatusCode  int    `json:"status_code,omitempty"`
	HeaderName  string `json:"header_name,omitempty"`
	HeaderValue string `json:"header_value,omitempty"`
}

// EdgeRouterOptions configures optional Upgrade 20 Edge Analytics auto-injection in the generated Worker.
type EdgeRouterOptions struct {
	AnalyticsAutoInject    bool
	AnalyticsCollectURL    string
	AnalyticsVitalsEnabled bool
	AnalyticsSampleRate    float64
	FlagsAPIBaseURL        string
}

// GenerateEdgeRouterWorker emits a self-contained ES-module Cloudflare Worker that serves
// multi-file static/SPA/SSR bundles with redirects, rewrites, ETag 304, R2/inline fallback,
// SPA /index.html routing, custom response headers, and /_popdeploy/manifest health metadata.
func GenerateEdgeRouterWorker(manifest domain.SiteAssetManifest, rules []domain.SiteRoutingRule, inlineAssets map[string][]byte) []byte {
	return GenerateEdgeRouterWorkerWithOptions(manifest, rules, inlineAssets, EdgeRouterOptions{})
}

// GenerateEdgeRouterWorkerWithOptions emits the Edge Asset CDN Router Worker with optional
// first-party privacy-first analytics beacon auto-injection (/_popdeploy/beacon.js & /_popdeploy/collect).
func GenerateEdgeRouterWorkerWithOptions(manifest domain.SiteAssetManifest, rules []domain.SiteRoutingRule, inlineAssets map[string][]byte, opts EdgeRouterOptions) []byte {
	assetsMap := make(map[string]embeddedAsset, len(manifest.Files))
	for _, f := range manifest.Files {
		shortHash := f.SHA256
		if len(shortHash) > 16 {
			shortHash = shortHash[:16]
		}
		entry := embeddedAsset{
			ContentType:  f.ContentType,
			CacheControl: f.CacheControl,
			ETag:         fmt.Sprintf("%q", shortHash),
			SizeBytes:    f.SizeBytes,
		}
		if raw, ok := inlineAssets[f.Path]; ok {
			if isTextContentType(f.ContentType) && utf8.Valid(raw) {
				entry.Encoding = "utf8"
				entry.Body = string(raw)
			} else {
				entry.Encoding = "base64"
				entry.Body = base64.StdEncoding.EncodeToString(raw)
			}
		}
		assetsMap[f.Path] = entry
	}

	workerRules := make([]workerRule, 0, len(rules))
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		workerRules = append(workerRules, workerRule{
			Type:        r.RuleType,
			Source:      r.SourcePattern,
			Destination: r.Destination,
			StatusCode:  r.StatusCode,
			HeaderName:  r.HeaderName,
			HeaderValue: r.HeaderValue,
		})
	}

	sampleRate := opts.AnalyticsSampleRate
	if sampleRate < 0.01 || sampleRate > 1.0 {
		sampleRate = 1.0
	}
	analyticsMeta := map[string]any{
		"auto_inject": opts.AnalyticsAutoInject && opts.AnalyticsCollectURL != "",
		"collect_url": opts.AnalyticsCollectURL,
		"vitals":      opts.AnalyticsVitalsEnabled,
		"sample_rate": sampleRate,
	}
	beaconJS := ""
	if opts.AnalyticsAutoInject && opts.AnalyticsCollectURL != "" {
		beaconJS = analytics.RenderBeaconJS("/_popdeploy/collect", sampleRate, opts.AnalyticsVitalsEnabled)
	}

	manifestMeta := map[string]any{
		"id":            manifest.ID,
		"project_id":    manifest.ProjectID,
		"deployment_id": manifest.DeploymentID,
		"build_id":      manifest.BuildID,
		"framework":     manifest.Framework,
		"spa_fallback":  manifest.SPAFallback,
		"file_count":    manifest.FileCount,
		"total_bytes":   manifest.TotalBytes,
		"r2_prefix":     manifest.R2Prefix,
		"rules_count":   len(workerRules),
	}

	metaJSON, _ := json.Marshal(manifestMeta)
	assetsJSON, _ := json.Marshal(assetsMap)
	rulesJSON, _ := json.Marshal(workerRules)
	analyticsJSON, _ := json.Marshal(analyticsMeta)
	beaconJSON, _ := json.Marshal(beaconJS)
	flagsBase := strings.TrimRight(opts.FlagsAPIBaseURL, "/")
	if flagsBase == "" {
		flagsBase = "https://api.popdeploy.dev"
	}
	flagsBaseJSON, _ := json.Marshal(flagsBase)

	script := fmt.Sprintf(`// PopDeploy Edge Asset CDN Router Worker (Manifest: %s)
const MANIFEST = %s;
const ASSETS = %s;
const RULES = %s;
const ANALYTICS = %s;
const BEACON_JS = %s;
const FLAGS_API_BASE = %s;
const EDGE_WAF_FAIL_CLOSED = %s;
const BEACON_TAG = '<script defer src="/_popdeploy/beacon.js"></script>';

function matchPattern(pattern, pathname) {
  if (pattern === pathname) return { matched: true, splat: "" };
  if (pattern.endsWith("/*")) {
    const prefix = pattern.slice(0, -1);
    if (pathname.startsWith(prefix)) {
      return { matched: true, splat: pathname.slice(prefix.length) };
    }
  }
  return { matched: false, splat: "" };
}

function applyHeaders(headers, pathname) {
  headers.set("X-Content-Type-Options", "nosniff");
  headers.set("Referrer-Policy", "strict-origin-when-cross-origin");
  headers.set("X-PopDeploy-Manifest", MANIFEST.id || "");
  for (const r of RULES) {
    if (r.type !== "header" || !r.header_name) continue;
    if (matchPattern(r.source, pathname).matched) {
      headers.set(r.header_name, r.header_value || "");
    }
  }
}

function decodeBase64(b64) {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return bytes;
}

function injectAnalyticsBeacon(html) {
  if (!ANALYTICS.auto_inject || typeof html !== "string" || html.includes("/_popdeploy/beacon.js")) {
    return html;
  }
  const bodyIdx = html.lastIndexOf("</body>");
  if (bodyIdx >= 0) return html.slice(0, bodyIdx) + BEACON_TAG + html.slice(bodyIdx);
  const headIdx = html.lastIndexOf("</head>");
  if (headIdx >= 0) return html.slice(0, headIdx) + BEACON_TAG + html.slice(headIdx);
  return html + BEACON_TAG;
}

async function serveAsset(assetPath, asset, request, env, pathname) {
  const ct = asset.ct || "application/octet-stream";
  const isHTML = ct.toLowerCase().includes("text/html");
  const headers = new Headers();
  headers.set("Content-Type", ct);
  headers.set("Cache-Control", asset.cc || "public, max-age=3600");
  if (asset.etag) headers.set("ETag", asset.etag);
  applyHeaders(headers, pathname);

  const inm = request.headers.get("If-None-Match");
  if (inm && asset.etag && inm.trim() === asset.etag) {
    headers.set("X-PopDeploy-Cache", "REVALIDATED");
    return new Response(null, { status: 304, headers });
  }

  if (env && env.ASSETS_BUCKET && MANIFEST.r2_prefix) {
    const key = MANIFEST.r2_prefix.replace(/\/+$/, "") + assetPath;
    const obj = await env.ASSETS_BUCKET.get(key);
    if (obj) {
      headers.set("X-PopDeploy-Cache", "R2-EDGE");
      if (isHTML && ANALYTICS.auto_inject) {
        const text = await obj.text();
        return new Response(injectAnalyticsBeacon(text), { status: 200, headers });
      }
      return new Response(obj.body, { status: 200, headers });
    }
  }

  headers.set("X-PopDeploy-Cache", "EDGE-INLINE");
  if (asset.enc === "base64") {
    return new Response(decodeBase64(asset.body || ""), { status: 200, headers });
  }
  const body = isHTML && ANALYTICS.auto_inject ? injectAnalyticsBeacon(asset.body || "") : (asset.body || "");
  return new Response(body, { status: 200, headers });
}

let WAF_CACHE = { expiresAt: 0, data: null };
const BAD_BOT_SIGS = ["sqlmap", "nikto", "masscan", "python-requests", "scrapy", "curl/", "zgrab", "nmap", "headlesschrome"];

// Upgrade 38: returns the manifest, or { __waf_unavailable: true } when rules cannot be loaded and
// no cached copy exists. evaluateInlineEdgeWaf fails closed (503) in that case when enabled.
async function loadEdgeWafManifest() {
  const now = Date.now();
  if (WAF_CACHE.data && WAF_CACHE.expiresAt > now) return WAF_CACHE.data;
  let unavailable = false;
  try {
    const res = await fetch(FLAGS_API_BASE + "/api/v1/waf/" + MANIFEST.project_id + "/manifest.json", { method: "GET" });
    if (res.ok) {
      const data = await res.json();
      WAF_CACHE = { expiresAt: now + 15000, data };
      return data;
    }
    if (res.status === 503) unavailable = true;
  } catch (_) {}
  // Serve the last known good manifest (stale) when available.
  if (WAF_CACHE.data) return WAF_CACHE.data;
  if (unavailable || EDGE_WAF_FAIL_CLOSED) return { __waf_unavailable: true };
  return null;
}

function matchEdgeRule(rule, ip, country, method, pathname, ua) {
  const f = (rule.match_field || "").toLowerCase();
  const op = (rule.match_op || "").toLowerCase();
  const val = String(rule.match_value || "");
  if (!val) return false;
  let target = pathname;
  if (f === "ip") target = ip;
  else if (f === "country") target = country;
  else if (f === "method") target = method;
  else if (f === "user_agent") target = ua;
  if (op === "equals") return target === val;
  if (op === "prefix") return target.startsWith(val);
  if (op === "contains") return target.toLowerCase().includes(val.toLowerCase());
  if (op === "regex") {
    try { return new RegExp(val).test(target); } catch (_) { return false; }
  }
  return false;
}

// Upgrade 27: isolate-scoped sliding-window rate limiter (bounded to 5,000 keys, oldest-key eviction).
const EDGE_WAF_RATE_MAX_KEYS = 5000;
const EDGE_WAF_RATE_WINDOWS = new Map();
const EDGE_WAF_DECISIONS = new WeakMap();

function edgeWafSlidingWindowAllow(key, limit, windowMs) {
  const now = Date.now();
  const cutoff = now - windowMs;
  const prev = EDGE_WAF_RATE_WINDOWS.get(key);
  const kept = [];
  if (Array.isArray(prev)) {
    for (let i = 0; i < prev.length; i++) {
      if (prev[i] > cutoff) kept.push(prev[i]);
    }
  }
  if (kept.length >= limit) {
    EDGE_WAF_RATE_WINDOWS.delete(key);
    EDGE_WAF_RATE_WINDOWS.set(key, kept);
    let retryAfter = Math.ceil((kept[0] + windowMs - now) / 1000);
    if (!Number.isFinite(retryAfter) || retryAfter < 1) retryAfter = 1;
    return { allowed: false, limit: limit, remaining: 0, retryAfter: retryAfter };
  }
  kept.push(now);
  // Re-insert so Map iteration order tracks recency; the first key is the oldest.
  EDGE_WAF_RATE_WINDOWS.delete(key);
  EDGE_WAF_RATE_WINDOWS.set(key, kept);
  if (EDGE_WAF_RATE_WINDOWS.size > EDGE_WAF_RATE_MAX_KEYS) {
    // Opportunistically drop fully expired windows first, then evict oldest keys.
    for (const [k, ts] of EDGE_WAF_RATE_WINDOWS) {
      if (EDGE_WAF_RATE_WINDOWS.size <= EDGE_WAF_RATE_MAX_KEYS) break;
      if (k !== key && (!ts.length || ts[ts.length - 1] <= cutoff)) EDGE_WAF_RATE_WINDOWS.delete(k);
    }
    while (EDGE_WAF_RATE_WINDOWS.size > EDGE_WAF_RATE_MAX_KEYS) {
      const oldestKey = EDGE_WAF_RATE_WINDOWS.keys().next().value;
      if (oldestKey === undefined || oldestKey === key) break;
      EDGE_WAF_RATE_WINDOWS.delete(oldestKey);
    }
  }
  return { allowed: true, limit: limit, remaining: Math.max(0, limit - kept.length), retryAfter: Math.max(1, Math.ceil(windowMs / 1000)) };
}

function edgeWafRateLimitedResponse(ruleName, rl) {
  return new Response(JSON.stringify({ error: "waf_rate_limited", rule: ruleName, retry_after: rl.retryAfter }), {
    status: 429,
    headers: {
      "Content-Type": "application/json",
      "Retry-After": String(rl.retryAfter),
      "X-RateLimit-Limit": String(rl.limit),
      "X-RateLimit-Remaining": "0",
      "X-PopDeploy-WAF-Action": "rate_limited",
      "Cache-Control": "no-store",
    },
  });
}

function applyEdgeWafDecisionHeaders(response, decision) {
  if (!decision || !response || (!decision.logged && decision.rlLimit === null)) return response;
  const headers = new Headers(response.headers);
  if (decision.logged) headers.set("X-PopDeploy-WAF-Action", "logged");
  if (decision.rlLimit !== null) {
    headers.set("X-RateLimit-Limit", String(decision.rlLimit));
    headers.set("X-RateLimit-Remaining", String(decision.rlRemaining === null ? 0 : decision.rlRemaining));
  }
  return new Response(response.body, { status: response.status, statusText: response.statusText, headers });
}

// evaluateInlineEdgeWaf mirrors the control-plane 8-step WAF pipeline inline at the edge.
// Returns { block: Response|null, logged: boolean, rlLimit, rlRemaining }.
async function evaluateInlineEdgeWaf(request, pathname) {
  const decision = { block: null, logged: false, rlLimit: null, rlRemaining: null };
  const manifest = await loadEdgeWafManifest();
  if (manifest && manifest.__waf_unavailable) {
    decision.block = new Response(JSON.stringify({ error: "waf_rules_unavailable", message: "WAF rules could not be loaded; request blocked (fail closed)" }), {
      status: 503,
      headers: { "Content-Type": "application/json", "Retry-After": "5", "Cache-Control": "no-store", "X-PopDeploy-WAF-Action": "fail_closed" },
    });
    return decision;
  }
  if (!manifest || !manifest.policy || !manifest.policy.enabled) return decision;
  const p = manifest.policy;
  const monitor = String(p.mode || "enforce").toLowerCase() === "monitor";
  const ip = (request.headers.get("CF-Connecting-IP") || "").trim() || "0.0.0.0";
  const country = (request.headers.get("CF-IPCountry") || "ZZ").trim().toUpperCase();
  const ua = (request.headers.get("User-Agent") || "").trim();
  const method = (request.method || "GET").toUpperCase();
  const projectKey = MANIFEST.project_id || "";

  // In monitor mode a would-be block/challenge/rate-limit is logged and allowed through.
  const deny = (resp) => {
    if (monitor) decision.logged = true;
    else decision.block = resp;
    return decision;
  };

  if (Array.isArray(p.allowed_ips) && ip && p.allowed_ips.includes(ip)) return decision;
  if (Array.isArray(p.blocked_ips) && ip && p.blocked_ips.includes(ip)) {
    return deny(new Response(JSON.stringify({ error: "waf_blocked", rule: "ip-blocklist" }), { status: 403, headers: { "Content-Type": "application/json", "X-PopDeploy-WAF-Action": "blocked" } }));
  }
  if (Array.isArray(p.blocked_countries) && p.blocked_countries.includes(country)) {
    return deny(new Response(JSON.stringify({ error: "waf_blocked", rule: "geo-shield", country }), { status: 403, headers: { "Content-Type": "application/json", "X-PopDeploy-WAF-Action": "blocked" } }));
  }
  if (p.block_known_bots && ua && BAD_BOT_SIGS.some((sig) => ua.toLowerCase().includes(sig))) {
    const action = p.turnstile_challenge_enabled ? "challenged" : "blocked";
    return deny(new Response(JSON.stringify({ error: "waf_" + action, rule: "bot-shield", challenge: p.turnstile_challenge_enabled ? { provider: "cloudflare-turnstile", mode: "managed" } : null }), { status: 403, headers: { "Content-Type": "application/json", "X-PopDeploy-WAF-Action": action } }));
  }

  const rules = Array.isArray(manifest.rules) ? manifest.rules.slice() : [];
  rules.sort((a, b) => (Number(a && a.priority) || 0) - (Number(b && b.priority) || 0));
  for (const r of rules) {
    if (!r || !r.enabled) continue;
    if (!matchEdgeRule(r, ip, country, method, pathname, ua)) continue;
    const act = (r.action || "").toLowerCase();
    if (act === "allow") return decision;
    if (act === "log") {
      decision.logged = true;
      return decision;
    }
    if (act === "block" || act === "challenge") {
      const lbl = act === "challenge" ? "challenged" : "blocked";
      return deny(new Response(JSON.stringify({ error: "waf_" + lbl, rule: r.name }), { status: 403, headers: { "Content-Type": "application/json", "X-PopDeploy-WAF-Action": lbl } }));
    }
    if (act === "rate_limit") {
      let rpm = Number(r.rate_limit_rpm) || 0;
      if (rpm <= 0) rpm = Number(p.rate_limit_requests) || 0;
      if (rpm > 0) {
        const rl = edgeWafSlidingWindowAllow("rule:" + projectKey + ":" + (r.id || r.name || "") + ":" + ip, rpm, 60000);
        if (!rl.allowed) {
          decision.rlLimit = rl.limit;
          decision.rlRemaining = 0;
          return deny(edgeWafRateLimitedResponse(r.name || "rate-limit-rule", rl));
        }
        decision.rlLimit = rl.limit;
        decision.rlRemaining = rl.remaining;
      }
    }
  }

  const globalLimit = Number(p.rate_limit_requests) || 0;
  const globalWindow = Number(p.rate_limit_window_seconds) || 0;
  if (globalLimit > 0 && globalWindow > 0) {
    const rl = edgeWafSlidingWindowAllow("global:" + projectKey + ":" + ip, globalLimit, globalWindow * 1000);
    decision.rlLimit = rl.limit;
    decision.rlRemaining = rl.remaining;
    if (!rl.allowed) {
      return deny(edgeWafRateLimitedResponse("sliding-window-rate-limit", rl));
    }
  }
  return decision;
}

const edgeRouter = {
  async fetch(request, env) {
    const url = new URL(request.url);
    let pathname = url.pathname || "/";

    if (pathname === "/_popdeploy/manifest") {
      const headers = new Headers({ "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
      applyHeaders(headers, pathname);
      return new Response(JSON.stringify({ ok: true, manifest: MANIFEST, analytics: ANALYTICS, paths: Object.keys(ASSETS) }), { status: 200, headers });
    }

    if (pathname.startsWith("/_popdeploy/img/")) {
      if (request.method === "OPTIONS") {
        return new Response(null, { status: 204, headers: { "Access-Control-Allow-Origin": "*", "Access-Control-Allow-Methods": "GET, OPTIONS", "Access-Control-Allow-Headers": "Accept, If-None-Match" } });
      }
      const rest = pathname.slice("/_popdeploy/img/".length);
      const target = FLAGS_API_BASE + "/api/v1/img/" + MANIFEST.project_id + "/" + rest + (url.search || "");
      const fwd = new Headers();
      const accept = request.headers.get("Accept");
      if (accept) fwd.set("Accept", accept);
      const inm = request.headers.get("If-None-Match");
      if (inm) fwd.set("If-None-Match", inm);
      const upstream = await fetch(target, { method: "GET", headers: fwd });
      const outHeaders = new Headers();
      for (const hName of ["Content-Type", "Cache-Control", "ETag", "X-PopDeploy-Image-Cache", "X-PopDeploy-Original-Bytes", "X-PopDeploy-Transformed-Bytes", "X-PopDeploy-Width", "X-PopDeploy-Height"]) {
        const v = upstream.headers.get(hName);
        if (v) outHeaders.set(hName, v);
      }
      outHeaders.set("Access-Control-Allow-Origin", "*");
      return new Response(upstream.body, { status: upstream.status, headers: outHeaders });
    }

    if (pathname === "/_popdeploy/waf") {
      if (request.method === "OPTIONS") {
        return new Response(null, { status: 204, headers: { "Access-Control-Allow-Origin": "*", "Access-Control-Allow-Methods": "GET, POST, OPTIONS", "Access-Control-Allow-Headers": "Content-Type, X-PopDeploy-Key" } });
      }
      const target = request.method === "POST"
        ? FLAGS_API_BASE + "/api/v1/waf/" + MANIFEST.project_id + "/evaluate"
        : FLAGS_API_BASE + "/api/v1/waf/" + MANIFEST.project_id + "/manifest.json";
      const fwd = new Headers({ "Content-Type": "application/json" });
      const cc = request.headers.get("CF-IPCountry");
      if (cc) fwd.set("CF-IPCountry", cc);
      const cip = request.headers.get("CF-Connecting-IP");
      if (cip) fwd.set("CF-Connecting-IP", cip);
      const upstream = await fetch(target, { method: request.method === "POST" ? "POST" : "GET", headers: fwd, body: request.method === "POST" ? request.body : undefined });
      return new Response(upstream.body, { status: upstream.status, headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": request.method === "POST" ? "no-store" : "public, max-age=15", "Access-Control-Allow-Origin": "*" } });
    }

    if (pathname === "/_popdeploy/flags") {
      if (request.method === "OPTIONS") {
        return new Response(null, { status: 204, headers: { "Access-Control-Allow-Origin": "*", "Access-Control-Allow-Methods": "GET, POST, OPTIONS", "Access-Control-Allow-Headers": "Content-Type" } });
      }
      const target = request.method === "POST"
        ? FLAGS_API_BASE + "/api/v1/flags/" + MANIFEST.project_id + "/evaluate"
        : FLAGS_API_BASE + "/api/v1/flags/" + MANIFEST.project_id + "/manifest.json";
      const fwd = new Headers({ "Content-Type": "application/json" });
      const cc = request.headers.get("CF-IPCountry");
      if (cc) fwd.set("CF-IPCountry", cc);
      const upstream = await fetch(target, { method: request.method === "POST" ? "POST" : "GET", headers: fwd, body: request.method === "POST" ? request.body : undefined });
      return new Response(upstream.body, { status: upstream.status, headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": request.method === "POST" ? "no-store" : "public, max-age=15" } });
    }

    if (pathname === "/_popdeploy/beacon.js") {
      const headers = new Headers({
        "Content-Type": "application/javascript; charset=utf-8",
        "Cache-Control": "public, max-age=3600",
        "Access-Control-Allow-Origin": "*",
      });
      return new Response(BEACON_JS || "/* PopDeploy Analytics inactive */", { status: 200, headers });
    }

    if (pathname === "/_popdeploy/collect") {
      if (request.method === "OPTIONS") {
        return new Response(null, {
          status: 204,
          headers: {
            "Access-Control-Allow-Origin": "*",
            "Access-Control-Allow-Methods": "POST, OPTIONS",
            "Access-Control-Allow-Headers": "Content-Type",
          },
        });
      }
      if (!ANALYTICS.collect_url) {
        return new Response(JSON.stringify({ accepted: false }), { status: 202, headers: { "Content-Type": "application/json" } });
      }
      const fwdHeaders = new Headers({ "Content-Type": "application/json" });
      const cc = request.headers.get("CF-IPCountry");
      if (cc) fwdHeaders.set("CF-IPCountry", cc);
      const ua = request.headers.get("User-Agent");
      if (ua) fwdHeaders.set("User-Agent", ua);
      const ip = request.headers.get("CF-Connecting-IP");
      if (ip) fwdHeaders.set("CF-Connecting-IP", ip);
      const upstream = await fetch(ANALYTICS.collect_url, { method: "POST", headers: fwdHeaders, body: request.body });
      return new Response(upstream.body, { status: upstream.status, headers: { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" } });
    }

    // 0. Inline Edge WAF Shield (cached /api/v1/waf/{projectId}/manifest.json) + Upgrade 27 sliding-window 429s
    if (FLAGS_API_BASE && !pathname.startsWith("/_popdeploy/")) {
      const wafDecision = await evaluateInlineEdgeWaf(request, pathname);
      EDGE_WAF_DECISIONS.set(request, wafDecision);
      if (wafDecision && wafDecision.block) return wafDecision.block;
    }

    // 1. Evaluate redirects
    for (const r of RULES) {
      if (r.type !== "redirect") continue;
      const m = matchPattern(r.source, pathname);
      if (m.matched && r.destination) {
        const target = r.destination.replace("$1", m.splat);
        const location = target.startsWith("http://") || target.startsWith("https://") ? target : new URL(target, url.origin).toString();
        const headers = new Headers({ Location: location });
        applyHeaders(headers, pathname);
        return new Response(null, { status: r.status_code || 301, headers });
      }
    }

    // 2. Evaluate rewrites
    for (const r of RULES) {
      if (r.type !== "rewrite") continue;
      const m = matchPattern(r.source, pathname);
      if (m.matched && r.destination) {
        pathname = r.destination.replace("$1", m.splat);
        break;
      }
    }

    // 3. Exact static file match
    const candidates = [pathname];
    if (pathname === "/") candidates.unshift("/index.html");
    else if (pathname.endsWith("/")) candidates.push(pathname + "index.html");
    else if (!pathname.split("/").pop().includes(".")) candidates.push(pathname + "/index.html", pathname + ".html");

    for (const cand of candidates) {
      if (Object.prototype.hasOwnProperty.call(ASSETS, cand)) {
        return serveAsset(cand, ASSETS[cand], request, env, pathname);
      }
    }

    // 4. SPA fallback to /index.html for non-asset routes
    const lastSeg = pathname.split("/").pop() || "";
    if (MANIFEST.spa_fallback && !lastSeg.includes(".") && Object.prototype.hasOwnProperty.call(ASSETS, "/index.html")) {
      return serveAsset("/index.html", ASSETS["/index.html"], request, env, pathname);
    }

    const notFoundHeaders = new Headers({ "Content-Type": "text/plain; charset=utf-8" });
    applyHeaders(notFoundHeaders, pathname);
    return new Response("Not Found", { status: 404, headers: notFoundHeaders });
  }
};

export default {
  async fetch(request, env, ctx) {
    const response = await edgeRouter.fetch(request, env, ctx);
    const decision = EDGE_WAF_DECISIONS.get(request) || null;
    EDGE_WAF_DECISIONS.delete(request);
    if (decision && decision.block) return response;
    return applyEdgeWafDecisionHeaders(response, decision);
  }
};
`, manifest.ID, string(metaJSON), string(assetsJSON), string(rulesJSON), string(analyticsJSON), string(beaconJSON), string(flagsBaseJSON), strconv.FormatBool(waf.FailClosed()))

	return []byte(script)
}

func isTextContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "text/") ||
		strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "json") ||
		strings.Contains(ct, "xml") ||
		strings.Contains(ct, "svg")
}
