"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { CheckCircle2, Loader2, MailWarning, Zap } from "lucide-react";
import { ApiClientError, apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";

type Status = "working" | "ok" | "error" | "missing";

export default function VerifyEmailPage() {
  const { refreshUser, signedIn } = useConsole();
  const [status, setStatus] = useState<Status>("working");
  const [message, setMessage] = useState("");

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const token = params.get("verify_token") || params.get("token") || "";
    if (!token) {
      setStatus("missing");
      setMessage("This verification link is missing its token. Use the link from your email, or resend a verification email from the console.");
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const res = await apiClient.verifyEmail(token);
        if (cancelled) return;
        setStatus("ok");
        setMessage(res.already_verified ? "Your email address was already verified." : "Your email address has been verified.");
        try {
          window.sessionStorage.removeItem("popdeploy_verify_preview");
        } catch {
          // ignore
        }
        window.history.replaceState(null, "", "/verify-email");
        await refreshUser();
      } catch (err) {
        if (cancelled) return;
        setStatus("error");
        setMessage(
          err instanceof ApiClientError
            ? err.message
            : "Could not verify your email. The link may be invalid or expired."
        );
      }
    })();
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="mx-auto flex min-h-[60vh] w-full max-w-md flex-col justify-center">
      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-6 shadow-2xl shadow-black/40">
        <div className="mb-4 flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-red-600 shadow-[0_0_22px_rgba(239,68,68,0.35)]">
            <Zap className="h-5 w-5 fill-white text-white" />
          </div>
          <h1 className="text-lg font-bold tracking-tight text-white">Email verification</h1>
        </div>
        {status === "working" && (
          <p className="flex items-center gap-2 text-sm text-zinc-300">
            <Loader2 className="h-4 w-4 animate-spin text-red-400" /> Verifying your email address…
          </p>
        )}
        {status === "ok" && (
          <p className="flex items-start gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-sm text-emerald-200">
            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" /> {message}
          </p>
        )}
        {(status === "error" || status === "missing") && (
          <p className="flex items-start gap-2 rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
            <MailWarning className="mt-0.5 h-4 w-4 shrink-0" /> {message}
          </p>
        )}
        <div className="mt-5 flex gap-2">
          <Link
            href={signedIn ? "/" : "/login"}
            className="inline-flex items-center justify-center rounded-lg bg-red-600 px-3 py-2 text-xs font-semibold text-white hover:bg-red-500"
          >
            {signedIn ? "Go to console" : "Go to sign in"}
          </Link>
        </div>
      </div>
    </div>
  );
}
