"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Clock, Trash2 } from "lucide-react";
import type { ObservabilityRetentionPolicy } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, ErrorBanner } from "@/components/ui";

const card = "rounded-xl border border-[#27272a] bg-[#111113] p-5";
const input =
  "w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none disabled:cursor-not-allowed disabled:opacity-60";
const label = "mb-1.5 block text-xs font-medium text-zinc-300";

export function ObservabilityRetentionCard() {
  const { activeOrg, activeRole, notify, handleError } = useConsole();
  const canAdmin = activeRole === "admin" || activeRole === "owner";

  const [policy, setPolicy] = useState<ObservabilityRetentionPolicy | null>(null);
  const [logDays, setLogDays] = useState(30);
  const [metricDays, setMetricDays] = useState(90);
  const [autoPrune, setAutoPrune] = useState(true);
  const [intervalMins, setIntervalMins] = useState(60);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [pruning, setPruning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!activeOrg) return;
    setLoading(true);
    try {
      const res = await apiClient.getObservabilityRetention(activeOrg.id);
      setPolicy(res.policy);
      setLogDays(res.policy.log_retention_days);
      setMetricDays(res.policy.metric_retention_days);
      setAutoPrune(res.policy.auto_prune_enabled);
      setIntervalMins(res.policy.prune_interval_minutes);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load retention policy");
    } finally {
      setLoading(false);
    }
  }, [activeOrg]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrg || !canAdmin) return;
    setSaving(true);
    try {
      const res = await apiClient.updateObservabilityRetention(activeOrg.id, {
        log_retention_days: logDays,
        metric_retention_days: metricDays,
        auto_prune_enabled: autoPrune,
        prune_interval_minutes: intervalMins,
      });
      setPolicy(res.policy);
      notify(
        `Retention policy saved (Logs ${res.policy.log_retention_days}d · Metrics ${res.policy.metric_retention_days}d · Auto-prune ${res.policy.auto_prune_enabled ? "on" : "off"})`,
        "success"
      );
    } catch (err) {
      handleError(err, "Save retention policy");
    } finally {
      setSaving(false);
    }
  };

  const handlePruneNow = async () => {
    if (!activeOrg || !canAdmin) return;
    setPruning(true);
    try {
      const res = await apiClient.pruneOrgObservability(activeOrg.id);
      setPolicy(res.policy);
      notify(
        `Pruned ${res.pruned_logs} expired log(s) and ${res.pruned_metrics} expired metric rollup(s).`,
        "success"
      );
    } catch (err) {
      handleError(err, "Run observability prune");
    } finally {
      setPruning(false);
    }
  };

  return (
    <section className={card}>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Clock className="h-4 w-4 text-emerald-400" />
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">Observability Retention Policy</h2>
            <p className="text-[11px] text-zinc-500">
              Control durable log &amp; hourly metric rollup retention windows and background auto-pruning.
            </p>
          </div>
        </div>
        <ActionButton
          variant="secondary"
          disabled={!canAdmin || pruning || loading}
          loading={pruning}
          onClick={handlePruneNow}
        >
          <Trash2 className="h-3.5 w-3.5" /> Run Prune Now
        </ActionButton>
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <p className="text-xs text-zinc-500">Loading retention policy…</p>
      ) : (
        <form onSubmit={handleSave} className="space-y-4">
          <div className="grid gap-3 md:grid-cols-3">
            <div>
              <label className={label} htmlFor="obs-log-retention">Log Retention (days)</label>
              <input
                id="obs-log-retention"
                type="number"
                min={1}
                max={3650}
                value={logDays}
                disabled={!canAdmin}
                onChange={(e) => setLogDays(Number(e.target.value))}
                className={input}
              />
            </div>
            <div>
              <label className={label} htmlFor="obs-metric-retention">Metric Rollup Retention (days)</label>
              <input
                id="obs-metric-retention"
                type="number"
                min={1}
                max={3650}
                value={metricDays}
                disabled={!canAdmin}
                onChange={(e) => setMetricDays(Number(e.target.value))}
                className={input}
              />
            </div>
            <div>
              <label className={label} htmlFor="obs-prune-interval">Prune Interval (minutes)</label>
              <input
                id="obs-prune-interval"
                type="number"
                min={5}
                max={1440}
                value={intervalMins}
                disabled={!canAdmin}
                onChange={(e) => setIntervalMins(Number(e.target.value))}
                className={input}
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2.5">
            <label className="flex cursor-pointer items-center gap-2 text-xs text-zinc-200">
              <input
                type="checkbox"
                checked={autoPrune}
                disabled={!canAdmin}
                onChange={(e) => setAutoPrune(e.target.checked)}
                className="h-3.5 w-3.5 accent-emerald-500"
              />
              Enable automatic background pruning
            </label>
            <span className="font-mono text-[10px] text-zinc-500">
              Last pruned: {policy?.last_pruned_at ? new Date(policy.last_pruned_at).toLocaleString() : "never"}
            </span>
          </div>

          <div className="flex items-center justify-end gap-2">
            <ActionButton type="submit" disabled={!canAdmin || saving} loading={saving}>
              Save Retention Policy
            </ActionButton>
          </div>
        </form>
      )}
    </section>
  );
}
