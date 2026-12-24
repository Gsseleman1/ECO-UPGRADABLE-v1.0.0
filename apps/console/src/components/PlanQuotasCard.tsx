"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Gauge, RefreshCw, ShieldCheck } from "lucide-react";
import { apiClient } from "@/lib/api";
import type { OrgQuotasResponse, QuotaResource } from "@/lib/api";

// Upgrade 1: Plan Quotas & Guardrails card (GET /api/v1/orgs/{orgId}/quotas).

const PLAN_LABEL: Record<string, string> = { free: "Free", starter: "Free", pro: "Pro", enterprise: "Enterprise" };

function badge(r: QuotaResource): { text: string; cls: string } | null {
  if (r.exceeded || (r.limit > 0 && r.used >= r.limit)) {
    return { text: "Limit reached", cls: "border-red-500/50 bg-red-500/15 text-red-300" };
  }
  if (r.percent >= 80) {
    return { text: "Nearing limit", cls: "border-amber-500/40 bg-amber-500/10 text-amber-300" };
  }
  return null;
}

export function PlanQuotasCard({ orgId }: { orgId: string }) {
  const [data, setData] = useState<OrgQuotasResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    if (!orgId) return;
    setLoading(true);
    try {
      const res = await apiClient.getOrgQuotas(orgId);
      setData(res);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load plan quotas");
    } finally {
      setLoading(false);
    }
  }, [orgId]);

  useEffect(() => {
    void load();
  }, [load]);

  const plan = data?.plan || "";

  return (
    <section data-testid="plan-quotas-card" className="rounded-xl border border-[#27272a] bg-[#111113]">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#18181b] px-5 py-3.5">
        <div className="flex items-center gap-2.5">
          <div className="flex h-8 w-8 items-center justify-center rounded-lg border border-red-500/30 bg-red-500/10">
            <Gauge className="h-4 w-4 text-red-500" />
          </div>
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">Plan Quotas &amp; Guardrails</h2>
            <p className="text-[11px] text-zinc-500">Org-wide resource limits for your current plan</p>
          </div>
        </div>
        <div className="flex items-center gap-2">
          {data && (
            <span className="rounded-full border border-red-500/30 bg-red-500/10 px-2.5 py-0.5 text-[11px] font-semibold uppercase tracking-wider text-red-300">
              {PLAN_LABEL[plan] || plan} plan
            </span>
          )}
          {data && (
            <span
              className={
                "inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-medium " +
                (data.enforcement_enabled
                  ? "border-white/15 bg-white/[0.04] text-zinc-200"
                  : "border-zinc-700 bg-zinc-800/60 text-zinc-400")
              }
            >
              <ShieldCheck className="h-3 w-3" />
              {data.enforcement_enabled ? "Enforced" : "Enforcement off"}
            </span>
          )}
          <button
            type="button"
            onClick={() => void load()}
            aria-label="Refresh plan quotas"
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border border-[#27272a] text-zinc-400 hover:border-red-500/50 hover:text-white"
          >
            <RefreshCw className={"h-3.5 w-3.5 " + (loading ? "animate-spin" : "")} />
          </button>
        </div>
      </div>

      <div className="px-5 py-4">
        {error ? (
          <p className="rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-200">{error}</p>
        ) : !data ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
            {[0, 1, 2, 3, 4].map((i) => (
              <div key={i} className="h-20 animate-pulse rounded-lg bg-white/[0.04]" />
            ))}
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
            {data.resources.map((r) => {
              const b = badge(r);
              const pct = Math.min(100, Math.max(0, r.limit > 0 ? (r.used / r.limit) * 100 : 0));
              return (
                <div
                  key={r.key}
                  data-testid={"plan-quota-" + r.key}
                  className={"rounded-lg border bg-[#0b0b0d] p-3.5 " + (b && b.text === "Limit reached" ? "border-red-500/50" : "border-white/10")}
                >
                  <div className="flex items-start justify-between gap-2">
                    <p className="text-xs font-medium text-zinc-300">{r.label}</p>
                    {b && <span className={"shrink-0 rounded-full border px-1.5 py-0.5 text-[10px] font-semibold " + b.cls}>{b.text}</span>}
                  </div>
                  <p className="mt-2 font-mono text-lg font-semibold text-white">
                    {r.used.toLocaleString("en-US")}
                    <span className="text-sm text-zinc-500"> / {r.limit.toLocaleString("en-US")}</span>
                  </p>
                  <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-white/10">
                    <div
                      className={"h-full rounded-full transition-all " + (b && b.text === "Limit reached" ? "bg-red-500" : b ? "bg-red-400" : "bg-white")}
                      style={{ width: pct + "%" }}
                    />
                  </div>
                  <p className="mt-1.5 font-mono text-[10px] text-zinc-500">{r.percent}% used</p>
                </div>
              );
            })}
          </div>
        )}
        {data && plan !== "enterprise" && (
          <p className="mt-3 text-[11px] text-zinc-500">
            Need more? Upgrade your plan below to raise these limits. Requests beyond a limit return{" "}
            <span className="font-mono text-zinc-400">429 quota_exceeded</span>.
          </p>
        )}
      </div>
    </section>
  );
}

export default PlanQuotasCard;
