"use client";

import { AlertTriangle } from "lucide-react";
import type { ConfirmErrorView } from "@/lib/storage-confirm-errors";

export function ConfirmUploadError({ error }: { error: ConfirmErrorView }) {
  return (
    <div
      role="alert"
      data-testid="confirm-upload-error"
      className="flex items-start gap-2 rounded-lg border border-rose-500/50 bg-rose-950/60 p-3 text-rose-100"
    >
      <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
      <div className="min-w-0 space-y-1 break-words">
        <p className="font-medium">{error.title}</p>
        <p>{error.message}</p>
        {error.detail && <p className="font-mono text-[11px] text-rose-200">Server response: {error.detail}</p>}
      </div>
    </div>
  );
}
