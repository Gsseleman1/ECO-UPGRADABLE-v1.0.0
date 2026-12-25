"use client";

import React from "react";
import type { AnalyticsVitalSummary } from "@/lib/analytics-api";

const META: Record<string, { title: string; target: string }> = {
  LCP: { title: "Largest Contentful Paint", target: "Good <= 2500 ms" },
  INP: { title: "Interaction to Next Paint", target: "Good <= 200 ms" },
  CLS: { title: "Cumulative Layout Shift", target: "Good <= 0.10" },
  FCP: { title: "First Contentful Paint", target: "Good <= 1800 ms" },
  TTFB: { title: "Time to First Byte", target: "Good <= 800 ms" },
};

function badgeClass(rating: string): string {
  if (rating === "good") return "border-white/25 bg-white/10 text-white";
  if (rating === "needs-improvement") return "border-amber-500/40 bg-amber-500/10 text-amber-300";
  if (rating === "poor") return "border-red-500/50 bg-red-600/15 text-red-400";
  return "border-zinc-700 bg-zinc-900 text-zinc-400";
}

export function WebVitalsGrid({ vitals }: { vitals: AnalyticsVitalSummary[] }) {
  return (
    <div data-testid="web-vitals-grid" className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
      {vitals.map((v) => {
        const info = META[v.metric] || { title: v.metric, target: "" };
        const formatted =
          v.samples === 0
            ? "—"
            : v.metric === "CLS"
              ? v.p75.toFixed(2)
              : `${Math.round(v.p75)}${v.unit ? " " + v.unit : ""}`;
        return (
          <div
            key={v.metric}
            data-testid={`vital-card-${v.metric}`}
            className="flex flex-col justify-between rounded-xl border border-zinc-800 bg-zinc-950 p-4"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-bold tracking-wider text-red-500">{v.metric}</span>
              <span className={`rounded-full border px-2 py-0.5 text-[10px] font-medium uppercase ${badgeClass(v.rating)}`}>
                {v.rating === "no-data" ? "No Data" : v.rating}
              </span>
            </div>
            <div className="mt-3 text-2xl font-bold text-white">{formatted}</div>
            <div className="mt-1 text-xs text-zinc-400">{info.title}</div>
            <div className="mt-3 flex items-center justify-between border-t border-zinc-900 pt-2 text-[11px] text-zinc-500">
              <span>{info.target}</span>
              <span>{v.samples} pts</span>
            </div>
          </div>
        );
      })}
    </div>
  );
}
