"use client";

import { CheckCircle2, AlertTriangle, X, Info } from "lucide-react";

export interface ToastItem {
  id: string;
  title: string;
  description?: string;
  variant: "success" | "error" | "info";
}

export function ToastStack({
  toasts,
  onDismiss,
}: {
  toasts: ToastItem[];
  onDismiss: (id: string) => void;
}) {
  if (toasts.length === 0) return null;
  return (
    <div className="fixed bottom-5 right-5 z-[100] flex w-full max-w-sm flex-col gap-2.5">
      {toasts.map((t) => {
        const border =
          t.variant === "success"
            ? "border-emerald-500/40 bg-[#111113]"
            : t.variant === "error"
            ? "border-rose-500/40 bg-[#111113]"
            : "border-sky-500/40 bg-[#111113]";
        return (
          <div
            key={t.id}
            className={"flex items-start gap-3 rounded-lg border p-3.5 shadow-2xl " + border}
          >
            {t.variant === "success" && <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />}
            {t.variant === "error" && <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />}
            {t.variant === "info" && <Info className="mt-0.5 h-4 w-4 shrink-0 text-sky-400" />}
            <div className="min-w-0 flex-1">
              <p className="text-sm font-medium text-zinc-100">{t.title}</p>
              {t.description && <p className="mt-0.5 text-xs text-zinc-400">{t.description}</p>}
            </div>
            <button
              onClick={() => onDismiss(t.id)}
              className="rounded p-0.5 text-zinc-500 transition hover:bg-zinc-800 hover:text-zinc-200"
              aria-label="Dismiss notification"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
