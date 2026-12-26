"use client";

import React, { useState } from "react";
import { Activity, CheckCircle2, Clock, Layers, Play, ShieldAlert } from "lucide-react";
import type {
  JourneyProbeSummary,
  RollingSLOWindow,
  RouteLatencySummary,
} from "@/lib/status-api";

interface Props {
  rollingWindows: RollingSLOWindow[];
  perRouteLatency: RouteLatencySummary[];
  probeSummary: JourneyProbeSummary[];
  canManage: boolean;
  sweepBusy: boolean;
  onRunSweep: () => Promise<void>;
}

const JOURNEY_LABELS: Record<string, string> = {
  control_plane_health: "Control Plane Health & DB Ping",
  auth_session: "End-User Auth & JTI Revocation",
  authenticated_db_rw: "Authenticated DB Read/Write",
  private_storage_signed: "Private Signed R2 Object Access",
  realtime_sse: "Realtime SSE Stream Delivery",
};

export function StatusTelemetryPanel({
  rollingWindows,
  perRouteLatency,
  probeSummary,
  canManage,
  sweepBusy,
  onRunSweep,
}: Props) {
  const [selectedWindow, setSelectedWindow] = useState<"1h" | "24h" | "7d" | "30d">("24h");
  const activeWin =
    rollingWindows.find((w) => w.window === selectedWindow) ||
    rollingWindows[0] ||
    null;

  const cpProbes = probeSummary.filter((p) => p.plane === "control_plane");
  const dpProbes = probeSummary.filter((p) => p.plane === "data_plane");

  return (
    <div className="min-w-0 max-w-full space-y-8">
      {/* Durable Rolling SLO Windows (1h / 24h / 7d / 30d) */}
      <section
        data-testid="status-rolling-slo-section"
        className="rounded-2xl border border-zinc-800 bg-zinc-950 p-6 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Clock className="h-4 w-4 text-red-500" />
            <h2 className="text-sm font-semibold uppercase tracking-wider text-zinc-200">
              Durable Rolling SLO Windows (PostgreSQL-Persisted)
            </h2>
          </div>
          <div className="flex items-center gap-1.5" role="tablist" aria-label="SLO Rolling Windows">
            {(["1h", "24h", "7d", "30d"] as const).map((win) => (
              <button
                key={win}
                type="button"
                role="tab"
                aria-selected={selectedWindow === win}
                data-testid={"slo-window-tab-" + win}
                onClick={() => setSelectedWindow(win)}
                className={
                  "rounded-md px-3 py-1 text-xs font-semibold transition " +
                  (selectedWindow === win
                    ? "bg-red-600 text-white"
                    : "border border-zinc-800 bg-black text-zinc-400 hover:border-zinc-600 hover:text-white")
                }
              >
                {win}
              </button>
            ))}
          </div>
        </div>

        {activeWin ? (
          <div className="space-y-3" data-testid="slo-window-detail">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span
                data-testid="slo-window-sufficiency-badge"
                className={
                  "inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium " +
                  (activeWin.window_sufficient
                    ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
                    : "border-amber-500/40 bg-amber-500/10 text-amber-300")
                }
              >
                {activeWin.window_sufficient ? (
                  <>
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    Window Verified ({activeWin.observation_hours.toFixed(1)}h / {activeWin.window_hours}h)
                  </>
                ) : (
                  <>
                    <ShieldAlert className="h-3.5 w-3.5" />
                    Observation Building — {activeWin.observation_hours.toFixed(2)}h of {activeWin.window_hours}h
                  </>
                )}
              </span>
              <span className="text-[11px] text-zinc-500">
                Denominator: <code className="text-zinc-300">{activeWin.denominator_type}</code> · Data Loss: {activeWin.data_loss_indicator ? "Yes" : "No"}
              </span>
            </div>

            <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
              <div className="rounded-xl border border-zinc-800 bg-black p-3.5">
                <div className="text-[11px] text-zinc-400">Durable Availability ({activeWin.window})</div>
                <div className="mt-1 text-xl font-bold text-white">{activeWin.availability_pct.toFixed(3)}%</div>
                <div className="text-[11px] text-zinc-500">Target {activeWin.slo_target_pct}%</div>
              </div>
              <div className="rounded-xl border border-zinc-800 bg-black p-3.5">
                <div className="text-[11px] text-zinc-400">Persisted Requests</div>
                <div className="mt-1 text-xl font-bold text-white">{activeWin.total_requests.toLocaleString()}</div>
                <div className="text-[11px] text-zinc-500">{activeWin.error_5xx_requests} HTTP 5xx</div>
              </div>
              <div className="rounded-xl border border-zinc-800 bg-black p-3.5">
                <div className="text-[11px] text-zinc-400">Error Budget Left</div>
                <div className="mt-1 text-xl font-bold text-white">{activeWin.error_budget_remaining_pct.toFixed(1)}%</div>
                <div className="text-[11px] text-zinc-500">Burn rate {activeWin.burn_rate.toFixed(2)}x</div>
              </div>
              <div className="rounded-xl border border-zinc-800 bg-black p-3.5">
                <div className="text-[11px] text-zinc-400">Observation Span</div>
                <div className="mt-1 text-xl font-bold text-white">{activeWin.observation_hours.toFixed(2)}h</div>
                <div className="text-[11px] text-zinc-500">Survives deploys</div>
              </div>
            </div>

            <p className="text-[11px] text-zinc-400">
              <span className="font-semibold text-zinc-300">SLO Denominator:</span> {activeWin.denominator_definition}
            </p>
          </div>
        ) : (
          <p className="text-xs text-zinc-500">No persisted rolling window samples yet.</p>
        )}
      </section>

      {/* Per-Route Latency Breakdown */}
      <section
        data-testid="status-per-route-latency"
        className="min-w-0 max-w-full rounded-2xl border border-zinc-800 bg-zinc-950 p-6 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Activity className="h-4 w-4 text-red-500" />
            <h2 className="text-sm font-semibold uppercase tracking-wider text-zinc-200">
              Per-Route Latency Breakdown (24h Durable Buckets)
            </h2>
          </div>
          <span className="text-[11px] text-zinc-500">Normalized route templates (no raw UUIDs)</span>
        </div>

        {perRouteLatency.length === 0 ? (
          <p className="text-xs text-zinc-500">Awaiting first flushed route telemetry bucket.</p>
        ) : (
          <div className="w-full min-w-0 max-w-full overflow-x-auto">
            <table className="w-full min-w-[560px] text-left text-xs">
              <thead>
                <tr className="border-b border-zinc-800 text-zinc-400">
                  <th className="py-2 pr-4 font-medium">Route</th>
                  <th className="py-2 px-3 font-medium">Region</th>
                  <th className="py-2 px-3 font-medium text-right">Samples</th>
                  <th className="py-2 px-3 font-medium text-right">p50</th>
                  <th className="py-2 px-3 font-medium text-right">p95</th>
                  <th className="py-2 px-3 font-medium text-right">p99</th>
                  <th className="py-2 pl-3 font-medium text-right">5xx %</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-900">
                {perRouteLatency.map((r) => (
                  <tr key={r.route + "|" + r.region} className="hover:bg-white/[0.02]">
                    <td className="py-2.5 pr-4 font-mono text-[11px] text-white whitespace-nowrap">{r.route}</td>
                    <td className="py-2.5 px-3 text-zinc-400">{r.region}</td>
                    <td className="py-2.5 px-3 text-right text-zinc-200">{r.sample_count.toLocaleString()}</td>
                    <td className="py-2.5 px-3 text-right text-zinc-300">{r.p50_ms.toFixed(1)} ms</td>
                    <td className="py-2.5 px-3 text-right text-zinc-200">{r.p95_ms.toFixed(1)} ms</td>
                    <td className="py-2.5 px-3 text-right text-zinc-200">{r.p99_ms.toFixed(1)} ms</td>
                    <td className="py-2.5 pl-3 text-right text-zinc-300">{r.error_rate_pct.toFixed(2)}%</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* Customer-Journey Synthetic Probes (Control Plane vs Customer Data Plane) */}
      <section
        data-testid="status-journey-probes"
        className="rounded-2xl border border-zinc-800 bg-zinc-950 p-6 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Layers className="h-4 w-4 text-red-500" />
            <h2 className="text-sm font-semibold uppercase tracking-wider text-zinc-200">
              Customer-Journey Synthetic Probes
            </h2>
          </div>
          {canManage && (
            <button
              type="button"
              data-testid="run-probe-sweep-btn"
              disabled={sweepBusy}
              onClick={onRunSweep}
              className="inline-flex items-center gap-1.5 rounded-md bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              <Play className="h-3.5 w-3.5" />
              {sweepBusy ? "Running 5-Journey Sweep..." : "Run Probe Sweep"}
            </button>
          )}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="rounded-xl border border-zinc-800 bg-black p-4 space-y-3">
            <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
              Control Plane
            </div>
            {cpProbes.map((p) => (
              <ProbeRow key={p.journey_name} probe={p} />
            ))}
          </div>
          <div className="rounded-xl border border-zinc-800 bg-black p-4 space-y-3">
            <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
              Customer Data Plane (Auth · DB · R2 · Realtime)
            </div>
            {dpProbes.map((p) => (
              <ProbeRow key={p.journey_name} probe={p} />
            ))}
          </div>
        </div>
      </section>
    </div>
  );
}

function ProbeRow({ probe }: { probe: JourneyProbeSummary }) {
  const statusCls =
    probe.latest_status === "pass"
      ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
      : probe.latest_status === "unprobed"
        ? "border-zinc-700 bg-zinc-900 text-zinc-400"
        : "border-red-500/40 bg-red-500/10 text-red-300";

  return (
    <div
      data-testid={"journey-probe-" + probe.journey_name}
      className="flex items-center justify-between gap-3 rounded-lg border border-zinc-900 bg-zinc-950/70 px-3 py-2.5"
    >
      <div>
        <div className="text-xs font-semibold text-white">
          {JOURNEY_LABELS[probe.journey_name] || probe.journey_name}
        </div>
        <div className="text-[11px] text-zinc-500">
          {probe.total_count > 0
            ? probe.pass_count + "/" + probe.total_count + " passed (" + probe.pass_rate_pct.toFixed(1) + "%) · " + probe.latest_latency_ms + " ms"
            : "Awaiting first probe sweep"}
        </div>
      </div>
      <span className={"rounded-full border px-2.5 py-0.5 text-[11px] font-medium " + statusCls}>
        {probe.latest_status}
      </span>
    </div>
  );
}
