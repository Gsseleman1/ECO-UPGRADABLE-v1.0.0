"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  Bell,
  CheckCircle2,
  Gauge,
  RefreshCw,
  Send,
  ShieldAlert,
  ShieldCheck,
  XCircle,
} from "lucide-react";
import type { OrgSecurityPolicy, SecurityAlert, SecurityOverview } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, ErrorBanner } from "@/components/ui";

const card = "rounded-xl border border-[#27272a] bg-[#09090b] p-5";
const subCard = "rounded-lg border border-[#27272a] bg-[#111113] p-4";
const inputCls =
  "w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-red-500 focus:outline-none disabled:cursor-not-allowed disabled:opacity-60";
const labelCls = "mb-1.5 block text-xs font-medium text-zinc-300";

function StatusPill({ status }: { status: "pass" | "warn" | "fail" }) {
  if (status === "pass") {
    return (
      <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase text-emerald-300">
        <CheckCircle2 className="h-3 w-3" />
        Pass
      </span>
    );
  }
  if (status === "warn") {
    return (
      <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase text-amber-300">
        <AlertTriangle className="h-3 w-3" />
        Warn
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-full border border-red-500/40 bg-red-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase text-red-300">
      <XCircle className="h-3 w-3" />
      Fail
    </span>
  );
}

function SeverityPill({ severity }: { severity: SecurityAlert["severity"] }) {
  const cls =
    severity === "critical"
      ? "border-red-500/40 bg-red-500/15 text-red-300"
      : severity === "warning"
      ? "border-amber-500/30 bg-amber-500/10 text-amber-300"
      : "border-zinc-600/40 bg-zinc-800/70 text-zinc-200";
  return <span className={"rounded-full border px-2 py-0.5 font-mono text-[10px] uppercase " + cls}>{severity}</span>;
}

export function ProductionHardeningCard({ orgId, canAdmin }: { orgId: string; canAdmin: boolean }) {
  const { notify, handleError } = useConsole();
  const [overview, setOverview] = useState<SecurityOverview | null>(null);
  const [alerts, setAlerts] = useState<SecurityAlert[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // Policy form state
  const [alertEmail, setAlertEmail] = useState("");
  const [alertWebhookURL, setAlertWebhookURL] = useState("");
  const [notifyRateLimit, setNotifyRateLimit] = useState(true);
  const [notifyAuthFailures, setNotifyAuthFailures] = useState(true);
  const [notifyQuotaExceeded, setNotifyQuotaExceeded] = useState(true);
  const [requireVerifiedEmail, setRequireVerifiedEmail] = useState(false);

  const [savingPolicy, setSavingPolicy] = useState(false);
  const [sendingTest, setSendingTest] = useState(false);
  const [ackingId, setAckingId] = useState<string | null>(null);

  const syncPolicyForm = useCallback((p: OrgSecurityPolicy) => {
    setAlertEmail(p.alert_email || "");
    setAlertWebhookURL(p.alert_webhook_url || "");
    setNotifyRateLimit(Boolean(p.notify_on_rate_limit));
    setNotifyAuthFailures(Boolean(p.notify_on_auth_failures));
    setNotifyQuotaExceeded(Boolean(p.notify_on_quota_exceeded));
    setRequireVerifiedEmail(Boolean(p.require_verified_email));
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [ov, al] = await Promise.all([
        apiClient.getSecurityOverview(orgId),
        apiClient.listSecurityAlerts(orgId),
      ]);
      setOverview(ov);
      setAlerts(al.alerts || []);
      syncPolicyForm(ov.policy);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load security overview");
    } finally {
      setLoading(false);
    }
  }, [orgId, syncPolicyForm]);

  useEffect(() => {
    void load();
  }, [load]);

  const savePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canAdmin) return;
    setSavingPolicy(true);
    try {
      const saved = await apiClient.updateSecurityPolicy(orgId, {
        alert_email: alertEmail.trim(),
        alert_webhook_url: alertWebhookURL.trim(),
        notify_on_rate_limit: notifyRateLimit,
        notify_on_auth_failures: notifyAuthFailures,
        notify_on_quota_exceeded: notifyQuotaExceeded,
        require_verified_email: requireVerifiedEmail,
      });
      syncPolicyForm(saved);
      setOverview((prev) => (prev ? { ...prev, policy: saved } : prev));
      notify("Security policy saved", "success", saved.alert_email || "Alert preferences updated");
    } catch (err) {
      handleError(err, "Could not save security policy");
    } finally {
      setSavingPolicy(false);
    }
  };

  const sendTestAlert = async () => {
    if (!canAdmin) return;
    setSendingTest(true);
    try {
      const res = await apiClient.sendTestSecurityAlert(orgId);
      setAlerts((prev) => [res.alert, ...prev]);
      setOverview((prev) =>
        prev ? { ...prev, unacknowledged_alerts: prev.unacknowledged_alerts + 1 } : prev
      );
      const via = [
        res.dispatched.email ? "email" : null,
        res.dispatched.webhook ? "webhook" : null,
      ]
        .filter(Boolean)
        .join(" + ");
      notify("Test security alert created", "success", via ? "Dispatched via " + via : "Recorded in feed");
    } catch (err) {
      handleError(err, "Could not send test alert");
    } finally {
      setSendingTest(false);
    }
  };

  const ackAlert = async (alertId: string) => {
    if (!canAdmin) return;
    setAckingId(alertId);
    try {
      const updated = await apiClient.acknowledgeSecurityAlert(orgId, alertId);
      setAlerts((prev) => prev.map((a) => (a.id === alertId ? updated : a)));
      setOverview((prev) =>
        prev ? { ...prev, unacknowledged_alerts: Math.max(0, prev.unacknowledged_alerts - 1) } : prev
      );
      notify("Security alert acknowledged", "info", alertId);
    } catch (err) {
      handleError(err, "Could not acknowledge security alert");
    } finally {
      setAckingId(null);
    }
  };

  const score = overview?.score ?? 0;
  const grade = overview?.grade ?? "—";
  const scoreColor =
    score >= 90
      ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
      : score >= 70
      ? "border-amber-500/40 bg-amber-500/10 text-amber-300"
      : "border-red-500/40 bg-red-500/15 text-red-300";

  return (
    <section className={card} data-testid="production-hardening-card">
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <ShieldCheck className="h-4 w-4 text-red-500" />
            <h2 className="text-sm font-semibold text-white">Production Hardening &amp; Security Alerts</h2>
          </div>
          <p className="mt-1 text-xs text-zinc-400">
            Live control-plane readiness posture, per-route rate-limit guardrails, and organization security alert routing.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {overview && (
            <div
              data-testid="security-readiness-score"
              className={"inline-flex items-center gap-2 rounded-lg border px-3 py-1.5 font-mono text-xs font-semibold " + scoreColor}
            >
              <span>Readiness</span>
              <span>{score}/100</span>
              <span className="rounded bg-black/50 px-1.5 py-0.5 text-[11px]">Grade {grade}</span>
            </div>
          )}
          <button
            type="button"
            onClick={() => void load()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#27272a] bg-black px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-zinc-600 hover:text-white"
          >
            <RefreshCw className={"h-3.5 w-3.5 " + (loading ? "animate-spin" : "")} />
            Refresh
          </button>
        </div>
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {overview && (
        <div className="space-y-5">
          {/* Rate-Limit Guardrails strip */}
          <div className={subCard}>
            <div className="mb-2.5 flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Gauge className="h-3.5 w-3.5 text-red-400" />
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">Rate-Limit Guardrails</h3>
              </div>
              <span
                className={
                  "rounded-full border px-2 py-0.5 font-mono text-[10px] uppercase " +
                  (overview.posture.rate_limit_enabled
                    ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                    : "border-red-500/40 bg-red-500/15 text-red-300")
                }
              >
                {overview.posture.rate_limit_enabled ? "Enforced" : "Disabled"}
              </span>
            </div>
            <div className="flex flex-wrap gap-2" data-testid="rate-limit-pills">
              <span className="rounded-md border border-[#27272a] bg-black px-2.5 py-1 font-mono text-xs text-zinc-200">
                Auth: <strong className="text-white">{overview.posture.rate_limits.auth_per_min}/min</strong>
              </span>
              <span className="rounded-md border border-[#27272a] bg-black px-2.5 py-1 font-mono text-xs text-zinc-200">
                API: <strong className="text-white">{overview.posture.rate_limits.api_per_min}/min</strong>
              </span>
              <span className="rounded-md border border-[#27272a] bg-black px-2.5 py-1 font-mono text-xs text-zinc-200">
                Webhooks: <strong className="text-white">{overview.posture.rate_limits.webhook_per_min}/min</strong>
              </span>
            </div>
          </div>

          {/* Checklist */}
          <div className={subCard}>
            <h3 className="mb-3 text-xs font-semibold uppercase tracking-wider text-zinc-300">
              Production Readiness Checklist
            </h3>
            <div className="grid gap-2.5 md:grid-cols-2" data-testid="security-checklist">
              {overview.checks.map((chk) => (
                <div
                  key={chk.key}
                  data-testid={"security-check-" + chk.key}
                  className="flex flex-col justify-between rounded-lg border border-[#27272a] bg-black/80 p-3"
                >
                  <div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-white">{chk.label}</span>
                      <StatusPill status={chk.status} />
                    </div>
                    <p className="mt-1.5 text-[11px] leading-relaxed text-zinc-400">{chk.detail}</p>
                  </div>
                  <p className="mt-2 border-t border-[#1c1c1f] pt-2 font-mono text-[10px] text-zinc-500">
                    {chk.remediation}
                  </p>
                </div>
              ))}
            </div>
          </div>

          {/* Policy & Alerts side-by-side */}
          <div className="grid gap-5 lg:grid-cols-2">
            {/* Alerting & Policy form */}
            <form onSubmit={savePolicy} className={subCard}>
              <div className="mb-3 flex items-center gap-2">
                <Bell className="h-3.5 w-3.5 text-red-400" />
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
                  Alerting &amp; Security Policy
                </h3>
              </div>

              <div className="space-y-3">
                <div>
                  <label htmlFor="sec-alert-email" className={labelCls}>
                    Alert Email
                  </label>
                  <input
                    id="sec-alert-email"
                    data-testid="security-alert-email"
                    type="email"
                    value={alertEmail}
                    onChange={(e) => setAlertEmail(e.target.value)}
                    disabled={!canAdmin}
                    placeholder="security@popdeploy.dev"
                    className={inputCls + " font-mono"}
                  />
                </div>

                <div>
                  <label htmlFor="sec-alert-webhook" className={labelCls}>
                    Alert Webhook URL
                  </label>
                  <input
                    id="sec-alert-webhook"
                    data-testid="security-alert-webhook"
                    type="url"
                    value={alertWebhookURL}
                    onChange={(e) => setAlertWebhookURL(e.target.value)}
                    disabled={!canAdmin}
                    placeholder="https://hooks.slack.com/services/..."
                    className={inputCls + " font-mono"}
                  />
                </div>

                <div className="space-y-2 pt-1">
                  <label className="flex items-center gap-2 text-xs text-zinc-300">
                    <input
                      type="checkbox"
                      className="h-3.5 w-3.5 accent-red-500"
                      checked={notifyRateLimit}
                      onChange={(e) => setNotifyRateLimit(e.target.checked)}
                      disabled={!canAdmin}
                    />
                    Notify on rate-limit bursts
                  </label>
                  <label className="flex items-center gap-2 text-xs text-zinc-300">
                    <input
                      type="checkbox"
                      className="h-3.5 w-3.5 accent-red-500"
                      checked={notifyAuthFailures}
                      onChange={(e) => setNotifyAuthFailures(e.target.checked)}
                      disabled={!canAdmin}
                    />
                    Notify on repeated auth failures
                  </label>
                  <label className="flex items-center gap-2 text-xs text-zinc-300">
                    <input
                      type="checkbox"
                      className="h-3.5 w-3.5 accent-red-500"
                      checked={notifyQuotaExceeded}
                      onChange={(e) => setNotifyQuotaExceeded(e.target.checked)}
                      disabled={!canAdmin}
                    />
                    Notify on plan quota exceeded
                  </label>
                  <label className="flex items-center gap-2 text-xs text-zinc-300">
                    <input
                      type="checkbox"
                      className="h-3.5 w-3.5 accent-red-500"
                      checked={requireVerifiedEmail}
                      onChange={(e) => setRequireVerifiedEmail(e.target.checked)}
                      disabled={!canAdmin}
                    />
                    Require verified email for members
                  </label>
                </div>
              </div>

              <div className="mt-4 flex items-center justify-between gap-2">
                <span className="text-[11px] text-zinc-500">
                  {canAdmin ? "Admin/Owner write access" : "Read-only for current role"}
                </span>
                <ActionButton type="submit" loading={savingPolicy} disabled={!canAdmin}>
                  Save Policy
                </ActionButton>
              </div>
            </form>

            {/* Security Alerts Feed */}
            <div className={subCard}>
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <ShieldAlert className="h-3.5 w-3.5 text-red-400" />
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
                    Security Alerts Feed
                  </h3>
                  {overview.unacknowledged_alerts > 0 && (
                    <span
                      data-testid="unacked-alerts-badge"
                      className="rounded-full border border-red-500/40 bg-red-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold text-red-300"
                    >
                      {overview.unacknowledged_alerts} open
                    </span>
                  )}
                </div>
                <ActionButton
                  type="button"
                  variant="secondary"
                  loading={sendingTest}
                  disabled={!canAdmin}
                  onClick={sendTestAlert}
                >
                  <Send className="h-3 w-3" />
                  Send Test Alert
                </ActionButton>
              </div>

              {alerts.length === 0 ? (
                <div className="rounded-lg border border-dashed border-[#27272a] bg-black/60 p-6 text-center text-xs text-zinc-500">
                  No security alerts recorded yet. Click <strong className="text-zinc-300">Send Test Alert</strong> to verify routing.
                </div>
              ) : (
                <div className="max-h-72 space-y-2 overflow-y-auto pr-1" data-testid="security-alerts-list">
                  {alerts.map((al) => (
                    <div
                      key={al.id}
                      data-testid="security-alert-row"
                      className="rounded-lg border border-[#27272a] bg-black/80 p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          <SeverityPill severity={al.severity} />
                          <span className="rounded border border-[#27272a] bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                            {al.category}
                          </span>
                          <span className="text-xs font-semibold text-white">{al.title}</span>
                        </div>
                        {al.acknowledged_at ? (
                          <span
                            data-testid="alert-acked-badge"
                            className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px] text-emerald-300"
                          >
                            <CheckCircle2 className="h-3 w-3" />
                            Acknowledged
                          </span>
                        ) : (
                          <button
                            type="button"
                            disabled={!canAdmin || ackingId === al.id}
                            onClick={() => void ackAlert(al.id)}
                            className="rounded-md border border-red-500/40 bg-red-500/10 px-2.5 py-1 text-[11px] font-medium text-red-300 transition hover:bg-red-500/20 disabled:opacity-50"
                          >
                            {ackingId === al.id ? "Saving…" : "Acknowledge"}
                          </button>
                        )}
                      </div>
                      <p className="mt-1.5 text-[11px] text-zinc-400">{al.message}</p>
                      <p className="mt-1 font-mono text-[10px] text-zinc-600">
                        {new Date(al.created_at).toLocaleString()}
                        {al.acknowledged_by ? " · ack by " + al.acknowledged_by : ""}
                      </p>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
