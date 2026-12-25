export type GuideCategory =
  | "Core"
  | "Data & Storage"
  | "Edge & Routing"
  | "Operations & Security";

export interface TutorialStep {
  id: string;
  number: number;
  title: string;
  shortTitle: string;
  category: GuideCategory;
  href: string;
  ctaLabel: string;
  summary: string;
  howTo: [string, string, string];
  proTip: string;
  keywords: string[];
}

export interface FirstFiveMinutesItem {
  id: string;
  title: string;
  description: string;
  href: string;
  actionLabel: string;
  estimatedTime: string;
}

export const TOUR_OPEN_EVENT = "popdeploy:open-tour";
export const TOUR_LAUNCH_STORAGE_KEY = "popdeploy_launch_tour";
export const TOUR_COMPLETED_STEPS_KEY = "popdeploy.tour.completedSteps";
export const TOUR_FINISHED_KEY = "popdeploy.tour.completed";
export const GUIDE_CHECKLIST_KEY = "popdeploy.guide.checklist";

export const TUTORIAL_STEPS: TutorialStep[] = [
  {
    id: "overview",
    number: 1,
    title: "Welcome & Workspace Overview",
    shortTitle: "Overview",
    category: "Core",
    href: "/",
    ctaLabel: "Open Overview",
    summary:
      "Your command center for everything running on PopDeploy. Switch organizations and projects from the top bar, monitor live KPIs, and check platform health at a glance.",
    howTo: [
      "Use the Organization & Project switcher in the top-left bar to jump between workspaces or create a new project.",
      "Review the 4 live KPI cards for active Edge Deployments, Postgres 17 Databases, R2 Storage, and Edge Status.",
      "Open Quickstart or Guided Tour anytime from the Overview header whenever you want a refresher.",
    ],
    proTip:
      "PopDeploy isolates resources by Organization and enforces role-based access (Owner, Admin, Developer, Viewer) so teammates only see and change what they should.",
    keywords: ["overview", "workspace", "organization", "project", "roles", "dashboard", "kpi"],
  },
  {
    id: "deployments",
    number: 2,
    title: "Edge Deployments & GitHub Auto-Deploy",
    shortTitle: "Deployments",
    category: "Core",
    href: "/deployments",
    ctaLabel: "Open Deployments",
    summary:
      "Ship Cloudflare Workers globally in seconds. Trigger manual or bundle deployments, or connect your GitHub repository for automatic deploys on every git push and branch previews.",
    howTo: [
      "Click Trigger Deployment to ship a release immediately, or upload a Worker bundle from your laptop.",
      "Open the Git Auto-Deploy tab, enter your GitHub repo (owner/repo), and copy the unique Webhook URL and secret.",
      "Add the webhook in GitHub Settings → Webhooks, or click Simulate Git Push to test production and branch preview deploys.",
    ],
    proTip:
      "Pushes to your production branch update live traffic, while pushes to feature branches automatically spin up isolated Preview deployments with commit metadata.",
    keywords: ["deploy", "deployments", "worker", "github", "webhook", "auto-deploy", "branch", "preview", "git push"],
  },
  {
    id: "databases",
    number: 3,
    title: "Managed Postgres 17 Databases",
    shortTitle: "Databases",
    category: "Data & Storage",
    href: "/databases",
    ctaLabel: "Open Databases",
    summary:
      "Provision serverless Neon-backed Postgres 17 databases with one click, create instant copy-on-write branches for staging or testing, and reveal encrypted connection strings safely.",
    howTo: [
      "Click Provision Database, pick a name and region, and PopDeploy creates a ready-to-use Postgres 17 instance.",
      "Use Create Branch on any database to spin up an isolated staging or feature branch in seconds.",
      "Click Reveal Connection String to copy your encrypted DATABASE_URL for local development or Env Vars.",
    ],
    proTip:
      "Store your database URL inside Env Vars (encrypted with AES-256-GCM) so your Worker deployments always receive secrets securely without hardcoding them in Git.",
    keywords: ["database", "postgres", "neon", "sql", "branch", "connection string", "migrations"],
  },
  {
    id: "storage",
    number: 4,
    title: "Edge Object Storage (R2)",
    shortTitle: "Storage (R2)",
    category: "Data & Storage",
    href: "/storage",
    ctaLabel: "Open Storage",
    summary:
      "Store user uploads, images, backups, and static assets on Cloudflare R2 with zero egress fees. Manage bucket visibility, CORS rules, and live Cloudflare R2 synchronization.",
    howTo: [
      "Click Create Bucket to provision a new R2 bucket scoped to your active project.",
      "Configure CORS origins and public/private access policies directly from the bucket card.",
      "Use Sync R2 to pull live bucket metrics and verify alignment with your Cloudflare account.",
    ],
    proTip:
      "Pair private R2 buckets with signed URLs or a Cloudflare Worker proxy so sensitive user files are never exposed directly to the public internet.",
    keywords: ["storage", "r2", "bucket", "s3", "cors", "files", "uploads", "object"],
  },
  {
    id: "domains",
    number: 5,
    title: "Custom Domains & Worker Routing",
    shortTitle: "Domains",
    category: "Edge & Routing",
    href: "/domains",
    ctaLabel: "Open Domains",
    summary:
      "Attach your own domain (like app.yourdomain.com) with guided DNS verification, automatic SSL certificates, and one-click routing straight to your project's Cloudflare Worker.",
    howTo: [
      "Enter your hostname and click Add Domain to generate the required TXT verification and CNAME routing records.",
      "Add both records in your DNS provider (Cloudflare DNS recommended) and click Verify DNS.",
      "Once verified, click Bind to Worker to route live HTTPS traffic directly to your deployed Worker.",
    ],
    proTip:
      "Turn Cloudflare Proxy (orange cloud) off while verifying TXT records if your DNS provider warns about CNAME flattening, then verify and bind in one click.",
    keywords: ["domain", "custom domain", "dns", "txt", "cname", "ssl", "tls", "worker", "routing"],
  },
  {
    id: "observability",
    number: 6,
    title: "Live Worker Observability & Logs",
    shortTitle: "Observability",
    category: "Edge & Routing",
    href: "/observability",
    ctaLabel: "Open Observability",
    summary:
      "Watch your edge traffic in real time. Inspect Cloudflare GraphQL metrics over 1h, 24h, or 7d windows, search structured Worker logs, and run live edge probes with latency and cf-ray details.",
    howTo: [
      "Switch between 1h, 24h, and 7d time windows to inspect requests, error rates, and latency charts.",
      "Click Probe Live Worker to send a real HTTP health check and immediately capture status, latency, and cf-ray.",
      "Filter the live log stream by severity (Info, Warn, Error) or keyword, and toggle Auto-Refresh for live tailing.",
    ],
    proTip:
      "After every production deploy or domain bind, click Probe Live Worker once to confirm your edge endpoint returns HTTP 200 with low latency.",
    keywords: ["observability", "logs", "metrics", "analytics", "probe", "latency", "cf-ray", "monitoring"],
  },
  {
    id: "billing",
    number: 7,
    title: "Plan Quotas & Billing",
    shortTitle: "Billing & Quotas",
    category: "Operations & Security",
    href: "/billing",
    ctaLabel: "Open Billing",
    summary:
      "Stay in control of your resource limits with transparent free-tier guardrails, real-time quota usage bars, and seamless upgrades across Free, Pro, and Enterprise plans (USD & TZS).",
    howTo: [
      "Check the Plan Quotas & Guardrails card to see live usage across projects, databases, R2 buckets, domains, and daily deploys.",
      "Compare Free, Pro, and Enterprise tiers with instant USD and TZS pricing transparency.",
      "Upgrade your plan or manage payment methods anytime before hitting a free-tier limit.",
    ],
    proTip:
      "PopDeploy warns you visually before you hit a free-tier ceiling and returns clear quota_exceeded messages so nothing fails silently.",
    keywords: ["billing", "quotas", "free tier", "plan", "upgrade", "pricing", "usd", "tzs", "usage"],
  },
  {
    id: "settings",
    number: 8,
    title: "Production Hardening & Security Alerts",
    shortTitle: "Security & Settings",
    category: "Operations & Security",
    href: "/settings",
    ctaLabel: "Open Settings",
    summary:
      "Lock down your platform for real customers. Track your live 0–100 Production Readiness Score, configure security alert emails and webhooks, review per-route rate limits, and disable Demo Sign-In.",
    howTo: [
      "Review your Production Readiness Score (Grade A–F) and follow any Railway remediation hints on the checklist.",
      "Configure your security alert email and webhook URL, then click Save Policy.",
      "Click Send Test Alert to verify delivery, acknowledge incoming alerts, and set AUTH_ALLOW_DEMO_LOGIN=false once ready.",
    ],
    proTip:
      "Always create and verify your own email/password Owner account before disabling Demo Sign-In in production so you never lock yourself out.",
    keywords: ["security", "hardening", "settings", "alerts", "rate limit", "demo login", "score", "readiness", "webhook"],
  },
  {
    id: "baas-sdk",
    number: 9,
    title: "Backend & SDK (BaaS Auth, Auto-REST, Visual RLS & Realtime)",
    shortTitle: "Backend & SDK",
    category: "Data & Storage",
    href: "/baas",
    ctaLabel: "Open Backend & SDK",
    summary:
      "Everything developers love about Supabase — built directly into your PopDeploy project alongside Cloudflare Edge Workers. Provision pk_live_* / sk_live_* API keys, authenticate your app's end-users, query Postgres via Auto-REST, build Row-Level Security visually, and stream live postgres_changes over SSE using @popdeploy/sdk.",
    howTo: [
      "Open Backend & SDK (/baas) and generate an anon (pk_live_*) key for browser apps or a service_role (sk_live_*) key for trusted backend workers.",
      "Switch to Visual RLS Policies to apply 1-click Owner-Only or Public Read rules, then test End-User sign-up in the End-User Auth tab.",
      "Use the Auto-REST & Realtime Playground to run POST/GET/DELETE queries and watch live postgres_changes events stream in — then copy the @popdeploy/sdk quickstart into your app.",
    ],
    proTip:
      "Unlike stitching Vercel + Supabase together across two bills and two dashboards, PopDeploy keeps your Edge Workers, Postgres 17, R2 Storage, End-User Auth, Auto-REST, and Realtime under one RBAC-governed project.",
    keywords: ["baas", "sdk", "popdeploy/sdk", "end-user", "auth", "auto-rest", "rls", "row level security", "realtime", "supabase", "sse", "api keys"],
  },
  {
    id: "sql-studio-templates",
    number: 10,
    title: "SQL Studio, Starter Templates, Live SSE Logs & Git-to-Build",
    shortTitle: "SQL Studio & Builds",
    category: "Core",
    href: "/templates",
    ctaLabel: "Open Templates",
    summary:
      "Launch full-stack starters in 1 click (/templates), browse tables and run live Postgres queries in SQL Studio (/databases), stream real-time logs with automatic 5xx/downtime uptime alerts (/observability), and ship from GitHub with framework auto-detection & live SSE build logs (/deployments).",
    howTo: [
      "Visit Templates (/templates) to deploy a complete Edge API + Postgres or SaaS starter in a single click.",
      "Open Databases (/databases) and launch SQL Studio to inspect schemas, browse rows, and save reusable SQL queries.",
      "Open Deployments (/deployments) for the Git-to-Build pipeline with live build logs & PR previews, and Observability (/observability) for live SSE logs and uptime monitors.",
    ],
    proTip:
      "Every upgrade works in both Demo Mode and Live Production with real Postgres 17, Cloudflare Workers, and R2 Storage.",
    keywords: ["sql studio", "templates", "starter", "git to build", "build logs", "pr previews", "uptime", "alerts", "live logs", "sse"],
  },
  {
    id: "edge-asset-cdn",
    number: 11,
    title: "Multi-File Edge Asset CDN, Custom Redirects/Headers & Atomic Rollbacks",
    shortTitle: "Edge Asset CDN",
    category: "Edge & Routing",
    href: "/deployments",
    ctaLabel: "Open Edge Asset CDN",
    summary:
      "Deploy entire Vite, Next.js, Astro, or static asset trees (JS chunks, CSS, images, fonts) to R2 + Cloudflare Edge Router with automatic SHA-256 ETags (304 Not Modified), 1-year immutable asset caching, SPA fallback routing, custom 301/302 redirects/rewrites/headers, and instant zero-rebuild atomic rollbacks.",
    howTo: [
      "Open Deployments (/deployments) and trigger a Git-to-Build deploy for a Vite, Next.js, Astro, or static site.",
      "Inspect the Edge Asset CDN & Atomic Rollbacks panel to expand any manifest and view every file's MIME type, SHA-256 ETag, and immutable vs revalidate Cache-Control policy.",
      "Add custom 301/302 redirects, path rewrites, or security headers (like X-Frame-Options or CSP) directly at the edge — and click Instant Rollback / Promote on any historical manifest to switch traffic atomically with zero rebuild.",
    ],
    proTip:
      "PopDeploy replaces Vercel's Edge Network with $0-egress R2 asset bundles, immutable fingerprinted caching, and single-click atomic rollbacks — right beside your Postgres 17 database and BaaS SDK.",
    keywords: ["edge cdn", "static hosting", "spa", "ssr", "vite", "nextjs", "astro", "r2", "etag", "cache-control", "immutable", "redirects", "rewrites", "headers", "atomic rollback", "vercel"],
  },
  {
    id: "migration-safety-budgets",
    number: 12,
    title: "6-Step Migration Safety, Budget Hard Caps & OpenAPI 3.1",
    shortTitle: "Migration & Budgets",
    category: "Operations & Security",
    href: "/migrate",
    ctaLabel: "Open Migration Safety",
    summary:
      "Migrate safely with the PopDeploy Hosting + Existing Supabase wedge, run deterministic SHA-256 parity rehearsals that gate cutover, download a zero-lock-in Portable Exit Bundle, enforce per-project hard spend caps (/billing), and inspect the live OpenAPI 3.1 spec + Honest GA/Beta Compatibility Matrix.",
    howTo: [
      "Open Migrate (/migrate), select PopDeploy Hosting + Existing Supabase, and run Stages 1–6 (Discover → Plan → Rehearse Parity → Approve Cutover → Cutover/Rollback → Portable Exit Bundle).",
      "Open Billing (/billing) to configure a monthly dollar limit with 50%/80%/100% alerts and block_paid_overages (402 hard cap).",
      "Inspect the Honest GA/Beta Compatibility Matrix and click OpenAPI 3.1 JSON to integrate with /api/v1/openapi.json.",
    ],
    proTip:
      "Parity mismatch strictly blocks cutover (409 parity_not_passed), and every project can export a Portable Exit Bundle anytime with zero vendor lock-in.",
    keywords: ["migration", "safety", "supabase", "wedge", "parity", "checksum", "exit bundle", "budget", "hard cap", "openapi", "compatibility"],
  },
  {
    id: "popapp-pilot-evidence",
    number: 13,
    title: "PopApp Social Pilot, Timed Backup/Restore & Reliability Evidence Pack",
    shortTitle: "Reliability Evidence",
    category: "Operations & Security",
    href: "/observability",
    ctaLabel: "Open Reliability Evidence",
    summary:
      "Inspect real measured PostgreSQL 17.12 reliability proofs — PopApp full-stack social pilot (auth, SET LOCAL RLS, R2 signed media, DLQ queues, canary rollback, budget cap), 2×2 tenant isolation, and timed pg_dump/psql scratch-DB restore with SHA-256 parity — and run a live pilot drill on demand.",
    howTo: [
      "Open Observability (/observability) and inspect the 4 verified Reliability Evidence Pack cards (PopApp Pilot, 2×2 Isolation, Canary Rollback RTO, and pg_dump Backup/Restore RTO).",
      "Click Run Live Pilot Drill to execute POST /api/v1/projects/{projectId}/evidence/run-pilot and inspect step-by-step millisecond timings.",
      "Fetch GET /api/v1/platform/evidence (public with ETag/304) to embed verified SLO evidence in status pages or customer reviews.",
    ],
    proTip:
      "Every metric in the Reliability Evidence Pack is captured from executed PostgreSQL 17.12 drills — never fabricated.",
    keywords: ["popapp", "pilot", "evidence", "rto", "rpo", "backup", "restore", "pg_dump", "canary", "rollback", "reliability", "slo"],
  },
  {
    id: "status-slo-key-rotation",
    number: 14,
    title: "Public Status Page, SLO Error-Budget Burn Rate & Zero-Downtime Key Rotation",
    shortTitle: "Status & Key Rotation",
    category: "Operations & Security",
    href: "/status",
    ctaLabel: "Open Public Status",
    summary:
      "Monitor live platform health across all 6 subsystems on the public /status page, track real-time 99.9% SLO error-budget burn rate (/api/v1/observability/slo), post or resolve incidents, inspect the verified 5-subprocessor inventory, and rotate project API keys with configurable grace windows on /baas.",
    howTo: [
      "Open /status (public, no sign-in required) to inspect live component health, 99.9% SLO burn rate, active incidents, and subprocessor transparency.",
      "Open Backend & SDK (/baas) and click Rotate on any project API key to issue a successor key while keeping the old key valid during a 1h–72h grace window.",
      "Use @popdeploy/cli (popdeploy status, releases, migrate export, budget) and @popdeploy/sdk (auth.logout() JWT revocation + realtime auto-reconnect).",
    ],
    proTip:
      "Every incident posted by an Admin automatically updates GET /api/v1/platform/status (with ETag/304) and returns to operational immediately upon resolution.",
    keywords: ["status", "incidents", "slo", "error budget", "burn rate", "key rotation", "grace window", "subprocessors", "runbooks", "cli", "sdk"],
  },
  {
    id: "durable-telemetry-openapi",
    number: 15,
    title: "Durable Rolling SLO Windows, Synthetic Probes & Canonical OpenAPI 3.1",
    shortTitle: "Durable Telemetry & OpenAPI",
    category: "Operations & Security",
    href: "/status",
    ctaLabel: "Open Durable Telemetry",
    summary:
      "Inspect PostgreSQL-persisted 1h, 24h, 7d, and 30d rolling SLO windows that survive deploys, drill into per-route p50/p95/p99 latency without high-cardinality UUID noise, run 5-journey control-plane & data-plane synthetic probes, and consume the CI-verified canonical https://api.popdeploy.dev OpenAPI 3.1.0 contract.",
    howTo: [
      "Open /status and switch between the 1h, 24h, 7d, and 30d rolling SLO window tabs to verify durable request counts and honest Window Verified vs Observation Building badges.",
      "Inspect the Per-Route Latency Breakdown table to spot slow endpoints across p50, p95, and p99.",
      "Click Run Probe Sweep to execute all 5 synthetic customer journeys (Control Plane Health, Auth/JTI, DB R/W, Signed R2, Realtime SSE) and persist results to PostgreSQL.",
    ],
    proTip:
      "PopDeploy never claims a 30-day SLO window is sufficient until at least 95% of the 720-hour window has durable persisted samples.",
    keywords: ["telemetry", "rolling windows", "30d", "per-route", "latency", "p95", "p99", "probes", "synthetic", "openapi", "contract", "api.popdeploy.dev"],
  },
  {
    id: "qualification-evidence-u34",
    number: 16,
    title: "Reproducible Qualification Evidence, Adversarial Security & 10/50/100-VU Load",
    shortTitle: "Qualification Evidence",
    category: "Operations & Security",
    href: "/observability",
    ctaLabel: "Inspect Qualification Pack",
    summary:
      "Review all 6 reproducible PostgreSQL 17.12 qualification suites — including the 24-worker Adversarial Security Suite, 10,550-row Scaled Backup/Restore + Post-Cutover Reconciliation drill, and 10/50/100-VU PopApp Sandbox Ledger load test — each labeled with Environment Class badges, SHA-256 artifact hashes, rerun commands, and explicit Known Omissions.",
    howTo: [
      "Open /observability and inspect all 6 cards in the Reproducible Qualification & Reliability Evidence Pack.",
      "Verify each card's Environment Class pill (Integration Fixture vs Staging Drill vs Production Observation) and Known Omissions disclosure.",
      "Copy any suite's $ rerun_command to reproduce the exact PostgreSQL 17.12 -race gate locally or in CI.",
    ],
    proTip:
      "Every number in GET /api/v1/platform/evidence is captured from real executed PostgreSQL 17.12 drills and explicitly separates local integration fixtures from staging soaks.",
    keywords: ["qualification", "adversarial", "security", "rls", "backup", "restore", "reconciliation", "load", "100 vu", "ledger", "known omissions", "evidence"],
  },
];

export const FIRST_FIVE_MINUTES: FirstFiveMinutesItem[] = [
  {
    id: "edge-asset-cdn-rollback",
    title: "Inspect Edge Asset CDN Manifests & Redirects",
    description: "Explore multi-file immutable caching, add an edge redirect or security header, and test instant atomic rollback.",
    href: "/deployments",
    actionLabel: "Open Edge Asset CDN",
    estimatedTime: "1 min",
  },
  {
    id: "enable-baas-sdk",
    title: "Enable BaaS Auth, Auto-REST & @popdeploy/sdk",
    description: "Generate a project API key, configure a Visual RLS policy, and stream Realtime database changes.",
    href: "/baas",
    actionLabel: "Open Backend & SDK",
    estimatedTime: "1 min",
  },
  {
    id: "first-deploy",
    title: "Trigger your first Edge Deployment",
    description: "Ship a Cloudflare Worker to the global edge and confirm it goes Active.",
    href: "/deployments",
    actionLabel: "Go to Deployments",
    estimatedTime: "1 min",
  },
  {
    id: "connect-github",
    title: "Connect GitHub Auto-Deploy",
    description: "Link a repository webhook so every git push ships automatically with branch previews.",
    href: "/deployments",
    actionLabel: "Open Git Auto-Deploy",
    estimatedTime: "1 min",
  },
  {
    id: "provision-db",
    title: "Provision a Postgres 17 Database",
    description: "Create a managed Neon Postgres instance and copy its encrypted connection string.",
    href: "/databases",
    actionLabel: "Go to Databases",
    estimatedTime: "1 min",
  },
  {
    id: "probe-observability",
    title: "Probe your Live Worker & inspect logs",
    description: "Run a one-click live edge probe to verify HTTP 200 status, latency, and cf-ray.",
    href: "/observability",
    actionLabel: "Go to Observability",
    estimatedTime: "1 min",
  },
  {
    id: "edge-feature-flags",
    title: "Ship an Edge Feature Flag, A/B Test & Kill Switch",
    description: "Create a 50/50 A/B experiment on /flags, test deterministic Edge evaluation + LCP lift, and verify the 1-click Instant Kill Switch.",
    href: "/flags",
    actionLabel: "Open Feature Flags",
    estimatedTime: "1 min",
  },
  {
    id: "ai-gateway-pgvector",
    title: "Test AI Edge Gateway Semantic Cache & pgvector Studio",
    description: "Run a prompt twice on /ai to verify Cache MISS -> Cache HIT ($0.00) and search embedded documents in pgvector Studio.",
    href: "/ai",
    actionLabel: "Open AI Gateway",
    estimatedTime: "1 min",
  },
  {
    id: "pr-preview-branches",
    title: "Provision a Full-Stack PR Preview DB Branch",
    description: "Pair a Git PR Edge URL with an isolated Postgres branch, inspect Schema Diff + Promotion SQL, and test auto-teardown.",
    href: "/deployments",
    actionLabel: "Open Preview Branches",
    estimatedTime: "1 min",
  },
  {
    id: "edge-analytics",
    title: "Inspect Edge Web Analytics & Core Web Vitals",
    description: "Send a cookieless test beacon and check your Real Experience Score (LCP, INP, CLS, FCP, TTFB).",
    href: "/analytics",
    actionLabel: "Open Web Analytics",
    estimatedTime: "1 min",
  },
  {
    id: "queues-email-studio",
    title: "Enqueue a Durable Background Job & Send a Template Email",
    description: "Create an HMAC-signed queue with DLQ replay and send a {{variable}} transactional email on /queues.",
    href: "/queues",
    actionLabel: "Open Queues & Email",
    estimatedTime: "1 min",
  },
  {
    id: "edge-image-r2-sdk",
    title: "Optimize Edge Images & Issue a Signed R2 Upload URL",
    description: "Configure allowed widths on /storage, upload a sample PNG via HMAC-signed R2 URL, and verify Edge cache MISS -> HIT savings.",
    href: "/storage",
    actionLabel: "Open Storage & Images",
    estimatedTime: "1 min",
  },
  {
    id: "edge-waf-shield",
    title: "Configure Edge WAF, Sliding-Window Rate Limit & Geo Shield",
    description: "Set a sliding-window rate limit, add a custom /admin path block rule, and run the Live Edge Request Simulator on /waf.",
    href: "/waf",
    actionLabel: "Open Edge WAF",
    estimatedTime: "1 min",
  },
  {
    id: "check-security",
    title: "Review your Production Readiness Score",
    description: "Inspect your 0–100 hardening checklist and set up a security alert email or webhook.",
    href: "/settings",
    actionLabel: "Go to Settings",
    estimatedTime: "1 min",
  },
];

export function openGuidedTour() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new Event(TOUR_OPEN_EVENT));
  }
}
