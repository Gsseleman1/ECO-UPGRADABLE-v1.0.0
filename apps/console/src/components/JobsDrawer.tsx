"use client";

import React, { useCallback, useState } from "react";
import { Bell, ListChecks, X } from "lucide-react";
import type { Job, ProjectJobsResponse } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { usePolling } from "@/lib/use-polling";
import { useConsole } from "./ConsoleProvider";
import { PollingControls } from "./PollingControls";
import { StatusPill } from "./ui";

function fmt(iso?: string) {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleTimeString();
}

/** Topbar button + slide-over drawer showing live eco.jobs.* background jobs for the active project. */
export function JobsDrawerButton({ variant = "default" }: { variant?: "default" | "bell" } = {}) {
  const { activeProject } = useConsole();
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<ProjectJobsResponse | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!activeProject) return;
    setData(await apiClient.listProjectJobs(activeProject.id));
  }, [activeProject]);

  const jobs: Job[] = data?.jobs || [];
  const activeCount = jobs.filter((j) => j.status === "queued" || j.status === "running").length;
  const polling = usePolling(load, { enabled: !!activeProject, active: open || activeCount > 0, intervalMs: 2500, idleIntervalMs: 10000 });

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className={
          variant === "bell"
            ? "relative inline-flex h-10 w-10 items-center justify-center rounded-lg text-zinc-300 transition hover:bg-white/[0.05] hover:text-white"
            : "inline-flex items-center gap-1.5 rounded-md border border-[#27272a] bg-[#111113] px-2.5 py-1.5 text-xs text-zinc-200 hover:border-zinc-600"
        }
        aria-label="Open background jobs"
      >
        {variant === "bell" ? <Bell className="h-5 w-5" /> : <ListChecks className="h-3.5 w-3.5 text-sky-300" />}
        {variant !== "bell" && <span className="hidden sm:inline">Jobs</span>}
        {activeCount > 0 && variant !== "bell" && (
          <span className="rounded-full bg-sky-500/20 px-1.5 font-mono text-[10px] text-sky-300">{activeCount}</span>
        )}
        {activeCount > 0 && variant === "bell" && (
          <span className="absolute right-2 top-2 h-2 w-2 rounded-full bg-red-500 ring-2 ring-[#09090b]" aria-label={activeCount + " active jobs"} />
        )}
      </button>

      {open && (
        <div className="fixed inset-0 z-50 flex justify-end bg-black/50" onClick={() => setOpen(false)}>
          <aside
            className="flex h-full w-full max-w-md flex-col border-l border-[#27272a] bg-[#0b0b0e] shadow-2xl"
            onClick={(e) => e.stopPropagation()}
            aria-label="Background jobs"
          >
            <div className="flex items-center justify-between border-b border-[#27272a] px-4 py-3">
              <div>
                <h2 className="text-sm font-semibold text-zinc-100">Background Jobs</h2>
                <p className="font-mono text-[11px] text-zinc-500">
                  bus: {data?.bus || "…"} · {(data?.subjects || ["eco.jobs.deployments", "eco.jobs.upgrades", "eco.jobs.databases"]).join(", ")}
                </p>
              </div>
              <button type="button" onClick={() => setOpen(false)} aria-label="Close jobs drawer" className="rounded-md p-1 text-zinc-400 hover:bg-zinc-800">
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="border-b border-[#27272a] px-4 py-2">
              <PollingControls polling={polling} intervalLabel={activeCount > 0 ? "live 2.5s" : "idle 10s"} />
            </div>
            <div className="flex-1 space-y-2 overflow-y-auto p-4">
              {polling.error && <p className="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{polling.error}</p>}
              {jobs.length === 0 ? (
                <p className="py-8 text-center text-xs text-zinc-500">No background jobs for this project yet. Create a deployment, database or upgrade to enqueue one.</p>
              ) : (
                jobs.map((j) => (
                  <div key={j.id} className="rounded-lg border border-[#27272a] bg-[#111113] p-3 text-xs">
                    <button type="button" className="flex w-full items-center justify-between gap-2 text-left" onClick={() => setExpanded(expanded === j.id ? null : j.id)}>
                      <div className="min-w-0">
                        <p className="truncate font-mono text-zinc-100">
                          {j.type} <span className="text-zinc-500">· {j.resource_id}</span>
                        </p>
                        <p className="font-mono text-[10px] text-sky-300">{j.subject}</p>
                      </div>
                      <StatusPill status={j.status} />
                    </button>
                    <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1 font-mono text-[10px] text-zinc-500">
                      <span>{j.id}</span>
                      <span>
                        attempt {j.attempts}/{j.max_attempts}
                      </span>
                      <span>created {fmt(j.created_at)}</span>
                      <span>started {fmt(j.started_at)}</span>
                      <span>finished {fmt(j.finished_at)}</span>
                    </div>
                    {j.last_error && <p className="mt-1 text-[11px] text-rose-300">{j.last_error}</p>}
                    {expanded === j.id && (
                      <ul className="mt-2 space-y-0.5 rounded-md bg-black/40 p-2 font-mono text-[10px] text-zinc-400">
                        {j.logs.map((l, i) => (
                          <li key={i}>
                            <span className="text-zinc-600">{fmt(l.at)}</span> [{l.level}] {l.message}
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                ))
              )}
            </div>
          </aside>
        </div>
      )}
    </>
  );
}
