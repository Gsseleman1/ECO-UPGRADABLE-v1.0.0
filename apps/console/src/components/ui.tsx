"use client";

import React, { useState } from "react";
import { Check, Copy, Loader2, X } from "lucide-react";
import { SkeletonCards } from "./ui-states";
import type { OrgRole } from "@eco/shared-types";

// Batch 6: shared loading / error / empty states live in ui-states.tsx and are re-exported here
// so existing imports keep working.
export { EmptyState, ErrorBanner, SkeletonCards, SkeletonTable, PageHeader } from "./ui-states";

/** Backwards-compatible single skeleton card. */
export function SkeletonCard() {
  return <SkeletonCards count={1} className="!grid-cols-1" />;
}

export function StatusPill({ status }: { status: string }) {
  const s = status.toLowerCase();
  let cls = "border-zinc-700 bg-zinc-800/80 text-zinc-300";
  let dot = "bg-zinc-400";
  if (["ready", "running", "active", "completed", "passed", "stable"].includes(s)) {
    cls = "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
    dot = "bg-emerald-400";
  } else if (["building", "provisioning", "canary", "warning", "preview"].includes(s)) {
    cls = "border-sky-500/30 bg-sky-500/10 text-sky-300";
    dot = "bg-sky-400";
  } else if (["paused", "rolled_back", "pending"].includes(s)) {
    cls = "border-amber-500/30 bg-amber-500/10 text-amber-300";
    dot = "bg-amber-400";
  } else if (["failed", "deleting", "breaking", "dead_letter"].includes(s)) {
    cls = "border-rose-500/30 bg-rose-500/10 text-rose-300";
    dot = "bg-rose-400";
  }
  return (
    <span className={"inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium " + cls}>
      <span className={"h-1.5 w-1.5 rounded-full " + dot} />
      {status}
    </span>
  );
}

export function RoleBadge({ role }: { role: OrgRole }) {
  const styles: Record<OrgRole, string> = {
    owner: "border-red-500/30 bg-red-500/15 text-red-300",
    admin: "border-sky-500/30 bg-sky-500/15 text-sky-300",
    developer: "border-violet-500/30 bg-violet-500/15 text-violet-300",
    viewer: "border-zinc-700 bg-zinc-800/80 text-zinc-300",
  };
  return (
    <span className={"inline-flex items-center rounded-md border px-2 py-0.5 font-mono text-[11px] font-medium uppercase tracking-wide " + styles[role]}>
      {role}
    </span>
  );
}

export function ActionButton({
  children,
  loading,
  disabled,
  variant = "primary",
  size = "md",
  type = "button",
  onClick,
  title,
  "data-testid": dataTestId,
}: {
  children: React.ReactNode;
  loading?: boolean;
  disabled?: boolean;
  variant?: "primary" | "secondary" | "danger" | "ghost";
  size?: "sm" | "md";
  type?: "button" | "submit";
  onClick?: () => void;
  title?: string;
  "data-testid"?: string;
}) {
  const base =
    "inline-flex items-center justify-center gap-1.5 rounded-lg font-medium transition focus:outline-none disabled:cursor-not-allowed disabled:opacity-50";
  const sz = size === "sm" ? "px-2.5 py-1.5 text-xs" : "px-3.5 py-2 text-xs";
  const variants = {
    primary: "bg-red-600 text-white hover:bg-red-500",
    secondary: "border border-[#27272a] bg-zinc-900 text-zinc-100 hover:border-zinc-600 hover:bg-zinc-800",
    danger: "border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20",
    ghost: "text-zinc-400 hover:bg-zinc-800/80 hover:text-zinc-100",
  };
  return (
    <button
      type={type}
      disabled={disabled || loading}
      onClick={onClick}
      title={title}
      data-testid={dataTestId}
      className={[base, sz, variants[variant]].join(" ")}
    >
      {loading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
      {children}
    </button>
  );
}

export function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    } catch {
      // ignore clipboard errors in restricted environments
    }
  };
  return (
    <button
      type="button"
      onClick={handleCopy}
      className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-300 transition hover:border-zinc-600 hover:text-zinc-100"
    >
      {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
      {copied ? "Copied" : label}
    </button>
  );
}

export function Modal({
  open,
  title,
  description,
  onClose,
  children,
}: {
  open: boolean;
  title: string;
  description?: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="w-full max-w-lg rounded-2xl border border-[#27272a] bg-[#111113] shadow-2xl">
        <div className="flex items-start justify-between border-b border-[#27272a] px-5 py-4">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">{title}</h2>
            {description && <p className="mt-0.5 text-xs text-zinc-400">{description}</p>}
          </div>
          <button
            onClick={onClose}
            className="rounded-md p-1 text-zinc-400 transition hover:bg-zinc-800 hover:text-zinc-100"
            aria-label="Close modal"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}
