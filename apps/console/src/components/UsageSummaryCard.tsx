"use client";

import React, { useCallback, useState } from "react";
import { Gauge } from "lucide-react";
import type { OrgUsageResponse, ProjectUsageResponse } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { usePolling } from "@/lib/use-polling";
import { useConsole } from "./ConsoleProvider";
import { PollingControls } from "./PollingControls";

function usd(cents: number): string {
  return "$" + (cents / 100).toFixed(4);
}

/** Compact Usage & Metering summary for the Overview page (project meters + org totals). */
export function UsageSummaryCard({ projectId, orgId }: { projectId: string; orgId?: string }) {
  const [project, setProject] = useState<ProjectUsageResponse | null>(null);
  const [org, setOrg] = useState<OrgUsageResponse | null>(null);

  const load = useCallback(async () => {
    const [p, o] = await Promise.all([apiClient.getProjectUsage(projectId), orgId ? apiClient.getOrgUsage(orgId).catch(() => null) : Promise.resolve(null)]);
    setProject(p);
    setOrg(o);
  }, [projectId, orgId]);

  const polling = usePolling(load, { intervalMs: 5000, idleIntervalMs: 5000, active: true });
  const summary = project?.summary;

  return (
    <div className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#27272a] pb-3">
        <div className="flex items-center gap-2">
          <Gauge className="h-4 w-4 text-emerald-400" />
          <h2 className="text-sm font-semibold text-zinc-100">Usage &amp; Metering</h2>
          <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">billing stub</span>
        </div>
        <PollingControls polling={polling} intervalLabel="every 5s" />
      </div>

      {polling.error && !project && <p className="mt-3 text-xs text-rose-300">{polling.error}</p>}

      <div className="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-3">
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-1">
          <div className="rounded-lg border border-[#27272a] bg-zinc-950/70 p-3">
            <p className="text-[11px] text-zinc-500">Project usage events</p>
            <p className="mt-1 font-mono text-xl font-semibold text-zinc-100">{summary ? summary.total_events : "—"}</p>
          </div>
          <div className="rounded-lg border border-[#27272a] bg-zinc-950/70 p-3">
            <p className="text-[11px] text-zinc-500">Estimated stub spend (project)</p>
            <p className="mt-1 font-mono text-xl font-semibold text-emerald-300">{summary ? usd(summary.estimated_total_usd_cents) : "—"}</p>
            {org && <p className="mt-0.5 font-mono text-[10px] text-zinc-500">org total: {usd(org.summary.estimated_total_usd_cents)} · {org.summary.total_events} events</p>}
          </div>
        </div>

        <div className="lg:col-span-2">
          {!summary || summary.meters.length === 0 ? (
            <p className="text-xs text-zinc-500">No usage recorded yet. Deploy, presign R2 objects, provision databases or apply upgrades to record meters.</p>
          ) : (
            <div className="overflow-x-auto rounded-lg border border-[#27272a]">
              <table className="w-full text-left text-[11px]">
                <thead className="border-b border-[#27272a] bg-zinc-950/60 font-mono uppercase text-zinc-500">
                  <tr>
                    <th className="px-3 py-2">Meter</th>
                    <th className="px-3 py-2 text-right">Events</th>
                    <th className="px-3 py-2 text-right">Quantity</th>
                    <th className="px-3 py-2 text-right">Unit price</th>
                    <th className="px-3 py-2 text-right">Est. cost</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[#27272a]">
                  {summary.meters.map((m) => (
                    <tr key={m.meter}>
                      <td className="px-3 py-1.5 font-mono text-zinc-200">{m.meter}</td>
                      <td className="px-3 py-1.5 text-right font-mono text-zinc-300">{m.events}</td>
                      <td className="px-3 py-1.5 text-right font-mono text-zinc-300">
                        {m.quantity} {m.unit}
                      </td>
                      <td className="px-3 py-1.5 text-right font-mono text-zinc-500">{m.unit_price_usd_cents}¢</td>
                      <td className="px-3 py-1.5 text-right font-mono text-emerald-300">{usd(m.estimated_usd_cents)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {project && project.recent_events.length > 0 && (
            <p className="mt-2 truncate font-mono text-[10px] text-zinc-500">
              latest: {project.recent_events[0].meter} · {new Date(project.recent_events[0].recorded_at).toLocaleTimeString()}
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
