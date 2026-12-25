"use client";

import React from "react";
import type { AnalyticsRatingDist } from "@/lib/analytics-api";

interface Props {
  score: number;
  distribution: AnalyticsRatingDist;
  pageviews: number;
  uniqueVisitors: number;
}

export function ExperienceGaugeCard({ score, distribution, pageviews, uniqueVisitors }: Props) {
  const hasSamples = distribution.total_samples > 0;
  const clamped = Math.max(0, Math.min(100, score));
  const radius = 52;
  const circumference = 2 * Math.PI * radius;
  const dashOffset = circumference - (clamped / 100) * circumference;

  const strokeColor = !hasSamples
    ? "#3f3f46"
    : clamped >= 90
      ? "#ffffff"
      : clamped >= 50
        ? "#f59e0b"
        : "#ef4444";

  const label = !hasSamples
    ? "Awaiting samples"
    : clamped >= 90
      ? "Great Experience"
      : clamped >= 50
        ? "Needs Improvement"
        : "Poor Experience";

  return (
    <div
      data-testid="experience-gauge-card"
      className="grid gap-4 rounded-xl border border-zinc-800 bg-zinc-950 p-5 md:grid-cols-3"
    >
      <div className="flex items-center gap-5">
        <div className="relative h-32 w-32 shrink-0">
          <svg viewBox="0 0 128 128" className="h-full w-full -rotate-90">
            <circle cx="64" cy="64" r={radius} fill="none" stroke="#27272a" strokeWidth="10" />
            <circle
              cx="64"
              cy="64"
              r={radius}
              fill="none"
              stroke={strokeColor}
              strokeWidth="10"
              strokeLinecap="round"
              strokeDasharray={circumference}
              strokeDashoffset={hasSamples ? dashOffset : circumference}
            />
          </svg>
          <div className="absolute inset-0 flex flex-col items-center justify-center">
            <span data-testid="experience-score-value" className="text-3xl font-bold text-white">
              {hasSamples ? clamped : "—"}
            </span>
            <span className="text-[10px] uppercase tracking-wider text-zinc-400">RES / 100</span>
          </div>
        </div>
        <div>
          <div className="text-xs font-semibold uppercase tracking-wider text-red-500">
            Real Experience Score
          </div>
          <div className="mt-1 text-lg font-semibold text-white">{label}</div>
          <p className="mt-1 text-xs text-zinc-400">
            Weighted p75 across LCP, INP, CLS, FCP &amp; TTFB ({distribution.total_samples.toLocaleString()} samples).
          </p>
        </div>
      </div>

      <div className="flex flex-col justify-center gap-3 border-t border-zinc-800 pt-4 md:border-l md:border-t-0 md:pl-5 md:pt-0">
        <div className="grid grid-cols-2 gap-3">
          <div className="rounded-lg border border-zinc-800 bg-black p-3">
            <div className="text-xs text-zinc-400">Pageviews</div>
            <div data-testid="analytics-pageviews-count" className="mt-1 text-2xl font-bold text-white">
              {pageviews.toLocaleString()}
            </div>
          </div>
          <div className="rounded-lg border border-zinc-800 bg-black p-3">
            <div className="text-xs text-zinc-400">Unique Visitors</div>
            <div data-testid="analytics-visitors-count" className="mt-1 text-2xl font-bold text-white">
              {uniqueVisitors.toLocaleString()}
            </div>
          </div>
        </div>
        <div className="text-[11px] text-zinc-500">
          100% cookieless · daily salted session hash · zero PII or raw IP stored.
        </div>
      </div>

      <div className="flex flex-col justify-center gap-2 border-t border-zinc-800 pt-4 md:border-l md:border-t-0 md:pl-5 md:pt-0">
        <div className="flex items-center justify-between text-xs text-zinc-400">
          <span>Vitals Rating Split</span>
          <span className="text-white">{distribution.good_pct.toFixed(1)}% Good</span>
        </div>
        <div className="flex h-3 w-full overflow-hidden rounded-full bg-zinc-900">
          <div style={{ width: `${distribution.good_pct}%` }} className="bg-white" />
          <div style={{ width: `${distribution.needs_improvement_pct}%` }} className="bg-amber-500" />
          <div style={{ width: `${distribution.poor_pct}%` }} className="bg-red-600" />
        </div>
        <div className="flex justify-between text-[11px] text-zinc-400">
          <span>Good {distribution.good_pct.toFixed(1)}%</span>
          <span>Needs Work {distribution.needs_improvement_pct.toFixed(1)}%</span>
          <span className="text-red-400">Poor {distribution.poor_pct.toFixed(1)}%</span>
        </div>
      </div>
    </div>
  );
}
