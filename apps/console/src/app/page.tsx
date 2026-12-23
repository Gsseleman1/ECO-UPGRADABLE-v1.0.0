"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  ArrowUpCircle,
  CheckCircle2,
  Database,
  ExternalLink,
  HardDrive,
  Rocket,
  ShieldCheck,
  Plus,
} from "lucide-react";
import type { DatabaseInstance, Deployment, R2Bucket } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { formatBytes } from "@/lib/demo-data";
import { useConsole } from "@/components/ConsoleProvider";
import { UsageSummaryCard } from "@/components/UsageSummaryCard";
import { OnboardingChecklist } from "@/components/onboarding-checklist";
import { EmptyState, ErrorBanner, PageHeader, SkeletonCards, SkeletonTable, StatusPill } from "@/components/ui";

export default function OverviewPage() {
  const { activeProject, activeOrg, demoMode, apiBackend } = useConsole();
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

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={(activeOrg?.name || "Organization") + " / Project Overview"}
        title={activeProject?.name || "Select a Project"}
        actions={<>
        {activeProject && (
          <Link
            href="/deployments"
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-2 text-xs font-medium text-white shadow-[0_0_20px_rgba(220,38,38,0.25)] transition hover:bg-red-500"
          >
            <Plus className="h-3.5 w-3.5" /> Trigger Deployment
          </Link>
        )}
        {activeProject && (
          <div className="flex items-center gap-2 font-mono text-xs text-zinc-400">
            <span className="rounded-md border border-white/10 bg-[#0d0d10] px-2.5 py-1">
              id: {activeProject.id}
            </span>
            <span className="rounded-md border border-white/10 bg-[#0d0d10] px-2.5 py-1">
              region: {activeProject.region}
            </span>
          </div>
        )}
        </>}
      />

      <OnboardingChecklist />

      {error && <ErrorBanner message={error} onRetry={fetchOverview} />}
      {!activeProject && !loading && (
        <EmptyState title="No project selected" description="Choose an organization and project from the top bar to see its overview." />
      )}

      {/* KPI Stat Cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {loading ? (
          <>
            <div className="sm:col-span-2 lg:col-span-4">
              <SkeletonCards count={4} />
            </div>
          </>
        ) : (
          <>
            <div className="rounded-xl border border-white/10 bg-[#0d0d10] p-5">
              <div className="flex items-center justify-between text-xs text-zinc-400">
                <span>Active Deployments</span>
                <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-red-600 text-white"><Rocket className="h-4 w-4" /></span>
              </div>
              <p className="mt-3 font-mono text-2xl font-bold text-white">
                {deployments.filter((d) => d.status === "ready").length}
              </p>
              <p className="mt-1 text-xs text-zinc-500">
                {deployments.length} total revisions on CF Edge
              </p>
            </div>

            <div className="rounded-xl border border-white/10 bg-[#0d0d10] p-5">
              <div className="flex items-center justify-between text-xs text-zinc-400">
                <span>Postgres 17 Databases</span>
                <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-red-600 text-white"><Database className="h-4 w-4" /></span>
              </div>
              <p className="mt-3 font-mono text-2xl font-bold text-white">
                {runningDbs} / {databases.length}
              </p>
              <p className="mt-1 text-xs text-zinc-500">Postgres 17.2 with pooling</p>
            </div>

            <div className="rounded-xl border border-white/10 bg-[#0d0d10] p-5">
              <div className="flex items-center justify-between text-xs text-zinc-400">
                <span>R2 Storage Used</span>
                <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-red-600 text-white"><HardDrive className="h-4 w-4" /></span>
              </div>
              <p className="mt-3 font-mono text-2xl font-bold text-white">
                {formatBytes(totalR2Bytes)}
              </p>
              <p className="mt-1 text-xs text-zinc-500">
                Across {buckets.length} R2 bucket(s) · $0 egress
              </p>
            </div>

            <div className="rounded-xl border border-white/10 bg-[#0d0d10] p-5">
              <div className="flex items-center justify-between text-xs text-zinc-400">
                <span>Platform Version</span>
                <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-red-600 text-white"><ArrowUpCircle className="h-4 w-4" /></span>
              </div>
              <p className="mt-3 font-mono text-2xl font-bold text-white">
                v{activeProject?.platform_version || "2.4.0"}
              </p>
              <p className="mt-1 text-xs text-red-400">Upgrade 2.5.0 available</p>
            </div>
          </>
        )}
      </div>

      {/* Quick Actions */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { href: "/deployments", title: "Trigger Deployment", desc: "Ship to Workers or Pages", icon: Rocket },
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

      {/* Recent Deployments + System Health */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
        <div className="lg:col-span-2">
          {loading ? (
            <SkeletonTable rows={3} />
          ) : (
            <div className="overflow-hidden rounded-xl border border-white/10 bg-[#0d0d10]">
              <div className="flex items-center justify-between border-b border-[#27272a] px-5 py-3.5">
                <h2 className="text-sm font-semibold text-zinc-100">Recent Deployments</h2>
                <Link href="/deployments" className="text-xs font-medium text-red-500 hover:text-red-400 hover:underline">
                  View all
                </Link>
              </div>
              <div className="divide-y divide-[#27272a]">
                {deployments.slice(0, 4).map((d) => (
                  <div key={d.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-xs font-medium text-zinc-100">{d.branch}</span>
                        <span className="font-mono text-[11px] text-zinc-500">@{d.commit_sha}</span>
                        <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                          {d.target}
                        </span>
                      </div>
                      <p className="mt-1 truncate text-xs text-zinc-400">{d.commit_message}</p>
                    </div>
                    <div className="flex items-center gap-3">
                      <a
                        href={d.preview_url}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 font-mono text-[11px] text-sky-400 hover:underline"
                      >
                        Preview <ExternalLink className="h-3 w-3" />
                      </a>
                      <StatusPill status={d.status} />
                    </div>
                  </div>
                ))}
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
            </div>
          )}
        </div>

        <div className="rounded-xl border border-white/10 bg-[#0d0d10] p-5">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-zinc-100">System Health</h2>
            <ShieldCheck className="h-4 w-4 text-red-400" />
          </div>
          <div className="mt-4 space-y-3 text-xs">
            {[
              { name: "Control Plane API", detail: demoMode ? "Demo Mode Fallback" : "Live (" + apiBackend + ")" },
              { name: "Cloudflare Edge Workers", detail: "310 PoPs · Operational" },
              { name: "Cloudflare R2 S3 Adapter", detail: "Zero-Egress · Ready" },
              { name: "Postgres 17 Pooler", detail: "PgBouncer · Healthy" },
              { name: "Upgrade Engine", detail: "Staged Pipeline · Idle" },
            ].map((item) => (
              <div key={item.name} className="flex items-center justify-between rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2.5">
                <div className="flex items-center gap-2">
                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
                  <span className="font-medium text-zinc-200">{item.name}</span>
                </div>
                <span className="font-mono text-[11px] text-zinc-400">{item.detail}</span>
              </div>
            ))}
          </div>
        </div>
      </div>
    {activeProject && <UsageSummaryCard projectId={activeProject.id} orgId={activeOrg?.id} />}
    </div>
  );
}
