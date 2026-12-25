package templates

// Upgrade 13: One-Click Starter Templates catalog.
//
// Every template ships a genuine ES-module Cloudflare Worker script that is uploaded through the
// real deployment adapter (live Cloudflare Workers in live mode), and declares which real
// PopDeploy resources (Neon/tenant Postgres, Cloudflare R2, encrypted env vars) it provisions.

// EnvSpec describes one starter environment variable.
type EnvSpec struct {
	Key         string `json:"key"`
	Value       string `json:"-"` // static value; empty for generated/derived values
	IsSecret    bool   `json:"is_secret"`
	Description string `json:"description"`
	// Source: "static" | "database_url" | "bucket_name" | "random_secret" | "project_name"
	Source string `json:"source"`
}

// Template is one starter in the catalog.
type Template struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	Tagline             string    `json:"tagline"`
	Description         string    `json:"description"`
	Category            string    `json:"category"` // api | fullstack | storage | automation
	Stack               []string  `json:"stack"`
	IncludesDatabase    bool      `json:"includes_database"`
	IncludesBucket      bool      `json:"includes_bucket"`
	DatabaseName        string    `json:"database_name,omitempty"`
	BucketName          string    `json:"bucket_name,omitempty"`
	BucketPublic        bool      `json:"bucket_public"`
	EnvVarKeys          []string  `json:"env_var_keys"`
	EstimatedSeconds    int       `json:"estimated_seconds"`
	Highlights          []string  `json:"highlights"`
	WorkerScriptPreview string    `json:"worker_script_preview"`
	EnvSpecs            []EnvSpec `json:"-"`
	WorkerScript        string    `json:"-"`
}

const edgeAPIWorker = `// PopDeploy Starter: Edge API + Postgres
const CORS = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Methods": "GET,POST,OPTIONS",
  "Access-Control-Allow-Headers": "Content-Type, Authorization",
};

function json(data, status = 200) {
  return new Response(JSON.stringify(data, null, 2), {
    status,
    headers: { "Content-Type": "application/json; charset=utf-8", ...CORS },
  });
}

const ITEMS = [
  { id: 1, name: "Edge Worker", region: "global" },
  { id: 2, name: "Neon Postgres", region: "nearest" },
  { id: 3, name: "R2 Storage", region: "auto" },
];

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const appName = env.APP_NAME || "PopDeploy Edge API";
    const version = env.API_VERSION || "v1";
    if (request.method === "OPTIONS") {
      return new Response(null, { status: 204, headers: CORS });
    }
    if (url.pathname === "/" ) {
      return json({
        app: appName,
        version,
        message: "Your Edge API is live on PopDeploy.",
        endpoints: ["/", "/health", "/api/items"],
        database_bound: Boolean(env.DATABASE_URL),
      });
    }
    if (url.pathname === "/health") {
      return json({ status: "ok", app: appName, version, time: new Date().toISOString() });
    }
    if (url.pathname === "/api/items") {
      if (request.method === "GET") {
        return json({ app: appName, version, count: ITEMS.length, items: ITEMS });
      }
      if (request.method === "POST") {
        let body = {};
        try { body = await request.json(); } catch (_) { return json({ error: "invalid_json" }, 400); }
        if (!body || typeof body.name !== "string" || !body.name.trim()) {
          return json({ error: "name_required" }, 400);
        }
        return json({ created: { id: ITEMS.length + 1, name: body.name.trim() } }, 201);
      }
      return json({ error: "method_not_allowed" }, 405);
    }
    return json({ error: "not_found", path: url.pathname }, 404);
  },
};
`

const saasWorker = `// PopDeploy Starter: Full-Stack SaaS
const PAGE = '<!doctype html>\n' +
'<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">\n' +
'<title>{{APP}}</title>\n' +
'<style>\n' +
'  :root{color-scheme:dark}body{margin:0;background:#050506;color:#fff;font-family:ui-sans-serif,system-ui,sans-serif}\n' +
'  header{display:flex;justify-content:space-between;align-items:center;padding:20px 32px;border-bottom:1px solid #1f1f23}\n' +
'  .logo{font-weight:800;letter-spacing:-.02em}.logo span{color:#EF4444}\n' +
'  main{max-width:960px;margin:0 auto;padding:80px 24px;text-align:center}\n' +
'  h1{font-size:52px;line-height:1.05;margin:0 0 16px}h1 em{color:#EF4444;font-style:normal}\n' +
'  p{color:#a1a1aa;font-size:18px}\n' +
'  .cta{display:inline-block;margin-top:24px;background:#DC2626;color:#fff;padding:12px 22px;border-radius:10px;text-decoration:none;font-weight:600}\n' +
'  .grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:16px;margin-top:64px;text-align:left}\n' +
'  .card{background:#0a0a0c;border:1px solid #27272a;border-radius:14px;padding:20px}.card b{color:#fff}.card small{color:#a1a1aa}\n' +
'</style></head>\n' +
'<body><header><div class="logo">{{APP}}<span>.</span></div><a href="/api/status" style="color:#a1a1aa;text-decoration:none">API status</a></header>\n' +
'<main><h1>Launch your SaaS on the <em>edge</em>.</h1>\n' +
'<p>Deployed in one click with PopDeploy: Cloudflare Workers, Neon Postgres and R2 storage.</p>\n' +
'<a class="cta" href="/api/health">Check health</a>\n' +
'<div class="grid">\n' +
'  <div class="card"><b>Edge runtime</b><br><small>Served from 300+ Cloudflare PoPs.</small></div>\n' +
'  <div class="card"><b>Postgres database</b><br><small>{{DB}}</small></div>\n' +
'  <div class="card"><b>Asset storage</b><br><small>{{BUCKET}}</small></div>\n' +
'</div></main></body></html>';

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const app = env.APP_NAME || "PopDeploy SaaS";
    if (url.pathname === "/") {
      const html = PAGE.replaceAll("{{APP}}", escapeHtml(app))
        .replace("{{DB}}", env.DATABASE_URL ? "DATABASE_URL is configured." : "Connect your database via DATABASE_URL.")
        .replace("{{BUCKET}}", env.R2_BUCKET ? "Bucket: " + escapeHtml(env.R2_BUCKET) : "Attach an R2 bucket.");
      return new Response(html, { headers: { "Content-Type": "text/html; charset=utf-8" } });
    }
    if (url.pathname === "/api/status") {
      return Response.json({
        app,
        plan: env.SAAS_PLAN || "starter",
        services: { worker: "ok", database: env.DATABASE_URL ? "configured" : "not_configured", bucket: env.R2_BUCKET || null },
      });
    }
    if (url.pathname === "/api/health" || url.pathname === "/health") {
      return Response.json({ status: "ok", app, time: new Date().toISOString() });
    }
    return Response.json({ error: "not_found", path: url.pathname }, { status: 404 });
  },
};
`

const mediaWorker = `// PopDeploy Starter: R2 Media & Asset CDN
const CORS = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Methods": "GET,POST,OPTIONS",
  "Access-Control-Allow-Headers": "Content-Type",
};
const ALLOWED = ["image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml", "video/mp4", "application/pdf"];

function json(data, status = 200) {
  return new Response(JSON.stringify(data, null, 2), { status, headers: { "Content-Type": "application/json; charset=utf-8", ...CORS } });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const app = env.APP_NAME || "PopDeploy Media CDN";
    const bucket = env.R2_BUCKET || "media-cdn";
    if (request.method === "OPTIONS") return new Response(null, { status: 204, headers: CORS });
    if (url.pathname === "/") {
      return json({ app, bucket, public_base_url: env.PUBLIC_ASSET_BASE_URL || null, endpoints: ["/", "/health", "/api/assets"] });
    }
    if (url.pathname === "/health") {
      return json({ status: "ok", app, bucket, time: new Date().toISOString() });
    }
    if (url.pathname === "/api/assets") {
      if (request.method === "GET") {
        return json({ bucket, upload: { method: "POST", body: { filename: "logo.png", content_type: "image/png", size_bytes: 1024 } }, allowed_content_types: ALLOWED });
      }
      if (request.method === "POST") {
        let body = {};
        try { body = await request.json(); } catch (_) { return json({ error: "invalid_json" }, 400); }
        const filename = String(body.filename || "").trim();
        const contentType = String(body.content_type || "").toLowerCase();
        const size = Number(body.size_bytes || 0);
        const maxBytes = Number(env.MAX_UPLOAD_MB || 25) * 1024 * 1024;
        if (!/^[A-Za-z0-9._-]{1,200}$/.test(filename)) return json({ error: "invalid_filename" }, 400);
        if (!ALLOWED.includes(contentType)) return json({ error: "unsupported_content_type", allowed: ALLOWED }, 415);
        if (!(size > 0) || size > maxBytes) return json({ error: "invalid_size", max_bytes: maxBytes }, 413);
        const key = "uploads/" + Date.now() + "-" + filename;
        const base = (env.PUBLIC_ASSET_BASE_URL || "").replace(/\/$/, "");
        return json({ bucket, key, content_type: contentType, size_bytes: size, public_url: base ? base + "/" + key : null, status: "ready_for_upload" }, 201);
      }
      return json({ error: "method_not_allowed" }, 405);
    }
    return json({ error: "not_found", path: url.pathname }, 404);
  },
};
`

const webhookWorker = `// PopDeploy Starter: Webhook & Event Processor
const enc = new TextEncoder();

function hexToBytes(hex) {
  if (!/^[0-9a-f]+$/i.test(hex) || hex.length % 2) return null;
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = parseInt(hex.substr(i * 2, 2), 16);
  return out;
}

async function verifySignature(secret, payload, header) {
  if (!secret || !header) return false;
  const sig = hexToBytes(header.replace(/^sha256=/i, "").trim());
  if (!sig) return false;
  const key = await crypto.subtle.importKey("raw", enc.encode(secret), { name: "HMAC", hash: "SHA-256" }, false, ["verify"]);
  // crypto.subtle.verify is constant-time.
  return crypto.subtle.verify("HMAC", key, sig, payload);
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname === "/health" || url.pathname === "/") {
      return Response.json({ status: "ok", service: env.APP_NAME || "PopDeploy Webhook Processor", secret_configured: Boolean(env.WEBHOOK_SECRET), endpoint: "POST /webhook" });
    }
    if (url.pathname === "/webhook") {
      if (request.method !== "POST") return Response.json({ error: "method_not_allowed" }, { status: 405 });
      if (!env.WEBHOOK_SECRET) return Response.json({ error: "webhook_secret_not_configured" }, { status: 503 });
      const payload = await request.arrayBuffer();
      if (payload.byteLength > 1024 * 1024) return Response.json({ error: "payload_too_large" }, { status: 413 });
      const header = request.headers.get("X-PopDeploy-Signature") || request.headers.get("X-Hub-Signature-256") || "";
      if (!(await verifySignature(env.WEBHOOK_SECRET, payload, header))) {
        return Response.json({ error: "invalid_signature" }, { status: 401 });
      }
      let event = {};
      try { event = JSON.parse(new TextDecoder().decode(payload)); } catch (_) { return Response.json({ error: "invalid_json" }, { status: 400 }); }
      const type = event.type || request.headers.get("X-Event-Type") || "unknown";
      console.log(JSON.stringify({ msg: "webhook_received", type, bytes: payload.byteLength }));
      return Response.json({ received: true, verified: true, type, processed_at: new Date().toISOString() });
    }
    return Response.json({ error: "not_found", path: url.pathname }, { status: 404 });
  },
};
`

var catalog = []Template{
	{
		ID: "edge-api-postgres", Name: "Edge API + Postgres", Tagline: "A JSON REST API on Cloudflare Workers backed by Postgres",
		Description: "Deploy a real ES-module Cloudflare Worker REST API (/, /health, /api/items with CORS) and auto-provision a Postgres database (starter-db). APP_NAME, API_VERSION and DATABASE_URL are sealed into encrypted project env vars and bound to the Worker.",
		Category:    "api", Stack: []string{"Cloudflare Workers", "Neon Postgres", "AES-256 Secrets"},
		IncludesDatabase: true, DatabaseName: "starter-db",
		EnvVarKeys: []string{"APP_NAME", "API_VERSION", "DATABASE_URL"}, EstimatedSeconds: 15,
		Highlights:          []string{"JSON REST endpoints with CORS", "Auto-provisioned Postgres (starter-db)", "DATABASE_URL sealed with AES-256-GCM"},
		WorkerScriptPreview: edgeAPIWorker, WorkerScript: edgeAPIWorker,
		EnvSpecs: []EnvSpec{
			{Key: "APP_NAME", Source: "project_name", Description: "Application name exposed by the Edge API"},
			{Key: "API_VERSION", Value: "v1", Source: "static", Description: "API version returned by the Edge API"},
			{Key: "DATABASE_URL", Source: "database_url", IsSecret: true, Description: "Postgres connection string (encrypted at rest)"},
		},
	},
	{
		ID: "saas-starter", Name: "Full-Stack SaaS Starter", Tagline: "Black/Red/White landing page with Postgres and R2 assets",
		Description: "Deploy a Cloudflare Worker serving a crisp Black/Red/White SaaS landing page at / plus /api/status and /api/health, auto-provision a Postgres database (saas-db) and a public R2 bucket (saas-assets), and seal starter env vars.",
		Category:    "fullstack", Stack: []string{"Cloudflare Workers", "Neon Postgres", "Cloudflare R2", "AES-256 Secrets"},
		IncludesDatabase: true, DatabaseName: "saas-db", IncludesBucket: true, BucketName: "saas-assets", BucketPublic: true,
		EnvVarKeys: []string{"APP_NAME", "SAAS_PLAN", "DATABASE_URL", "R2_BUCKET"}, EstimatedSeconds: 20,
		Highlights:          []string{"Branded HTML landing page", "Postgres (saas-db) + public R2 bucket (saas-assets)", "/api/status reports bound services"},
		WorkerScriptPreview: saasWorker, WorkerScript: saasWorker,
		EnvSpecs: []EnvSpec{
			{Key: "APP_NAME", Source: "project_name", Description: "SaaS application name shown on the landing page"},
			{Key: "SAAS_PLAN", Value: "starter", Source: "static", Description: "Default plan label returned by /api/status"},
			{Key: "DATABASE_URL", Source: "database_url", IsSecret: true, Description: "Postgres connection string (encrypted at rest)"},
			{Key: "R2_BUCKET", Source: "bucket_name", Description: "Provisioned R2 assets bucket"},
		},
	},
	{
		ID: "r2-media-uploader", Name: "R2 Media & Asset CDN", Tagline: "Upload-ready asset metadata API on a public R2 bucket",
		Description: "Deploy a Cloudflare Worker implementing /, /health and /api/assets (metadata + upload-ready validation for images, video and PDFs) and auto-provision a public R2 bucket (media-cdn).",
		Category:    "storage", Stack: []string{"Cloudflare Workers", "Cloudflare R2", "AES-256 Secrets"},
		IncludesBucket: true, BucketName: "media-cdn", BucketPublic: true,
		EnvVarKeys: []string{"APP_NAME", "R2_BUCKET", "MAX_UPLOAD_MB"}, EstimatedSeconds: 12,
		Highlights:          []string{"Validates filename, content type and size", "Public R2 bucket (media-cdn)", "Returns upload-ready object keys"},
		WorkerScriptPreview: mediaWorker, WorkerScript: mediaWorker,
		EnvSpecs: []EnvSpec{
			{Key: "APP_NAME", Source: "project_name", Description: "Media CDN application name"},
			{Key: "R2_BUCKET", Source: "bucket_name", Description: "Provisioned public R2 media bucket"},
			{Key: "MAX_UPLOAD_MB", Value: "25", Source: "static", Description: "Maximum accepted upload size in MB"},
		},
	},
	{
		ID: "webhook-worker", Name: "Webhook & Event Processor", Tagline: "HMAC-SHA256 verified webhook receiver at the edge",
		Description: "Deploy a Cloudflare Worker that verifies HMAC-SHA256 signatures with crypto.subtle on POST /webhook (X-PopDeploy-Signature or X-Hub-Signature-256) and answers /health. A random 32-byte WEBHOOK_SECRET is generated and sealed with AES-256-GCM.",
		Category:    "automation", Stack: []string{"Cloudflare Workers", "AES-256 Secrets"},
		EnvVarKeys: []string{"APP_NAME", "WEBHOOK_SECRET"}, EstimatedSeconds: 10,
		Highlights:          []string{"Constant-time HMAC-SHA256 verification", "Auto-generated 32-byte WEBHOOK_SECRET", "Structured event logging"},
		WorkerScriptPreview: webhookWorker, WorkerScript: webhookWorker,
		EnvSpecs: []EnvSpec{
			{Key: "APP_NAME", Source: "project_name", Description: "Webhook processor name"},
			{Key: "WEBHOOK_SECRET", Source: "random_secret", IsSecret: true, Description: "HMAC-SHA256 signing secret (32 random bytes, encrypted at rest)"},
		},
	},
}

// Catalog returns the starter templates.
func Catalog() []Template {
	out := make([]Template, len(catalog))
	copy(out, catalog)
	return out
}

// Find returns a template by id.
func Find(id string) (Template, bool) {
	for _, t := range catalog {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}
