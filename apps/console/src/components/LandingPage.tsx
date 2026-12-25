"use client";

import React from "react";
import Link from "next/link";
import { CompatibilityMatrixPanel } from "@/components/CompatibilityMatrixPanel";
import {
  ArrowRight,
  Check,
  Database,
  GitBranch,
  Globe,
  HardDrive,
  Lock,
  Rocket,
  ShieldCheck,
  Terminal,
  Zap,
} from "lucide-react";

// Upgrade 1: public marketing landing page (Black / Red / White).
// Rendered at /welcome always, and at / for unauthenticated visitors in live mode.

const SIGNUP = "/login?tab=signup";

const STACK = [
  {
    icon: Rocket,
    title: "Edge Workers & Multi-File Asset CDN",
    desc: "Ship Workers and full Vite/Next.js/Astro static & SPA bundles to R2 + Edge Router with ETag 304, custom redirects/headers, and instant atomic rollbacks.",
    points: ["R2 + Immutable Edge CDN", "Custom redirects & headers", "Zero-rebuild atomic rollbacks"],
  },
  {
    icon: HardDrive,
    title: "R2 Object Storage",
    desc: "$0 egress fees on Cloudflare R2, with bucket CORS policies, public access controls and presigned upload/download URLs.",
    points: ["$0 egress", "CORS & public access", "Presigned URLs"],
  },
  {
    icon: Database,
    title: "Neon Postgres",
    desc: "Instant serverless Postgres databases with branching, pooled and direct connection strings, backups and PITR.",
    points: ["Serverless Postgres", "Instant branching", "Encrypted connection strings"],
  },
  {
    icon: Globe,
    title: "BaaS Auth, Auto-REST & Realtime",
    desc: "Built-in End-User Auth, Auto-Generated Postgres REST API, Visual RLS Policy Builder, Realtime SSE streams, and @popdeploy/sdk — plus custom domains & SSL.",
    points: ["End-User Auth & Visual RLS", "Auto-REST + Realtime SSE", "@popdeploy/sdk + Custom SSL"],
  },
];

type Plan = {
  name: string;
  usd: string;
  tzs: string;
  tagline: string;
  highlight?: boolean;
  limits: [string, string][];
  cta: string;
};

const PLANS: Plan[] = [
  {
    name: "Free",
    usd: "$0",
    tzs: "TZS 0",
    tagline: "For side projects and first deploys.",
    limits: [
      ["Projects", "3"],
      ["Postgres databases", "2"],
      ["R2 buckets", "3"],
      ["Custom domains", "2"],
      ["Deployments / day", "20"],
    ],
    cta: "Start Free",
  },
  {
    name: "Pro",
    usd: "$29",
    tzs: "TZS 75,400",
    tagline: "For growing teams shipping to production.",
    highlight: true,
    limits: [
      ["Projects", "20"],
      ["Postgres databases", "10"],
      ["R2 buckets", "25"],
      ["Custom domains", "25"],
      ["Deployments / day", "500"],
    ],
    cta: "Start with Pro",
  },
  {
    name: "Enterprise",
    usd: "$299",
    tzs: "TZS 777,400",
    tagline: "For platforms that need scale and control.",
    limits: [
      ["Projects", "200"],
      ["Postgres databases", "100"],
      ["R2 buckets", "250"],
      ["Custom domains", "250"],
      ["Deployments / day", "10,000"],
    ],
    cta: "Contact Sales",
  },
];


type CompareRow = {
  capability: string;
  popdeploy: string;
  vercel: string;
  supabase: string;
};

const COMPARE_ROWS: CompareRow[] = [
  {
    capability: "Edge Deployments, GitHub Auto-Deploy & Branch Previews",
    popdeploy: "Built-in",
    vercel: "Yes",
    supabase: "Edge Functions only",
  },
  {
    capability: "Multi-File Static/SPA/SSR Edge CDN, Custom Redirects/Headers & Atomic Rollbacks",
    popdeploy: "Built-in ($0 Egress)",
    vercel: "Yes (Bandwidth billed)",
    supabase: "No",
  },
  {
    capability: "Scheduled Cron Workers & Real-Time Postgres Event Webhooks",
    popdeploy: "Built-in (HMAC-signed)",
    vercel: "Cron only (no DB triggers)",
    supabase: "Manual pg_cron + pg_net",
  },
  {
    capability: "Immutable Full-Stack Release Manifests, Preflight Gate & 2×2 Isolation Proof",
    popdeploy: "Built-in (SHA-256 + Canary + SET LOCAL RLS)",
    vercel: "Frontend-only releases",
    supabase: "Separate DB migrations",
  },
  {
    capability: "Durable Background Queues (DLQ Replay) & Transactional Email Studio",
    popdeploy: "Built-in (HMAC Queues + {{var}} Templates)",
    vercel: "External QStash + Resend",
    supabase: "Manual pgmq + external SMTP",
  },
  {
    capability: "Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield",
    popdeploy: "Built-in (/_popdeploy/waf + Turnstile)",
    vercel: "Enterprise ($2,500+/mo)",
    supabase: "No",
  },
  {
    capability: "On-the-Fly Edge Image Optimization & Zero-Egress Signed R2 SDK",
    popdeploy: "Built-in (/_popdeploy/img + $0 R2 Egress)",
    vercel: "$5 / 1k source images",
    supabase: "Pro add-on + egress fees",
  },
  {
    capability: "Edge Feature Flags, A/B Experiments & Instant Kill Switches",
    popdeploy: "Built-in (Sticky Edge + LCP Lift)",
    vercel: "Enterprise add-on",
    supabase: "No",
  },
  {
    capability: "AI Edge Gateway, Semantic Cache & pgvector Similarity Studio",
    popdeploy: "Built-in (Multi-Provider + Spend Caps)",
    vercel: "Separate AI Gateway",
    supabase: "Manual pgvector only",
  },
  {
    capability: "Full-Stack PR Preview Branches (Edge URL + Isolated Postgres DB + Schema Diff)",
    popdeploy: "Built-in (Auto-Inject + Auto-Teardown)",
    vercel: "Frontend preview only",
    supabase: "DB branch only (Paid add-on)",
  },
  {
    capability: "Privacy-First Edge Web Analytics & Core Web Vitals (Speed Insights)",
    popdeploy: "Built-in (Cookieless + Auto-Inject)",
    vercel: "Paid add-on",
    supabase: "No",
  },
  {
    capability: "Managed Postgres 17 + Instant Branching",
    popdeploy: "Built-in",
    vercel: "Add-on / Third-party",
    supabase: "Yes",
  },
  {
    capability: "S3-Compatible Edge Storage (R2 · $0 Egress)",
    popdeploy: "Built-in",
    vercel: "Blob add-on",
    supabase: "Storage",
  },
  {
    capability: "Auth, RBAC, MFA, SSO & Email Verification",
    popdeploy: "Built-in",
    vercel: "Bring your own",
    supabase: "Auth",
  },
  {
    capability: "Custom Domains + Direct Worker Routing",
    popdeploy: "Built-in",
    vercel: "Yes",
    supabase: "Paid add-on",
  },
  {
    capability: "Live Worker Metrics, Edge Probe & Logs",
    popdeploy: "Built-in",
    vercel: "Limited on free",
    supabase: "Partial",
  },
  {
    capability: "Production Hardening Score & Security Alerts",
    popdeploy: "Built-in",
    vercel: "Enterprise only",
    supabase: "Enterprise only",
  },
  {
    capability: "USD Cards + East Africa Mobile Money (M-Pesa / Tigo / Airtel)",
    popdeploy: "Built-in",
    vercel: "Cards only",
    supabase: "Cards only",
  },
];

function Logo({ size = "md" }: { size?: "md" | "sm" }) {
  return (
    <Link href="/welcome" className="flex items-center gap-2.5" aria-label="PopDeploy home">
      <Zap
        className={(size === "md" ? "h-7 w-7" : "h-5 w-5") + " fill-red-500 text-red-500 drop-shadow-[0_0_10px_rgba(239,68,68,0.45)]"}
        strokeWidth={1.5}
      />
      <span className={(size === "md" ? "text-xl" : "text-base") + " font-bold tracking-tight text-white"}>PopDeploy</span>
    </Link>
  );
}

function TerminalPreview() {
  return (
    <div
      data-testid="landing-terminal"
      className="relative w-full overflow-hidden rounded-2xl border border-white/10 bg-[#0a0a0c] shadow-[0_0_60px_rgba(239,68,68,0.12)]"
    >
      <div className="flex items-center justify-between border-b border-white/10 bg-[#0f0f12] px-4 py-2.5">
        <div className="flex items-center gap-1.5">
          <span className="h-2.5 w-2.5 rounded-full bg-red-500" />
          <span className="h-2.5 w-2.5 rounded-full bg-zinc-600" />
          <span className="h-2.5 w-2.5 rounded-full bg-zinc-700" />
        </div>
        <span className="flex items-center gap-1.5 font-mono text-[11px] text-zinc-500">
          <Terminal className="h-3 w-3" /> popdeploy — deploy
        </span>
        <span className="rounded-full border border-red-500/30 bg-red-500/10 px-2 py-0.5 font-mono text-[10px] text-red-300">live</span>
      </div>
      <div className="space-y-2 px-5 py-5 font-mono text-[12.5px] leading-relaxed">
        <p className="text-zinc-500">
          <span className="text-red-400">$</span> git push popdeploy main
        </p>
        <p className="text-zinc-400">→ Cloning <span className="text-white">acme/edge-commerce-api</span> @ <span className="text-white">9f4a2c1</span></p>
        <p className="text-zinc-400">→ Bundling with esbuild <span className="text-zinc-600">(worker, 184 KB)</span></p>
        <p className="text-zinc-400">→ Uploading to Cloudflare Workers edge…</p>
        <p className="text-zinc-400">
          → Provisioning Postgres <span className="text-white">commerce-primary</span> on Neon <span className="text-zinc-600">(pooled)</span>
        </p>
        <p className="text-zinc-400">
          → Binding R2 bucket <span className="text-white">storefront-assets</span>
        </p>
        <p className="pt-1 text-white">
          <span className="text-red-500">✓</span> Deployed in <span className="text-red-300">4.2s</span> to 300+ edge locations
        </p>
        <div className="mt-3 rounded-lg border border-white/10 bg-black/60 p-3">
          <div className="flex items-center justify-between gap-3">
            <span className="text-zinc-500">popdeploy.dev</span>
            <ArrowRight className="h-3.5 w-3.5 shrink-0 text-red-500" />
            <span className="truncate text-white">edge-commerce-api.popdeployhq.workers.dev</span>
          </div>
        </div>
      </div>
      <div className="grid grid-cols-3 divide-x divide-white/10 border-t border-white/10 bg-[#0c0c0f] text-center">
        {[
          ["Workers", "ready"],
          ["R2", "synced"],
          ["Postgres", "running"],
        ].map(([k, v]) => (
          <div key={k} className="px-3 py-2.5">
            <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">{k}</p>
            <p className="mt-0.5 flex items-center justify-center gap-1.5 text-xs font-medium text-white">
              <span className="h-1.5 w-1.5 rounded-full bg-red-500" /> {v}
            </p>
          </div>
        ))}
      </div>
    </div>
  );
}

export function LandingPage() {
  return (
    <div data-testid="landing-page" className="relative min-h-screen overflow-x-hidden bg-[#050506] text-white antialiased">
      {/* Ambient red glow */}
      <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-[640px] overflow-hidden">
        <div className="absolute left-1/2 top-[-260px] h-[520px] w-[900px] -translate-x-1/2 rounded-full bg-red-600/20 blur-[140px]" />
        <div
          className="absolute inset-0 opacity-[0.07]"
          style={{
            backgroundImage:
              "linear-gradient(to right, #ffffff 1px, transparent 1px), linear-gradient(to bottom, #ffffff 1px, transparent 1px)",
            backgroundSize: "48px 48px",
            maskImage: "radial-gradient(ellipse at top, black 30%, transparent 75%)",
          }}
        />
      </div>

      {/* Top navbar */}
      <header className="sticky top-0 z-40 border-b border-white/10 bg-[#050506]/85 backdrop-blur-md">
        <nav className="mx-auto flex h-[72px] max-w-7xl items-center justify-between px-5 sm:px-8">
          <Logo />
          <div className="hidden items-center gap-8 text-sm text-zinc-400 md:flex">
            <a href="#features" className="transition hover:text-white">Features</a>
            <a href="#stack" className="transition hover:text-white">Stack</a>
            <a href="#compare" className="transition hover:text-white">Compare</a>
            <a href="#pricing" className="transition hover:text-white">Pricing</a>
          </div>
          <div className="flex items-center gap-2 sm:gap-3">
            <Link
              href="/login"
              className="inline-flex h-9 items-center rounded-lg px-3 text-sm font-medium text-zinc-300 transition hover:bg-white/5 hover:text-white"
            >
              Sign In
            </Link>
            <Link
              href={SIGNUP}
              className="inline-flex h-9 items-center gap-1.5 rounded-lg bg-red-600 px-4 text-sm font-semibold text-white shadow-[0_0_20px_rgba(239,68,68,0.35)] transition hover:bg-red-500"
            >
              Start Free <ArrowRight className="h-3.5 w-3.5" />
            </Link>
          </div>
        </nav>
      </header>

      <main className="relative">
        {/* Hero */}
        <section id="features" className="mx-auto grid max-w-7xl scroll-mt-24 grid-cols-1 items-center gap-12 px-5 pb-20 pt-16 sm:px-8 lg:grid-cols-[1.05fr_1fr] lg:pt-24">
          <div>
            <div className="inline-flex items-center gap-2 rounded-full border border-red-500/30 bg-red-500/10 px-3 py-1 text-xs font-medium text-red-300">
              <span className="h-1.5 w-1.5 rounded-full bg-red-500" />
              Replaces Vercel + Supabase · One unified cloud, zero glue code
            </div>
            <h1 className="mt-6 text-4xl font-extrabold leading-[1.05] tracking-tight text-white sm:text-5xl lg:text-6xl">
              Deploy Edge Workers, R2 Storage &amp; Postgres{" "}
              <span className="bg-gradient-to-r from-red-500 to-red-300 bg-clip-text text-transparent">in seconds</span>
            </h1>
            <p className="mt-6 max-w-xl text-base leading-relaxed text-zinc-400 sm:text-lg">
              PopDeploy replaces both Vercel and Supabase in one unified Cloudflare-first platform. Push your code and get
              Edge Workers, GitHub auto-deploy, serverless Postgres 17, R2 storage, Auth, custom domains and live observability
              — one dashboard, one bill, from Dar es Salaam to anywhere on earth.
            </p>
            <div className="mt-8 flex flex-col gap-3 sm:flex-row">
              <Link
                href={SIGNUP}
                className="inline-flex h-12 items-center justify-center gap-2 rounded-xl bg-red-600 px-6 text-sm font-semibold text-white shadow-[0_0_28px_rgba(239,68,68,0.4)] transition hover:bg-red-500"
              >
                Start Deploying Free <ArrowRight className="h-4 w-4" />
              </Link>
              <Link
                href="/login"
                className="inline-flex h-12 items-center justify-center gap-2 rounded-xl border border-white/15 bg-white/[0.03] px-6 text-sm font-semibold text-white transition hover:border-white/30 hover:bg-white/[0.06]"
              >
                View Live Demo / Sign In
              </Link>
            </div>
            <ul className="mt-8 flex flex-wrap gap-x-6 gap-y-2 text-xs text-zinc-500">
              {["No credit card required", "Free tier forever", "M-Pesa & mobile money ready"].map((t) => (
                <li key={t} className="flex items-center gap-1.5">
                  <Check className="h-3.5 w-3.5 text-red-500" /> {t}
                </li>
              ))}
            </ul>
          </div>
          <TerminalPreview />
        </section>

        {/* Core stack */}
        <section id="stack" className="mx-auto max-w-7xl scroll-mt-24 px-5 py-16 sm:px-8">
          <div className="max-w-2xl">
            <p className="font-mono text-xs uppercase tracking-[0.2em] text-red-500">The Stack</p>
            <h2 className="mt-3 text-3xl font-bold tracking-tight text-white sm:text-4xl">Everything your app needs, in one console</h2>
            <p className="mt-3 text-zinc-400">
              Compute, storage, databases, domains and identity — wired together with RBAC, audit logs and usage metering.
            </p>
          </div>
          <div className="mt-10 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {STACK.map((s) => {
              const Icon = s.icon;
              return (
                <div
                  key={s.title}
                  data-testid="landing-stack-card"
                  className="group relative overflow-hidden rounded-2xl border border-white/10 bg-[#0d0d10] p-6 transition hover:-translate-y-0.5 hover:border-red-500/50"
                >
                  <div aria-hidden className="absolute inset-x-0 top-0 h-px bg-gradient-to-r from-transparent via-red-500/60 to-transparent opacity-0 transition group-hover:opacity-100" />
                  <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-red-500/30 bg-red-500/10">
                    <Icon className="h-5 w-5 text-red-500" />
                  </div>
                  <h3 className="mt-5 text-lg font-semibold text-white">{s.title}</h3>
                  <p className="mt-2 text-sm leading-relaxed text-zinc-400">{s.desc}</p>
                  <ul className="mt-4 space-y-1.5">
                    {s.points.map((p) => (
                      <li key={p} className="flex items-center gap-2 text-xs text-zinc-300">
                        <span className="h-1 w-1 rounded-full bg-red-500" /> {p}
                      </li>
                    ))}
                  </ul>
                </div>
              );
            })}
          </div>

          <div className="mt-6 grid grid-cols-1 gap-4 sm:grid-cols-3">
            {[
              { icon: GitBranch, t: "Git-native workflow", d: "Connect a repository and deploy branches with preview environments." },
              { icon: ShieldCheck, t: "Secure by default", d: "RBAC roles, scoped tokens, MFA/SSO and full audit logs." },
              { icon: Lock, t: "Encrypted secrets", d: "Environment variables and DB connection strings encrypted at rest." },
            ].map((f) => {
              const Icon = f.icon;
              return (
                <div key={f.t} className="flex items-start gap-3 rounded-xl border border-white/10 bg-[#0a0a0c] p-4">
                  <Icon className="mt-0.5 h-4 w-4 shrink-0 text-red-500" />
                  <div>
                    <p className="text-sm font-medium text-white">{f.t}</p>
                    <p className="mt-0.5 text-xs text-zinc-500">{f.d}</p>
                  </div>
                </div>
              );
            })}
          </div>
        </section>


        {/* Compare: Unified Replacement for Vercel + Supabase */}
        <section id="compare" data-testid="landing-compare-section" className="mx-auto max-w-7xl scroll-mt-24 px-5 py-16 sm:px-8">
          <div className="max-w-3xl">
            <p className="font-mono text-xs uppercase tracking-[0.2em] text-red-500">One Platform, Not Two Bills</p>
            <h2 className="mt-3 text-3xl font-bold tracking-tight text-white sm:text-4xl">
              Why PopDeploy Replaces Vercel + Supabase
            </h2>
            <p className="mt-3 text-zinc-400">
              Stop stitching together separate hosting, database, storage, auth and billing dashboards. PopDeploy unifies
              your edge compute and backend data plane into one console, one RBAC model, and one transparent bill.
            </p>
          </div>

          <div className="mt-10 overflow-hidden rounded-2xl border border-white/10 bg-[#0a0a0d] shadow-[0_0_50px_rgba(239,68,68,0.08)]">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[720px] border-collapse text-left text-sm">
                <thead>
                  <tr className="border-b border-white/10 bg-[#0f0f13]">
                    <th className="px-6 py-4 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                      Capability
                    </th>
                    <th className="border-x border-red-500/25 bg-red-600/[0.12] px-6 py-4 text-xs font-semibold uppercase tracking-wider text-white">
                      <span className="inline-flex items-center gap-1.5">
                        <Zap className="h-3.5 w-3.5 fill-red-500 text-red-500" />
                        PopDeploy (Unified)
                      </span>
                    </th>
                    <th className="px-6 py-4 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                      Vercel
                    </th>
                    <th className="px-6 py-4 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                      Supabase
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-white/[0.07]">
                  {COMPARE_ROWS.map((row) => (
                    <tr key={row.capability} className="transition hover:bg-white/[0.02]">
                      <td className="px-6 py-4 font-medium text-zinc-100">{row.capability}</td>
                      <td className="border-x border-red-500/20 bg-red-600/[0.06] px-6 py-4">
                        <span className="inline-flex items-center gap-1.5 rounded-full border border-red-500/35 bg-red-500/15 px-2.5 py-0.5 text-xs font-semibold text-white">
                          <Check className="h-3.5 w-3.5 text-red-400" />
                          {row.popdeploy}
                        </span>
                      </td>
                      <td className="px-6 py-4 text-zinc-400">{row.vercel}</td>
                      <td className="px-6 py-4 text-zinc-400">{row.supabase}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>

          <div className="mt-6 flex flex-wrap items-center justify-between gap-4 rounded-xl border border-white/10 bg-[#0d0d10] px-6 py-4">
            <p className="text-sm text-zinc-300">
              <span className="font-semibold text-white">Zero glue code.</span> Your Edge Workers, Postgres 17 databases,
              R2 buckets, Custom Domains and Security Alerts share one workspace and one audit log.
            </p>
            <div className="flex flex-wrap items-center gap-2">
              <Link
                href="/migrate"
                data-testid="landing-migrate-cta"
                className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/40 bg-red-500/10 px-4 py-2 text-xs font-semibold text-red-200 transition hover:bg-red-500/20 hover:text-white"
              >
                Migrating from Vercel + Supabase? Open Wizard <ArrowRight className="h-3.5 w-3.5" />
              </Link>
              <Link
                href={SIGNUP}
                className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500"
              >
                Switch to PopDeploy Free <ArrowRight className="h-3.5 w-3.5" />
              </Link>
            </div>
          </div>
        </section>

        {/* Pricing */}
        <section id="pricing" className="mx-auto max-w-7xl scroll-mt-24 px-5 py-16 sm:px-8">
          <div className="mx-auto max-w-2xl text-center">
            <p className="font-mono text-xs uppercase tracking-[0.2em] text-red-500">Pricing</p>
            <h2 className="mt-3 text-3xl font-bold tracking-tight text-white sm:text-4xl">Transparent plans, clear limits</h2>
            <p className="mt-3 text-zinc-400">Start free. Upgrade when you grow. Prices in USD and Tanzanian Shillings.</p>
          </div>
          <div className="mt-10 grid grid-cols-1 gap-5 md:grid-cols-3">
            {PLANS.map((p) => (
              <div
                key={p.name}
                data-testid={"landing-plan-" + p.name.toLowerCase()}
                className={
                  "relative flex flex-col rounded-2xl border p-7 " +
                  (p.highlight
                    ? "border-red-500/60 bg-gradient-to-b from-red-600/[0.12] to-[#0d0d10] shadow-[0_0_40px_rgba(239,68,68,0.18)]"
                    : "border-white/10 bg-[#0d0d10]")
                }
              >
                {p.highlight && (
                  <span className="absolute -top-3 left-7 rounded-full bg-red-600 px-3 py-0.5 text-[11px] font-semibold uppercase tracking-wider text-white">
                    Most popular
                  </span>
                )}
                <h3 className="text-lg font-semibold text-white">{p.name}</h3>
                <p className="mt-1 text-sm text-zinc-500">{p.tagline}</p>
                <div className="mt-5 flex items-baseline gap-2">
                  <span className="text-4xl font-extrabold tracking-tight text-white">{p.usd}</span>
                  <span className="text-sm text-zinc-500">/ month</span>
                </div>
                <p className="mt-1 font-mono text-xs text-red-300">{p.tzs} / month</p>
                <ul className="mt-6 space-y-2.5 border-t border-white/10 pt-5">
                  {p.limits.map(([k, v]) => (
                    <li key={k} className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2 text-zinc-400">
                        <Check className="h-3.5 w-3.5 text-red-500" /> {k}
                      </span>
                      <span className="font-mono font-semibold text-white">{v}</span>
                    </li>
                  ))}
                </ul>
                <Link
                  href={SIGNUP}
                  className={
                    "mt-7 inline-flex h-11 items-center justify-center gap-2 rounded-xl px-5 text-sm font-semibold transition " +
                    (p.highlight
                      ? "bg-red-600 text-white hover:bg-red-500"
                      : "border border-white/15 bg-white/[0.03] text-white hover:border-red-500/50 hover:bg-white/[0.06]")
                  }
                >
                  {p.cta} <ArrowRight className="h-4 w-4" />
                </Link>
              </div>
            ))}
          </div>
        </section>

        {/* Final CTA */}
        <section className="mx-auto max-w-7xl px-5 pb-20 sm:px-8">
          <div className="relative overflow-hidden rounded-3xl border border-red-500/30 bg-[#0d0d10] px-6 py-12 text-center sm:px-12">
            <div aria-hidden className="absolute left-1/2 top-0 h-40 w-[600px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-red-600/25 blur-[90px]" />
            <h2 className="relative text-3xl font-bold tracking-tight text-white">Ship your next app to the edge today</h2>
            <p className="relative mx-auto mt-3 max-w-xl text-zinc-400">Create a free PopDeploy account and deploy your first Worker in minutes.</p>
            <Link
              href={SIGNUP}
              className="relative mt-7 inline-flex h-12 items-center justify-center gap-2 rounded-xl bg-red-600 px-7 text-sm font-semibold text-white shadow-[0_0_28px_rgba(239,68,68,0.4)] transition hover:bg-red-500"
            >
              Start Free <ArrowRight className="h-4 w-4" />
            </Link>
          </div>
        </section>
      </main>

      {/* Footer */}
      <div className="mx-auto max-w-6xl px-6 pb-8">
        <div
          data-testid="landing-evidence-highlight"
          className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-red-500/30 bg-[#0a0a0c] p-5"
        >
          <div>
            <div className="flex items-center gap-2">
              <span className="h-2 w-2 rounded-full bg-[#ef4444]" />
              <span className="text-sm font-semibold text-white">
                Durable 1h/24h/7d/30d SLO Telemetry, Synthetic Journey Probes & Canonical OpenAPI 3.1 (PostgreSQL 17.12)
              </span>
            </div>
            <p className="mt-1 text-xs text-zinc-400">
              Adversarial 24-worker pooled SET LOCAL RLS (0 leaks, 13 cross-org blocks), 10,550-row <code className="text-zinc-200">pg_dump</code> / <code className="text-zinc-200">psql</code> restore RTO <strong className="text-white">76ms</strong> (9 indexes, 12 constraints, 4 sequences, 4 RLS policies + delta reconciliation), and 10/50/100-VU load (640 ops, 0 5xx, exact sandbox ledger parity) — labeled with honest <code className="text-zinc-200">Integration Fixture</code> &amp; Known Omissions metadata.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Link
              href="/status"
              data-testid="landing-status-link"
              className="inline-flex items-center gap-1.5 rounded-lg border border-white/15 bg-black px-3.5 py-2 text-xs font-semibold text-white hover:border-red-500/60"
            >
              Live Status &amp; SLOs
            </Link>
            <Link
              href="/observability"
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#ef4444] px-4 py-2 text-xs font-semibold text-white hover:bg-red-500"
            >
              Inspect Live Evidence Pack
              <ArrowRight className="h-3.5 w-3.5" />
            </Link>
          </div>
        </div>
      </div>

      <div className="mx-auto max-w-6xl px-6 pb-16">
        <CompatibilityMatrixPanel testId="landing-compatibility-matrix" />
      </div>

      <footer className="border-t border-white/10 bg-[#050506]">
        <div className="mx-auto flex max-w-7xl flex-col items-center justify-between gap-4 px-5 py-8 sm:flex-row sm:px-8">
          <div className="flex items-center gap-3">
            <Logo size="sm" />
            <span className="font-mono text-xs text-zinc-500">popdeploy.dev</span>
          </div>
          <div className="flex items-center gap-6 text-xs text-zinc-500">
            <a href="#features" className="hover:text-white">Features</a>
            <a href="#stack" className="hover:text-white">Stack</a>
            <a href="#compare" className="hover:text-white">Compare</a>
            <a href="#pricing" className="hover:text-white">Pricing</a>
            <Link href="/login" className="hover:text-white">Sign In</Link>
            <Link href="/status" className="hover:text-white">Status</Link>
            <Link href="/privacy" className="hover:text-white">Privacy Policy</Link>
            <Link href="/terms" className="hover:text-white">Terms of Service</Link>
          </div>
          <p className="text-xs text-zinc-600">© {new Date().getFullYear()} PopDeploy · Cloudflare-first cloud platform</p>
        </div>
      </footer>
    </div>
  );
}

export default LandingPage;
