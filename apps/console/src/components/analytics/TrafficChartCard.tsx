"use client";

import React from "react";
import type { AnalyticsTimeBucket, AnalyticsTopItem } from "@/lib/analytics-api";

interface Props {
  series: AnalyticsTimeBucket[];
  topPages: AnalyticsTopItem[];
  topReferrers: AnalyticsTopItem[];
  devices: AnalyticsTopItem[];
  countries: AnalyticsTopItem[];
}

function BreakdownList({
  title,
  items,
  emptyLabel,
}: {
  title: string;
  items: AnalyticsTopItem[];
  emptyLabel: string;
}) {
  const max = Math.max(1, ...items.map((i) => i.count));
  return (
    <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
      <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-zinc-400">
        {title}
      </div>
      {items.length === 0 ? (
        <div className="py-6 text-center text-xs text-zinc-500">{emptyLabel}</div>
      ) : (
        <div className="space-y-2.5">
          {items.map((item) => (
            <div key={item.key} className="space-y-1">
              <div className="flex items-center justify-between text-xs">
                <span className="truncate font-mono text-zinc-200">{item.key}</span>
                <span className="ml-2 shrink-0 font-semibold text-white">
                  {item.count.toLocaleString()}
                </span>
              </div>
              <div className="h-1.5 w-full overflow-hidden rounded-full bg-zinc-900">
                <div
                  className="h-full rounded-full bg-red-600"
                  style={{ width: `${Math.max(4, Math.round((item.count / max) * 100))}%` }}
                />
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function TrafficChartCard({
  series,
  topPages,
  topReferrers,
  devices,
  countries,
}: Props) {
  const maxPv = Math.max(1, ...series.map((b) => b.pageviews));
  const width = 680;
  const height = 180;
  const padX = 24;
  const padY = 18;
  const innerW = width - padX * 2;
  const innerH = height - padY * 2;

  const points = series.map((b, i) => {
    const x =
      series.length <= 1
        ? padX + innerW / 2
        : padX + (i / (series.length - 1)) * innerW;
    const y = padY + innerH - (b.pageviews / maxPv) * innerH;
    return { x, y, b };
  });

  const linePath = points
    .map((p, idx) => `${idx === 0 ? "M" : "L"} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
    .join(" ");
  const areaPath =
    points.length > 0
      ? `${linePath} L ${points[points.length - 1].x.toFixed(1)} ${(padY + innerH).toFixed(1)} L ${points[0].x.toFixed(1)} ${(padY + innerH).toFixed(1)} Z`
      : "";

  return (
    <div className="space-y-4">
      <div
        data-testid="analytics-traffic-chart"
        className="rounded-xl border border-zinc-800 bg-zinc-950 p-5"
      >
        <div className="mb-3 flex items-center justify-between">
          <div>
            <div className="text-sm font-semibold text-white">Edge Traffic Over Time</div>
            <div className="text-xs text-zinc-400">
              Pageviews (red) &amp; unique cookieless visitors across Cloudflare Edge PoPs
            </div>
          </div>
          <div className="text-xs text-zinc-400">Peak: {maxPv.toLocaleString()} views</div>
        </div>
        <svg viewBox={`0 0 ${width} ${height}`} className="h-44 w-full">
          <defs>
            <linearGradient id="pdAnalyticsGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#dc2626" stopOpacity="0.45" />
              <stop offset="100%" stopColor="#dc2626" stopOpacity="0.02" />
            </linearGradient>
          </defs>
          {[0, 0.5, 1].map((f) => {
            const y = padY + innerH * f;
            return (
              <line
                key={f}
                x1={padX}
                y1={y}
                x2={width - padX}
                y2={y}
                stroke="#27272a"
                strokeDasharray="4 4"
              />
            );
          })}
          {areaPath && <path d={areaPath} fill="url(#pdAnalyticsGrad)" />}
          {linePath && (
            <path d={linePath} fill="none" stroke="#ef4444" strokeWidth="2.5" strokeLinejoin="round" />
          )}
          {points.map((p, i) => (
            <circle key={i} cx={p.x} cy={p.y} r="3.5" fill="#ffffff" stroke="#dc2626" strokeWidth="1.5" />
          ))}
        </svg>
        {series.length > 0 && (
          <div className="mt-1 flex justify-between px-4 text-[10px] text-zinc-500">
            <span>{series[0].bucket}</span>
            <span>{series[Math.floor(series.length / 2)].bucket}</span>
            <span>{series[series.length - 1].bucket}</span>
          </div>
        )}
      </div>

      <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-4">
        <BreakdownList title="Top Pages" items={topPages} emptyLabel="No pageviews recorded yet." />
        <BreakdownList title="Top Referrers" items={topReferrers} emptyLabel="No referrers yet." />
        <BreakdownList title="Devices" items={devices} emptyLabel="No device data yet." />
        <BreakdownList title="Countries" items={countries} emptyLabel="No country data yet." />
      </div>
    </div>
  );
}
