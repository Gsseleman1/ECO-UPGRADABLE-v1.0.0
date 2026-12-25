"use client";

import type { AIGatewayStats, AIRange } from "@/lib/ai-gateway-api";

interface Props {
  stats: AIGatewayStats | null;
  range: AIRange;
  onRangeChange: (r: AIRange) => void;
  onRefresh: () => void;
  loading: boolean;
}

export function AIGatewayOverview({ stats, range, onRangeChange, onRefresh, loading }: Props) {
  const pct = Math.min(100, stats?.budget_utilization_pct ?? 0);

  return (
    <div className="space-y-5" data-testid="ai-gateway-overview">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          {(["24h", "7d", "30d"] as AIRange[]).map((r) => (
            <button
              key={r}
              type="button"
              onClick={() => onRangeChange(r)}
              className={`rounded-lg border px-3 py-1.5 text-xs font-medium transition ${
                range === r
                  ? "border-red-500 bg-red-600 text-white"
                  : "border-zinc-800 bg-zinc-950 text-zinc-400 hover:border-zinc-700 hover:text-white"
              }`}
            >
              {r}
            </button>
          ))}
        </div>
        <button
          type="button"
          onClick={onRefresh}
          disabled={loading}
          className="rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 text-xs font-medium text-zinc-300 hover:border-zinc-600 hover:text-white disabled:opacity-50"
        >
          {loading ? "Refreshing..." : "Refresh Telemetry"}
        </button>
      </div>

      {/* KPI Strip */}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Total Requests</div>
          <div className="mt-1 text-2xl font-bold text-white" data-testid="ai-kpi-requests">
            {stats?.total_requests ?? 0}
          </div>
          <div className="mt-1 text-xs text-zinc-400">{(stats?.total_tokens ?? 0).toLocaleString()} tokens</div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Cache Hit Rate</div>
          <div className="mt-1 text-2xl font-bold text-red-400" data-testid="ai-kpi-hit-rate">
            {(stats?.cache_hit_rate_pct ?? 0).toFixed(1)}%
          </div>
          <div className="mt-1 text-xs text-zinc-400">{stats?.cache_hits ?? 0} semantic hits</div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Est. Cache Savings</div>
          <div className="mt-1 text-2xl font-bold text-white" data-testid="ai-kpi-savings">
            ${(stats?.estimated_savings_usd ?? 0).toFixed(5)}
          </div>
          <div className="mt-1 text-xs text-zinc-400">$0.00 marginal on HIT</div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Avg Latency</div>
          <div className="mt-1 text-2xl font-bold text-white">
            {stats?.avg_latency_ms ?? 0} ms
          </div>
          <div className="mt-1 text-xs text-zinc-400">{stats?.fallback_count ?? 0} fallbacks</div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Monthly Spend vs Cap</div>
          <div className="mt-1 text-lg font-bold text-white">
            ${(stats?.monthly_spend_usd ?? 0).toFixed(4)}{" "}
            <span className="text-xs font-normal text-zinc-500">/ ${(stats?.monthly_budget_usd ?? 25).toFixed(2)}</span>
          </div>
          <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
            <div className="h-full bg-red-600 transition-all" style={{ width: `${pct}%` }} />
          </div>
        </div>
      </div>

      {/* Recent Requests Telemetry */}
      <div className="rounded-xl border border-zinc-800 bg-zinc-950 overflow-hidden">
        <div className="border-b border-zinc-800 px-4 py-3 flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white">Recent AI Gateway Requests</h3>
          <span className="text-xs text-zinc-500">Live token, cost &amp; semantic cache log</span>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-zinc-800 bg-black/60 text-zinc-400">
              <tr>
                <th className="px-4 py-2.5">Cache</th>
                <th className="px-4 py-2.5">Provider / Model</th>
                <th className="px-4 py-2.5">Tokens</th>
                <th className="px-4 py-2.5">Cost</th>
                <th className="px-4 py-2.5">Latency</th>
                <th className="px-4 py-2.5">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-900 text-zinc-300">
              {(!stats || stats.recent_requests.length === 0) ? (
                <tr>
                  <td colSpan={6} className="px-4 py-6 text-center text-zinc-500">
                    No AI requests yet. Run a prompt in the AI Playground to see live Cache MISS → HIT telemetry.
                  </td>
                </tr>
              ) : (
                stats.recent_requests.map((req) => (
                  <tr key={req.id} className="hover:bg-zinc-900/40">
                    <td className="px-4 py-2.5">
                      <span
                        className={`inline-flex rounded px-2 py-0.5 text-[10px] font-semibold ${
                          req.cache_hit
                            ? "border border-red-500/40 bg-red-600/20 text-red-300"
                            : "border border-zinc-700 bg-zinc-900 text-zinc-300"
                        }`}
                      >
                        {req.cache_hit ? "HIT" : "MISS"}
                      </span>
                    </td>
                    <td className="px-4 py-2.5 font-mono text-white">
                      {req.provider} / {req.model}
                      {req.fallback_used && (
                        <span className="ml-2 rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-red-400">
                          FALLBACK
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-2.5">{req.total_tokens}</td>
                    <td className="px-4 py-2.5 font-mono">${req.cost_usd.toFixed(6)}</td>
                    <td className="px-4 py-2.5 font-mono">{req.latency_ms} ms</td>
                    <td className="px-4 py-2.5">
                      <span className={req.status_code < 400 ? "text-white" : "text-red-400"}>
                        {req.status_code}
                      </span>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
