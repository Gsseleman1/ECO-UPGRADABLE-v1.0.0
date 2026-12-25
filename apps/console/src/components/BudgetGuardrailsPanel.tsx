"use client";

import React, { useCallback, useEffect, useState } from "react";
import { AlertTriangle, DollarSign, RotateCcw, ShieldAlert, ShieldCheck } from "lucide-react";
import { type BudgetSummary, type ProjectBudget, upgrade30Api } from "@/lib/upgrade30-api";

export function BudgetGuardrailsPanel({
  projectId,
  demoMode,
}: {
  projectId: string;
  demoMode: boolean;
}) {
  const [summary, setSummary] = useState<BudgetSummary | null>(null);
  const [limitDollars, setLimitDollars] = useState("25");
  const [mode, setMode] = useState<ProjectBudget["enforcement_mode"]>("block_paid_overages");
  const [simCents, setSimCents] = useState("1500");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const s = await upgrade30Api.getBudget(projectId, demoMode);
      setSummary(s);
      if (s.configured && s.budget.monthly_limit_cents > 0) {
        setLimitDollars((s.budget.monthly_limit_cents / 100).toFixed(2));
        setMode(s.budget.enforcement_mode);
      }
    } catch {
      // ignore initial load error
    }
  }, [projectId, demoMode]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSave = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const cents = Math.max(0, Math.round(Number(limitDollars || "0") * 100));
      const res = await upgrade30Api.upsertBudget(
        projectId,
        { monthly_limit_cents: cents, alert_thresholds: [50, 80, 100], enforcement_mode: mode },
        demoMode
      );
      setSummary(res);
      setNotice("Budget guardrail saved ($" + (cents / 100).toFixed(2) + "/mo · " + mode + ").");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save budget");
    } finally {
      setBusy(false);
    }
  };

  const handleRecordSpend = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const delta = Math.max(1, parseInt(simCents || "500", 10));
      const res = await upgrade30Api.recordSpend(
        projectId,
        { delta_cents: delta, source: "ai_gateway", note: "console spend guardrail check" },
        demoMode
      );
      setSummary(res);
      setNotice("Recorded $" + (delta / 100).toFixed(2) + " metered spend.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to record spend");
    } finally {
      setBusy(false);
    }
  };

  const handleReset = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await upgrade30Api.resetBudget(projectId, demoMode);
      setSummary(res);
      setNotice("Monthly spend reset and hard cap cleared.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reset budget");
    } finally {
      setBusy(false);
    }
  };

  const pct = Math.min(100, Math.max(0, summary?.utilization_pct ?? 0));
  const capped = summary?.budget.hard_cap_triggered ?? false;
  const spendUsd = ((summary?.budget.current_spend_cents ?? 0) / 100).toFixed(2);
  const limitUsd = ((summary?.budget.monthly_limit_cents ?? 0) / 100).toFixed(2);

  return (
    <section
      data-testid="budget-guardrails-panel"
      className="rounded-xl border border-red-500/30 bg-[#111113] p-5 space-y-4"
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="inline-flex items-center gap-1.5 font-mono text-[10px] uppercase tracking-wider text-red-400">
            <DollarSign className="h-3.5 w-3.5" /> Per-Project Budget Alerts &amp; Hard Spend Caps
          </div>
          <h2 className="mt-1 text-base font-semibold text-white">No Surprise Bills — Hard Cap Enforcement</h2>
          <p className="mt-0.5 text-xs text-zinc-400">
            Set a monthly dollar ceiling with 50% / 80% / 100% alerts. In{" "}
            <code className="text-zinc-200">block_paid_overages</code> mode, paid endpoints return{" "}
            <code className="text-red-300">402 budget_hard_cap_exceeded</code> once reached.
          </p>
        </div>
        <span
          data-testid="budget-status-badge"
          className={
            "inline-flex items-center gap-1.5 rounded-lg border px-3 py-1 font-mono text-xs uppercase " +
            (capped
              ? "border-red-500 bg-red-500/20 text-red-200"
              : "border-emerald-500/30 bg-emerald-500/10 text-emerald-300")
          }
        >
          {capped ? <ShieldAlert className="h-3.5 w-3.5" /> : <ShieldCheck className="h-3.5 w-3.5" />}
          {summary?.status || "unconfigured"}
        </span>
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
        <div>
          <label className="block font-mono text-[10px] uppercase text-zinc-400">Monthly Limit (USD)</label>
          <input
            type="number"
            min="0"
            step="1"
            value={limitDollars}
            onChange={(e) => setLimitDollars(e.target.value)}
            data-testid="budget-limit-input"
            className="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
          />
        </div>
        <div>
          <label className="block font-mono text-[10px] uppercase text-zinc-400">Enforcement Mode</label>
          <select
            value={mode}
            onChange={(e) => setMode(e.target.value as ProjectBudget["enforcement_mode"])}
            data-testid="budget-mode-select"
            className="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
          >
            <option value="warn_only">warn_only (alerts at 50/80/100%)</option>
            <option value="throttle_non_critical">throttle_non_critical</option>
            <option value="block_paid_overages">block_paid_overages (402 hard cap)</option>
          </select>
        </div>
        <div className="flex items-end gap-2">
          <button
            type="button"
            disabled={busy}
            data-testid="budget-save-btn"
            onClick={handleSave}
            className="flex-1 rounded-lg bg-red-600 px-3 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
          >
            Save Guardrail
          </button>
          <button
            type="button"
            disabled={busy || !summary?.configured}
            data-testid="budget-reset-btn"
            onClick={handleReset}
            className="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-black px-3 py-2 text-xs text-zinc-300 hover:border-white/40 disabled:opacity-40"
          >
            <RotateCcw className="h-3.5 w-3.5" /> Reset
          </button>
        </div>
      </div>

      <div className="space-y-1.5 rounded-lg border border-zinc-800 bg-black/60 p-3">
        <div className="flex items-center justify-between font-mono text-xs">
          <span className="text-zinc-400">
            Current spend: <strong className="text-white">{"$" + spendUsd}</strong> / {"$" + limitUsd}
          </span>
          <span data-testid="budget-utilization-pct" className={capped ? "text-red-400 font-semibold" : "text-zinc-300"}>
            {(summary?.utilization_pct ?? 0).toFixed(1)}%
          </span>
        </div>
        <div className="h-2 w-full overflow-hidden rounded-full bg-zinc-900">
          <div
            className={"h-full transition-all " + (capped ? "bg-red-500" : pct >= 80 ? "bg-amber-400" : "bg-emerald-500")}
            style={{ width: pct + "%" }}
          />
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <input
          type="number"
          min="1"
          value={simCents}
          onChange={(e) => setSimCents(e.target.value)}
          data-testid="budget-sim-cents-input"
          className="w-36 rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
        />
        <button
          type="button"
          disabled={busy || !summary?.configured}
          data-testid="budget-record-spend-btn"
          onClick={handleRecordSpend}
          className="rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-1.5 text-xs font-medium text-red-200 hover:bg-red-500/20 disabled:opacity-40"
        >
          Record Metered Spend (cents)
        </button>
      </div>

      {notice && (
        <div
          data-testid="budget-notice"
          className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300"
        >
          {notice}
        </div>
      )}
      {error && (
        <div className="flex items-center gap-2 rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-xs text-red-300">
          <AlertTriangle className="h-3.5 w-3.5" /> {error}
        </div>
      )}

      {summary && summary.events.length > 0 && (
        <div data-testid="budget-events-list" className="space-y-1.5 border-t border-zinc-800 pt-3">
          <div className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">Recent Budget Events</div>
          {summary.events.slice(0, 5).map((ev) => (
            <div
              key={ev.id}
              className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-zinc-800/80 bg-zinc-950 px-2.5 py-1.5 text-[11px]"
            >
              <span className="font-mono text-red-300">{ev.event_type}</span>
              <span className="flex-1 text-zinc-300">{ev.message}</span>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
