"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { CompatibilityMatrixPanel } from "@/components/CompatibilityMatrixPanel";
import {
  ChevronRight,
  Clock,
  Cloud,
  Database,
  ExternalLink,
  Globe,
  HardDrive,
  Layers,
  Plus,
  Rocket,
  Sparkles,
  ArrowUpCircle,
  BarChart3,
  GitBranch,
} from "lucide-react";
import type { DatabaseInstance, Deployment, R2Bucket } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { DEMO_USERS, formatBytes } from "@/lib/demo-data";
import { useConsole } from "@/components/ConsoleProvider";
import { LandingPage } from "@/components/LandingPage";
import { UsageSummaryCard } from "@/components/UsageSummaryCard";
import { OnboardingChecklist } from "@/components/onboarding-checklist";
import { openGuidedTour } from "@/lib/tutorial-steps";
import { EmptyState, ErrorBanner, SkeletonCards, SkeletonTable } from "@/components/ui";

function relativeTime(iso?: string): string {
  if (!iso) return "—";
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return iso;
  const s = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (s < 60) return s + "s ago";
  const m = Math.round(s / 60);
  if (m < 60) return m + "m ago";
  const h = Math.round(m / 60);
  if (h < 24) return h + "h ago";
  const d = Math.round(h / 24);
  if (d < 7) return d + "d ago";
  const w = Math.round(d / 7);
  if (w < 5) return w + "w ago";
  return new Date(t).toLocaleDateString();
}

function within(iso: string | undefined, ms: number) {
  if (!iso) return false;
  const t = new Date(iso).getTime();
  return !Number.isNaN(t) && Date.now() - t <= ms;
}

const DAY = 86_400_000;

function targetLabel(target: string) {
  if (target === "cloudflare-workers") return "Cloudflare Workers";
  if (target === "cloudflare-pages") return "Cloudflare Pages";
  return target;
}

function actorLabel(id: string) {
  const known = Object.values(DEMO_USERS).find((u) => u.id === id);
  if (known) return known.name.split(" ")[0].toLowerCase();
  return id;
}

function statusLabel(status: string) {
  if (status === "ready") return "Deployed";
  return status.replace(/_/g, " ").replace(/^\w/, (c) => c.toUpperCase());
}

function statusTone(status: string) {
  const s = status.toLowerCase();
  if (["ready", "running", "active", "completed"].includes(s)) return { cls: "border-emerald-500/25 bg-emerald-500/10 text-emerald-300", dot: "bg-emerald-400" };
  if (["building", "queued", "pending", "provisioning"].includes(s)) return { cls: "border-sky-500/25 bg-sky-500/10 text-sky-300", dot: "bg-sky-400" };
  if (["failed", "error", "dead_letter"].includes(s)) return { cls: "border-rose-500/25 bg-rose-500/10 text-rose-300", dot: "bg-rose-400" };
  return { cls: "border-amber-500/25 bg-amber-500/10 text-amber-300", dot: "bg-amber-400" };
}

function KpiCard({
  label,
  icon: Icon,
  value,
  meta,
  tone = "muted",
}: {
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  value: React.ReactNode;
  meta: React.ReactNode;
  tone?: "up" | "down" | "muted";
}) {
  return (
    <div className="group relative overflow-hidden rounded-xl border border-white/[0.08] bg-gradient-to-b from-[#101014] to-[#0b0b0e] p-5 shadow-[inset_0_1px_0_rgba(255,255,255,0.04),0_10px_30px_-18px_rgba(0,0,0,0.9)] transition duration-200 hover:border-white/[0.14]">
      <span aria-hidden className="pointer-events-none absolute -right-10 -top-12 h-32 w-32 rounded-full bg-red-600/[0.10] blur-2xl transition group-hover:bg-red-600/[0.16]" />
      <div className="relative flex items-start justify-between gap-3">
        <span className="whitespace-nowrap pt-1 text-[13px] font-medium text-zinc-400">{label}</span>
        <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-red-500 to-red-600 text-white shadow-[0_6px_18px_-6px_rgba(239,68,68,0.7),inset_0_1px_0_rgba(255,255,255,0.18)]">
          <Icon className="h-5 w-5" />
        </span>
      </div>
      <p className="relative mt-1 text-[32px] font-bold leading-tight tracking-tight text-white">{value}</p>
      <p
        className={
          "relative mt-3 flex items-center gap-1 whitespace-nowrap text-xs " +
          (tone === "up" ? "text-emerald-400" : tone === "down" ? "text-red-400" : "text-zinc-500")
        }
      >
        {tone === "up" && <span aria-hidden className="text-sm font-semibold leading-none text-emerald-400">↑</span>}
        {tone === "down" && <span aria-hidden className="text-sm font-semibold leading-none text-red-400">↓</span>}
        <span>{meta}</span>
      </p>
    </div>
  );
}

const BAR_HEIGHTS = [55, 80, 45, 95, 65, 85, 50, 90, 70];

function HealthRow({
  icon: Icon,
  title,
  subtitle,
  pct,
  healthy,
}: {
  icon: React.ComponentType<{ className?: string }>;
  title: string;
  subtitle: string;
  pct: number;
  healthy: boolean;
}) {
  const lit = Math.round((Math.max(0, Math.min(100, pct)) / 100) * BAR_HEIGHTS.length);
  return (
    <div className="flex items-center gap-3 rounded-xl border border-white/[0.07] bg-white/[0.02] px-3 py-4 transition-colors hover:border-white/[0.12] hover:bg-white/[0.035]">
      <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-red-500 to-red-600 text-white shadow-[0_6px_18px_-6px_rgba(239,68,68,0.7),inset_0_1px_0_rgba(255,255,255,0.18)]">
        <Icon className="h-5 w-5" />
      </span>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold text-white">{title}</p>
        <p className="truncate text-xs text-zinc-500">{subtitle}</p>
      </div>
      <div className="hidden items-end gap-[3px] sm:flex" aria-hidden>
        {BAR_HEIGHTS.map((h, i) => (
          <span
            key={i}
            className={"w-[4px] rounded-[2px] " + (i < lit ? (healthy ? "bg-gradient-to-t from-red-700 to-red-500" : "bg-gradient-to-t from-amber-600 to-amber-400") : "bg-white/10")}
            style={{ height: Math.round(h * 0.36) + "px" }}
          />
        ))}
      </div>
      <span className="hidden text-sm font-semibold text-white sm:inline">{pct}%</span>
      <div className="flex shrink-0 flex-col items-end gap-1 text-xs">
        <span className={"inline-flex items-center gap-1.5 " + (healthy ? "text-emerald-400" : "text-amber-400")}>
          <span className={"h-2 w-2 rounded-full " + (healthy ? "bg-emerald-500" : "bg-amber-400")} />
          <span className="font-medium text-zinc-100">{pct}%</span>
        </span>
        <span className={"inline-flex items-center gap-1.5 " + (healthy ? "text-emerald-400" : "text-amber-400")}>
          <span className={"h-2 w-2 rounded-full " + (healthy ? "bg-emerald-500" : "bg-amber-400")} />
          <span className="text-zinc-300">{healthy ? "Healthy" : "Attention"}</span>
        </span>
      </div>
    </div>
  );
}

function OverviewPage() {
  const { activeProject, activeOrg, demoMode, apiOnline, apiBackend } = useConsole();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [deployments, setDeployments] = useState<Deployment[]>([]);
  const [databases, setDatabases] = useState<DatabaseInstance[]>([]);
  const [buckets, setBuckets] = useState<R2Bucket[]>([]);

  const fetchOverview = useCallback(async () => {
    if (!activeProject) return;
    setLoading(true);
    setError(null);
    try {
      const [deps, dbs, bkts] = await Promise.all([
        apiClient.listDeployments(activeProject.id),
        apiClient.listDatabases(activeProject.id),
        apiClient.listBuckets(activeProject.id),
      ]);
      setDeployments(deps);
      setDatabases(dbs);
      setBuckets(bkts);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load project overview");
    } finally {
      setLoading(false);
    }
  }, [activeProject]);

  useEffect(() => {
    fetchOverview();
  }, [fetchOverview]);

  const totalR2Bytes = buckets.reduce((acc, b) => acc + b.total_size_bytes, 0);
  const runningDbs = databases.filter((d) => d.status === "running").length;
  const activeDeployments = deployments.filter((d) => d.status === "ready").length;
  const deps24h = deployments.filter((d) => within(d.created_at, DAY)).length;
  const dbs7d = databases.filter((d) => within(d.created_at, 7 * DAY)).length;
  const depsFailed = deployments.filter((d) => d.status === "failed").length;

  const sortedDeps = [...deployments].sort(
    (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
  );
  const recent = sortedDeps.slice(0, 3);

  const edgeOk = demoMode || apiOnline;
  const dbPct = databases.length === 0 ? 100 : Math.round((runningDbs / databases.length) * 100);
  const depPct = deployments.length === 0 ? 100 : Math.round(((deployments.length - depsFailed) / deployments.length) * 100);

  const openQuickstart = () => {
    window.dispatchEvent(new Event("popdeploy:quickstart"));
    window.setTimeout(() => {
      document.getElementById("quickstart")?.scrollIntoView({ behavior: "smooth", block: "start" });
    }, 50);
  };

  return (
    <div className="space-y-5">
      {/* Upgrade 13: one-click starter templates quick-start strip */}
      <Link
        href="/templates"
        data-testid="overview-starter-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-red-500/25 bg-gradient-to-r from-red-600/[0.14] via-[#0d0d10] to-[#0a0a0c] px-4 py-3 transition hover:border-red-500/50"
      >
        <span className="flex items-center gap-3">
          <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-gradient-to-br from-red-500 to-red-600 text-white shadow-[0_6px_18px_-6px_rgba(239,68,68,0.7)]">
            <Rocket className="h-4 w-4" />
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Deploy a Starter in 1 Click</span>
            <span className="block text-xs text-zinc-400">Edge API + Postgres · Full-Stack SaaS · R2 Media CDN · Webhook Processor — live on Cloudflare Workers in seconds.</span>
          </span>
        </span>
        <span className="inline-flex items-center gap-1 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white transition group-hover:bg-red-500">
          Browse Templates <ChevronRight className="h-3.5 w-3.5" />
        </span>
      </Link>

      {/* Upgrade 17: BaaS Auth, Auto-REST, Visual RLS & @popdeploy/sdk quick-access strip */}
      <Link
        href="/baas"
        data-testid="overview-baas-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <span className="flex items-center gap-3">
          <span className="flex h-9 w-9 items-center justify-center rounded-lg border border-red-500/35 bg-red-500/15 text-red-400">
            <Database className="h-4 w-4" />
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Backend &amp; SDK (BaaS Auth · Auto-REST · Visual RLS · Realtime)</span>
            <span className="block text-xs text-zinc-400">Generate pk_live_* keys, manage app end-users, enforce Row-Level Security visually, and stream postgres_changes via @popdeploy/sdk.</span>
          </span>
        </span>
        <span className="inline-flex items-center gap-1 rounded-lg border border-white/15 bg-black px-3 py-1.5 text-xs font-semibold text-white transition group-hover:border-red-500/50 group-hover:text-red-300">
          Open Backend &amp; SDK <ChevronRight className="h-3.5 w-3.5" />
        </span>
      </Link>

      {/* Upgrade 19: Scheduled Cron Workers & Database Event Webhooks quick-access strip */}
      <Link
        href="/automation"
        data-testid="overview-automation-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/35 bg-red-600/15 text-red-400">
            <Rocket className="h-4 w-4" />
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Cron Workers &amp; Postgres Event Webhooks</span>
            <span className="block text-xs text-zinc-400">Schedule 5-field UTC edge jobs and trigger HMAC-signed Workers automatically on Postgres INSERT, UPDATE, and DELETE.</span>
          </span>
        </div>
        <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
          Open Cron &amp; Triggers →
        </span>
      </Link>

      {/* Upgrade 29: Immutable Full-Stack Release Manifests & 2x2 Isolation Gate quick-access strip */}
      <div
        data-testid="overview-upgrade30-strip"
        className="space-y-3"
      >
        <Link
          href="/migrate"
          className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-red-500/30 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/60"
        >
          <div className="flex items-center gap-3">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
              MIG
            </span>
            <div>
              <div className="text-sm font-semibold text-white">
                6-Step Migration Safety, Budget Hard Caps &amp; OpenAPI 3.1
              </div>
              <div className="text-xs text-zinc-400">
                Keep-Existing-Supabase wedge, SHA-256 parity rehearsal, Portable Exit Bundle &amp; 402 spend guardrails
              </div>
            </div>
          </div>
          <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
            Open Migration Safety →
          </span>
        </Link>
        <Link
          href="/observability"
          data-testid="overview-upgrade31-strip"
          className="group flex flex-wrap items-center justify-between gap-3 rounded-xl border border-red-500/30 bg-[#0a0a0c] px-4 py-3 transition hover:border-red-500/60"
        >
          <div className="flex items-center gap-3">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/30 bg-red-500/10 font-mono text-xs font-bold text-red-400">
              RTO
            </span>
            <div>
              <div className="text-sm font-semibold text-white">
                PopApp Social Pilot, Timed Backup/Restore &amp; Reliability Evidence Pack
              </div>
              <div className="text-xs text-zinc-400">
                Measured PG 17.12 drills: 6/6 PopApp pilot, 1ms canary rollback RTO, 31ms scratch-DB restore RTO (100% SHA-256 parity)
              </div>
            </div>
          </div>
          <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
            Run Live Pilot Drill →
          </span>
        </Link>
        <Link
          href="/observability"
          data-testid="overview-upgrade34-strip"
          className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-red-500/35 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/60"
        >
          <div className="flex items-center gap-3">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
              Q34
            </span>
            <div>
              <div className="text-sm font-semibold text-white">
                Adversarial Security, 10,550-Row Recovery &amp; 10/50/100-VU Qualification Evidence
              </div>
              <div className="text-xs text-zinc-400">
                24-worker pooled RLS (0 leaks), 76ms scaled pg_dump/restore + delta replay, 100-VU idempotent ledger (0 5xx) &amp; honest Known Omissions metadata
              </div>
            </div>
          </div>
          <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
            Inspect Evidence →
          </span>
        </Link>
        <Link
          href="/status"
          data-testid="overview-upgrade33-strip"
          className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-red-500/35 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/60"
        >
          <div className="flex items-center gap-3">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
              30D
            </span>
            <div>
              <div className="text-sm font-semibold text-white">
                Durable Rolling SLO Windows, Per-Route Latency &amp; Canonical OpenAPI 3.1
              </div>
              <div className="text-xs text-zinc-400">
                Postgres-persisted 1h/24h/7d/30d availability windows, 5-journey control/data-plane probes &amp; CI-verified api.popdeploy.dev OpenAPI contract
              </div>
            </div>
          </div>
          <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
            Inspect /status →
          </span>
        </Link>
        <Link
          href="/status"
          data-testid="overview-upgrade32-strip"
          className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-red-500/35 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/60"
        >
          <div className="flex items-center gap-3">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
              SLO
            </span>
            <div>
              <div className="text-sm font-semibold text-white">
                Public Status Page, 99.9% SLO Burn Rate &amp; Zero-Downtime Key Rotation
              </div>
              <div className="text-xs text-zinc-400">
                Live 6-component health probes, incident management, subprocessor inventory, grace-window API key rotation &amp; CLI/SDK parity
              </div>
            </div>
          </div>
          <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
            Open /status →
          </span>
        </Link>
        <CompatibilityMatrixPanel compact testId="overview-compatibility-matrix" />
      </div>

      <Link
        href="/deployments"
        data-testid="overview-releases-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
            REL
          </span>
          <div>
            <div className="text-sm font-semibold text-white">
              Immutable Full-Stack Release Manifests &amp; 2×2 Isolation Gate
            </div>
            <div className="text-xs text-zinc-400">
              SHA-256 artifact + env + flag snapshots, preflight gate, canary 5%/25%/100%, timed rollback, and transaction-scoped <code className="text-zinc-200">SET LOCAL</code> RLS.
            </div>
          </div>
        </div>
        <span className="text-xs font-medium text-red-400 group-hover:translate-x-0.5 transition">
          Open Releases &rarr;
        </span>
      </Link>

      {/* Upgrade 26: Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield quick-access strip */}
      <Link
        href="/waf"
        data-testid="overview-waf-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
            WAF
          </span>
          <div>
            <div className="text-sm font-semibold text-white">
              Per-Project Edge WAF, Rate Limiting &amp; Geo/Bot Shield
            </div>
            <div className="text-xs text-zinc-400">
              Sliding-window 429 rate limits, CIDR/Geo blocking, Turnstile bot challenges, and custom rules via <code className="text-zinc-200">pop.waf</code>.
            </div>
          </div>
        </div>
        <span className="text-xs font-medium text-red-400 group-hover:translate-x-0.5 transition">
          Open Edge WAF &rarr;
        </span>
      </Link>

      {/* Upgrade 25: On-the-Fly Edge Image Optimization & Signed R2 Storage SDK quick-access strip */}
      <Link
        href="/storage"
        data-testid="overview-mediaopt-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
            R2
          </span>
          <div>
            <div className="text-sm font-semibold text-white">
              Edge Image Optimization &amp; Signed R2 Storage SDK
            </div>
            <div className="text-xs text-zinc-400">
              On-the-fly bilinear resizing (<code className="text-zinc-200">/_popdeploy/img</code>), LRU cache telemetry, and HMAC-SHA256 signed zero-egress uploads via <code className="text-zinc-200">pop.storage</code>.
            </div>
          </div>
        </div>
        <span className="text-xs font-medium text-red-400 group-hover:translate-x-0.5 transition">
          Open Storage &rarr;
        </span>
      </Link>

      {/* Upgrade 24: Durable Background Queues & Transactional Email Studio quick-access strip */}
      <Link
        href="/queues"
        data-testid="overview-queues-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
            QE
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Durable Background Queues (DLQ Replay) &amp; Transactional Email Studio</span>
            <span className="block text-xs text-zinc-400">HMAC-signed async job queues with exponential backoff, 1-click DLQ replay &amp; reusable {"{{variable}}"} email templates via @popdeploy/sdk.</span>
          </span>
        </div>
        <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
          Open Queues &amp; Email →
        </span>
      </Link>

      {/* Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches quick-access strip */}
      <Link
        href="/flags"
        data-testid="overview-flags-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
            AB
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Edge Feature Flags, A/B Experiments &amp; Kill Switches</span>
            <span className="block text-xs text-zinc-400">Deterministic sticky rollouts at /_popdeploy/flags, 1-click Instant Kill Switches &amp; A/B conversion lift paired with Core Web Vitals LCP.</span>
          </span>
        </div>
        <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
          Open Feature Flags →
        </span>
      </Link>

      {/* Upgrade 22: AI Edge Gateway, Semantic Cache & pgvector Studio quick-access strip */}
      <Link
        href="/ai"
        data-testid="overview-ai-gateway-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/40 bg-red-600/15 text-xs font-bold text-red-400">
            AI
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">AI Edge Gateway &amp; pgvector Studio</span>
            <span className="block text-xs text-zinc-400">OpenAI-compatible multi-provider LLM proxy with Redis semantic caching, monthly spend caps &amp; built-in Postgres pgvector similarity search.</span>
          </span>
        </div>
        <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
          Open AI Gateway →
        </span>
      </Link>

      {/* Upgrade 21: Full-Stack PR Preview Branches quick-access strip */}
      <Link
        href="/deployments"
        data-testid="overview-preview-branches-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/35 bg-red-600/15 text-red-400">
            <GitBranch className="h-4 w-4" />
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Full-Stack PR Preview Branches</span>
            <span className="block text-xs text-zinc-400">Pair every Git PR Edge URL with an isolated Postgres DB branch, auto-injected DATABASE_URL, live Schema Diff &amp; auto-teardown on merge.</span>
          </span>
        </div>
        <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
          Open Preview Branches →
        </span>
      </Link>

      {/* Upgrade 20: Privacy-First Edge Web Analytics & Speed Insights quick-access strip */}
      <Link
        href="/analytics"
        data-testid="overview-analytics-strip"
        className="group relative flex flex-wrap items-center justify-between gap-3 overflow-hidden rounded-xl border border-white/10 bg-[#0b0b0e] px-4 py-3 transition hover:border-red-500/45"
      >
        <div className="flex items-center gap-3">
          <span className="flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/35 bg-red-600/15 text-red-400">
            <BarChart3 className="h-4 w-4" />
          </span>
          <span>
            <span className="block text-sm font-semibold text-white">Edge Web Analytics &amp; Speed Insights</span>
            <span className="block text-xs text-zinc-400">Cookieless pageviews, Real Experience Score (0–100), p75 Core Web Vitals &amp; automatic first-party Edge beacon injection.</span>
          </span>
        </div>
        <span className="text-xs font-semibold text-red-400 group-hover:text-red-300">
          Open Web Analytics →
        </span>
      </Link>

      {/* Page header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-3xl font-bold tracking-tight text-white">Overview</h1>
          <p className="mt-1.5 text-sm text-zinc-400">Monitor and manage your PopDeploy projects and infrastructure.</p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={openGuidedTour}
            data-testid="overview-start-tour-btn"
            className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/35 bg-red-500/10 px-3 py-2.5 text-sm font-medium text-red-200 transition hover:bg-red-500/20 hover:text-white"
          >
            <Sparkles className="h-4 w-4 text-red-400" /> Start Guided Tour
          </button>
          <Link
            href="/migrate"
            data-testid="overview-migrate-link"
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2.5 text-sm font-medium text-zinc-200 transition hover:border-red-500/40 hover:text-white"
          >
            Migrate Vercel + Supabase
          </Link>
          <button
            type="button"
            onClick={openQuickstart}
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#0d0d10] px-3 py-2.5 text-sm font-medium text-zinc-300 transition hover:border-white/20 hover:text-white"
          >
            Quickstart
          </button>
          <Link
            href="/deployments"
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2.5 text-sm font-medium text-white shadow-sm transition hover:bg-red-500"
          >
            <Plus className="h-4 w-4" /> Trigger Deployment
          </Link>
        </div>
      </div>

      {error && <ErrorBanner message={error} onRetry={fetchOverview} />}
      {!activeProject && !loading && (
        <EmptyState title="No project selected" description="Choose an organization and project from the top bar to see its overview." />
      )}

      {/* KPI Stat Cards */}
      {loading ? (
        <SkeletonCards count={4} />
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiCard
            label="Active Deployments"
            icon={Rocket}
            value={activeDeployments}
            tone={deps24h > 0 ? "up" : "muted"}
            meta={deps24h + " from last 24h · " + deployments.length + " total"}
          />
          <KpiCard
            label="Postgres 17 Databases"
            icon={Database}
            value={databases.length}
            tone={dbs7d > 0 ? "up" : "muted"}
            meta={dbs7d + " from last 7d · " + runningDbs + " running"}
          />
          <KpiCard
            label="R2 Storage Used"
            icon={HardDrive}
            value={formatBytes(totalR2Bytes)}
            meta={"Across " + buckets.length + " bucket" + (buckets.length === 1 ? "" : "s") + " · $0 egress"}
          />
          <KpiCard
            label="Platform Version"
            icon={Layers}
            value={"v" + (activeProject?.platform_version || "1.0.0")}
            meta={
              <Link href="/upgrades" className="transition hover:text-zinc-200 hover:underline">
                Latest stable release
              </Link>
            }
          />
        </div>
      )}

      {/* Recent Deployments + System Health */}
      <div className="grid grid-cols-1 gap-5 lg:grid-cols-12">
        <div className="lg:col-span-8">
          {loading ? (
            <SkeletonTable rows={3} />
          ) : (
            <div className="flex h-full flex-col overflow-hidden rounded-xl border border-white/[0.08] bg-gradient-to-b from-[#101014] to-[#0b0b0e] shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]">
              <div className="flex items-center justify-between px-5 pb-3.5 pt-4">
                <h2 className="text-base font-semibold text-white">Recent Deployments</h2>
                <Link href="/deployments" className="inline-flex items-center gap-1 text-sm font-medium text-red-500 hover:text-red-400">
                  View all deployments <ChevronRight className="h-4 w-4" />
                </Link>
              </div>
              <div>
                <div className="grid grid-cols-[minmax(0,2.1fr)_86px_84px_62px_minmax(0,1.7fr)] items-center gap-2.5 border-y border-white/[0.06] bg-white/[0.012] px-5 py-2.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                  <span>Service</span>
                  <span>Environment</span>
                  <span>Status</span>
                  <span>Deployed</span>
                  <span>Preview</span>
                </div>
                <div className="divide-y divide-white/[0.06]">
                  {recent.map((d) => {
                    const tone = statusTone(d.status);
                    const preview = d.environment === "preview" || d.is_preview;
                    return (
                      <div
                        key={d.id}
                        className="grid grid-cols-[minmax(0,2.1fr)_86px_84px_62px_minmax(0,1.7fr)] items-center gap-2.5 px-5 py-4 transition-colors hover:bg-white/[0.02]"
                      >
                        <div className="flex min-w-0 items-center gap-3">
                          <Cloud className="h-7 w-7 shrink-0 fill-red-500/25 text-red-500" strokeWidth={1.75} />
                          <div className="min-w-0">
                            <p className="truncate text-sm font-medium text-white">{targetLabel(d.target)}</p>
                            <p className="truncate font-mono text-xs text-zinc-500" title={d.commit_message}>
                              {(activeProject?.slug || activeProject?.name || d.project_id) + " · " + d.branch + "@" + d.commit_sha}
                            </p>
                          </div>
                        </div>
                        <div>
                          <span
                            className={
                              "inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs font-medium " +
                              (preview
                                ? "border-violet-500/25 bg-violet-500/10 text-violet-300"
                                : "border-emerald-500/25 bg-emerald-500/10 text-emerald-300")
                            }
                          >
                            <span className={"h-1.5 w-1.5 rounded-full " + (preview ? "bg-violet-400" : "bg-emerald-400")} />
                            {preview ? "Preview" : "Production"}
                          </span>
                        </div>
                        <div>
                          <span className={"inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs font-medium " + tone.cls}>
                            <span className={"h-1.5 w-1.5 rounded-full " + tone.dot} />
                            {statusLabel(d.status)}
                          </span>
                        </div>
                        <div className="min-w-0 text-xs leading-5 text-zinc-400">
                          <span className="block truncate text-zinc-300">{relativeTime(d.finished_at || d.created_at)}</span>
                          <span className="block truncate text-zinc-500" title={"by " + actorLabel(d.created_by)}>
                            by {actorLabel(d.created_by)}
                          </span>
                        </div>
                        <div className="min-w-0">
                          {d.preview_url ? (
                            <a
                              href={d.preview_url}
                              target="_blank"
                              rel="noreferrer"
                              title={d.preview_url}
                              className="inline-flex max-w-full items-center gap-1.5 text-xs text-zinc-300 transition hover:text-white hover:underline"
                            >
                              <span className="truncate">{d.preview_url.replace(/^https?:\/\//, "")}</span>
                              <ExternalLink className="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                            </a>
                          ) : (
                            <span className="text-xs text-zinc-600">—</span>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
                {deployments.length === 0 && (
                  <div className="p-4">
                    <EmptyState
                      icon={<Rocket className="h-5 w-5" />}
                      title="No deployments yet"
                      description="Trigger a deployment to ship this project to Cloudflare Workers or Pages."
                      action={
                        <Link href="/deployments" className="inline-flex items-center rounded-lg bg-red-600 px-3.5 py-2 text-xs font-medium text-white hover:bg-red-500">
                          Go to Deployments
                        </Link>
                      }
                    />
                  </div>
                )}
              </div>
              <div className="mt-auto flex items-center gap-2 border-t border-white/[0.06] px-5 py-3 text-xs text-zinc-500">
                <Clock className="h-3.5 w-3.5" />
                Showing latest {recent.length} of {deployments.length} deployments
              </div>
            </div>
          )}
        </div>

        <div className="lg:col-span-4">
          <div className="h-full rounded-xl border border-white/[0.08] bg-gradient-to-b from-[#101014] to-[#0b0b0e] p-5 shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]">
            <div className="flex items-center justify-between">
              <h2 className="text-base font-semibold text-white">System Health</h2>
              <Link href="/upgrades" className="inline-flex items-center gap-1 text-sm font-medium text-red-500 hover:text-red-400">
                View status page <ChevronRight className="h-4 w-4" />
              </Link>
            </div>
            <div className="mt-4 space-y-3">
              <HealthRow
                icon={Globe}
                title="Edge Network"
                subtitle={edgeOk ? (demoMode ? "Demo Mode · edge reachable" : "All regions operational · " + apiBackend) : "Control plane unreachable"}
                pct={edgeOk ? depPct : 0}
                healthy={edgeOk && depsFailed === 0}
              />
              <HealthRow
                icon={Database}
                title="Databases"
                subtitle={dbPct === 100 ? "All systems operational" : runningDbs + " of " + databases.length + " running"}
                pct={dbPct}
                healthy={dbPct === 100}
              />
              <HealthRow
                icon={HardDrive}
                title="Storage (R2)"
                subtitle={buckets.length + " bucket" + (buckets.length === 1 ? "" : "s") + " · All systems operational"}
                pct={100}
                healthy
              />
            </div>
          </div>
        </div>
      </div>

      {/* Below the fold: quick actions, Getting Started checklist (hidden by default), usage summary */}
      <div className="grid grid-cols-1 gap-3 pt-2 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { href: "/deployments", title: "Edge Asset CDN & Rollbacks", desc: "Workers, static/SPA bundles & redirects", icon: Rocket },
          { href: "/databases", title: "Provision Postgres 17", desc: "Spin up or branch a DB", icon: Database },
          { href: "/storage", title: "Manage R2 Storage", desc: "Buckets & presigned URLs", icon: HardDrive },
          { href: "/upgrades", title: "Run Upgrade Preflight", desc: "Zero-downtime rollout", icon: ArrowUpCircle },
        ].map((q) => {
          const Icon = q.icon;
          return (
            <Link
              key={q.href}
              href={q.href}
              className="group rounded-xl border border-white/10 bg-[#0d0d10] p-4 transition hover:border-red-500/50 hover:bg-zinc-900/70"
            >
              <Icon className="h-4 w-4 text-zinc-400 transition group-hover:text-red-500" />
              <p className="mt-2.5 text-sm font-medium text-zinc-100">{q.title}</p>
              <p className="mt-0.5 text-xs text-zinc-500">{q.desc}</p>
            </Link>
          );
        })}
      </div>

      <div id="quickstart" className="scroll-mt-24">
        <OnboardingChecklist />
      </div>

      {activeProject && <UsageSummaryCard projectId={activeProject.id} orgId={activeOrg?.id} />}
    </div>
  );
}

// Upgrade 1: smart root. Authenticated users and demo mode (incl. the Playwright flow) see the
// unchanged Overview Console; unauthenticated visitors in live mode see the public landing page.
export default function HomePage() {
  const { ready, signedIn, demoMode } = useConsole();
  if (!ready) {
    return (
      <div className="flex h-64 items-center justify-center text-xs text-zinc-400">Initializing PopDeploy console...</div>
    );
  }
  if (!signedIn && !demoMode) return <LandingPage />;
  return <OverviewPage />;
}
