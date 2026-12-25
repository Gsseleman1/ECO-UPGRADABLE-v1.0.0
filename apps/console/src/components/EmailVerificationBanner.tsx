"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { Loader2, MailWarning } from "lucide-react";
import { apiClient } from "@/lib/api";
import { useConsole } from "./ConsoleProvider";

// Milestone 1: subtle banner shown only for signed-in live accounts whose email is unverified.
export function EmailVerificationBanner() {
  const { user, signedIn, demoMode, refreshUser, notify } = useConsole();
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const [preview, setPreview] = useState<string | null>(null);
  const [deliveryErr, setDeliveryErr] = useState<string | null>(null);
  const [dismissed, setDismissed] = useState(false);

  useEffect(() => {
    try {
      setPreview(window.sessionStorage.getItem("popdeploy_verify_preview"));
      setDeliveryErr(window.sessionStorage.getItem("popdeploy_verify_error"));
    } catch {
      // ignore
    }
  }, [user?.id]);

  if (!signedIn || demoMode || dismissed || !user || user.email_verified !== false) return null;

  const resend = async () => {
    setBusy(true);
    try {
      const res = await apiClient.resendVerification();
      if (res.already_verified) {
        await refreshUser();
        notify("Email already verified", "success");
        return;
      }
      setSent(true);
      if (res.verification_sent) {
        setDeliveryErr(null);
        try { window.sessionStorage.removeItem("popdeploy_verify_error"); } catch { /* ignore */ }
      }
      if (res.verification_preview_token) setPreview(res.verification_preview_token);
      notify(
        res.verification_sent ? "Verification email sent" : "Could not send verification email",
        res.verification_sent ? "success" : "error",
        res.verification_sent ? "Check your inbox for the verification link." : res.delivery_error
      );
    } catch (err) {
      notify("Could not resend verification email", "error", err instanceof Error ? err.message : undefined);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      role="status"
      className="flex flex-wrap items-center justify-between gap-3 border-b border-red-500/25 bg-red-500/[0.07] px-5 py-2 text-xs text-zinc-200"
    >
      <span className="flex items-center gap-2">
        <MailWarning className="h-3.5 w-3.5 shrink-0 text-red-400" />
        <span>
          Please verify your email address <span className="font-mono text-zinc-400">({user.email})</span>.{deliveryErr && <span className="ml-1.5 text-amber-300">({deliveryErr})</span>}
          {preview && (
            <>
              {" "}
              <Link
                href={"/verify-email?verify_token=" + encodeURIComponent(preview)}
                className="font-medium text-red-300 underline hover:text-red-200"
              >
                Verify now (dev link)
              </Link>
            </>
          )}
        </span>
      </span>
      <span className="flex items-center gap-2">
        <button
          type="button"
          onClick={resend}
          disabled={busy}
          className="inline-flex items-center gap-1.5 rounded-md border border-red-500/40 px-2 py-1 font-medium text-red-200 hover:bg-red-500/15 disabled:opacity-60"
        >
          {busy && <Loader2 className="h-3 w-3 animate-spin" />}
          {sent ? "Resend again" : "Resend verification email"}
        </button>
        <button
          type="button"
          onClick={() => setDismissed(true)}
          aria-label="Dismiss email verification reminder"
          className="rounded-md px-1.5 py-1 text-zinc-500 hover:text-white"
        >
          ✕
        </button>
      </span>
    </div>
  );
}
