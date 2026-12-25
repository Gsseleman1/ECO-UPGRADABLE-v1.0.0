"use client";

import React, { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { AlertCircle, ArrowLeft, Loader2, Zap } from "lucide-react";
import { useConsole } from "@/components/ConsoleProvider";
import { ApiClientError, apiClient, clearStoredDemoMode } from "@/lib/api";

function providerLabel(provider: string | null): string {
  if (provider === "github") return "GitHub";
  if (provider === "google") return "Google";
  return "your provider";
}

export default function OAuthCallbackPage() {
  const router = useRouter();
  const { adoptSession, continueAsDemo } = useConsole();
  const [provider, setProvider] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const ranRef = useRef(false);

  useEffect(() => {
    if (ranRef.current || typeof window === "undefined") return;
    ranRef.current = true;

    const params = new URLSearchParams(window.location.search);
    const code = params.get("code")?.trim() || "";
    const prov = params.get("provider")?.trim().toLowerCase() || null;
    const isNew = params.get("is_new") === "true";
    setProvider(prov);

    if (!code) {
      setError("Missing OAuth sign-in code. Please start sign-in again from the login page.");
      return;
    }

    (async () => {
      try {
        // Upgrade 11: only the explicit offline demo shortcut uses Demo Mode. A real OAuth
        // code is always exchanged with the live API, even if this browser previously saved
        // Demo Mode (or the provider has not finished hydrating and demoMode is still true).
        if (code.startsWith("demo_oauth_")) {
          await continueAsDemo("owner");
          if (isNew) {
            window.localStorage.setItem("popdeploy_launch_tour", "1");
          }
          router.replace("/");
          return;
        }
        clearStoredDemoMode();
        apiClient.setMode(false);
        const res = await apiClient.exchangeOAuthCode(code, isNew);
        await adoptSession(res.token, res.user);
        if (isNew || res.is_new) {
          window.localStorage.setItem("popdeploy_launch_tour", "1");
        }
        router.replace("/");
      } catch (err) {
        const msg =
          err instanceof ApiClientError
            ? err.message
            : err instanceof Error
            ? err.message
            : "Could not complete OAuth sign-in.";
        setError(msg);
      }
    })();
  }, [adoptSession, continueAsDemo, router]);

  return (
    <div className="mx-auto flex min-h-[70vh] w-full max-w-md flex-col justify-center">
      <div className="mb-6 flex items-center gap-3">
        <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-red-600 shadow-[0_0_22px_rgba(239,68,68,0.35)]">
          <Zap className="h-5 w-5 fill-white text-white" />
        </div>
        <div>
          <h1 className="text-lg font-bold tracking-tight text-white">PopDeploy Sign-In</h1>
          <p className="text-xs text-zinc-500">Cloudflare-first unified cloud console</p>
        </div>
      </div>

      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-6 shadow-2xl shadow-black/40">
        {!error ? (
          <div className="flex flex-col items-center py-6 text-center" data-testid="oauth-callback-loading">
            <Loader2 className="mb-3 h-7 w-7 animate-spin text-red-500" />
            <p className="text-sm font-semibold text-white">
              Completing sign-in with {providerLabel(provider)}...
            </p>
            <p className="mt-1 text-xs text-zinc-500">
              Exchanging your one-time sign-in code for a secure PopDeploy session.
            </p>
          </div>
        ) : (
          <div className="space-y-4" data-testid="oauth-callback-error">
            <div className="flex items-start gap-2.5 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3.5 py-3 text-xs text-rose-200">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
              <div>
                <p className="font-semibold text-white">Sign-in could not be completed</p>
                <p className="mt-1 text-rose-200/90">{error}</p>
              </div>
            </div>
            <Link
              href="/login"
              className="flex w-full items-center justify-center gap-2 rounded-lg bg-red-600 px-3 py-2 text-sm font-semibold text-white transition hover:bg-red-500"
            >
              <ArrowLeft className="h-4 w-4" />
              Back to Sign In
            </Link>
          </div>
        )}
      </div>
    </div>
  );
}
