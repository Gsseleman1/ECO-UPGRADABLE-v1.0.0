"use client";

import React, { useState } from "react";
import { Clock, History, Pause, Play, Plus, Trash2, Zap } from "lucide-react";
import type { CronJob, CronJobRun } from "@eco/shared-types";
import { automationApi } from "@/lib/automation-api";

const PRESETS = [
  { label: "Every 5 min", expr: "*/5 * * * *" },
  { label: "Hourly", expr: "0 * * * *" },
  { label: "Daily 00:00 UTC", expr: "0 0 * * *" },
  { label: "Weekdays 09:00 UTC", expr: "0 9 * * 1-5" },
];

interface Props {
  projectId: string;
  crons: CronJob[];
  onRefresh: () => Promise<void>;
}

export function CronJobsTab({ projectId, crons, onRefresh }: Props) {
  const [name, setName] = useState("");
  const [schedule, setSchedule] = useState("*/5 * * * *");
  const [targetUrl, setTargetUrl] = useState("https://example.com/api/cron/task");
  const [method, setMethod] = useState<"GET" | "POST" | "PUT">("POST");
  const [payload, setPayload] = useState('{"source":"popdeploy-cron"}');
  const [submitting, setSubmitting] = useState(false);
  const [runningId, setRunningId] = useState<string | null>(null);
  const [selectedCron, setSelectedCron] = useState<CronJob | null>(null);
  const [runs, setRuns] = useState<CronJobRun[]>([]);
  const [runsLoading, setRunsLoading] = useState(false);
  const [notice, setNotice] = useState<{ kind: "ok" | "err"; text: string } | null>(null);

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    if (!projectId || !name.trim() || !schedule.trim() || !targetUrl.trim()) return;
    setSubmitting(true);
    setNotice(null);
    try {
      const created = await automationApi.createCron(projectId, {
        name: name.trim(),
        schedule_cron: schedule.trim(),
        target_url: targetUrl.trim(),
        http_method: method,
        payload_json: payload.trim() || "{}",
      });
      setName("");
      setNotice({ kind: "ok", text: `Scheduled "${created.name}" (${created.schedule_cron}) with HMAC-SHA256 signing.` });
      await onRefresh();
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Failed to create cron job" });
    } finally {
      setSubmitting(false);
    }
  }

  async function handleToggle(job: CronJob) {
    setNotice(null);
    try {
      await automationApi.updateCron(projectId, job.id, { enabled: !job.enabled });
      await onRefresh();
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Toggle failed" });
    }
  }

  async function handleRunNow(job: CronJob) {
    setRunningId(job.id);
    setNotice(null);
    try {
      const res = await automationApi.runCronNow(projectId, job.id);
      setNotice({
        kind: res.run.status === "succeeded" ? "ok" : "err",
        text: `Manual run for "${job.name}" finished: ${res.run.status.toUpperCase()} (HTTP ${res.run.http_status}, ${res.run.duration_ms}ms)`,
      });
      await onRefresh();
      await openHistory(res.cron || job);
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Manual trigger failed" });
    } finally {
      setRunningId(null);
    }
  }

  async function openHistory(job: CronJob) {
    setSelectedCron(job);
    setRunsLoading(true);
    try {
      const items = await automationApi.listCronRuns(projectId, job.id);
      setRuns(items);
    } catch {
      setRuns([]);
    } finally {
      setRunsLoading(false);
    }
  }

  async function handleDelete(job: CronJob) {
    setNotice(null);
    try {
      await automationApi.deleteCron(projectId, job.id);
      if (selectedCron?.id === job.id) {
        setSelectedCron(null);
        setRuns([]);
      }
      await onRefresh();
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Delete failed" });
    }
  }

  return (
    <div className="space-y-5" data-testid="cron-jobs-panel">
      {notice && (
        <div
          data-testid="cron-notice"
          className={`rounded-xl border px-4 py-2.5 text-xs ${
            notice.kind === "ok"
              ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-200"
              : "border-red-500/35 bg-red-500/10 text-red-200"
          }`}
        >
          {notice.text}
        </div>
      )}

      <form
        onSubmit={handleCreate}
        className="rounded-2xl border border-white/10 bg-[#0a0a0c] p-5 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-white">Create Scheduled Cron Worker</h2>
            <p className="text-xs text-zinc-400">
              Native 5-field UTC cron scheduler with automatic <code className="text-zinc-200">X-PopDeploy-Signature</code> HMAC-SHA256 headers.
            </p>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {PRESETS.map((p) => (
              <button
                key={p.expr}
                type="button"
                onClick={() => setSchedule(p.expr)}
                className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                  schedule === p.expr
                    ? "border-red-500/60 bg-red-600/20 text-white"
                    : "border-white/10 bg-black/60 text-zinc-300 hover:border-white/25"
                }`}
              >
                {p.label}
              </button>
            ))}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-3">
          <input
            data-testid="cron-name-input"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Job name (e.g. Daily Billing Sync)"
            required
            className="rounded-xl border border-white/10 bg-black/70 px-3 py-2 text-xs text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
          <input
            data-testid="cron-schedule-input"
            value={schedule}
            onChange={(e) => setSchedule(e.target.value)}
            placeholder="*/5 * * * *"
            required
            className="rounded-xl border border-white/10 bg-black/70 px-3 py-2 font-mono text-xs text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
          <input
            data-testid="cron-url-input"
            value={targetUrl}
            onChange={(e) => setTargetUrl(e.target.value)}
            placeholder="https://my-worker.popdeploy.app/cron"
            required
            className="rounded-xl border border-white/10 bg-black/70 px-3 py-2 font-mono text-xs text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
          <div className="flex gap-2">
            <select
              data-testid="cron-method-select"
              value={method}
              onChange={(e) => setMethod(e.target.value as "GET" | "POST" | "PUT")}
              className="w-24 rounded-xl border border-white/10 bg-black/70 px-2.5 py-2 text-xs text-white focus:border-red-500/60 focus:outline-none"
            >
              <option value="POST">POST</option>
              <option value="GET">GET</option>
              <option value="PUT">PUT</option>
            </select>
            <button
              type="submit"
              data-testid="cron-create-btn"
              disabled={submitting}
              className="flex-1 inline-flex items-center justify-center gap-1.5 rounded-xl bg-red-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              <Plus className="h-3.5 w-3.5" />
              {submitting ? "Saving..." : "Schedule Cron"}
            </button>
          </div>
        </div>

        <input
          value={payload}
          onChange={(e) => setPayload(e.target.value)}
          placeholder='JSON body e.g. {"task":"cleanup"}'
          className="w-full rounded-xl border border-white/10 bg-black/70 px-3 py-2 font-mono text-[11px] text-zinc-300 placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
        />
      </form>

      <div className="rounded-2xl border border-white/10 bg-[#0a0a0c] overflow-hidden">
        <div className="flex items-center justify-between border-b border-white/10 px-5 py-3">
          <span className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
            Active Schedules ({crons.length})
          </span>
          <span className="text-[11px] text-zinc-500">30s precision loop · SSRF-protected</span>
        </div>

        {crons.length === 0 ? (
          <div className="p-8 text-center text-xs text-zinc-500">
            No scheduled cron workers yet. Pick a preset above to create your first edge schedule.
          </div>
        ) : (
          <div className="divide-y divide-white/5">
            {crons.map((job) => (
              <div
                key={job.id}
                data-testid={`cron-row-${job.id}`}
                className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 hover:bg-white/[0.02]"
              >
                <div className="space-y-1 min-w-[240px]">
                  <div className="flex items-center gap-2">
                    <Clock className="h-3.5 w-3.5 text-red-400" />
                    <span className="text-sm font-semibold text-white">{job.name}</span>
                    <code className="rounded bg-white/5 px-1.5 py-0.5 text-[11px] text-red-300">
                      {job.schedule_cron}
                    </code>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                        job.enabled
                          ? "bg-emerald-500/15 text-emerald-300"
                          : "bg-zinc-800 text-zinc-400"
                      }`}
                    >
                      {job.enabled ? "Enabled" : "Paused"}
                    </span>
                    <span className="rounded-full bg-white/5 px-2 py-0.5 text-[10px] text-zinc-300">
                      {job.last_status}
                    </span>
                  </div>
                  <div className="font-mono text-[11px] text-zinc-400 truncate max-w-xl">
                    {job.http_method} {job.target_url}
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    data-testid={`cron-run-${job.id}`}
                    disabled={runningId === job.id}
                    onClick={() => handleRunNow(job)}
                    className="inline-flex items-center gap-1 rounded-lg border border-red-500/40 bg-red-600/15 px-2.5 py-1.5 text-xs font-medium text-red-200 hover:bg-red-600/25 disabled:opacity-50"
                  >
                    <Zap className="h-3 w-3" />
                    {runningId === job.id ? "Running..." : "Run Now"}
                  </button>
                  <button
                    type="button"
                    data-testid={`cron-history-${job.id}`}
                    onClick={() => openHistory(job)}
                    className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-black/60 px-2.5 py-1.5 text-xs text-zinc-200 hover:border-white/25"
                  >
                    <History className="h-3 w-3" /> History
                  </button>
                  <button
                    type="button"
                    onClick={() => handleToggle(job)}
                    title={job.enabled ? "Pause schedule" : "Resume schedule"}
                    className="rounded-lg border border-white/10 bg-black/60 p-1.5 text-zinc-300 hover:border-white/25"
                  >
                    {job.enabled ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                  </button>
                  <button
                    type="button"
                    data-testid={`cron-delete-${job.id}`}
                    onClick={() => handleDelete(job)}
                    className="rounded-lg border border-white/10 bg-black/60 p-1.5 text-zinc-400 hover:border-red-500/50 hover:text-red-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {selectedCron && (
        <div
          data-testid="cron-runs-drawer"
          className="rounded-2xl border border-red-500/25 bg-[#0a0a0c] p-5 space-y-3"
        >
          <div className="flex items-center justify-between">
            <div>
              <h3 className="text-sm font-semibold text-white">
                Execution History — {selectedCron.name}
              </h3>
              <p className="text-[11px] text-zinc-400">
                Schedule <code className="text-zinc-200">{selectedCron.schedule_cron}</code> · Signed with HMAC-SHA256
              </p>
            </div>
            <button
              type="button"
              onClick={() => setSelectedCron(null)}
              className="rounded-lg border border-white/10 px-2.5 py-1 text-xs text-zinc-400 hover:text-white"
            >
              Close
            </button>
          </div>

          {runsLoading ? (
            <div className="text-xs text-zinc-500">Loading execution history...</div>
          ) : runs.length === 0 ? (
            <div className="text-xs text-zinc-500">No runs recorded yet. Click Run Now to test immediately.</div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-white/10 text-[11px] text-zinc-400">
                  <tr>
                    <th className="py-2 pr-3">Status</th>
                    <th className="py-2 pr-3">Trigger</th>
                    <th className="py-2 pr-3">HTTP</th>
                    <th className="py-2 pr-3">Duration</th>
                    <th className="py-2">Response / Error</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-white/5">
                  {runs.map((r) => (
                    <tr key={r.id} data-testid={`cron-run-row-${r.id}`}>
                      <td className="py-2 pr-3">
                        <span
                          className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                            r.status === "succeeded"
                              ? "bg-emerald-500/15 text-emerald-300"
                              : "bg-red-500/15 text-red-300"
                          }`}
                        >
                          {r.status}
                        </span>
                      </td>
                      <td className="py-2 pr-3 text-zinc-300">{r.trigger_source}</td>
                      <td className="py-2 pr-3 font-mono text-zinc-200">{r.http_status || "—"}</td>
                      <td className="py-2 pr-3 font-mono text-zinc-300">{r.duration_ms}ms</td>
                      <td className="py-2 font-mono text-[11px] text-zinc-400 truncate max-w-md">
                        {r.error_message || r.response_snippet || "ok"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
