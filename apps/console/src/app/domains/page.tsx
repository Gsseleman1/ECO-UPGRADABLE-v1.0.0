"use client";

import React, { useCallback, useEffect, useState } from "react";
import { BookOpen, Check, ChevronDown, ChevronRight, Copy, Globe, Link2, Plus, RefreshCw, ShieldCheck, Trash2 } from "lucide-react";
import type { CustomDomain, CustomDomainListResponse, CustomDomainTargetType, CustomDomainVerifyResponse } from "@eco/shared-types";
import { apiClient, ApiClientError } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, EmptyState, ErrorBanner, SkeletonTable } from "@/components/ui";

const TARGETS: { value: CustomDomainTargetType; label: string }[] = [
  { value: "worker", label: "Worker" },
  { value: "console", label: "Console" },
  { value: "r2", label: "R2" },
];

function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      aria-label={"Copy " + label}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
        } catch {
          /* clipboard may be unavailable */
        }
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      }}
      className="inline-flex shrink-0 items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-red-500/40 hover:text-white"
    >
      {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
      {copied ? "Copied" : "Copy"}
    </button>
  );
}

function StatusBadge({ ok, okLabel, pendingLabel, failed }: { ok: boolean; okLabel: string; pendingLabel: string; failed?: boolean }) {
  const cls = ok
    ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
    : failed
      ? "border-red-500/40 bg-red-500/10 text-red-300"
      : "border-amber-500/30 bg-amber-500/10 text-amber-300";
  return (
    <span className={"inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium " + cls}>
      <span className={"h-1.5 w-1.5 rounded-full " + (ok ? "bg-emerald-400" : failed ? "bg-red-400" : "bg-amber-400")} />
      {ok ? okLabel : failed ? "SSL Failed" : pendingLabel}
    </span>
  );
}

function RecordRow({ type, name, value, note }: { type: string; name: string; value: string; note?: string }) {
  return (
    <div className="grid gap-2 rounded-lg border border-[#27272a] bg-[#0b0b0d] p-3 sm:grid-cols-[64px_1fr_1fr_auto] sm:items-center">
      <span className="w-fit rounded border border-red-500/40 bg-red-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold text-red-300">{type}</span>
      <div className="min-w-0">
        <div className="text-[10px] uppercase tracking-wide text-zinc-500">Name</div>
        <div className="flex items-center gap-2">
          <code className="truncate font-mono text-xs text-zinc-100">{name}</code>
          <CopyButton text={name} label={type + " name"} />
        </div>
      </div>
      <div className="min-w-0">
        <div className="text-[10px] uppercase tracking-wide text-zinc-500">Value {note ? "· " + note : ""}</div>
        <div className="flex items-center gap-2">
          <code className="truncate font-mono text-xs text-zinc-100">{value}</code>
          <CopyButton text={value} label={type + " value"} />
        </div>
      </div>
      <span className="hidden sm:block" />
    </div>
  );
}

function PlatformDomainGuide({ appDomain }: { appDomain: string }) {
  const [open, setOpen] = useState(false);
  const brand = appDomain || "popdeploy.dev";
  return (
    <div className="rounded-xl border border-[#27272a] bg-[#111113]">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        className="flex w-full items-center justify-between gap-3 px-5 py-4 text-left"
      >
        <span className="flex items-center gap-2 text-sm font-semibold text-white">
          <BookOpen className="h-4 w-4 text-red-400" /> Platform Domain Setup Guide
          <span className="font-mono text-xs font-normal text-zinc-400">({brand})</span>
        </span>
        {open ? <ChevronDown className="h-4 w-4 text-zinc-400" /> : <ChevronRight className="h-4 w-4 text-zinc-400" />}
      </button>
      {open && (
        <div className="space-y-4 border-t border-[#27272a] px-5 py-4 text-xs text-zinc-300">
          <div>
            <h3 className="mb-2 text-sm font-semibold text-white">1. Console on {brand} (Railway)</h3>
            <p className="mb-2 text-zinc-400">
              In Railway open the Console service → Settings → Networking → Custom Domain, add <code className="text-zinc-100">{brand}</code> (and{" "}
              <code className="text-zinc-100">www.{brand}</code> if wanted). Railway shows the exact CNAME target; create these records at your DNS provider:
            </p>
            <div className="space-y-2">
              <RecordRow type="CNAME" name={"www." + brand} value="<railway-console-target>.up.railway.app" note="from Railway" />
              <RecordRow type="ALIAS/ANAME" name={brand + " (apex)"} value="<railway-console-target>.up.railway.app" note="apex cannot be a CNAME at most registrars" />
            </div>
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold text-white">2. API on api.{brand} (Railway)</h3>
            <p className="mb-2 text-zinc-400">
              Add <code className="text-zinc-100">api.{brand}</code> as a custom domain on the Railway API service, then create:
            </p>
            <RecordRow type="CNAME" name={"api." + brand} value="<railway-api-target>.up.railway.app" note="from Railway" />
            <p className="mt-2 text-zinc-400">
              Then set <code className="text-zinc-100">CONSOLE_PUBLIC_URL=https://{brand}</code> and add <code className="text-zinc-100">https://{brand}</code> to{" "}
              <code className="text-zinc-100">CORS_ALLOWED_ORIGINS</code> on the API, and <code className="text-zinc-100">NEXT_PUBLIC_API_URL=https://api.{brand}</code> on the Console.
            </p>
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold text-white">3. Edge target for customer domains (Cloudflare)</h3>
            <p className="mb-2 text-zinc-400">
              Put <code className="text-zinc-100">{brand}</code> on Cloudflare DNS and create a proxied record for the shared edge target. Set{" "}
              <code className="text-zinc-100">POPDEPLOY_APP_DOMAIN={brand}</code> on the API so new custom domains are told to CNAME here:
            </p>
            <RecordRow type="CNAME" name={"edge." + brand} value="<your-worker>.<workers-subdomain>.workers.dev" note="proxied (orange cloud)" />
            <p className="mt-2 text-zinc-400">
              For automatic SSL on customer hostnames, enable Cloudflare for SaaS on the zone, then set <code className="text-zinc-100">CUSTOM_DOMAIN_MODE=live</code> and{" "}
              <code className="text-zinc-100">CLOUDFLARE_ZONE_ID</code> on the API.
            </p>
          </div>
        </div>
      )}
    </div>
  );
}

export default function DomainsPage() {
  const { activeProject, activeRole, notify, handleError } = useConsole();
  const [data, setData] = useState<CustomDomainListResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [hostname, setHostname] = useState("");
  const [targetType, setTargetType] = useState<CustomDomainTargetType>("worker");
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [checks, setChecks] = useState<Record<string, CustomDomainVerifyResponse>>({});
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);

  const canWrite = activeRole !== "viewer";

  const load = useCallback(async () => {
    if (!activeProject) return;
    setError(null);
    try {
      setData(await apiClient.listCustomDomains(activeProject.id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load custom domains");
    } finally {
      setLoading(false);
    }
  }, [activeProject]);

  useEffect(() => {
    setLoading(true);
    setChecks({});
    void load();
  }, [load]);

  const addDomain = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setFormError(null);
    setSubmitting(true);
    try {
      const res = await apiClient.createCustomDomain(activeProject.id, { hostname: hostname.trim(), target_type: targetType });
      notify("Custom domain added", "success", "Create the TXT and CNAME records for " + res.domain.hostname + ", then click Verify DNS.");
      setHostname("");
      await load();
    } catch (err) {
      setFormError(err instanceof ApiClientError || err instanceof Error ? err.message : "Could not add domain");
    } finally {
      setSubmitting(false);
    }
  };

  const verify = async (d: CustomDomain) => {
    if (!activeProject) return;
    setBusyId(d.id);
    try {
      const res = await apiClient.verifyCustomDomain(activeProject.id, d.id);
      setChecks((p) => ({ ...p, [d.id]: res }));
      notify(res.verified ? "DNS verified" : "DNS not verified yet", res.verified ? "success" : "info", res.message);
      await load();
    } catch (err) {
      handleError(err, "DNS verification failed");
    } finally {
      setBusyId(null);
    }
  };

  const bindWorker = async (d: CustomDomain) => {
    if (!activeProject) return;
    setBusyId(d.id);
    try {
      const res = await apiClient.bindDomainToWorker(activeProject.id, d.id);
      notify(
        "Domain routed to Worker",
        "success",
        `${res.domain.hostname} -> ${res.domain.worker_script_name || "worker"} (${res.worker_routing_mode})`
      );
      await load();
    } catch (err) {
      handleError(err, "Could not bind domain to Worker");
    } finally {
      setBusyId(null);
    }
  };

  const remove = async (d: CustomDomain) => {
    if (!activeProject) return;
    if (confirmDelete !== d.id) {
      setConfirmDelete(d.id);
      return;
    }
    setBusyId(d.id);
    try {
      await apiClient.deleteCustomDomain(activeProject.id, d.id);
      notify("Custom domain deleted", "success", d.hostname);
      setConfirmDelete(null);
      await load();
    } catch (err) {
      handleError(err, "Could not delete domain");
    } finally {
      setBusyId(null);
    }
  };

  const domains = data?.domains || [];
  const mode = data?.custom_domain_mode || "stub";

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">Domains</h1>
          <p className="mt-1 text-xs text-zinc-400">Bind your own hostnames to project Workers, the Console or R2 with DNS ownership verification and SSL.</p>
        </div>
        <div className="flex items-center gap-2">
          <span
            data-testid="custom-domain-mode"
            className={
              "rounded border px-2 py-0.5 font-mono text-[10px] font-semibold " +
              (mode === "live" ? "border-red-500/40 bg-red-500/10 text-red-300" : "border-zinc-700 bg-zinc-900 text-zinc-400")
            }
          >
            {mode === "live" ? "Cloudflare SSL Live" : "Stub SSL"}
          </span>
          {data?.app_domain && <span className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-300">{data.app_domain}</span>}
        </div>
      </div>

      <form onSubmit={addDomain} className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
        <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold text-white">
          <Globe className="h-4 w-4 text-red-400" /> Add Custom Domain
        </h2>
        <div className="grid gap-3 md:grid-cols-[1fr_180px_auto] md:items-end">
          <label className="block">
            <span className="mb-1.5 block text-xs font-medium text-zinc-300">Hostname</span>
            <input
              value={hostname}
              onChange={(e) => setHostname(e.target.value)}
              placeholder="app.example.com"
              aria-label="Hostname"
              autoCapitalize="none"
              spellCheck={false}
              className="w-full rounded-lg border border-[#27272a] bg-[#09090b] px-3 py-2 font-mono text-sm text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />
          </label>
          <label className="block">
            <span className="mb-1.5 block text-xs font-medium text-zinc-300">Target</span>
            <select
              value={targetType}
              onChange={(e) => setTargetType(e.target.value as CustomDomainTargetType)}
              aria-label="Target type"
              className="w-full rounded-lg border border-[#27272a] bg-[#09090b] px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
            >
              {TARGETS.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </select>
          </label>
          <ActionButton type="submit" loading={submitting} disabled={!canWrite || !hostname.trim()}>
            <Plus className="h-3.5 w-3.5" /> Add Domain
          </ActionButton>
        </div>
        {!canWrite && <p className="mt-2 text-[11px] text-zinc-500">Viewers can see domains but need the developer role or higher to add, verify or delete them.</p>}
        {formError && <p className="mt-2 text-xs text-red-400">{formError}</p>}
        {data?.default_cname_target && (
          <p className="mt-2 text-[11px] text-zinc-500">
            New domains will point to <code className="text-zinc-300">{data.default_cname_target}</code>.
          </p>
        )}
      </form>

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}

      {loading ? (
        <SkeletonTable rows={3} columns={3} />
      ) : domains.length === 0 ? (
        <EmptyState
          icon={<Globe className="h-6 w-6 text-red-400" />}
          title="No custom domains yet"
          description="Add a hostname above to get the TXT verification record and CNAME target to create at your DNS provider."
        />
      ) : (
        <div className="space-y-4">
          {domains.map((d) => {
            const check = checks[d.id];
            return (
              <div key={d.id} data-testid="custom-domain-card" className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-base font-semibold text-white">{d.hostname}</span>
                      <span className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 font-mono text-[10px] uppercase text-zinc-400">{d.target_type}</span>
                    </div>
                    <div className="mt-2 flex flex-wrap gap-2">
                      <StatusBadge ok={d.dns_verified} okLabel="DNS Verified" pendingLabel="DNS Pending" />
                      <StatusBadge ok={d.ssl_status === "active"} failed={d.ssl_status === "failed"} okLabel="SSL Active" pendingLabel="SSL Pending" />
                      {d.target_type === "worker" && (
                        <span
                          data-testid="worker-route-badge"
                          className={
                            "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 font-mono text-[10px] font-medium " +
                            (d.worker_route_status === "active"
                              ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                              : d.worker_route_status === "failed"
                              ? "border-red-500/30 bg-red-500/10 text-red-300"
                              : "border-zinc-700 bg-zinc-900 text-zinc-400")
                          }
                        >
                          <Link2 className="h-3 w-3" />
                          {d.worker_route_status === "active"
                            ? `Routed · ${d.worker_script_name || "worker"}`
                            : d.worker_route_status === "failed"
                            ? "Route Failed"
                            : d.dns_verified
                            ? "Ready to Route"
                            : "Pending DNS"}
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <ActionButton variant="secondary" onClick={() => void verify(d)} loading={busyId === d.id} disabled={!canWrite}>
                      <RefreshCw className="h-3.5 w-3.5" /> Verify DNS
                    </ActionButton>
                    {d.target_type === "worker" && d.dns_verified && (
                      <ActionButton
                        variant={d.worker_route_status === "active" ? "secondary" : "primary"}
                        onClick={() => void bindWorker(d)}
                        loading={busyId === d.id}
                        disabled={!canWrite}
                        data-testid="bind-worker-btn"
                      >
                        <Link2 className="h-3.5 w-3.5" /> {d.worker_route_status === "active" ? "Re-bind Worker" : "Bind to Worker"}
                      </ActionButton>
                    )}
                    <ActionButton variant="danger" onClick={() => void remove(d)} disabled={!canWrite || busyId === d.id}>
                      <Trash2 className="h-3.5 w-3.5" /> {confirmDelete === d.id ? "Confirm delete" : "Delete"}
                    </ActionButton>
                  </div>
                </div>

                <div className="mt-4 space-y-2">
                  <RecordRow type="TXT" name={d.txt_record.name} value={d.txt_record.value} />
                  <RecordRow type="CNAME" name={d.cname_record.name} value={d.cname_record.value} note={"route " + d.hostname + " to target"} />
                </div>

                {check && (
                  <div
                    data-testid="verify-result"
                    className={
                      "mt-3 rounded-lg border px-3 py-2 text-xs " +
                      (check.verified ? "border-emerald-500/30 bg-emerald-500/5 text-emerald-200" : "border-amber-500/30 bg-amber-500/5 text-amber-200")
                    }
                  >
                    <div className="flex items-center gap-1.5 font-medium">
                      <ShieldCheck className="h-3.5 w-3.5" /> {check.message}
                    </div>
                    <div className="mt-1 grid gap-1 font-mono text-[11px] text-zinc-300 sm:grid-cols-2">
                      <span>
                        TXT: {check.txt_matched ? "matched" : "not matched"}
                        {check.observed_txt.length > 0 ? " · observed " + check.observed_txt.join(", ") : " · no TXT observed"}
                      </span>
                      <span>
                        CNAME: {check.cname_matched ? "matched" : "not matched"} · observed {check.observed_cname || "none"}
                      </span>
                    </div>
                  </div>
                )}
                {!check && d.last_error && !d.dns_verified && <p className="mt-3 text-[11px] text-amber-300/90">{d.last_error}</p>}
                {d.last_checked_at && <p className="mt-2 text-[10px] text-zinc-500">Last checked {new Date(d.last_checked_at).toLocaleString()}</p>}
              </div>
            );
          })}
        </div>
      )}

      <PlatformDomainGuide appDomain={data?.app_domain || ""} />
    </div>
  );
}
