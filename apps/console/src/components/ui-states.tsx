"use client";

import React from "react";
import { AlertTriangle, Inbox, RefreshCw } from "lucide-react";

/**
 * Batch 6 shared UI states for the ECO console.
 * Obsidian surfaces (#111113), hairline borders (#27272a / #18181b), subtle shimmer skeletons.
 */

export function SkeletonCards({ count = 4, className = "" }: { count?: number; className?: string }) {
  return (
    <div className={"grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4 " + className} aria-busy="true" aria-label="Loading">
      {Array.from({ length: count }).map((_, i) => (
        <div key={i} className="eco-shimmer rounded-xl border border-[#27272a] bg-[#111113] p-5">
          <div className="flex items-center justify-between">
            <div className="h-3 w-24 rounded bg-zinc-800/90" />
            <div className="h-4 w-4 rounded bg-zinc-800/70" />
          </div>
          <div className="mt-3 h-7 w-20 rounded bg-zinc-800" />
          <div className="mt-2 h-3 w-32 rounded bg-zinc-800/60" />
        </div>
      ))}
    </div>
  );
}

export function SkeletonTable({ rows = 4, columns = 4 }: { rows?: number; columns?: number }) {
  return (
    <div className="overflow-hidden rounded-xl border border-[#27272a] bg-[#111113]" aria-busy="true" aria-label="Loading">
      <div className="flex items-center justify-between border-b border-[#18181b] bg-zinc-950/60 px-5 py-3">
        <div className="eco-shimmer h-3.5 w-48 rounded bg-zinc-800" />
        <div className="eco-shimmer h-3.5 w-16 rounded bg-zinc-800/60" />
      </div>
      <div className="divide-y divide-[#18181b]">
        {Array.from({ length: rows }).map((_, i) => (
          <div key={i} className="eco-shimmer flex items-center gap-4 px-5 py-4">
            <div className="flex flex-1 flex-col gap-2">
              <div className="h-4 w-44 max-w-full rounded bg-zinc-800" />
              <div className="h-3 w-64 max-w-full rounded bg-zinc-800/60" />
            </div>
            {Array.from({ length: Math.max(0, columns - 2) }).map((__, c) => (
              <div key={c} className="hidden h-3 w-16 rounded bg-zinc-800/60 sm:block" />
            ))}
            <div className="h-6 w-20 rounded-full bg-zinc-800" />
          </div>
        ))}
      </div>
    </div>
  );
}

export function ErrorBanner({
  message,
  onRetry,
  requestId,
  tone = "error",
  title,
}: {
  message: string;
  onRetry?: () => void;
  requestId?: string;
  tone?: "error" | "warning";
  title?: string;
}) {
  // Allow callers to pass "message (request id: req_x)" and surface the id separately.
  let text = message;
  let rid = requestId;
  const m = message.match(/\(request[_ ]id[:=]\s*([^)]+)\)/i);
  if (m) {
    rid = rid || m[1].trim();
    text = message.replace(m[0], "").trim();
  }
  const warn = tone === "warning";
  return (
    <div
      role="alert"
      className={
        "flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-3 text-sm " +
        (warn ? "border-amber-500/30 bg-amber-950/20 text-amber-100" : "border-rose-500/30 bg-rose-950/25 text-rose-100")
      }
    >
      <div className="flex min-w-0 items-start gap-2.5">
        <AlertTriangle className={"mt-0.5 h-4 w-4 shrink-0 " + (warn ? "text-amber-400" : "text-rose-400")} />
        <div className="min-w-0">
          <p className="font-medium">{title || (warn ? "Something needs attention" : "Request failed")}</p>
          <p className={"mt-0.5 break-words text-xs " + (warn ? "text-amber-200/80" : "text-rose-200/80")}>{text}</p>
          {rid && <p className="mt-1 font-mono text-[10px] text-zinc-500">request id: {rid}</p>}
        </div>
      </div>
      {onRetry && (
        <button
          onClick={onRetry}
          className={
            "inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition " +
            (warn
              ? "border-amber-500/40 bg-amber-500/10 text-amber-100 hover:bg-amber-500/20"
              : "border-rose-500/40 bg-rose-500/10 text-rose-100 hover:bg-rose-500/20")
          }
        >
          <RefreshCw className="h-3.5 w-3.5" />
          Retry
        </button>
      )}
    </div>
  );
}

export function EmptyState({
  icon,
  title,
  description,
  action,
  actionLabel,
  onAction,
}: {
  icon?: React.ReactNode;
  title: string;
  description: string;
  action?: React.ReactNode;
  actionLabel?: string;
  onAction?: () => void;
}) {
  return (
    <div className="flex flex-col items-center justify-center rounded-xl border border-dashed border-[#27272a] bg-[#0d0d10] px-6 py-12 text-center">
      <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-[#27272a] bg-[#111113] text-zinc-400 shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]">
        {icon || <Inbox className="h-5 w-5" />}
      </div>
      <h3 className="mt-4 text-sm font-semibold tracking-tight text-zinc-100">{title}</h3>
      <p className="mt-1 max-w-md text-xs leading-relaxed text-zinc-400">{description}</p>
      {action && <div className="mt-5">{action}</div>}
      {!action && actionLabel && onAction && (
        <button
          onClick={onAction}
          className="mt-5 inline-flex items-center rounded-lg bg-emerald-500 px-3.5 py-2 text-xs font-medium text-zinc-950 transition hover:bg-emerald-400"
        >
          {actionLabel}
        </button>
      )}
    </div>
  );
}

/** Consistent page header: eyebrow, title, description and right-aligned actions. */
export function PageHeader({
  eyebrow,
  title,
  description,
  actions,
}: {
  eyebrow?: React.ReactNode;
  title: React.ReactNode;
  description?: React.ReactNode;
  actions?: React.ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#18181b] pb-5">
      <div className="min-w-0">
        {eyebrow && <p className="font-mono text-[11px] uppercase tracking-[0.14em] text-emerald-400">{eyebrow}</p>}
        <h1 className="mt-1 text-2xl font-semibold tracking-tight text-zinc-50">{title}</h1>
        {description && <p className="mt-1 text-xs text-zinc-400">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}
