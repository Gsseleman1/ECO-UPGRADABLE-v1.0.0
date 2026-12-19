"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Cloud, CheckCircle2, AlertTriangle, ShieldCheck, RefreshCw } from "lucide-react";
import type { CloudflareStatusReport, CloudflareVerifyResult } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton } from "@/components/ui";

export function CloudflareAdapterCard({ canAdmin }: { canAdmin: boolean }) {
  const { notify, handleError } = useConsole();
  const [status, setStatus] = useState<CloudflareStatusReport | null>(null);
  const [verifyRes, setVerifyRes] = useState<CloudflareVerifyResult | null>(null);
  const [loading, setLoading] = useState(true);
  const [verifying, setVerifying] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setStatus(await apiClient.getCloudflareStatus());
    } catch (err) {
      handleError(err, "Failed to load Cloudflare adapter status");
    } finally {
      setLoading(false);
    }
  }, [handleError]);

  useEffect(() => {
    load();
  }, [load]);

  const handleVerify = async () => {
    setVerifying(true);
    try {
      const res = await apiClient.verifyCloudflare();
      setVerifyRes(res);
      setStatus(res);
      notify(
        res.verified ? "Cloudflare adapter verified" : "Cloudflare verification failed",
        res.verified ? "success" : "error",
        res.token_status
      );
    } catch (err) {
      handleError(err, "Cloudflare verification failed");
    } finally {
      setVerifying(false);
    }
  };

  const active = verifyRes || status;
  const badgeColor =
    active?.status === "live_ready"
      ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
      : active?.status === "live_misconfigured"
        ? "border-rose-500/40 bg-rose-500/10 text-rose-300"
        : "border-sky-500/40 bg-sky-500/10 text-sky-300";

  return (
    <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Cloud className="h-4 w-4 text-sky-400" />
          <h2 className="text-sm font-semibold text-zinc-100">Cloudflare Adapter Readiness</h2>
          {active && (
            <span className={"rounded-full border px-2 py-0.5 font-mono text-[10px] " + badgeColor}>
              {active.status}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          <ActionButton size="sm" variant="secondary" onClick={load} loading={loading}>
            <RefreshCw className="h-3 w-3" /> Refresh
          </ActionButton>
          <ActionButton
            size="sm"
            onClick={handleVerify}
            loading={verifying}
            disabled={!canAdmin}
            title={!canAdmin ? "Requires admin or owner role" : "Run credential-safe adapter verification"}
          >
            <ShieldCheck className="h-3.5 w-3.5" /> Verify Adapter
          </ActionButton>
        </div>
      </div>

      <p className="mt-1.5 text-xs text-zinc-400">
        Credential-safe status for R2 storage and Workers/Pages deployment adapters. Secrets are never returned or logged.
      </p>

      {active && (
        <div className="mt-4 space-y-3 text-xs">
          <div className="grid gap-3 sm:grid-cols-4">
            <div className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-3">
              <div className="text-[10px] uppercase text-zinc-500">R2 Mode</div>
              <div className="mt-1 font-mono text-zinc-100">{active.r2_mode}</div>
            </div>
            <div className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-3">
              <div className="text-[10px] uppercase text-zinc-500">Deploy Mode</div>
              <div className="mt-1 font-mono text-zinc-100">{active.deploy_mode}</div>
            </div>
            <div className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-3">
              <div className="text-[10px] uppercase text-zinc-500">Account ID</div>
              <div className="mt-1 font-mono text-zinc-100">{active.account_id_masked || "—"}</div>
            </div>
            <div className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-3">
              <div className="text-[10px] uppercase text-zinc-500">API Token</div>
              <div className="mt-1 font-mono text-zinc-100">
                {verifyRes ? verifyRes.token_status : active.api_token_configured ? "configured" : "not set"}
              </div>
            </div>
          </div>

          {active.missing_env_vars && active.missing_env_vars.length > 0 && (
            <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 font-mono text-[11px] text-rose-200">
              Missing env vars: {active.missing_env_vars.join(", ")}
            </div>
          )}

          <div className="space-y-1.5">
            {active.checks.map((c) => (
              <div key={c.name + c.message} className="flex items-start gap-2 rounded-lg border border-[#1f1f23] bg-zinc-950/40 px-3 py-2">
                {c.status === "fail" ? (
                  <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-400" />
                ) : (
                  <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                )}
                <div className="min-w-0">
                  <span className="font-mono text-[11px] text-zinc-200">{c.name}</span>
                  <span className="mx-1.5 font-mono text-[10px] uppercase text-zinc-500">[{c.status}]</span>
                  <span className="text-zinc-400">{c.message}</span>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
