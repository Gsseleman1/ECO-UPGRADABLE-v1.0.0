"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  Activity,
  AlertTriangle,
  Cpu,
  ExternalLink,
  Play,
  Radio,
  RefreshCw,
  Search,
  Terminal,
  Zap,
} from "lucide-react";
import type {
  WorkerMetricsResponse,
  WorkerMetricsWindow,
  WorkerRuntimeLog,
  WorkerRuntimeLogsResponse,
} from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, EmptyState, ErrorBanner, SkeletonTable } from "@/components/ui";
import { LiveLogStreamPanel } from "@/components/LiveLogStreamPanel";
import { UptimeMonitorsCard } from "@/components/UptimeMonitorsCard";
import { PilotEvidencePanel } from "@/components/PilotEvidencePanel";

const WINDOWS: { value: WorkerMetricsWindow; label: string }[] = [
  { value: "1h", label: "1h" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7d" },
];

const LEVELS: { value: "all" | "info" | "warn" | "error"; label: string }[] = [
  { value: "all", label: "All" },
  { value: "info", label: "Info" },
  { value: "warn", label: "Warn" },
  { value: "error", label: "Error" },
];

function levelPill(level: string) {
  if (level === "error") return "border-red-500/40 bg-red-500/15 text-red-300";
  if (level === "warn") return "border-amber-500/40 bg-amber-500/15 text-amber-300";
  return "border-zinc-700 bg-zinc-900 text-zinc-300";
}

function sourcePill(source: string) {
  if (source === "cloudflare_edge") return "border-red-500/30 bg-red-500/10 text-red-300";
  if (source === "routing") return "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
  return "border-zinc-800 bg-zinc-950 text-zinc-400";
}

export default function ObservabilityPage() {
  const { activeProject, activeRole, ready, notify, handleError } = useConsole();
  const canWrite = activeRole !== "viewer";

  const [windowVal, setWindowVal] = useState<WorkerMetricsWindow>("24h");
  const [metrics, setMetrics] = useState<WorkerMetricsResponse | null>(null);
  const [metricsLoading, setMetricsLoading] = useState(true);
  const [metricsError, setMetricsError] = useState<string | null>(null);

  const [level, setLevel] = useState<"all" | "info" | "warn" | "error">("all");
  const [query, setQuery] = useState("");
  const [logsResp, setLogsResp] = useState<WorkerRuntimeLogsResponse | null>(null);
  const [logsLoading, setLogsLoading] = useState(true);
  const [logsError, setLogsError] = useState<string | null>(null);

  const [autoRefresh, setAutoRefresh] = useState(false);
  const [probing, setProbing] = useState(false);

  const loadMetrics = useCallback(async () => {
    if (!activeProject) return;
    setMetricsLoading(true);
    setMetricsError(null);
    try {
      const res = await apiClient.getWorkerMetrics(activeProject.id, windowVal);
      setMetrics(res);
    } catch (err) {
      setMetricsError(err instanceof Error ? err.message : "Failed to load Worker metrics");
    } finally {
      setMetricsLoading(false);
    }
  }, [activeProject, windowVal]);

  const loadLogs = useCallback(async () => {
    if (!activeProject) return;
    setLogsLoading(true);
    setLogsError(null);
    try {
      const res = await apiClient.listWorkerLogs(activeProject.id, { level, q: query, limit: 50 });
      setLogsResp(res);
    } catch (err) {
      setLogsError(err instanceof Error ? err.message : "Failed to load Worker logs");
    } finally {
      setLogsLoading(false);
    }
  }, [activeProject, level, query]);

  useEffect(() => {
    if (ready && activeProject) void loadMetrics();
  }, [ready, activeProject, loadMetrics]);

  useEffect(() => {
    if (ready && activeProject) void loadLogs();
  }, [ready, activeProject, loadLogs]);

  useEffect(() => {
    if (!autoRefresh || !activeProject) return;
    const timer = setInterval(() => {
      void loadLogs();
      void loadMetrics();
    }, 5000);
    return () => clearInterval(timer);
  }, [autoRefresh, activeProject, loadLogs, loadMetrics]);

  const probeLiveWorker = async () => {
    if (!activeProject) return;
    setProbing(true);
    try {
      const res = await apiClient.probeWorker(activeProject.id, "/");
      notify(
        "Edge probe recorded",
        "success",
        `GET / -> ${res.log.status_code || "ERR"} (${res.log.duration_ms.toFixed(1)}ms)${res.log.ray_id ? " · " + res.log.ray_id : ""}`
      );
      await loadLogs();
    } catch (err) {
      handleError(err, "Worker probe failed");
    } finally {
      setProbing(false);
    }
  };

  const series = metrics?.series || [];
  const maxReqs = Math.max(1, ...series.map((b) => b.requests));
  const logs: WorkerRuntimeLog[] = logsResp?.logs || [];
  const isLive = metrics?.source === "cloudflare_live";

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-white">Observability</h1>
          <p className="mt-1 text-xs text-zinc-400">
            Live Cloudflare Worker metrics, latency quantiles, and structured edge runtime logs for{" "}
            <span className="font-mono text-zinc-200">{activeProject?.name || "project"}</span>.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <span
            data-testid="worker-metrics-source"
            className={
              "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[10px] font-semibold " +
              (isLive
                ? "border-red-500/40 bg-red-500/10 text-red-300"
                : "border-zinc-700 bg-zinc-900 text-zinc-300")
            }
          >
            <Radio className="h-3 w-3" />
            {isLive ? "Cloudflare Live" : "Simulated"}
          </span>

          <div className="inline-flex rounded-lg border border-[#27272a] bg-[#09090b] p-0.5" role="group" aria-label="Time window">
            {WINDOWS.map((w) => (
              <button
                key={w.value}
                type="button"
                data-testid={"window-btn-" + w.value}
                onClick={() => setWindowVal(w.value)}
                className={
                  "rounded-md px-2.5 py-1 font-mono text-xs font-medium transition-colors " +
                  (windowVal === w.value
                    ? "bg-[#E11D48] text-white"
                    : "text-zinc-400 hover:text-white")
                }
              >
                {w.label}
              </button>
            ))}
          </div>

          <ActionButton variant="secondary" onClick={() => { void loadMetrics(); void loadLogs(); }}>
            <RefreshCw className="h-3.5 w-3.5" /> Refresh
          </ActionButton>
        </div>
      </div>

      {metricsError && <ErrorBanner message={metricsError} onRetry={() => void loadMetrics()} />}
      {metrics?.warning && (
        <div className="flex items-start gap-2.5 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-200">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />
          <span>{metrics.warning}</span>
        </div>
      )}

      {/* 4 KPI Cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div className="rounded-xl border border-[#27272a] bg-[#09090b] p-4" data-testid="kpi-total-requests">
          <div className="flex items-center justify-between text-xs text-zinc-400">
            <span>Total Requests</span>
            <Activity className="h-4 w-4 text-[#E11D48]" />
          </div>
          <div className="mt-2 font-mono text-2xl font-semibold text-white">
            {metricsLoading ? "—" : (metrics?.totals.requests ?? 0).toLocaleString()}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">
            Window: {windowVal} · {(metrics?.totals.subrequests ?? 0).toLocaleString()} subrequests
          </div>
        </div>

        <div className="rounded-xl border border-[#27272a] bg-[#09090b] p-4" data-testid="kpi-error-rate">
          <div className="flex items-center justify-between text-xs text-zinc-400">
            <span>Error Rate</span>
            <AlertTriangle className="h-4 w-4 text-[#E11D48]" />
          </div>
          <div className="mt-2 font-mono text-2xl font-semibold text-white">
            {metricsLoading ? "—" : `${(metrics?.totals.error_rate ?? 0).toFixed(2)}%`}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">
            {(metrics?.totals.errors ?? 0).toLocaleString()} failed invocations
          </div>
        </div>

        <div className="rounded-xl border border-[#27272a] bg-[#09090b] p-4" data-testid="kpi-cpu-p99">
          <div className="flex items-center justify-between text-xs text-zinc-400">
            <span>P99 CPU Time</span>
            <Cpu className="h-4 w-4 text-[#E11D48]" />
          </div>
          <div className="mt-2 font-mono text-2xl font-semibold text-white">
            {metricsLoading ? "—" : `${(metrics?.totals.cpu_time_p99_ms ?? 0).toFixed(2)} ms`}
          </div>
          <div className="mt-1 text-[11px] text-zinc-500">
            P50: {(metrics?.totals.cpu_time_p50_ms ?? 0).toFixed(2)} ms · Dur P99: {(metrics?.totals.duration_p99_ms ?? 0).toFixed(1)} ms
          </div>
        </div>

        <div className="rounded-xl border border-[#27272a] bg-[#09090b] p-4" data-testid="kpi-active-worker">
          <div className="flex items-center justify-between text-xs text-zinc-400">
            <span>Active Worker</span>
            <Zap className="h-4 w-4 text-[#E11D48]" />
          </div>
          <div className="mt-2 truncate font-mono text-sm font-semibold text-white">
            {metrics?.worker_name || logsResp?.worker_name || "—"}
          </div>
          {metrics?.worker_url ? (
            <a
              href={metrics.worker_url}
              target="_blank"
              rel="noreferrer"
              className="mt-1.5 inline-flex max-w-full items-center gap-1 truncate font-mono text-[11px] text-red-400 hover:text-red-300"
            >
              <span className="truncate">{metrics.worker_url.replace(/^https?:\/\//, "")}</span>
              <ExternalLink className="h-3 w-3 shrink-0" />
            </a>
          ) : (
            <div className="mt-1 text-[11px] text-zinc-500">No production URL</div>
          )}
        </div>
      </div>

      {/* Traffic Bar Chart */}
      <div className="rounded-xl border border-[#27272a] bg-[#09090b] p-5">
        <div className="mb-3 flex items-center justify-between">
          <div>
            <h2 className="text-sm font-semibold text-white">Invocation Volume ({windowVal})</h2>
            <p className="text-[11px] text-zinc-500">Requests per bucket across edge PoPs</p>
          </div>
          <span className="font-mono text-[11px] text-zinc-400">{series.length} buckets</span>
        </div>
        {series.length === 0 ? (
          <div className="flex h-24 items-center justify-center rounded-lg border border-dashed border-[#27272a] text-xs text-zinc-500">
            No invocation buckets for this window yet.
          </div>
        ) : (
          <div className="flex h-28 items-end gap-1.5 pt-2" data-testid="worker-metrics-chart">
            {series.map((b, idx) => {
              const pct = Math.max(6, Math.round((b.requests / maxReqs) * 100));
              const hasErr = b.errors > 0;
              return (
                <div key={b.timestamp + "-" + idx} className="group relative flex flex-1 flex-col items-center justify-end h-full">
                  <div
                    style={{ height: `${pct}%` }}
                    title={`${new Date(b.timestamp).toLocaleTimeString()} · ${b.requests} reqs · ${b.errors} errs · P99 ${b.cpu_time_p99_ms}ms`}
                    className={
                      "w-full rounded-t transition-opacity group-hover:opacity-100 " +
                      (hasErr ? "bg-[#E11D48] opacity-90" : "bg-zinc-600/80 hover:bg-[#E11D48]")
                    }
                  />
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Upgrade 14: Real-Time SSE Log Stream & Uptime/5xx Alerts */}
      {activeProject && (
        <>
          <LiveLogStreamPanel
            projectId={activeProject.id}
            canWrite={canWrite}
            onNotify={notify}
            onError={handleError}
          />

          <PilotEvidencePanel projectId={activeProject?.id} />

      <UptimeMonitorsCard
            projectId={activeProject.id}
            canWrite={canWrite}
            onNotify={notify}
            onError={handleError}
          />
        </>
      )}

      {/* Live Worker Logs Console */}
      <div className="rounded-xl border border-[#27272a] bg-[#09090b] p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Terminal className="h-4 w-4 text-[#E11D48]" />
            <h2 className="text-sm font-semibold text-white">Live Worker Logs</h2>
            <span className="rounded border border-zinc-800 bg-black px-2 py-0.5 font-mono text-[10px] text-zinc-400">
              {logs.length} entries
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[#27272a] bg-black px-2.5 py-1.5 text-xs text-zinc-300">
              <input
                type="checkbox"
                checked={autoRefresh}
                onChange={(e) => setAutoRefresh(e.target.checked)}
                className="accent-[#E11D48]"
              />
              Auto-Refresh (5s)
            </label>

            <ActionButton
              onClick={() => void probeLiveWorker()}
              loading={probing}
              disabled={!canWrite}
              data-testid="probe-live-worker-btn"
            >
              <Play className="h-3.5 w-3.5" /> Probe Live Worker
            </ActionButton>
          </div>
        </div>

        {/* Filter Bar */}
        <div className="flex flex-wrap items-center gap-3">
          <div className="inline-flex rounded-lg border border-[#27272a] bg-black p-0.5">
            {LEVELS.map((lv) => (
              <button
                key={lv.value}
                type="button"
                data-testid={"log-level-" + lv.value}
                onClick={() => setLevel(lv.value)}
                className={
                  "rounded-md px-2.5 py-1 text-xs font-medium transition-colors " +
                  (level === lv.value ? "bg-[#E11D48] text-white" : "text-zinc-400 hover:text-white")
                }
              >
                {lv.label}
              </button>
            ))}
          </div>

          <div className="relative flex-1 min-w-[200px]">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search message, path, cf-ray..."
              data-testid="worker-logs-search"
              className="w-full rounded-lg border border-[#27272a] bg-black py-1.5 pl-8 pr-3 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-[#E11D48] focus:outline-none"
            />
          </div>
        </div>

        {logsError && <ErrorBanner message={logsError} onRetry={() => void loadLogs()} />}

        {logsLoading && logs.length === 0 ? (
          <SkeletonTable rows={4} columns={4} />
        ) : logs.length === 0 ? (
          <EmptyState
            icon={<Terminal className="h-6 w-6 text-[#E11D48]" />}
            title="No Worker runtime logs match your filter"
            description="Click Probe Live Worker to send a request to your edge Worker and stream the response here."
          />
        ) : (
          <div className="divide-y divide-[#1f1f23] rounded-lg border border-[#27272a] bg-black font-mono text-xs" data-testid="worker-logs-list">
            {logs.map((entry) => (
              <div
                key={entry.id}
                data-testid="worker-log-row"
                className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5 hover:bg-zinc-950"
              >
                <span className="shrink-0 text-[11px] text-zinc-500">
                  {new Date(entry.created_at).toLocaleTimeString()}
                </span>
                <span className={"shrink-0 rounded border px-1.5 py-0.5 text-[10px] uppercase " + levelPill(entry.level)}>
                  {entry.level}
                </span>
                <span className={"shrink-0 rounded border px-1.5 py-0.5 text-[10px] " + sourcePill(entry.source)}>
                  {entry.source}
                </span>
                {entry.status_code > 0 && (
                  <span
                    className={
                      "shrink-0 font-semibold " +
                      (entry.status_code >= 500
                        ? "text-red-400"
                        : entry.status_code >= 400
                        ? "text-amber-400"
                        : "text-emerald-400")
                    }
                  >
                    {entry.status_code}
                  </span>
                )}
                {entry.duration_ms > 0 && (
                  <span className="shrink-0 text-[11px] text-zinc-400">{entry.duration_ms.toFixed(1)}ms</span>
                )}
                <span className="min-w-0 flex-1 break-words text-zinc-200">{entry.message}</span>
                {entry.ray_id && (
                  <span className="shrink-0 rounded bg-zinc-900 px-1.5 py-0.5 text-[10px] text-zinc-400">
                    ray:{entry.ray_id}
                  </span>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
