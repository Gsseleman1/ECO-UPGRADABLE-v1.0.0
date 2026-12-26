"use client";

import React from "react";
import { Loader2 } from "lucide-react";

export type OAuthProvider = "github" | "google";

export function OAuthButtons({
  providers,
  busy,
  onStart,
}: {
  providers: { github: boolean; google: boolean };
  busy: string | null;
  onStart: (provider: OAuthProvider) => void;
}) {
  if (!providers.github && !providers.google) return null;

  return (
    <div className="mt-4 space-y-2" data-testid="oauth-providers-section">
      <div className="relative py-1">
        <div className="absolute inset-0 flex items-center">
          <span className="w-full border-t border-[#27272a]" />
        </div>
        <div className="relative flex justify-center text-[10px] uppercase tracking-wider">
          <span className="bg-[#111113] px-2 text-zinc-500">or continue with</span>
        </div>
      </div>
      {providers.github && (
        <button
          type="button"
          data-testid="oauth-btn-github"
          disabled={busy !== null}
          onClick={() => onStart("github")}
          className="flex w-full items-center justify-center gap-2.5 rounded-lg border border-white/15 bg-[#09090b] px-3 py-2 text-sm font-medium text-white transition hover:border-white/30 hover:bg-white/[0.06] disabled:opacity-60"
        >
          {busy === "oauth-github" ? (
            <Loader2 className="h-4 w-4 animate-spin text-zinc-300" />
          ) : (
            <svg viewBox="0 0 24 24" aria-hidden="true" className="h-4 w-4 fill-current text-white">
              <path d="M12 .5C5.65.5.5 5.65.5 12c0 5.08 3.29 9.39 7.86 10.91.58.11.79-.25.79-.56 0-.28-.01-1.02-.02-2-3.2.7-3.88-1.54-3.88-1.54-.52-1.33-1.28-1.69-1.28-1.69-1.05-.72.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.77 2.7 1.26 3.36.96.1-.75.4-1.26.73-1.55-2.55-.29-5.24-1.28-5.24-5.68 0-1.26.45-2.28 1.19-3.09-.12-.29-.52-1.46.11-3.04 0 0 .97-.31 3.18 1.18a11.06 11.06 0 0 1 5.79 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.58.23 2.75.11 3.04.74.81 1.19 1.83 1.19 3.09 0 4.41-2.69 5.39-5.26 5.67.41.36.78 1.06.78 2.14 0 1.55-.01 2.8-.01 3.18 0 .31.21.68.8.56A11.51 11.51 0 0 0 23.5 12C23.5 5.65 18.35.5 12 .5Z" />
            </svg>
          )}
          <span>Continue with GitHub</span>
        </button>
      )}
      {providers.google && (
        <button
          type="button"
          data-testid="oauth-btn-google"
          disabled={busy !== null}
          onClick={() => onStart("google")}
          className="flex w-full items-center justify-center gap-2.5 rounded-lg border border-white/15 bg-[#09090b] px-3 py-2 text-sm font-medium text-white transition hover:border-white/30 hover:bg-white/[0.06] disabled:opacity-60"
        >
          {busy === "oauth-google" ? (
            <Loader2 className="h-4 w-4 animate-spin text-zinc-300" />
          ) : (
            <svg viewBox="0 0 24 24" aria-hidden="true" className="h-4 w-4">
              <path fill="#EA4335" d="M12 10.2v3.9h5.45c-.24 1.25-.96 2.31-2.04 3.02l3.3 2.56c1.92-1.77 3.03-4.38 3.03-7.48 0-.72-.06-1.41-.19-2.07H12Z" />
              <path fill="#34A853" d="M12 22c2.75 0 5.06-.91 6.74-2.46l-3.3-2.56c-.91.61-2.08.97-3.44.97-2.64 0-4.88-1.78-5.68-4.18l-3.41 2.63A10.2 10.2 0 0 0 12 22Z" />
              <path fill="#4A90E2" d="M6.32 13.77A6.13 6.13 0 0 1 6 12c0-.61.11-1.21.32-1.77L2.91 7.6A10.2 10.2 0 0 0 1.8 12c0 1.65.4 3.21 1.11 4.4l3.41-2.63Z" />
              <path fill="#FBBC05" d="M12 6.05c1.5 0 2.84.52 3.9 1.53l2.92-2.92C17.05 3.01 14.74 2 12 2a10.2 10.2 0 0 0-9.09 5.6l3.41 2.63c.8-2.4 3.04-4.18 5.68-4.18Z" />
            </svg>
          )}
          <span>Continue with Google</span>
        </button>
      )}
    </div>
  );
}
