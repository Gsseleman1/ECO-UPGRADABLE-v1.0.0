"use client";

import { Pause, Play, RefreshCw } from "lucide-react";
import { formatLastUpdated, type PollingState } from "@/lib/use-polling";

/** Compact "Last updated Xs ago" + Refresh now + pause/resume auto-poll controls. */
export function PollingControls({ polling, intervalLabel }: { polling: PollingState; intervalLabel?: string }) {
  return (
    <div className="flex flex-wrap items-center gap-2 text-[11px] text-zinc-400">
      <span className="inline-flex items-center gap-1.5 font-mono">
        <span
          className={
            "h-1.5 w-1.5 rounded-full " + (polling.isPolling ? "animate-pulse bg-emerald-400" : "bg-amber-400")
          }
        />
        {formatLastUpdated(polling.secondsAgo)}
        {intervalLabel ? <span className="text-zinc-600">· {intervalLabel}</span> : null}
      </span>
      <button
        type="button"
        onClick={() => void polling.refreshNow()}
        disabled={polling.refreshing}
        className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-zinc-200 hover:border-zinc-600 disabled:opacity-60"
      >
        <RefreshCw className={"h-3 w-3 " + (polling.refreshing ? "animate-spin" : "")} />
        Refresh now
      </button>
      <button
        type="button"
        onClick={polling.togglePaused}
        aria-pressed={polling.paused}
        className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-zinc-200 hover:border-zinc-600"
      >
        {polling.paused ? <Play className="h-3 w-3" /> : <Pause className="h-3 w-3" />}
        {polling.paused ? "Resume auto-poll" : "Pause auto-poll"}
      </button>
    </div>
  );
}
