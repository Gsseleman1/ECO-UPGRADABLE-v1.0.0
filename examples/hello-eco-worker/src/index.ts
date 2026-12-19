/**
 * hello-eco-worker — minimal Cloudflare Worker starter for ECO UPGRADABLE.
 *
 * Routes:
 *   GET /          -> greeting JSON (uses the API_GREETING env var)
 *   GET /health    -> liveness JSON
 *   GET /api/info  -> app metadata (bindings, timestamp, region)
 *
 * Zero runtime dependencies; runs on the Workers runtime (and locally via
 * `wrangler dev` if you have Wrangler installed).
 */

export interface Env {
  /** Greeting text, provisioned with `eco-cli env set --key API_GREETING`. */
  API_GREETING?: string;
  /** Optional R2 bucket binding named in eco.json -> storage_buckets. */
  ASSETS?: { list?: () => Promise<unknown> };
  /** Optional deployment metadata injected by the platform. */
  ECO_REGION?: string;
  ECO_PROJECT_ID?: string;
}

interface Info {
  app: string;
  version: string;
  timestamp: string;
  region: string;
  project_id: string | null;
}

const APP_NAME = "hello-eco-worker";
const APP_VERSION = "0.9.0";

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body, null, 2) + "\n", {
    status,
    headers: {
      "content-type": "application/json; charset=utf-8",
      "cache-control": "no-store",
      "x-powered-by": "ECO UPGRADABLE",
    },
  });
}

function meta(env: Env, request: Request): Info {
  const colo = (request as Request & { cf?: { colo?: string } }).cf?.colo;
  return {
    app: APP_NAME,
    version: APP_VERSION,
    timestamp: new Date().toISOString(),
    region: env.ECO_REGION || colo || "global-edge",
    project_id: env.ECO_PROJECT_ID || null,
  };
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    const info = meta(env, request);

    switch (url.pathname) {
      case "/":
        return json({
          message: env.API_GREETING || "Hello from ECO UPGRADABLE!",
          greeting_source: env.API_GREETING ? "env:API_GREETING" : "default",
          routes: ["/", "/health", "/api/info"],
          ...info,
        });
      case "/health":
        return json({ status: "ok", ...info });
      case "/api/info":
        return json({
          ...info,
          bindings: {
            env_required: ["API_GREETING"],
            api_greeting_configured: typeof env.API_GREETING === "string",
            storage_buckets: ["assets"],
            assets_bound: !!env.ASSETS,
            databases: ["primary"],
          },
          runtime: "cloudflare-workers",
        });
      default:
        return json({ error: { code: "not_found", message: "no route for " + url.pathname } }, 404);
    }
  },
};
