"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  Building2,
  Check,
  Copy,
  Eye,
  FolderCog,
  Gauge,
  Plus,
  ScrollText,
  Send,
  Trash2,
  Webhook as WebhookIcon,
} from "lucide-react";
import type { LogEntry, LogLevel, MetricsSnapshot, ObservabilityMetricRollup, Webhook, WebhookDelivery, WebhookListResponse } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { usePolling } from "@/lib/use-polling";
import { useConsole } from "@/components/ConsoleProvider";
import { PollingControls } from "@/components/PollingControls";
import { PersonalTokensCard } from "@/components/PersonalTokensCard";
import { SecurityMfaSsoCard } from "@/components/SecurityMfaSsoCard";
import { ProductionHardeningCard } from "@/components/ProductionHardeningCard";
import { GitIntegrationCard } from "@/components/GitIntegrationCard";
import { RegionPolicyCard } from "@/components/RegionPolicyCard";
import { CloudflareAdapterCard } from "@/components/CloudflareAdapterCard";
import { ObservabilityRetentionCard } from "@/components/ObservabilityRetentionCard";
import { ActionButton, EmptyState, ErrorBanner, Modal, PageHeader, SkeletonCard } from "@/components/ui";

const card = "rounded-xl border border-[#27272a] bg-[#111113] p-5";
const input = "w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-xs text-zinc-100 focus:border-red-500 focus:outline-none disabled:cursor-not-allowed disabled:opacity-60";
const label = "mb-1.5 block text-xs font-medium text-zinc-300";

function CopyId({ value, onCopied }: { value: string; onCopied: () => void }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
        } catch {
          /* ignore */
        }
        setCopied(true);
        onCopied();
        setTimeout(() => setCopied(false), 1400);
      }}
      className="inline-flex items-center gap-1.5 rounded-md border border-[#27272a] bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-300 hover:border-zinc-600"
      title="Copy"
    >
      {value}
      {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
    </button>
  );
}

function metadataToText(meta?: Record<string, unknown>): string {
  const entries = Object.entries(meta || {});
  return entries.map(([k, v]) => k + "=" + (typeof v === "string" ? v : JSON.stringify(v))).join("\n");
}

function parseMetadata(text: string): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    const i = t.indexOf("=");
    if (i <= 0) throw new Error('Metadata lines must look like key=value (got "' + t + '")');
    const k = t.slice(0, i).trim();
    const v = t.slice(i + 1).trim();
    try {
      out[k] = /^[\[{"]|^-?\d+(\.\d+)?$|^(true|false|null)$/.test(v) ? JSON.parse(v) : v;
    } catch {
      out[k] = v;
    }
  }
  return out;
}

function DeliveryBadge({ status }: { status: string }) {
  const cls =
    status === "delivered"
      ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
      : status === "stubbed"
      ? "border-sky-500/30 bg-sky-500/10 text-sky-300"
      : status === "failed"
      ? "border-rose-500/30 bg-rose-500/10 text-rose-300"
      : "border-amber-500/30 bg-amber-500/10 text-amber-300";
  return <span className={"rounded-full border px-2 py-0.5 font-mono text-[10px] " + cls}>{status}</span>;
}

function LevelBadge({ level }: { level: LogLevel }) {
  const cls = level === "error" ? "text-rose-300 bg-rose-500/10 border-rose-500/30" : level === "warn" ? "text-amber-300 bg-amber-500/10 border-amber-500/30" : "text-sky-300 bg-sky-500/10 border-sky-500/30";
  return <span className={"inline-block w-12 rounded border px-1 text-center font-mono text-[10px] uppercase " + cls}>{level}</span>;
}

function MetricTile({ label: l, value, hint }: { label: string; value: React.ReactNode; hint?: string }) {
  return (
    <div className="rounded-lg border border-[#27272a] bg-zinc-950/70 px-3 py-2.5">
      <p className="text-[10px] uppercase tracking-wide text-zinc-500">{l}</p>
      <p className="mt-1 font-mono text-lg text-zinc-100">{value}</p>
      {hint && <p className="font-mono text-[10px] text-zinc-500">{hint}</p>}
    </div>
  );
}

function fmtUptime(s: number): string {
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = Math.floor(s % 60);
  return (h ? h + "h " : "") + (h || m ? m + "m " : "") + sec + "s";
}

export default function SettingsPage() {
  const { activeOrg, activeProject, activeRole, notify, handleError, refreshWorkspace, ready } = useConsole();
  const canAdmin = activeRole === "admin" || activeRole === "owner";

  // organization settings
  const [orgName, setOrgName] = useState("");
  const [orgSlug, setOrgSlug] = useState("");
  const [savingOrg, setSavingOrg] = useState(false);
  // project settings
  const [projName, setProjName] = useState("");
  const [projSlug, setProjSlug] = useState("");
  const [projMeta, setProjMeta] = useState("");
  const [projVersion, setProjVersion] = useState("");
  const [savingProj, setSavingProj] = useState(false);

  // webhooks
  const [hooks, setHooks] = useState<WebhookListResponse | null>(null);
  const [hooksError, setHooksError] = useState<string | null>(null);
  const [selectedHook, setSelectedHook] = useState<string | null>(null);
  const [deliveries, setDeliveries] = useState<WebhookDelivery[]>([]);
  const [expandedDelivery, setExpandedDelivery] = useState<string | null>(null);
  const [hookBusy, setHookBusy] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [whUrl, setWhUrl] = useState("https://");
  const [whSecret, setWhSecret] = useState("");
  const [whDesc, setWhDesc] = useState("");
  const [whEvents, setWhEvents] = useState<string[]>(["deployment.*", "upgrade.*"]);
  const [creating, setCreating] = useState(false);
  const [revealedSecret, setRevealedSecret] = useState<{ id: string; secret: string } | null>(null);

  // observability
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [logSource, setLogSource] = useState<"live" | "durable">("live");
  const [logLevel, setLogLevel] = useState("");
  const [logComponent, setLogComponent] = useState("");
  const [logQuery, setLogQuery] = useState("");
  const [components, setComponents] = useState<string[]>([]);
  const [metrics, setMetrics] = useState<MetricsSnapshot | null>(null);
  const [rollups, setRollups] = useState<ObservabilityMetricRollup[]>([]);
  const [snapshotting, setSnapshotting] = useState(false);
  const [obsError, setObsError] = useState<string | null>(null);
  const [obsLoading, setObsLoading] = useState(true);

  useEffect(() => {
    if (activeOrg) {
      setOrgName(activeOrg.name);
      setOrgSlug(activeOrg.slug);
    }
  }, [activeOrg]);

  useEffect(() => {
    if (!activeProject) return;
    setProjName(activeProject.name);
    setProjSlug(activeProject.slug);
    setProjVersion(activeProject.platform_version);
    apiClient
      .getProject(activeProject.id)
      .then((p) => {
        setProjName(p.name);
        setProjSlug(p.slug);
        setProjVersion(p.platform_version);
        setProjMeta(metadataToText(p.metadata));
      })
      .catch(() => setProjMeta(metadataToText(activeProject.metadata)));
  }, [activeProject]);

  const loadHooks = useCallback(async () => {
    if (!activeProject) return;
    try {
      const res = await apiClient.listWebhooks(activeProject.id);
      setHooks(res);
      setHooksError(null);
      setSelectedHook((prev) => (prev && res.webhooks.some((w) => w.id === prev) ? prev : res.webhooks[0]?.id || null));
    } catch (err) {
      setHooksError(err instanceof Error ? err.message : "Failed to load webhooks");
    }
  }, [activeProject]);

  const loadDeliveries = useCallback(async () => {
    if (!activeProject || !selectedHook) {
      setDeliveries([]);
      return;
    }
    try {
      setDeliveries(await apiClient.listWebhookDeliveries(activeProject.id, selectedHook));
    } catch {
      /* webhook may have been deleted */
    }
  }, [activeProject, selectedHook]);

  const loadObs = useCallback(async () => {
    if (!activeProject) return;
    try {
      const [l, m, h] = await Promise.all([
        logSource === "durable"
          ? apiClient.getLogsHistory({ project_id: activeProject.id, level: logLevel || undefined, component: logComponent || undefined, q: logQuery || undefined, limit: 100 })
          : apiClient.getProjectLogs(activeProject.id, { level: logLevel || undefined, component: logComponent || undefined, q: logQuery || undefined, limit: 100 }),
        apiClient.getMetrics(),
        apiClient.getMetricsHistory(12),
      ]);
      setLogs(l.logs);
      setComponents(l.components);
      setMetrics(m);
      setRollups(h.rollups || []);
      setObsError(null);
    } catch (err) {
      setObsError(err instanceof Error ? err.message : "Failed to load observability data");
    } finally {
      setObsLoading(false);
    }
  }, [activeProject, logSource, logLevel, logComponent, logQuery]);

  const takeMetricsSnapshot = async () => {
    setSnapshotting(true);
    try {
      const res = await apiClient.snapshotMetrics();
      notify("Metrics rollup snapshot saved", "success", res.rollup.total_requests + " requests · p95 " + res.rollup.p95_latency_ms + " ms");
      await loadObs();
    } catch (err) {
      handleError(err, "Could not snapshot metrics");
    } finally {
      setSnapshotting(false);
    }
  };

  const refreshAll = useCallback(async () => {
    await Promise.all([loadHooks(), loadDeliveries(), loadObs()]);
  }, [loadHooks, loadDeliveries, loadObs]);

  useEffect(() => {
    setObsLoading(true);
  }, [activeProject]);

  const polling = usePolling(refreshAll, { enabled: !!activeProject && ready, active: true, intervalMs: 3000, idleIntervalMs: 3000 });

  const saveOrg = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrg) return;
    setSavingOrg(true);
    try {
      const updated = await apiClient.updateOrg(activeOrg.id, { name: orgName.trim(), slug: orgSlug.trim() });
      notify("Organization settings saved", "success", updated.name + " · " + updated.slug);
      await refreshWorkspace();
    } catch (err) {
      handleError(err, "Could not save organization");
    } finally {
      setSavingOrg(false);
    }
  };

  const saveProject = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setSavingProj(true);
    try {
      const metadata = parseMetadata(projMeta);
      const updated = await apiClient.updateProject(activeProject.id, { name: projName.trim(), slug: projSlug.trim(), metadata });
      setProjMeta(metadataToText(updated.metadata));
      notify("Project settings saved", "success", updated.name + " · " + updated.slug);
      await refreshWorkspace();
    } catch (err) {
      handleError(err, "Could not save project");
    } finally {
      setSavingProj(false);
    }
  };

  const createWebhook = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setCreating(true);
    try {
      const wh = await apiClient.createWebhook(activeProject.id, { url: whUrl.trim(), secret: whSecret.trim() || undefined, events: whEvents, description: whDesc.trim() || undefined });
      if (wh.secret) setRevealedSecret({ id: wh.id, secret: wh.secret });
      setSelectedHook(wh.id);
      setCreateOpen(false);
      setWhUrl("https://");
      setWhSecret("");
      setWhDesc("");
      notify("Webhook created", "success", wh.url);
      await loadHooks();
    } catch (err) {
      handleError(err, "Could not create webhook");
    } finally {
      setCreating(false);
    }
  };

  const toggleHook = async (wh: Webhook) => {
    if (!activeProject) return;
    setHookBusy(wh.id);
    try {
      await apiClient.updateWebhook(activeProject.id, wh.id, { enabled: !wh.enabled });
      notify(wh.enabled ? "Webhook disabled" : "Webhook enabled", "info", wh.url);
      await loadHooks();
    } catch (err) {
      handleError(err, "Could not update webhook");
    } finally {
      setHookBusy(null);
    }
  };

  const testHook = async (wh: Webhook) => {
    if (!activeProject) return;
    setHookBusy(wh.id);
    try {
      const d = await apiClient.testWebhook(activeProject.id, wh.id);
      setSelectedHook(wh.id);
      notify("Test delivery " + d.status, d.status === "failed" ? "error" : "success", "HTTP " + d.response_code + " · " + d.id);
      setDeliveries(await apiClient.listWebhookDeliveries(activeProject.id, wh.id));
    } catch (err) {
      handleError(err, "Test delivery failed");
    } finally {
      setHookBusy(null);
    }
  };

  const deleteHook = async (wh: Webhook) => {
    if (!activeProject) return;
    setHookBusy(wh.id);
    try {
      await apiClient.deleteWebhook(activeProject.id, wh.id);
      if (revealedSecret?.id === wh.id) setRevealedSecret(null);
      notify("Webhook deleted", "info", wh.url);
      await loadHooks();
    } catch (err) {
      handleError(err, "Could not delete webhook");
    } finally {
      setHookBusy(null);
    }
  };

  const selectedWebhook = useMemo(() => hooks?.webhooks.find((w) => w.id === selectedHook) || null, [hooks, selectedHook]);
  const jobTotals = metrics?.jobs_by_status || {};

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={(activeOrg?.name || "Organization") + " / Settings"}
        title="Settings"
        description="Organization and project configuration, webhook notifications, and platform observability."
        actions={<PollingControls polling={polling} intervalLabel="live 3s" />}
      />

      <div className="grid gap-5 lg:grid-cols-2">
        {/* Organization settings */}
        <form onSubmit={saveOrg} className={card}>
          <div className="mb-4 flex items-center gap-2">
            <Building2 className="h-4 w-4 text-red-400" />
            <h2 className="text-sm font-semibold text-zinc-100">Organization Settings</h2>
            {activeOrg && <span className="ml-auto rounded border border-[#27272a] px-2 py-0.5 font-mono text-[10px] text-zinc-400">plan: {activeOrg.plan}</span>}
          </div>
          <div className="space-y-3">
            <div>
              <label className={label}>Organization name</label>
              <input className={input} value={orgName} onChange={(e) => setOrgName(e.target.value)} disabled={!canAdmin} required />
            </div>
            <div>
              <label className={label}>Slug</label>
              <input className={input + " font-mono"} value={orgSlug} onChange={(e) => setOrgSlug(e.target.value)} disabled={!canAdmin} required />
            </div>
            <div>
              <label className={label}>Organization ID</label>
              {activeOrg && <CopyId value={activeOrg.id} onCopied={() => notify("Organization ID copied", "info")} />}
            </div>
          </div>
          <div className="mt-4 flex items-center justify-between gap-3">
            <p className="text-[11px] text-zinc-500">
              {canAdmin ? "Requires admin or owner role." : "Read-only: editing organization settings requires the admin or owner role (current: " + activeRole + ")."}
            </p>
            <ActionButton type="submit" loading={savingOrg} disabled={!canAdmin}>
              Save Organization
            </ActionButton>
          </div>
        </form>

        {/* Project settings */}
        <form onSubmit={saveProject} className={card}>
          <div className="mb-4 flex items-center gap-2">
            <FolderCog className="h-4 w-4 text-sky-400" />
            <h2 className="text-sm font-semibold text-zinc-100">Project Settings</h2>
            <span className="ml-auto rounded border border-red-500/30 bg-red-500/10 px-2 py-0.5 font-mono text-[10px] text-red-300">platform v{projVersion || "—"}</span>
          </div>
          {!activeProject ? (
            <p className="text-xs text-zinc-500">Select a project to edit its settings.</p>
          ) : (
            <div className="space-y-3">
              <div>
                <label className={label}>Project name</label>
                <input className={input} value={projName} onChange={(e) => setProjName(e.target.value)} disabled={!canAdmin} required />
              </div>
              <div>
                <label className={label}>Slug</label>
                <input className={input + " font-mono"} value={projSlug} onChange={(e) => setProjSlug(e.target.value)} disabled={!canAdmin} required />
              </div>
              <div>
                <label className={label}>Metadata (one key=value per line)</label>
                <textarea className={input + " min-h-[64px] font-mono"} value={projMeta} onChange={(e) => setProjMeta(e.target.value)} disabled={!canAdmin} placeholder={"team=payments\ncost_center=42"} />
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <div>
                  <label className={label}>Project ID</label>
                  <CopyId value={activeProject.id} onCopied={() => notify("Project ID copied", "info")} />
                </div>
                <div>
                  <label className={label}>Region</label>
                  <span className="font-mono text-[11px] text-zinc-300">{activeProject.region}</span>
                </div>
              </div>
            </div>
          )}
          <div className="mt-4 flex items-center justify-between gap-3">
            <p className="text-[11px] text-zinc-500">
              {canAdmin ? "Requires admin or owner role." : "Read-only: editing project settings requires the admin or owner role (current: " + activeRole + ")."}
            </p>
            <ActionButton type="submit" loading={savingProj} disabled={!canAdmin || !activeProject}>
              Save Project
            </ActionButton>
          </div>
        </form>
      </div>

      {/* Webhooks */}
      <section className={card}>
        <div className="mb-4 flex flex-wrap items-center gap-2">
          <WebhookIcon className="h-4 w-4 text-violet-400" />
          <h2 className="text-sm font-semibold text-zinc-100">Webhooks &amp; Notifications</h2>
          {hooks && <span className="rounded border border-[#27272a] px-2 py-0.5 font-mono text-[10px] text-zinc-400">delivery mode: {hooks.delivery_mode}</span>}
          <div className="ml-auto">
            <ActionButton size="sm" onClick={() => setCreateOpen(true)} disabled={!canAdmin || !activeProject} title={canAdmin ? "Create webhook" : "Requires admin or owner"}>
              <Plus className="h-3.5 w-3.5" /> Add Webhook
            </ActionButton>
          </div>
        </div>
        <p className="mb-3 text-[11px] text-zinc-500">
          Signed with HMAC-SHA256 (<span className="font-mono">X-Eco-Signature</span>). Stub mode simulates deliveries (HTTP 200) without outbound calls unless the URL targets localhost.
        </p>
        {hooksError && <ErrorBanner message={hooksError} onRetry={loadHooks} />}
        {revealedSecret && (
          <div className="mb-3 flex flex-wrap items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-[11px] text-amber-200">
            <Eye className="h-3.5 w-3.5" /> Signing secret for {revealedSecret.id} (shown once):
            <CopyId value={revealedSecret.secret} onCopied={() => notify("Signing secret copied", "info")} />
            <button type="button" className="ml-auto text-amber-300/70 hover:text-amber-200" onClick={() => setRevealedSecret(null)}>
              dismiss
            </button>
          </div>
        )}
        {!hooks ? (
          <SkeletonCard />
        ) : hooks.webhooks.length === 0 ? (
          <EmptyState icon={<WebhookIcon className="h-5 w-5" />} title="No webhooks configured" description="Add an endpoint to receive signed deployment.* and upgrade.* status events." />
        ) : (
          <div className="grid gap-4 lg:grid-cols-5">
            <div className="space-y-2 lg:col-span-2">
              {hooks.webhooks.map((wh) => (
                <div
                  key={wh.id}
                  onClick={() => setSelectedHook(wh.id)}
                  className={"cursor-pointer rounded-lg border p-3 transition " + (selectedHook === wh.id ? "border-violet-500/40 bg-violet-500/5" : "border-[#27272a] bg-zinc-950/60 hover:border-zinc-600")}
                >
                  <div className="flex items-center gap-2">
                    <span className={"h-2 w-2 rounded-full " + (wh.enabled ? "bg-emerald-400" : "bg-zinc-600")} />
                    <span className="truncate font-mono text-xs text-zinc-100">{wh.url}</span>
                  </div>
                  <div className="mt-1.5 flex flex-wrap gap-1">
                    {wh.events.map((ev) => (
                      <span key={ev} className="rounded border border-[#27272a] px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                        {ev}
                      </span>
                    ))}
                    {wh.secret_hint && <span className="ml-auto font-mono text-[10px] text-zinc-500">{wh.secret_hint}</span>}
                  </div>
                  {wh.description && <p className="mt-1 text-[11px] text-zinc-500">{wh.description}</p>}
                  <div className="mt-2 flex flex-wrap gap-1.5" onClick={(e) => e.stopPropagation()}>
                    <ActionButton size="sm" variant="secondary" disabled={!canAdmin} loading={hookBusy === wh.id} onClick={() => toggleHook(wh)}>
                      {wh.enabled ? "Disable" : "Enable"}
                    </ActionButton>
                    <ActionButton size="sm" variant="secondary" disabled={!canAdmin} loading={hookBusy === wh.id} onClick={() => testHook(wh)}>
                      <Send className="h-3 w-3" /> Test Delivery
                    </ActionButton>
                    <ActionButton size="sm" variant="danger" disabled={!canAdmin} loading={hookBusy === wh.id} onClick={() => deleteHook(wh)}>
                      <Trash2 className="h-3 w-3" />
                    </ActionButton>
                  </div>
                </div>
              ))}
            </div>
            <div className="lg:col-span-3">
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-xs font-semibold text-zinc-200">Delivery history{selectedWebhook ? " · " + selectedWebhook.url : ""}</h3>
                <span className="font-mono text-[10px] text-zinc-500">{deliveries.length} deliveries</span>
              </div>
              {deliveries.length === 0 ? (
                <p className="rounded-lg border border-dashed border-[#27272a] px-3 py-6 text-center text-xs text-zinc-500">No deliveries yet. Trigger a deployment or send a test delivery.</p>
              ) : (
                <div className="max-h-[420px] overflow-auto rounded-lg border border-[#27272a]">
                  <table className="w-full text-left text-[11px]">
                    <thead className="sticky top-0 bg-zinc-900 font-mono text-[10px] uppercase text-zinc-500">
                      <tr>
                        <th className="px-3 py-2">Event</th>
                        <th className="px-3 py-2">Status</th>
                        <th className="px-3 py-2">HTTP</th>
                        <th className="px-3 py-2">Attempts</th>
                        <th className="px-3 py-2">Time</th>
                      </tr>
                    </thead>
                    <tbody>
                      {deliveries.map((d) => (
                        <React.Fragment key={d.id}>
                          <tr className="cursor-pointer border-t border-[#27272a] hover:bg-zinc-900/60" onClick={() => setExpandedDelivery(expandedDelivery === d.id ? null : d.id)}>
                            <td className="px-3 py-2 font-mono text-zinc-200">{d.event_type}</td>
                            <td className="px-3 py-2">
                              <DeliveryBadge status={d.status} />
                            </td>
                            <td className="px-3 py-2 font-mono text-zinc-300">{d.response_code || "—"}</td>
                            <td className="px-3 py-2 font-mono text-zinc-300">{d.attempts}</td>
                            <td className="px-3 py-2 font-mono text-zinc-500">{new Date(d.created_at).toLocaleTimeString()}</td>
                          </tr>
                          {expandedDelivery === d.id && (
                            <tr className="border-t border-[#27272a] bg-zinc-950">
                              <td colSpan={5} className="px-3 py-2">
                                <p className="mb-1 font-mono text-[10px] text-zinc-500">
                                  {d.id} · mode {d.mode || "stub"} · {d.duration_ms} ms · {d.signature}
                                </p>
                                {d.error && <p className="mb-1 text-[11px] text-rose-300">{d.error}</p>}
                                <pre className="max-h-56 overflow-auto rounded border border-[#27272a] bg-black/40 p-2 font-mono text-[10px] text-zinc-300">{JSON.stringify(d.payload, null, 2)}</pre>
                              </td>
                            </tr>
                          )}
                        </React.Fragment>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        )}
      </section>

      {/* Observability */}
      <section className={card}>
        <div className="mb-4 flex flex-wrap items-center gap-2">
          <Activity className="h-4 w-4 text-red-400" />
          <h2 className="text-sm font-semibold text-zinc-100">Observability</h2>
          <span className="rounded border border-[#27272a] px-2 py-0.5 font-mono text-[10px] text-zinc-400">structured logs · durable rollups</span>
          <div className="ml-auto flex items-center gap-2">
            <ActionButton size="sm" variant="secondary" disabled={!canAdmin} loading={snapshotting} onClick={takeMetricsSnapshot}>
              Snapshot Metrics
            </ActionButton>
          </div>
        </div>
        {obsError && <ErrorBanner message={obsError} onRetry={loadObs} />}
        {obsLoading ? (
          <SkeletonCard />
        ) : (
          <div className="space-y-4">
            {metrics && (
              <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
                <MetricTile label="HTTP requests" value={metrics.http.total} hint={"4xx " + (metrics.http.by_status_class["4xx"] || 0) + " · 5xx " + (metrics.http.by_status_class["5xx"] || 0)} />
                <MetricTile label="p95 latency" value={metrics.latency.p95_ms + " ms"} hint={"p50 " + metrics.latency.p50_ms + " ms · avg " + metrics.latency.avg_ms + " ms"} />
                <MetricTile
                  label="Jobs"
                  value={(jobTotals.completed || 0) + (jobTotals.running || 0) + (jobTotals.queued || 0) + (jobTotals.failed || 0)}
                  hint={"completed " + (jobTotals.completed || 0) + " · failed " + (jobTotals.failed || 0)}
                />
                <MetricTile label="Upgrade runs" value={Object.values(metrics.upgrade_runs_by_status).reduce((a, b) => a + b, 0)} hint={Object.entries(metrics.upgrade_runs_by_status).map(([k, v]) => k + " " + v).join(" · ") || "none"} />
                <MetricTile label="Webhook deliveries" value={Object.values(metrics.webhook_deliveries_by_status).reduce((a, b) => a + b, 0)} hint={Object.entries(metrics.webhook_deliveries_by_status).map(([k, v]) => k + " " + v).join(" · ") || "none"} />
                <MetricTile label="Uptime" value={fmtUptime(metrics.runtime.uptime_seconds)} hint={metrics.runtime.goroutines + " goroutines · " + metrics.runtime.heap_alloc_mb + " MB heap"} />
              </div>
            )}

            <div>
              <div className="mb-2 flex flex-wrap items-center gap-2">
                <ScrollText className="h-3.5 w-3.5 text-zinc-400" />
                <h3 className="text-xs font-semibold text-zinc-200">Structured logs</h3>
                <div className="inline-flex rounded-md border border-[#27272a] bg-zinc-950 p-0.5 text-[10px]">
                  <button
                    type="button"
                    onClick={() => setLogSource("live")}
                    className={`rounded px-2 py-0.5 font-medium transition ${logSource === "live" ? "bg-red-500/20 text-red-300" : "text-zinc-400 hover:text-zinc-200"}`}
                  >
                    Live Ring
                  </button>
                  <button
                    type="button"
                    onClick={() => setLogSource("durable")}
                    className={`rounded px-2 py-0.5 font-medium transition ${logSource === "durable" ? "bg-red-500/20 text-red-300" : "text-zinc-400 hover:text-zinc-200"}`}
                  >
                    Durable History
                  </button>
                </div>
                <div className="ml-auto flex flex-wrap gap-2">
                  <select value={logLevel} onChange={(e) => setLogLevel(e.target.value)} className="rounded-md border border-[#27272a] bg-zinc-950 px-2 py-1 text-[11px] text-zinc-200">
                    <option value="">all levels</option>
                    <option value="info">info+</option>
                    <option value="warn">warn+</option>
                    <option value="error">error</option>
                  </select>
                  <select value={logComponent} onChange={(e) => setLogComponent(e.target.value)} className="rounded-md border border-[#27272a] bg-zinc-950 px-2 py-1 text-[11px] text-zinc-200">
                    <option value="">all components</option>
                    {components.map((c) => (
                      <option key={c} value={c}>
                        {c}
                      </option>
                    ))}
                  </select>
                  <input value={logQuery} onChange={(e) => setLogQuery(e.target.value)} placeholder="search logs…" className="rounded-md border border-[#27272a] bg-zinc-950 px-2 py-1 text-[11px] text-zinc-200" />
                </div>
              </div>
              <div className="max-h-[380px] overflow-auto rounded-lg border border-[#27272a] bg-zinc-950/70 font-mono text-[11px]">
                {logs.length === 0 ? (
                  <p className="px-3 py-6 text-center text-zinc-500">No log entries match the current filters.</p>
                ) : (
                  logs.map((l) => (
                    <div key={l.id} className="flex items-start gap-2 border-b border-[#1c1c1f] px-3 py-1.5 last:border-b-0">
                      <span className="shrink-0 text-zinc-500">{new Date(l.timestamp).toLocaleTimeString()}</span>
                      <LevelBadge level={l.level} />
                      <span className="w-24 shrink-0 truncate text-violet-300">{l.component}</span>
                      <span className="text-zinc-200">{l.message}</span>
                      {l.request_id && <span className="ml-auto hidden shrink-0 text-zinc-600 md:inline">{l.request_id}</span>}
                    </div>
                  ))
                )}
              </div>
            </div>

            <div className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-3">
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-xs font-semibold text-zinc-200">Durable Metrics Rollups</h3>
                <span className="font-mono text-[10px] text-zinc-500">{rollups.length} hourly bucket{rollups.length === 1 ? "" : "s"}</span>
              </div>
              {rollups.length === 0 ? (
                <p className="py-3 text-center text-[11px] text-zinc-500">No durable metric rollups persisted yet. Click &ldquo;Snapshot Metrics&rdquo; to save the current hourly bucket.</p>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-left font-mono text-[10px]">
                    <thead className="text-zinc-500">
                      <tr>
                        <th className="py-1 pr-3">Bucket (UTC)</th>
                        <th className="py-1 pr-3">Requests</th>
                        <th className="py-1 pr-3">4xx / 5xx</th>
                        <th className="py-1 pr-3">p95 Latency</th>
                        <th className="py-1">Jobs (ok / fail / dlq)</th>
                      </tr>
                    </thead>
                    <tbody>
                      {rollups.map((r) => (
                        <tr key={r.id} className="border-t border-[#1c1c1f] text-zinc-300">
                          <td className="py-1 pr-3">{new Date(r.bucket_start).toLocaleString()}</td>
                          <td className="py-1 pr-3">{r.total_requests}</td>
                          <td className="py-1 pr-3">{r.status_4xx} / {r.status_5xx}</td>
                          <td className="py-1 pr-3">{r.p95_latency_ms.toFixed(2)} ms</td>
                          <td className="py-1">{r.jobs_completed} / {r.jobs_failed} / {r.jobs_dead_lettered}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>

            {metrics && metrics.http.routes.length > 0 && (
              <details className="rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2">
                <summary className="flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
                  <Gauge className="h-3.5 w-3.5" /> Requests by route ({metrics.http.routes.length})
                </summary>
                <table className="mt-2 w-full text-left font-mono text-[10px]">
                  <thead className="text-zinc-500">
                    <tr>
                      <th className="py-1">Method</th>
                      <th>Route</th>
                      <th>Class</th>
                      <th>Count</th>
                      <th>Avg ms</th>
                    </tr>
                  </thead>
                  <tbody>
                    {metrics.http.routes.map((r) => (
                      <tr key={r.method + r.route + r.status_class} className="border-t border-[#1c1c1f] text-zinc-300">
                        <td className="py-1">{r.method}</td>
                        <td>{r.route}</td>
                        <td>{r.status_class}</td>
                        <td>{r.count}</td>
                        <td>{r.avg_ms}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </details>
            )}
          </div>
        )}
      </section>

      <ObservabilityRetentionCard />

      <CloudflareAdapterCard canAdmin={canAdmin} />

      {activeProject && <RegionPolicyCard projectId={activeProject.id} canAdmin={canAdmin} />}

      {activeProject && <GitIntegrationCard projectId={activeProject.id} canAdmin={canAdmin} />}

      <PersonalTokensCard />

      {activeOrg && <ProductionHardeningCard orgId={activeOrg.id} canAdmin={canAdmin} />}

      {activeOrg && <SecurityMfaSsoCard orgId={activeOrg.id} />}

      <Modal open={createOpen} title="Create webhook" description="Receive signed deployment and upgrade status events." onClose={() => setCreateOpen(false)}>
        <form onSubmit={createWebhook} className="space-y-4 text-xs">
          <div>
            <label className={label}>Endpoint URL</label>
            <input className={input + " font-mono"} value={whUrl} onChange={(e) => setWhUrl(e.target.value)} required placeholder="https://example.com/hooks/eco" />
          </div>
          <div>
            <label className={label}>Signing secret (optional, generated if empty)</label>
            <input className={input + " font-mono"} value={whSecret} onChange={(e) => setWhSecret(e.target.value)} placeholder="whsec_…" />
          </div>
          <div>
            <label className={label}>Description (optional)</label>
            <input className={input} value={whDesc} onChange={(e) => setWhDesc(e.target.value)} />
          </div>
          <div>
            <label className={label}>Subscribed events</label>
            <div className="grid grid-cols-2 gap-1.5">
              {(hooks?.event_catalog || ["deployment.*", "upgrade.*"]).map((ev) => (
                <label key={ev} className="flex items-center gap-2 font-mono text-[11px] text-zinc-300">
                  <input
                    type="checkbox"
                    className="h-3.5 w-3.5 accent-red-500"
                    checked={whEvents.includes(ev)}
                    onChange={(e) => setWhEvents((prev) => (e.target.checked ? [...prev, ev] : prev.filter((x) => x !== ev)))}
                  />
                  {ev}
                </label>
              ))}
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setCreateOpen(false)}>
              Cancel
            </ActionButton>
            <ActionButton type="submit" loading={creating} disabled={whEvents.length === 0}>
              Create Webhook
            </ActionButton>
          </div>
        </form>
      </Modal>
    </div>
  );
}
