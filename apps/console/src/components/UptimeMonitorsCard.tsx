"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  Activity,
  AlertTriangle,
  Bell,
  CheckCircle2,
  Mail,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Trash2,
  Webhook,
} from "lucide-react";
import type { UptimeIncident, UptimeMonitor } from "@eco/shared-types";
import { apiClient } from "@/lib/api";

interface UptimeMonitorsCardProps {
  projectId: string;
  canWrite: boolean;
  onNotify: (msg: string, tone?: "success" | "info" | "error") => void;
  onError: (err: unknown, fallback?: string) => void;
}

function statusBadge(status: string): string {
  if (status === "up") return "border-emerald-500/40 bg-emerald-500/15 text-emerald-300";
  if (status === "down") return "border-red-500/50 bg-red-500/15 text-red-400";
  return "border-zinc-700 bg-zinc-900 text-zinc-400";
}

export function UptimeMonitorsCard({ projectId, canWrite, onNotify, onError }: UptimeMonitorsCardProps) {
  const [monitors, setMonitors] = useState<UptimeMonitor[]>([]);
  const [incidents, setIncidents] = useState<UptimeIncident[]>([]);
  const [openCount, setOpenCount] = useState(0);
  const [loading, setLoading] = useState(true);
  const [checkingId, setCheckingId] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);

  const [name, setName] = useState("");
  const [targetUrl, setTargetUrl] = useState("");
  const [intervalSec, setIntervalSec] = useState("60");
  const [threshold, setThreshold] = useState("2");
  const [alertEmail, setAlertEmail] = useState("");
  const [alertWebhookUrl, setAlertWebhookUrl] = useState("");

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [mRes, iRes] = await Promise.all([
        apiClient.listUptimeMonitors(projectId),
        apiClient.listUptimeIncidents(projectId),
      ]);
      setMonitors(mRes.monitors || []);
      setIncidents(iRes.incidents || []);
      setOpenCount(iRes.open_count || 0);
    } catch (err) {
      onError(err, "Failed to load uptime monitors");
    } finally {
      setLoading(false);
    }
  }, [projectId, onError]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canWrite || !name.trim() || !targetUrl.trim()) return;
    setCreating(true);
    try {
      await apiClient.createUptimeMonitor(projectId, {
        name: name.trim(),
        target_url: targetUrl.trim(),
        check_interval_sec: Number(intervalSec) || 60,
        consecutive_failures_threshold: Number(threshold) || 2,
        alert_email: alertEmail.trim(),
        alert_webhook_url: alertWebhookUrl.trim(),
      });
      setName("");
      setTargetUrl("");
      setAlertEmail("");
      setAlertWebhookUrl("");
      onNotify("Uptime monitor created", "success");
      await loadAll();
    } catch (err) {
      onError(err, "Could not create uptime monitor");
    } finally {
      setCreating(false);
    }
  };

  const handleCheckNow = async (monitorId: string) => {
    if (!canWrite) return;
    setCheckingId(monitorId);
    try {
      const res = await apiClient.runUptimeMonitorCheck(projectId, monitorId);
      if (res.check.healthy) {
        onNotify("Monitor UP: HTTP " + res.check.http_status + " (" + res.check.latency_ms + "ms)", "success");
      } else {
        onNotify("Monitor FAILED (" + (res.check.reason || "error") + "): " + (res.check.error || "unhealthy"), "error");
      }
      await loadAll();
    } catch (err) {
      onError(err, "Monitor check failed");
    } finally {
      setCheckingId(null);
    }
  };

  const handleToggle = async (m: UptimeMonitor) => {
    if (!canWrite) return;
    try {
      await apiClient.updateUptimeMonitor(projectId, m.id, { enabled: !m.enabled });
      onNotify(m.enabled ? "Monitor paused" : "Monitor enabled", "info");
      await loadAll();
    } catch (err) {
      onError(err, "Could not update monitor");
    }
  };

  const handleDelete = async (monitorId: string) => {
    if (!canWrite) return;
    try {
      await apiClient.deleteUptimeMonitor(projectId, monitorId);
      onNotify("Monitor deleted", "info");
      await loadAll();
    } catch (err) {
      onError(err, "Could not delete monitor");
    }
  };

  return (
    <div
      className="rounded-xl border border-[#27272a] bg-[#0a0a0c] p-5 space-y-5"
      data-testid="uptime-monitors-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <Bell className="h-4 w-4 text-red-500" />
          <div>
            <h2 className="text-sm font-semibold text-white">Uptime &amp; 5xx Alerts</h2>
            <p className="text-[11px] text-zinc-500">
              Automatic downtime &amp; 5xx monitoring with email and webhook incident alerts
            </p>
          </div>
        </div>
        <div className="flex items-center gap-2">
          {openCount > 0 ? (
            <span className="inline-flex items-center gap-1 rounded-full border border-red-500/50 bg-red-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-red-400">
              <AlertTriangle className="h-3 w-3" />
              {openCount} Open Incident{openCount === 1 ? "" : "s"}
            </span>
          ) : (
            <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/40 bg-emerald-500/10 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
              <CheckCircle2 className="h-3 w-3" />
              All Clear
            </span>
          )}
          <button
            type="button"
            onClick={() => void loadAll()}
            className="inline-flex items-center gap-1 rounded-lg border border-[#27272a] bg-[#050506] px-2.5 py-1 text-xs text-zinc-400 hover:text-white"
          >
            <RefreshCw className="h-3 w-3" />
            Refresh
          </button>
        </div>
      </div>

      {canWrite && (
        <form
          onSubmit={handleCreate}
          data-testid="create-monitor-form"
          className="grid grid-cols-1 gap-3 rounded-lg border border-[#1f1f23] bg-[#050506] p-4 md:grid-cols-6"
        >
          <div className="md:col-span-2">
            <label className="mb-1 block text-[11px] font-medium text-zinc-400">Monitor Name</label>
            <input
              type="text"
              required
              data-testid="monitor-name-input"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Production API /healthz"
              className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="md:col-span-2">
            <label className="mb-1 block text-[11px] font-medium text-zinc-400">Target URL</label>
            <input
              type="url"
              required
              data-testid="monitor-url-input"
              value={targetUrl}
              onChange={(e) => setTargetUrl(e.target.value)}
              placeholder="https://api.example.com/healthz"
              className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-[11px] font-medium text-zinc-400">Interval (s)</label>
            <input
              type="number"
              min={15}
              max={3600}
              value={intervalSec}
              onChange={(e) => setIntervalSec(e.target.value)}
              className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 text-xs text-white focus:border-red-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-[11px] font-medium text-zinc-400">Fail Threshold</label>
            <input
              type="number"
              min={1}
              max={10}
              data-testid="monitor-threshold-input"
              value={threshold}
              onChange={(e) => setThreshold(e.target.value)}
              className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 text-xs text-white focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="md:col-span-2">
            <label className="mb-1 block text-[11px] font-medium text-zinc-400">Alert Email (optional)</label>
            <input
              type="email"
              data-testid="monitor-email-input"
              value={alertEmail}
              onChange={(e) => setAlertEmail(e.target.value)}
              placeholder="ops@company.com"
              className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="md:col-span-3">
            <label className="mb-1 block text-[11px] font-medium text-zinc-400">Alert Webhook URL (optional)</label>
            <input
              type="url"
              value={alertWebhookUrl}
              onChange={(e) => setAlertWebhookUrl(e.target.value)}
              placeholder="https://hooks.slack.com/services/..."
              className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="flex items-end">
            <button
              type="submit"
              data-testid="create-monitor-submit"
              disabled={creating}
              className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              <Plus className="h-3.5 w-3.5" />
              {creating ? "Adding..." : "Add Monitor"}
            </button>
          </div>
        </form>
      )}

      <div className="space-y-2" data-testid="uptime-monitors-list">
        {loading ? (
          <div className="rounded-lg border border-[#1f1f23] bg-[#050506] p-4 text-xs text-zinc-500">
            Loading uptime monitors...
          </div>
        ) : monitors.length === 0 ? (
          <div className="rounded-lg border border-dashed border-[#27272a] bg-[#050506] p-5 text-center text-xs text-zinc-500">
            No uptime monitors configured yet. Add your production URL above to detect downtime and 5xx errors automatically.
          </div>
        ) : (
          monitors.map((m) => (
            <div
              key={m.id}
              data-testid="uptime-monitor-row"
              className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[#1f1f23] bg-[#050506] p-3.5"
            >
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={
                      "rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase " +
                      statusBadge(m.last_status)
                    }
                  >
                    {m.last_status || "pending"}
                  </span>
                  <span className="text-xs font-semibold text-white">{m.name}</span>
                  {!m.enabled && (
                    <span className="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 text-[10px] text-zinc-400">
                      PAUSED
                    </span>
                  )}
                </div>
                <div className="truncate font-mono text-[11px] text-zinc-400">{m.target_url}</div>
                <div className="flex flex-wrap items-center gap-3 text-[11px] text-zinc-500">
                  <span>Every {m.check_interval_sec}s</span>
                  <span>Threshold: {m.consecutive_failures}/{m.consecutive_failures_threshold}</span>
                  {m.last_http_status > 0 && (
                    <span className={m.last_http_status >= 500 ? "text-red-400 font-mono" : "text-zinc-300 font-mono"}>
                      HTTP {m.last_http_status}
                    </span>
                  )}
                  {m.last_latency_ms > 0 && <span className="font-mono">{m.last_latency_ms}ms</span>}
                  {m.alert_email && (
                    <span className="inline-flex items-center gap-1 text-zinc-400">
                      <Mail className="h-3 w-3" /> {m.alert_email}
                    </span>
                  )}
                  {m.alert_webhook_url && (
                    <span className="inline-flex items-center gap-1 text-zinc-400">
                      <Webhook className="h-3 w-3" /> Webhook
                    </span>
                  )}
                </div>
                {m.last_error && (
                  <div className="text-[11px] text-red-400">{m.last_error}</div>
                )}
              </div>

              {canWrite && (
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    data-testid="run-monitor-check-btn"
                    disabled={checkingId === m.id}
                    onClick={() => void handleCheckNow(m.id)}
                    className="inline-flex items-center gap-1 rounded-lg border border-red-500/40 bg-red-500/10 px-2.5 py-1.5 text-xs font-medium text-red-300 hover:bg-red-500/20 disabled:opacity-50"
                  >
                    <Activity className="h-3.5 w-3.5" />
                    {checkingId === m.id ? "Checking..." : "Run Check Now"}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleToggle(m)}
                    title={m.enabled ? "Pause monitor" : "Enable monitor"}
                    className="rounded-lg border border-[#27272a] bg-[#0a0a0c] p-1.5 text-zinc-400 hover:text-white"
                  >
                    {m.enabled ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleDelete(m.id)}
                    title="Delete monitor"
                    className="rounded-lg border border-[#27272a] bg-[#0a0a0c] p-1.5 text-zinc-400 hover:border-red-500/40 hover:text-red-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              )}
            </div>
          ))
        )}
      </div>

      <div className="space-y-2 border-t border-[#1f1f23] pt-4" data-testid="uptime-incidents-timeline">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
          Incidents Timeline ({incidents.length})
        </h3>
        {incidents.length === 0 ? (
          <div className="rounded-lg border border-[#1f1f23] bg-[#050506] p-3 text-xs text-zinc-500">
            No downtime or 5xx incidents recorded for this project.
          </div>
        ) : (
          <div className="space-y-2">
            {incidents.map((inc) => (
              <div
                key={inc.id}
                data-testid="uptime-incident-row"
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[#1f1f23] bg-[#050506] p-3 text-xs"
              >
                <div className="space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={
                        "rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase " +
                        (inc.status === "open"
                          ? "border-red-500/50 bg-red-500/15 text-red-400"
                          : "border-emerald-500/40 bg-emerald-500/10 text-emerald-300")
                      }
                    >
                      {inc.status}
                    </span>
                    <span className="font-semibold text-white">{inc.monitor_name || inc.monitor_id}</span>
                    <span className="rounded border border-zinc-800 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-red-300">
                      {inc.reason}
                    </span>
                    {inc.http_status > 0 && (
                      <span className="font-mono text-[11px] text-zinc-400">HTTP {inc.http_status}</span>
                    )}
                  </div>
                  <div className="text-[11px] text-zinc-400">{inc.error_message}</div>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-[10px]">
                  {inc.alert_delivered_email && (
                    <span className="inline-flex items-center gap-1 rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-emerald-300">
                      <Mail className="h-3 w-3" /> Email Sent
                    </span>
                  )}
                  {inc.alert_delivered_webhook && (
                    <span className="inline-flex items-center gap-1 rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-emerald-300">
                      <Webhook className="h-3 w-3" /> Webhook Sent
                    </span>
                  )}
                  <span className="font-mono text-zinc-500">
                    Opened {new Date(inc.opened_at).toLocaleTimeString()}
                    {inc.resolved_at ? " · Resolved " + new Date(inc.resolved_at).toLocaleTimeString() : ""}
                  </span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
