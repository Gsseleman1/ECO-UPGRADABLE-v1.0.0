"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Activity, Coins, Gauge, Layers, Receipt } from "lucide-react";
import type { OrgUsageResponse, ProjectUsageResponse, UsageEvent } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { usePolling } from "@/lib/use-polling";
import { useConsole } from "@/components/ConsoleProvider";
import { PollingControls } from "@/components/PollingControls";
import { BillingPanel } from "@/components/BillingPanel";
import { PlanQuotasCard } from "@/components/PlanQuotasCard";
import { BudgetGuardrailsPanel } from "@/components/BudgetGuardrailsPanel";
import { EmptyState, ErrorBanner, PageHeader, SkeletonCards, SkeletonTable } from "@/components/ui";

const inputCls =
  "rounded-lg border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-100 focus:border-red-500 focus:outline-none";

function usd(cents: number): string {
  return "$" + (cents / 100).toFixed(4);
}

function meterTone(meter: string): string {
  if (meter.startsWith("deployment.")) return "border-red-500/30 bg-red-500/10 text-red-300";
  if (meter.startsWith("r2.")) return "border-sky-500/30 bg-sky-500/10 text-sky-300";
  if (meter.startsWith("db.")) return "border-violet-500/30 bg-violet-500/10 text-violet-300";
  if (meter.startsWith("upgrade.")) return "border-amber-500/30 bg-amber-500/10 text-amber-300";
  if (meter.startsWith("env.")) return "border-rose-500/30 bg-rose-500/10 text-rose-300";
  if (meter.startsWith("webhook.")) return "border-cyan-500/30 bg-cyan-500/10 text-cyan-300";
  return "border-zinc-700 bg-zinc-800/80 text-zinc-300";
}

function metaPreview(meta?: Record<string, unknown>): string {
  if (!meta || Object.keys(meta).length === 0) return "—";
  const text = Object.entries(meta)
    .filter(([k]) => k !== "path")
    .map(([k, v]) => k + "=" + (typeof v === "string" ? v : JSON.stringify(v)))
    .join("  ");
  return text.length > 90 ? text.slice(0, 89) + "…" : text || "—";
}

export default function UsagePage() {
  const { activeProject, activeOrg, activeRole, demoMode, ready } = useConsole();
  const canAdmin = activeRole === "admin" || activeRole === "owner";
  const [scope, setScope] = useState<"project" | "org">("project");
  const [meter, setMeter] = useState("");
  const [limit, setLimit] = useState(50);
  const [project, setProject] = useState<ProjectUsageResponse | null>(null);
  const [org, setOrg] = useState<OrgUsageResponse | null>(null);
  const [catalog, setCatalog] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!activeProject) return;
    try {
      const [p, all, o] = await Promise.all([
        apiClient.getProjectUsage(activeProject.id, { meter: meter || undefined, limit }),
        meter ? apiClient.getProjectUsage(activeProject.id, { limit: 1 }) : Promise.resolve(null),
        activeOrg ? apiClient.getOrgUsage(activeOrg.id).catch(() => null) : Promise.resolve(null),
      ]);
      setProject(p);
      setOrg(o);
      const source = all || p;
      const meters = new Set<string>([...Object.keys(source.stub_pricing_usd_cents || {}), ...source.summary.meters.map((m) => m.meter)]);
      meters.delete("custom");
      setCatalog([...meters].sort());
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load usage");
    } finally {
      setLoading(false);
    }
  }, [activeProject, activeOrg, meter, limit]);

  useEffect(() => {
    setLoading(true);
  }, [activeProject, scope]);

  const polling = usePolling(load, { enabled: !!activeProject && ready, active: true, intervalMs: 5000, idleIntervalMs: 5000 });

  const summary = scope === "org" && org ? org.summary : project?.summary;
  const prices = project?.stub_pricing_usd_cents || {};
  const events: UsageEvent[] = useMemo(() => {
    const list = project?.recent_events || [];
    if (scope === "org" && meter === "") return list;
    return list;
  }, [project, scope, meter]);

  const maxQty = Math.max(1, ...(summary?.meters.map((m) => m.estimated_usd_cents) || [0]));

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={(activeOrg?.name || "Organization") + " / Usage & Billing"}
        title="Usage & Billing"
        description={"Resource usage events and estimated stub spend" + (demoMode ? " · Demo Mode" : "") + ". Prices are illustrative stubs, not Cloudflare invoices."}
        actions={
          <>
            <div className="flex rounded-lg border border-[#27272a] bg-[#111113] p-0.5">
              {(["project", "org"] as const).map((s) => (
                <button
                  key={s}
                  type="button"
                  onClick={() => setScope(s)}
                  className={"rounded-md px-3 py-1 text-xs font-medium " + (scope === s ? "bg-zinc-800 text-red-300" : "text-zinc-400 hover:text-zinc-100")}
                >
                  {s === "project" ? "Project" : "Organization"}
                </button>
              ))}
            </div>
            <PollingControls polling={polling} intervalLabel="live 5s" />
          </>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void polling.refreshNow()} />}

      {loading ? (
        <SkeletonCards count={4} />
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {[
            { label: "Total events", value: summary ? String(summary.total_events) : "—", icon: Activity, hint: scope === "org" ? "organization scope" : "project scope" },
            { label: "Active meters", value: summary ? String(summary.meters.length) : "—", icon: Layers, hint: catalog.length + " known meter types" },
            { label: "Estimated stub spend", value: summary ? usd(summary.estimated_total_usd_cents) : "—", icon: Coins, hint: "USD · stub pricing" },
            {
              label: "Scope",
              value: scope === "org" ? activeOrg?.name || "—" : activeProject?.name || "—",
              icon: Gauge,
              hint: scope === "org" && org ? org.summary.total_events + " org events" : (project?.summary.total_events ?? 0) + " project events",
            },
          ].map((k) => {
            const Icon = k.icon;
            return (
              <div key={k.label} className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <div className="flex items-center justify-between text-xs text-zinc-400">
                  <span>{k.label}</span>
                  <Icon className="h-4 w-4 text-red-400" />
                </div>
                {k.label === "Scope" ? (
                  <p className="mt-3 break-words font-mono text-lg font-semibold leading-snug tracking-tight text-zinc-50" title={k.value}>
                    {k.value}
                  </p>
                ) : (
                  <p className="mt-3 truncate font-mono text-2xl font-semibold tracking-tight text-zinc-50" title={k.value}>
                    {k.value}
                  </p>
                )}
                <p className="mt-1 text-xs text-zinc-500">{k.hint}</p>
              </div>
            );
          })}
        </div>
      )}

      {activeOrg && <PlanQuotasCard orgId={activeOrg.id} />}

      {activeProject && <BudgetGuardrailsPanel projectId={activeProject.id} demoMode={demoMode} />}

      {activeOrg && <BillingPanel orgId={activeOrg.id} canAdmin={canAdmin} />}

      <div className="rounded-xl border border-[#27272a] bg-[#111113]">
        <div className="flex items-center justify-between border-b border-[#18181b] px-5 py-3.5">
          <h2 className="text-sm font-semibold text-zinc-100">Meter breakdown</h2>
          <span className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">{scope} totals</span>
        </div>
        {loading ? (
          <div className="p-4">
            <SkeletonTable rows={3} />
          </div>
        ) : !summary || summary.meters.length === 0 ? (
          <div className="p-4">
            <EmptyState icon={<Receipt className="h-5 w-5" />} title="No usage recorded yet" description="Deploy, presign R2 objects, provision databases, reveal secrets or apply upgrades to record metering events." />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[#18181b] bg-zinc-950/60 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                <tr>
                  <th className="px-5 py-2.5">Meter</th>
                  <th className="px-3 py-2.5">Share of spend</th>
                  <th className="px-3 py-2.5 text-right">Events</th>
                  <th className="px-3 py-2.5 text-right">Quantity</th>
                  <th className="px-3 py-2.5 text-right">Unit price</th>
                  <th className="px-5 py-2.5 text-right">Est. cost</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#18181b]">
                {[...summary.meters].sort((a, b) => b.estimated_usd_cents - a.estimated_usd_cents).map((m) => (
                  <tr key={m.meter} className="hover:bg-zinc-900/40">
                    <td className="px-5 py-2.5">
                      <button type="button" onClick={() => setMeter(meter === m.meter ? "" : m.meter)} className={"rounded-md border px-2 py-0.5 font-mono text-[11px] " + meterTone(m.meter)}>
                        {m.meter}
                      </button>
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="h-1.5 w-40 max-w-full overflow-hidden rounded-full bg-zinc-800">
                        <div className="h-full rounded-full bg-red-500/80" style={{ width: Math.max(2, (m.estimated_usd_cents / maxQty) * 100) + "%" }} />
                      </div>
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono text-zinc-300">{m.events}</td>
                    <td className="px-3 py-2.5 text-right font-mono text-zinc-300">
                      {m.quantity} {m.unit}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono text-zinc-500">{m.unit_price_usd_cents}¢</td>
                    <td className="px-5 py-2.5 text-right font-mono text-red-300">{usd(m.estimated_usd_cents)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="rounded-xl border border-[#27272a] bg-[#111113]">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#18181b] px-5 py-3.5">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">Recent metering events</h2>
            <p className="mt-0.5 text-[11px] text-zinc-500">Project {activeProject?.name || ""} · newest first</p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <select value={meter} onChange={(e) => setMeter(e.target.value)} className={inputCls} aria-label="Filter by meter">
              <option value="">All meters</option>
              {catalog.map((m) => (
                <option key={m} value={m}>
                  {m}
                </option>
              ))}
            </select>
            <select value={limit} onChange={(e) => setLimit(Number(e.target.value))} className={inputCls} aria-label="Event limit">
              {[25, 50, 100, 250].map((n) => (
                <option key={n} value={n}>
                  last {n}
                </option>
              ))}
            </select>
          </div>
        </div>
        {loading ? (
          <div className="p-4">
            <SkeletonTable rows={5} />
          </div>
        ) : events.length === 0 ? (
          <div className="p-4">
            <EmptyState
              icon={<Receipt className="h-5 w-5" />}
              title={meter ? "No events for " + meter : "No metering events yet"}
              description={meter ? "Clear the meter filter to see all recent events." : "Metering events appear here as soon as billable actions happen in this project."}
              actionLabel={meter ? "Clear filter" : undefined}
              onAction={meter ? () => setMeter("") : undefined}
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[#18181b] bg-zinc-950/60 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                <tr>
                  <th className="px-5 py-2.5">Timestamp</th>
                  <th className="px-3 py-2.5">Meter</th>
                  <th className="px-3 py-2.5 text-right">Quantity</th>
                  <th className="px-3 py-2.5 text-right">Est. cost</th>
                  <th className="px-5 py-2.5">Metadata</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#18181b]">
                {events.map((e) => (
                  <tr key={e.id} className="hover:bg-zinc-900/40">
                    <td className="whitespace-nowrap px-5 py-2.5 font-mono text-[11px] text-zinc-400">{new Date(e.recorded_at).toLocaleString()}</td>
                    <td className="px-3 py-2.5">
                      <span className={"rounded-md border px-2 py-0.5 font-mono text-[11px] " + meterTone(e.meter)}>{e.meter}</span>
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono text-zinc-300">
                      {e.quantity} {e.unit}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono text-red-300">{usd((prices[e.meter] || 0) * e.quantity)}</td>
                    <td className="max-w-md truncate px-5 py-2.5 font-mono text-[11px] text-zinc-500" title={JSON.stringify(e.metadata || {})}>
                      {metaPreview(e.metadata)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
