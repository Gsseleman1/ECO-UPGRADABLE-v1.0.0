package sites

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/eco-upgradable/control-plane/internal/domain"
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

// GenerateEdgeRouterWorker emits a self-contained ES-module Cloudflare Worker that serves
// multi-file static/SPA/SSR bundles with redirects, rewrites, ETag 304, R2/inline fallback,
// SPA /index.html routing, custom response headers, and /_popdeploy/manifest health metadata.
func GenerateEdgeRouterWorker(manifest domain.SiteAssetManifest, rules []domain.SiteRoutingRule, inlineAssets map[string][]byte) []byte {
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

	script := fmt.Sprintf(`// PopDeploy Edge Asset CDN Router Worker (Manifest: %s)
const MANIFEST = %s;
const ASSETS = %s;
const RULES = %s;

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

async function serveAsset(assetPath, asset, request, env, pathname) {
  const headers = new Headers();
  headers.set("Content-Type", asset.ct || "application/octet-stream");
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
      return new Response(obj.body, { status: 200, headers });
    }
  }

  headers.set("X-PopDeploy-Cache", "EDGE-INLINE");
  if (asset.enc === "base64") {
    return new Response(decodeBase64(asset.body || ""), { status: 200, headers });
  }
  return new Response(asset.body || "", { status: 200, headers });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    let pathname = url.pathname || "/";

    if (pathname === "/_popdeploy/manifest") {
      const headers = new Headers({ "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
      applyHeaders(headers, pathname);
      return new Response(JSON.stringify({ ok: true, manifest: MANIFEST, paths: Object.keys(ASSETS) }), { status: 200, headers });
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
`, manifest.ID, string(metaJSON), string(assetsJSON), string(rulesJSON))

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
