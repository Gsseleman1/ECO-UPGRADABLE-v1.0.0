"use client";

import React from "react";
import { Loader2 } from "lucide-react";
import type { ControlPlaneState } from "@/lib/control-plane-probe";

export function ControlPlaneBadge({ state, demoAllowed }: { state: ControlPlaneState; demoAllowed: boolean }) {
  const styles =
    state === "checking"
      ? "bg-white/5 text-zinc-300 ring-1 ring-white/15"
      : state === "online"
        ? "bg-emerald-500/10 text-emerald-300 ring-1 ring-emerald-500/30"
        : "bg-amber-500/10 text-amber-300 ring-1 ring-amber-500/30";

  return (
    <span
      role="status"
      aria-live="polite"
      data-testid="control-plane-status"
      data-state={state}
      className={"inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 font-mono " + styles}
    >
      {state === "checking" ? (
        <Loader2 aria-hidden="true" className="h-3 w-3 animate-spin" />
      ) : (
        <span className={"h-1.5 w-1.5 rounded-full " + (state === "online" ? "bg-emerald-400" : "bg-amber-400")} />
      )}
      {state === "checking"
        ? "Checking control plane…"
        : state === "online"
          ? "Live API reachable"
          : demoAllowed
            ? "API offline · Demo Mode"
            : "Control plane unreachable"}
    </span>
  );
}
