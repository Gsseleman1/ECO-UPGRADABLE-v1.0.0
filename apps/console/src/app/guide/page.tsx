"use client";

import React, { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { CompatibilityMatrixPanel } from "@/components/CompatibilityMatrixPanel";
import {
  ArrowRight,
  BookOpen,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Circle,
  Clock,
  Compass,
  Lightbulb,
  RotateCcw,
  Search,
  Sparkles,
} from "lucide-react";
import {
  FIRST_FIVE_MINUTES,
  GUIDE_CHECKLIST_KEY,
  type GuideCategory,
  TUTORIAL_STEPS,
  openGuidedTour,
} from "@/lib/tutorial-steps";

const CATEGORIES: Array<"All" | GuideCategory> = [
  "All",
  "Core",
  "Data & Storage",
  "Edge & Routing",
  "Operations & Security",
];

function readChecklist(): string[] {
  try {
    const raw = window.localStorage.getItem(GUIDE_CHECKLIST_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function writeChecklist(ids: string[]) {
  try {
    window.localStorage.setItem(GUIDE_CHECKLIST_KEY, JSON.stringify(ids));
  } catch {
    // ignore storage failures
  }
}

export default function GuidePage() {
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState<"All" | GuideCategory>("All");
  const [expandedIds, setExpandedIds] = useState<string[]>(["overview", "deployments"]);
  const [checkedIds, setCheckedIds] = useState<string[]>([]);

  useEffect(() => {
    setCheckedIds(readChecklist());
  }, []);

  const toggleChecked = (id: string) => {
    setCheckedIds((prev) => {
      const next = prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id];
      writeChecklist(next);
      return next;
    });
  };

  const resetChecklist = () => {
    setCheckedIds([]);
    writeChecklist([]);
  };

  const toggleExpanded = (id: string) => {
    setExpandedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const filteredSteps = useMemo(() => {
    const q = search.trim().toLowerCase();
    return TUTORIAL_STEPS.filter((step) => {
      if (category !== "All" && step.category !== category) return false;
      if (!q) return true;
      return (
        step.title.toLowerCase().includes(q) ||
        step.summary.toLowerCase().includes(q) ||
        step.proTip.toLowerCase().includes(q) ||
        step.howTo.some((h) => h.toLowerCase().includes(q)) ||
        step.keywords.some((k) => k.toLowerCase().includes(q))
      );
    });
  }, [search, category]);

  const checklistPct = Math.round((checkedIds.length / FIRST_FIVE_MINUTES.length) * 100);

  return (
    <div className="space-y-6">
      {/* Hero Header */}
      <div className="flex flex-wrap items-start justify-between gap-4 rounded-2xl border border-white/10 bg-gradient-to-br from-[#12090b] via-[#09090b] to-[#09090b] p-6">
        <div className="max-w-2xl">
          <div className="inline-flex items-center gap-2 rounded-full border border-red-500/30 bg-red-500/10 px-3 py-1 text-xs font-medium text-red-300">
            <BookOpen className="h-3.5 w-3.5" /> Interactive PopDeploy Handbook
          </div>
          <h1 className="mt-3 text-3xl font-bold tracking-tight text-white">
            Quickstart Guide &amp; Feature Walkthrough
          </h1>
          <p className="mt-2 text-sm leading-relaxed text-zinc-400">
            Everything you need to go from a fresh workspace to a hardened production app on PopDeploy —
            step-by-step instructions, pro tips, and direct links into every feature.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            onClick={openGuidedTour}
            data-testid="guide-launch-tour-btn"
            className="inline-flex items-center gap-2 rounded-lg bg-red-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm transition hover:bg-red-500"
          >
            <Compass className="h-4 w-4" /> Launch Interactive Tour
          </button>
          <Link
            href="/deployments"
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/15 bg-[#0d0d10] px-4 py-2.5 text-sm font-medium text-zinc-200 transition hover:border-white/30 hover:text-white"
          >
            Deploy Now <ArrowRight className="h-4 w-4" />
          </Link>
        </div>
      </div>

      {/* Upgrade 17: Why PopDeploy Beats Vercel + Supabase Together */}
      <section
        data-testid="why-popdeploy-wins-card"
        className="rounded-2xl border border-red-500/30 bg-gradient-to-br from-red-950/25 via-[#0b0b0e] to-[#09090b] p-5 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="text-xs font-semibold uppercase tracking-wider text-red-400">
              One Unified Platform vs. Stitching Two Clouds
            </div>
            <h2 className="mt-1 text-xl font-bold text-white">
              Why PopDeploy Beats Vercel + Supabase Together
            </h2>
            <p className="mt-1 text-xs text-zinc-400">
              Stop paying two bills, syncing secrets across two dashboards, and paying egress fees. PopDeploy unifies edge compute, database, storage, and BaaS in one console.
            </p>
          </div>
          <Link
            href="/baas"
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-red-500"
          >
            Try Backend &amp; SDK <ArrowRight className="h-3.5 w-3.5" />
          </Link>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3 text-xs">
          <div className="rounded-xl border border-white/10 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">BaaS Auth + Auto-REST + RLS</div>
            <p className="text-zinc-400">Project-scoped end-user auth, Auto-REST CRUD API, Visual RLS builder, Realtime SSE streams, and zero-dependency <code className="text-zinc-200">@popdeploy/sdk</code>.</p>
          </div>
          <div data-testid="guide-edge-cdn-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Edge Asset CDN &amp; Atomic Rollbacks</div>
            <p className="text-zinc-400">Multi-file Vite, Next.js, Astro &amp; SPA hosting on R2 + Edge Router with ETag 304, immutable caching, custom redirects/headers &amp; zero-rebuild rollbacks.</p>
          </div>
          <div className="rounded-xl border border-white/10 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Postgres 17 SQL Studio + $0 Egress R2</div>
            <p className="text-zinc-400">In-browser SQL editor, table explorer, database branching, and Cloudflare R2 object storage with zero egress fees.</p>
          </div>
          <div data-testid="guide-automation-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Cron Workers &amp; DB Event Webhooks</div>
            <p className="text-zinc-400">Replace <code className="text-zinc-200">pg_cron</code>, Upstash QStash &amp; Vercel Cron with native 5-field HMAC-signed schedules and instant Postgres INSERT/UPDATE/DELETE triggers on <Link href="/automation" className="text-red-400 underline">/automation</Link>.</p>
          </div>
          <div className="rounded-xl border border-white/10 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Live SSE Logs &amp; Uptime Alerts</div>
            <p className="text-zinc-400">Real-time edge log streaming plus automatic downtime and 5xx spike alerting built right into Observability.</p>
          </div>
          <div data-testid="guide-analytics-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Edge Web Analytics &amp; Speed Insights</div>
            <p className="text-zinc-400">Replace Vercel Analytics + Speed Insights with zero-cookie pageviews, Real Experience Score (0–100), p75 Core Web Vitals (LCP, INP, CLS, FCP, TTFB), and automatic first-party Edge beacon injection on <Link href="/analytics" className="text-red-400 underline">/analytics</Link>.</p>
          </div>
          <div data-testid="guide-ai-gateway-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">AI Edge Gateway, Semantic Cache &amp; pgvector Studio</div>
            <p className="text-zinc-400">OpenAI-compatible LLM proxy across xAI, OpenAI, Anthropic, and Gemini with Redis semantic prompt caching ($0.00 on HIT), automatic fallback, hard monthly spend caps, and built-in Postgres <code className="text-zinc-200">pgvector</code> similarity search via <code className="text-zinc-200">pop.ai</code> on <Link href="/ai" className="text-red-400 underline">/ai</Link>.</p>
          </div>
          <div data-testid="guide-upgrade34-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Adversarial Multi-Tenant Security, Scaled 10,550-Row Recovery &amp; 10/50/100-VU Load Evidence</div>
            <p className="text-zinc-400">Every evidence suite on <Link href="/observability" className="text-red-400 underline">/observability</Link> and <code className="text-zinc-200">GET /api/v1/platform/evidence</code> now publishes reproducible metadata (<code className="text-zinc-200">environment_class</code>, dataset size, SHA-256 artifact hashes, rerun commands, and explicit <strong className="text-white">Known Omissions</strong>): 240 concurrent pooled <code className="text-zinc-200">SET LOCAL</code> RLS ops (24 workers, 0 leaks), 13 cross-org route blocks, 10,550-row <code className="text-zinc-200">pg_dump</code>/restore + 2× post-cutover reconciliation (<strong className="text-white">79ms / 76ms</strong>, 9 indexes, 12 constraints, 4 sequences, 4 RLS policies), and 10/50/100-VU sandbox POP Coin load (640 ops, 0 5xx, exact 104,000-coin ledger parity).</p>
          </div>
          <div data-testid="guide-upgrade33-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Durable Rolling SLO Windows (1h/24h/7d/30d), Synthetic Journey Probes &amp; Canonical OpenAPI 3.1</div>
            <p className="text-zinc-400">Single-flight cached (10s/15s TTL), lossless batched PostgreSQL 1-minute route telemetry buckets survive deploys on <Link href="/status" className="text-red-400 underline">/status</Link> with automatic background 5-journey probe sweeps, with honest window-sufficiency badges, per-route p50/p95/p99 latency, and 5-journey control-plane vs data-plane probes (<code className="text-zinc-200">GET/POST /api/v1/platform/probes</code>). The canonical <code className="text-zinc-200">https://api.popdeploy.dev</code> OpenAPI 3.1.0 spec (<code className="text-zinc-200">/api/v1/openapi.json</code>) is CI-linted with typed schemas, path params, and auth conformance tests.</p>
          </div>
          <div id="runbooks" data-testid="guide-upgrade32-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Public Status Page, 99.9% SLO Error-Budget Burn Rate &amp; Zero-Downtime Key Rotation</div>
            <p className="text-zinc-400">Monitor live component health, incidents, and subprocessor transparency on <Link href="/status" className="text-red-400 underline">/status</Link> (<code className="text-zinc-200">GET /api/v1/platform/status</code> + <code className="text-zinc-200">GET /api/v1/observability/slo</code>), rotate project API keys with configurable 1h–72h grace windows on <Link href="/baas" className="text-red-400 underline">/baas</Link>, and automate releases, migrations, and budgets via <code className="text-zinc-200">@popdeploy/cli</code> &amp; <code className="text-zinc-200">@popdeploy/sdk</code> (<code className="text-zinc-200">docs/RUNBOOKS.md</code>).</p>
          </div>
          <div data-testid="guide-upgrade31-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">PopApp Social Pilot, Timed Backup/Restore &amp; Reliability Evidence Pack</div>
            <p className="text-zinc-400">Inspect real measured PostgreSQL 17.12 reliability proofs — PopApp full-stack pilot (6/6 checks), 2×2 pooled <code className="text-zinc-200">SET LOCAL</code> RLS isolation (8/8), canary rollback RTO (<strong className="text-white">1ms</strong>), and timed <code className="text-zinc-200">pg_dump</code> / scratch-DB <code className="text-zinc-200">psql</code> restore RTO (<strong className="text-white">31ms</strong>, 100% SHA-256 parity) — or run a live pilot drill on <Link href="/observability" className="text-red-400 underline">/observability</Link> and <code className="text-zinc-200">GET /api/v1/platform/evidence</code>.</p>
          </div>
          <div data-testid="guide-upgrade30-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">6-Step Migration Safety System, Budget Hard Caps &amp; OpenAPI 3.1</div>
            <p className="text-zinc-400">Start with the low-risk <strong className="text-white">PopDeploy Hosting + Existing Supabase</strong> wedge, rehearse SHA-256 parity checksums before cutover, download a lock-in-free Portable Exit Bundle on <Link href="/migrate" className="text-red-400 underline">/migrate</Link>, enforce per-project hard spend caps (402) on <Link href="/billing" className="text-red-400 underline">/billing</Link>, and inspect the live <code className="text-zinc-200">/api/v1/openapi.json</code> spec.</p>
          </div>
          <div data-testid="guide-releases-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Immutable Full-Stack Release Manifests, Idempotent Operations &amp; 2×2 Isolation Gate</div>
            <p className="text-zinc-400">Bind code SHA-256 artifact digest, schema version, env config digest, and feature flag snapshot into one immutable release with automated preflight gating, canary rollouts (5%/25%/100%), timed rollback, crash-resumable idempotent provisioning, transaction-scoped Postgres <code className="text-zinc-200">SET LOCAL</code> RLS, and instant end-user JWT revocation on <Link href="/deployments" className="text-red-400 underline">/deployments</Link>.</p>
          </div>
          <div data-testid="guide-waf-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Per-Project Edge WAF, Sliding-Window Rate Limiting &amp; Geo/Bot Shield</div>
            <p className="text-zinc-400">Replace Vercel Enterprise Firewall ($2,500+/mo add-on) and third-party WAF bills with built-in per-project sliding-window rate limiting (429 + <code className="text-zinc-200">Retry-After</code>), CIDR/Geo blocking, Cloudflare Turnstile bot challenges, custom priority rules, and inline Edge Worker enforcement (<code className="text-zinc-200">/_popdeploy/waf</code>) via <code className="text-zinc-200">pop.waf</code> on <Link href="/waf" className="text-red-400 underline">/waf</Link>.</p>
          </div>
          <div data-testid="guide-mediaopt-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">On-the-Fly Edge Image Optimization &amp; Signed R2 Storage SDK</div>
            <p className="text-zinc-400">Replace Vercel Image Optimization ($5/1k source images) and Supabase Storage egress fees with built-in bilinear Edge resizing (<code className="text-zinc-200">/_popdeploy/img/&lt;bucket&gt;/&lt;key&gt;?w=640&amp;q=80&amp;fmt=auto</code>), LRU edge caching, and HMAC-SHA256 signed zero-egress R2 uploads via <code className="text-zinc-200">pop.storage</code> on <Link href="/storage" className="text-red-400 underline">/storage</Link>.</p>
          </div>
          <div data-testid="guide-queues-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
                <div className="font-semibold text-white">Durable Background Queues (with DLQ Replay) &amp; Transactional Email Studio</div>
                <p className="text-zinc-400">Replace Upstash QStash, Inngest, and external email dashboards with HMAC-SHA256 signed HTTP job queues, exponential backoff retries, 1-click Dead-Letter Queue (DLQ) replay, and reusable <code className="text-zinc-200">{"{{variable}}"}</code> transactional email templates callable from <code className="text-zinc-200">pop.queues.enqueue</code> and <code className="text-zinc-200">pop.emails.send</code> on <Link href="/queues" className="text-red-400 underline">/queues</Link>.</p>
              </div>
              <div data-testid="guide-flags-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Edge Feature Flags, A/B Experiments &amp; Instant Kill Switches</div>
            <p className="text-zinc-400">Replace LaunchDarkly and Vercel Enterprise Flags with deterministic SHA-256 sticky bucketing at the Edge (<code className="text-zinc-200">/_popdeploy/flags</code>), 1-click Instant Kill Switches, and built-in A/B conversion lift paired with Core Web Vitals (LCP) via <code className="text-zinc-200">pop.flags</code> on <Link href="/flags" className="text-red-400 underline">/flags</Link>.</p>
          </div>
          <div data-testid="guide-preview-branches-highlight" className="rounded-xl border border-red-500/30 bg-black/60 p-3.5 space-y-1">
            <div className="font-semibold text-white">Full-Stack PR Preview Branches (Edge + Isolated Postgres)</div>
            <p className="text-zinc-400">Go beyond Vercel previews and Supabase branching: every Git PR automatically gets an Edge preview URL paired with an isolated Postgres DB branch, auto-injected <code className="text-zinc-200">DATABASE_URL</code>, live schema diff + promotion SQL, and automatic teardown on PR merge in <Link href="/deployments" className="text-red-400 underline">/deployments</Link> &amp; <Link href="/databases" className="text-red-400 underline">/databases</Link>.</p>
          </div>
        </div>
      </section>

      {/* Your First 5 Minutes Checklist */}
      <section
        data-testid="first-five-minutes-card"
        className="rounded-2xl border border-white/10 bg-[#09090b] p-5"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <Sparkles className="h-4 w-4 text-red-400" />
              <h2 className="text-lg font-semibold text-white">Your First 5 Minutes on PopDeploy</h2>
            </div>
            <p className="mt-1 text-xs text-zinc-400">
              Tick off each milestone as you explore — your progress saves automatically in this browser.
            </p>
          </div>
          <div className="flex items-center gap-3">
            <span
              data-testid="guide-checklist-progress"
              className="rounded-full border border-white/10 bg-white/[0.04] px-3 py-1 text-xs font-medium text-zinc-200"
            >
              {checkedIds.length} / {FIRST_FIVE_MINUTES.length} completed ({checklistPct}%)
            </span>
            {checkedIds.length > 0 && (
              <button
                type="button"
                onClick={resetChecklist}
                className="inline-flex items-center gap-1 rounded-lg border border-white/10 px-2.5 py-1 text-xs text-zinc-400 transition hover:border-white/25 hover:text-white"
              >
                <RotateCcw className="h-3 w-3" /> Reset
              </button>
            )}
          </div>
        </div>

        <div className="mt-3 h-1.5 w-full overflow-hidden rounded-full bg-white/10">
          <div
            className="h-full rounded-full bg-red-600 transition-all duration-300"
            style={{ width: checklistPct + "%" }}
          />
        </div>

        <div className="mt-4 grid grid-cols-1 gap-2.5 lg:grid-cols-2">
          {FIRST_FIVE_MINUTES.map((item) => {
            const done = checkedIds.includes(item.id);
            return (
              <div
                key={item.id}
                data-testid={"checklist-item-" + item.id}
                className={
                  "flex items-start justify-between gap-3 rounded-xl border p-3.5 transition " +
                  (done
                    ? "border-red-500/30 bg-red-500/[0.06]"
                    : "border-white/10 bg-[#0d0d10] hover:border-white/20")
                }
              >
                <button
                  type="button"
                  onClick={() => toggleChecked(item.id)}
                  data-testid={"checklist-toggle-" + item.id}
                  aria-pressed={done}
                  className="flex flex-1 items-start gap-3 text-left"
                >
                  {done ? (
                    <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-red-400" />
                  ) : (
                    <Circle className="mt-0.5 h-5 w-5 shrink-0 text-zinc-500" />
                  )}
                  <div>
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={
                          "text-sm font-medium " + (done ? "text-zinc-300 line-through" : "text-white")
                        }
                      >
                        {item.title}
                      </span>
                      <span className="inline-flex items-center gap-1 rounded bg-white/[0.05] px-1.5 py-0.5 text-[10px] text-zinc-400">
                        <Clock className="h-2.5 w-2.5" /> {item.estimatedTime}
                      </span>
                    </div>
                    <p className="mt-0.5 text-xs text-zinc-400">{item.description}</p>
                  </div>
                </button>
                <Link
                  href={item.href}
                  className="shrink-0 rounded-lg border border-white/10 bg-white/[0.03] px-2.5 py-1.5 text-xs font-medium text-zinc-300 transition hover:border-red-500/40 hover:text-white"
                >
                  {item.actionLabel}
                </Link>
              </div>
            );
          })}
        </div>
      </section>

      {/* Search & Category Filter */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="relative min-w-[260px] flex-1 max-w-md">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-500" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search features, e.g. GitHub, Postgres, R2, DNS, logs..."
            data-testid="guide-search-input"
            className="w-full rounded-lg border border-white/10 bg-[#0d0d10] py-2 pl-9 pr-3 text-sm text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {CATEGORIES.map((cat) => {
            const active = category === cat;
            return (
              <button
                key={cat}
                type="button"
                onClick={() => setCategory(cat)}
                data-testid={"guide-cat-" + cat.toLowerCase().replace(/[^a-z0-9]+/g, "-")}
                className={
                  "rounded-lg border px-3 py-1.5 text-xs font-medium transition " +
                  (active
                    ? "border-red-500/50 bg-red-600/20 text-white"
                    : "border-white/10 bg-[#0d0d10] text-zinc-400 hover:border-white/25 hover:text-white")
                }
              >
                {cat}
              </button>
            );
          })}
        </div>
      </div>

      {/* Expandable Feature Walkthrough Cards */}
      {filteredSteps.length === 0 ? (
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-8 text-center text-sm text-zinc-400">
          No guide topics match &ldquo;{search}&rdquo;. Try clearing your filter or searching for{" "}
          <span className="text-white">Deployments</span>, <span className="text-white">Postgres</span>, or{" "}
          <span className="text-white">Domains</span>.
        </div>
      ) : (
        <div className="space-y-3">
          {filteredSteps.map((step) => {
            const expanded = expandedIds.includes(step.id) || search.trim().length > 0;
            return (
              <article
                key={step.id}
                data-testid={"guide-card-" + step.id}
                className="overflow-hidden rounded-xl border border-white/10 bg-[#09090b] transition hover:border-white/20"
              >
                <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
                  <button
                    type="button"
                    onClick={() => toggleExpanded(step.id)}
                    className="flex flex-1 items-center gap-3 text-left"
                  >
                    <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg border border-red-500/35 bg-red-500/10 font-mono text-xs font-bold text-red-400">
                      {step.number}
                    </span>
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <h3 className="text-base font-semibold text-white">{step.title}</h3>
                        <span className="rounded-full border border-white/10 bg-white/[0.04] px-2 py-0.5 text-[11px] text-zinc-400">
                          {step.category}
                        </span>
                      </div>
                      <p className="mt-0.5 text-xs text-zinc-400">{step.summary}</p>
                    </div>
                  </button>

                  <div className="flex items-center gap-2">
                    <Link
                      href={step.href}
                      className="inline-flex items-center gap-1 rounded-lg border border-red-500/35 bg-red-500/10 px-3 py-1.5 text-xs font-medium text-red-200 transition hover:bg-red-500/20"
                    >
                      {step.ctaLabel} <ArrowRight className="h-3.5 w-3.5" />
                    </Link>
                    <button
                      type="button"
                      onClick={() => toggleExpanded(step.id)}
                      aria-label={expanded ? "Collapse walkthrough" : "Expand walkthrough"}
                      className="rounded-lg border border-white/10 p-1.5 text-zinc-400 transition hover:border-white/25 hover:text-white"
                    >
                      {expanded ? <ChevronUp className="h-4 w-4" /> : <ChevronDown className="h-4 w-4" />}
                    </button>
                  </div>
                </div>

                {expanded && (
                  <div className="space-y-4 border-t border-white/10 bg-[#0d0d10] px-5 py-4">
                    <ol className="space-y-2">
                      {step.howTo.map((line, i) => (
                        <li key={i} className="flex items-start gap-2.5 text-sm text-zinc-300">
                          <Check className="mt-1 h-3.5 w-3.5 shrink-0 text-red-400" />
                          <span>{line}</span>
                        </li>
                      ))}
                    </ol>
                    <div className="flex items-start gap-2.5 rounded-lg border border-red-500/20 bg-red-500/[0.06] px-3.5 py-2.5 text-xs text-zinc-200">
                      <Lightbulb className="mt-0.5 h-3.5 w-3.5 shrink-0 text-red-400" />
                      <span>
                        <strong className="text-white">Pro Tip:</strong> {step.proTip}
                      </span>
                    </div>
                  </div>
                )}
              </article>
            );
          })}
        </div>
      )}
    
      <CompatibilityMatrixPanel testId="guide-compatibility-matrix" />
    </div>
  );
}
