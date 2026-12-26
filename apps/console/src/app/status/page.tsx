"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ExternalLink,
  RefreshCw,
  ShieldCheck,
  Server,
  Plus,
} from "lucide-react";
import { statusApi, PlatformStatusResponse } from "@/lib/status-api";
import { useConsole } from "@/components/ConsoleProvider";
import { StatusTelemetryPanel } from "@/components/StatusTelemetryPanel";

const STATUS_BADGE: Record<string, { label: string; cls: string }> = {
  operational: { label: "Operational", cls: "border-emerald-500/40 bg-emerald-500/10 text-emerald-300" },
  degraded_performance: { label: "Degraded Performance", cls: "border-amber-500/40 bg-amber-500/10 text-amber-300" },
  partial_outage: { label: "Partial Outage", cls: "border-red-500/40 bg-red-500/10 text-red-300" },
  major_outage: { label: "Major Outage", cls: "border-red-500/60 bg-red-600/20 text-red-200" },
};

export default function PlatformStatusPage() {
  const { signedIn, demoMode } = useConsole();
  const [data, setData] = useState<PlatformStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [sweepBusy, setSweepBusy] = useState(false);

  // Admin incident form
  const [showForm, setShowForm] = useState(false);
  const [title, setTitle] = useState("");
  const [severity, setSeverity] = useState<"minor" | "major" | "critical" | "maintenance">("minor");
  const [component, setComponent] = useState("edge-router");
  const [summary, setSummary] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await statusApi.getPublicStatus();
      setData(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load platform status");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const handleCreateIncident = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    setBusy(true);
    try {
      await statusApi.createIncident({
        title: title.trim(),
        severity,
        affected_components: [component],
        summary: summary.trim() || "Investigating impact and monitoring telemetry.",
      });
      setTitle("");
      setSummary("");
      setShowForm(false);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to post incident");
    } finally {
      setBusy(false);
    }
  };

  const handleResolve = async (id: string) => {
    setBusy(true);
    try {
      await statusApi.resolveIncident(id, "Mitigated and verified operational.");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to resolve incident");
    } finally {
      setBusy(false);
    }
  };

  const handleRunProbeSweep = async () => {
    setSweepBusy(true);
    try {
      await statusApi.runProbeSweep();
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to run probe sweep");
    } finally {
      setSweepBusy(false);
    }
  };

  const overall = STATUS_BADGE[data?.status || "operational"] || STATUS_BADGE.operational;
  const canManage = signedIn || demoMode;

  return (
    <div className="min-h-screen min-w-0 max-w-full overflow-x-hidden bg-[#050506] text-white">
      <header className="border-b border-zinc-800 bg-black/80 backdrop-blur">
        <div className="mx-auto max-w-5xl px-6 py-4 flex items-center justify-between">
          <Link href="/welcome" className="flex items-center gap-2.5">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg bg-red-600 text-xs font-bold text-white">
              PD
            </span>
            <span className="text-sm font-semibold tracking-tight text-white">PopDeploy Status</span>
          </Link>
          <div className="flex items-center gap-3 text-xs">
            <Link href="/guide" className="text-zinc-400 hover:text-white">
              Guide &amp; Runbooks
            </Link>
            <Link
              href="/"
              className="rounded-md border border-zinc-700 bg-zinc-900 px-3 py-1.5 font-medium text-white hover:border-red-500/60"
            >
              Open Console
            </Link>
          </div>
        </div>
      </header>

      <main className="mx-auto w-full min-w-0 max-w-5xl px-4 py-10 space-y-8 sm:px-6">
        {/* Overall Banner */}
        <section className="rounded-2xl border border-zinc-800 bg-zinc-950 p-6 flex flex-col md:flex-row md:items-center md:justify-between gap-4">
          <div className="space-y-1">
            <div className="flex items-center gap-2.5">
              {data?.status === "operational" ? (
                <CheckCircle2 className="h-6 w-6 text-emerald-400" />
              ) : (
                <AlertTriangle className="h-6 w-6 text-red-400" />
              )}
              <h1 className="text-2xl font-bold tracking-tight">
                {data?.status === "operational" ? "All Systems Operational" : overall.label}
              </h1>
            </div>
            <p className="text-xs text-zinc-400">
              Live control-plane, PostgreSQL 17, Edge Router, Signed R2, Realtime SSE &amp; Queue telemetry.
              {data?.checked_at ? ` Last checked ${new Date(data.checked_at).toLocaleTimeString()}.` : ""}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <span className={`rounded-full border px-3 py-1 text-xs font-medium ${overall.cls}`}>
              {overall.label}
            </span>
            <button
              type="button"
              onClick={load}
              disabled={loading}
              className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-black px-3 py-1.5 text-xs text-zinc-200 hover:border-zinc-600"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} /> Refresh
            </button>
          </div>
        </section>

        {error && (
          <div className="rounded-xl border border-red-500/40 bg-red-950/30 px-4 py-3 text-xs text-red-200">
            {error}
          </div>
        )}

        {/* SLO & Error-Budget Burn Rate */}
        {data?.slo && (
          <section className="rounded-2xl border border-zinc-800 bg-zinc-950 p-6 space-y-4">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-white flex items-center gap-2">
                <Activity className="h-4 w-4 text-red-500" /> 99.9% SLO &amp; Error-Budget Burn Rate
              </h2>
              <span
                className={`rounded-full border px-2.5 py-0.5 text-[11px] font-mono uppercase ${
                  data.slo.burn_status === "healthy"
                    ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
                    : data.slo.burn_status === "warning"
                    ? "border-amber-500/40 bg-amber-500/10 text-amber-300"
                    : "border-red-500/50 bg-red-600/20 text-red-300"
                }`}
              >
                burn: {data.slo.burn_status} ({data.slo.burn_rate}x)
              </span>
            </div>
            <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
              <div className="rounded-xl border border-zinc-800 bg-black p-4">
                <div className="text-[11px] text-zinc-400">Availability</div>
                <div className="mt-1 text-xl font-bold font-mono text-white">{data.slo.availability_pct}%</div>
                <div className="text-[11px] text-zinc-500">Target {data.slo.slo_target_pct}%</div>
              </div>
              <div className="rounded-xl border border-zinc-800 bg-black p-4">
                <div className="text-[11px] text-zinc-400">Error Budget Remaining</div>
                <div className="mt-1 text-xl font-bold font-mono text-emerald-400">
                  {data.slo.error_budget_remaining_pct}%
                </div>
                <div className="text-[11px] text-zinc-500">5xx errors: {data.slo.error_5xx_requests} / {data.slo.total_requests}</div>
              </div>
              <div className="rounded-xl border border-zinc-800 bg-black p-4">
                <div className="text-[11px] text-zinc-400">Latency p50 / p95</div>
                <div className="mt-1 text-xl font-bold font-mono text-white">
                  {data.slo.p50_ms} / {data.slo.p95_ms} ms
                </div>
                <div className="text-[11px] text-zinc-500">p99: {data.slo.p99_ms} ms</div>
              </div>
              <div className="rounded-xl border border-zinc-800 bg-black p-4">
                <div className="text-[11px] text-zinc-400">Active Incidents</div>
                <div className="mt-1 text-xl font-bold font-mono text-white">{data.active_incidents}</div>
                <div className="text-[11px] text-zinc-500">Live public status feed</div>
              </div>
            </div>
          </section>
        )}

        {/* Platform Components */}
        <section className="rounded-2xl border border-zinc-800 bg-zinc-950 overflow-hidden">
          <div className="border-b border-zinc-800 px-6 py-4 flex items-center justify-between">
            <h2 className="text-sm font-semibold text-white flex items-center gap-2">
              <Server className="h-4 w-4 text-red-500" /> Platform Components ({data?.components.length ?? 0})
            </h2>
            <span className="text-xs text-zinc-400 font-mono">GET /api/v1/platform/status</span>
          </div>
          <div className="divide-y divide-zinc-800/80">
            {(data?.components || []).map((c) => {
              const badge = STATUS_BADGE[c.status] || STATUS_BADGE.operational;
              return (
                <div key={c.id} className="px-6 py-4 flex items-center justify-between gap-4">
                  <div>
                    <div className="text-sm font-medium text-white">{c.name}</div>
                    <div className="text-xs text-zinc-400">{c.detail}</div>
                  </div>
                  <div className="flex items-center gap-3 shrink-0">
                    <span className="text-xs font-mono text-zinc-500">{c.latency_ms.toFixed(1)} ms</span>
                    <span className={`rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${badge.cls}`}>
                      {badge.label}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>

        {/* Incidents & Maintenance */}
        <section className="rounded-2xl border border-zinc-800 bg-zinc-950 p-6 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-white">Incidents &amp; Maintenance</h2>
            {canManage && (
              <button
                type="button"
                onClick={() => setShowForm((v) => !v)}
                className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500"
              >
                <Plus className="h-3.5 w-3.5" /> Post Incident
              </button>
            )}
          </div>

          {showForm && (
            <form onSubmit={handleCreateIncident} className="rounded-xl border border-zinc-800 bg-black p-4 space-y-3">
              <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                <input
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="Incident title (e.g. Edge Router Latency)"
                  required
                  className="md:col-span-1 rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-white"
                />
                <select
                  value={severity}
                  onChange={(e) => setSeverity(e.target.value as "minor" | "major" | "critical" | "maintenance")}
                  className="rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-white"
                >
                  <option value="minor">Minor</option>
                  <option value="major">Major</option>
                  <option value="critical">Critical</option>
                  <option value="maintenance">Scheduled Maintenance</option>
                </select>
                <select
                  value={component}
                  onChange={(e) => setComponent(e.target.value)}
                  className="rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-white"
                >
                  <option value="edge-router">Edge Router &amp; CDN</option>
                  <option value="control-plane">Control Plane API</option>
                  <option value="postgres">PostgreSQL Primary</option>
                  <option value="storage-r2">R2 Signed Storage</option>
                  <option value="realtime-sse">Realtime SSE Broker</option>
                  <option value="queues-email">Queues &amp; Email Worker</option>
                </select>
              </div>
              <textarea
                value={summary}
                onChange={(e) => setSummary(e.target.value)}
                rows={2}
                placeholder="Impact summary and mitigation steps..."
                className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-white"
              />
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-zinc-800 px-3 py-1.5 text-xs text-zinc-400"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busy}
                  className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500"
                >
                  Publish to Status Page
                </button>
              </div>
            </form>
          )}

          {(!data?.incidents || data.incidents.length === 0) ? (
            <div className="rounded-xl border border-zinc-800/80 bg-black/60 px-4 py-5 text-xs text-zinc-400">
              No active or recent incidents reported. All critical runtime journeys are healthy.
            </div>
          ) : (
            <div className="space-y-3">
              {data.incidents.map((inc) => (
                <div key={inc.id} className="rounded-xl border border-zinc-800 bg-black p-4 flex items-start justify-between gap-4">
                  <div className="space-y-1">
                    <div className="flex items-center gap-2">
                      <span className="text-sm font-semibold text-white">{inc.title}</span>
                      <span className="rounded bg-zinc-900 border border-zinc-700 px-2 py-0.5 text-[10px] font-mono uppercase text-zinc-300">
                        {inc.severity}
                      </span>
                      <span
                        className={`rounded px-2 py-0.5 text-[10px] font-mono uppercase ${
                          inc.status === "resolved"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : "bg-red-600/20 text-red-300"
                        }`}
                      >
                        {inc.status}
                      </span>
                    </div>
                    <p className="text-xs text-zinc-400">{inc.summary}</p>
                    <div className="text-[11px] text-zinc-500 font-mono">
                      Started: {new Date(inc.started_at).toLocaleString()}
                      {inc.resolved_at ? ` • Resolved: ${new Date(inc.resolved_at).toLocaleString()}` : ""}
                    </div>
                  </div>
                  {canManage && inc.status !== "resolved" && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleResolve(inc.id)}
                      className="shrink-0 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-1.5 text-xs font-medium text-emerald-300 hover:bg-emerald-500/20"
                    >
                      Resolve
                    </button>
                  )}
                </div>
              ))}
            </div>
          )}
        </section>

        {/* Upgrade 33: Durable Rolling SLO Windows, Per-Route Latency & Synthetic Probes */}
        <StatusTelemetryPanel
          rollingWindows={data?.rolling_windows || []}
          perRouteLatency={data?.per_route_latency || []}
          probeSummary={data?.journey_probes?.summary || []}
          canManage={canManage}
          sweepBusy={sweepBusy}
          onRunSweep={handleRunProbeSweep}
        />

        {/* Subprocessor Transparency & Security Disclosure */}
        <section className="rounded-2xl border border-zinc-800 bg-zinc-950 p-6 space-y-4">
          <div className="flex min-w-0 flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <h2 className="text-sm font-semibold text-white flex items-center gap-2">
              <ShieldCheck className="h-4 w-4 shrink-0 text-red-500" /> Subprocessor Inventory &amp; Security Disclosure
            </h2>
            {/* Upgrade 39: wrap contact emails so they never clip inside the card at 390px. */}
            <div className="flex min-w-0 max-w-full flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-400">
              <span className="min-w-0 break-all">Security: <code className="text-white">{data?.contacts.security || "security@popdeploy.dev"}</code></span>
              <span className="min-w-0 break-all">Incidents: <code className="text-white">{data?.contacts.incident || "incidents@popdeploy.dev"}</code></span>
            </div>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            {(data?.subprocessors || []).map((sp) => (
              <div key={sp.name} className="rounded-xl border border-zinc-800 bg-black p-4 space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-sm font-semibold text-white">{sp.name}</span>
                  <a
                    href={sp.status_url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-[11px] text-red-400 hover:text-red-300"
                  >
                    Vendor Status <ExternalLink className="h-3 w-3" />
                  </a>
                </div>
                <div className="text-xs text-zinc-300">{sp.purpose}</div>
                <div className="text-[11px] text-zinc-500">Data flow: {sp.data_flow}</div>
              </div>
            ))}
          </div>
        </section>
      </main>
    </div>
  );
}
