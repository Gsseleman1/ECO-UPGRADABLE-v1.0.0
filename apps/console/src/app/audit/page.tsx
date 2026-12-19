"use client";

import React, { useCallback, useEffect, useState } from "react";
import { RefreshCw, ScrollText } from "lucide-react";
import type { AuditLogEntry } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { EmptyState, ErrorBanner, SkeletonTable } from "@/components/ui";

const inputCls =
  "rounded-lg border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-100 focus:border-emerald-500 focus:outline-none";

function actionTone(action: string): string {
  if (action.includes("deleted") || action.includes("removed") || action.includes("rolled_back")) return "border-rose-500/30 bg-rose-500/10 text-rose-300";
  if (action.includes("revealed") || action.includes("pause")) return "border-amber-500/30 bg-amber-500/10 text-amber-300";
  if (action.includes("created") || action.includes("added") || action.includes("provisioned")) return "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
  return "border-sky-500/30 bg-sky-500/10 text-sky-300";
}

export default function AuditLogPage() {
  const { activeOrg, activeProject, projects } = useConsole();
  const [scope, setScope] = useState<"project" | "org">("project");
  const [action, setAction] = useState("");
  const [resourceType, setResourceType] = useState("");
  const [actor, setActor] = useState("");
  const [limit, setLimit] = useState(100);
  const [logs, setLogs] = useState<AuditLogEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);

  const load = useCallback(async () => {
    const q = { action: action.trim() || undefined, resource_type: resourceType || undefined, actor: actor.trim() || undefined, limit };
    setError(null);
    try {
      if (scope === "org") {
        if (!activeOrg) return;
        const res = await apiClient.listOrgAuditLogs(activeOrg.id, q);
        setLogs(res.audit_logs);
      } else {
        if (!activeProject) return;
        const res = await apiClient.listProjectAuditLogs(activeProject.id, q);
        setLogs(res.audit_logs);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load audit logs");
    } finally {
      setLoading(false);
    }
  }, [scope, action, resourceType, actor, limit, activeOrg, activeProject]);

  useEffect(() => {
    setLoading(true);
    const t = setTimeout(() => void load(), 200);
    return () => clearTimeout(t);
  }, [load]);

  const projectName = (id?: string) => projects.find((p) => p.id === id)?.name || id || "—";

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight text-zinc-100">
            <ScrollText className="h-5 w-5 text-emerald-400" /> Audit Log
          </h1>
          <p className="mt-1 text-xs text-zinc-400">
            Who did what: sensitive changes to organizations, members, storage, databases, environment variables, webhooks and upgrades. Readable by every member (viewer+).
          </p>
        </div>
        <button
          type="button"
          onClick={() => void load()}
          className="inline-flex items-center gap-1.5 rounded-md border border-[#27272a] px-2.5 py-1.5 text-[11px] text-zinc-300 hover:border-zinc-600"
        >
          <RefreshCw className="h-3 w-3" /> Refresh
        </button>
      </div>

      <div className="flex flex-wrap items-center gap-2 rounded-xl border border-[#27272a] bg-[#111113] p-3">
        <div className="flex rounded-lg border border-[#27272a] p-0.5">
          {(["project", "org"] as const).map((s) => (
            <button
              key={s}
              type="button"
              onClick={() => setScope(s)}
              className={"rounded-md px-2.5 py-1 text-[11px] " + (scope === s ? "bg-zinc-800 text-emerald-300" : "text-zinc-400")}
            >
              {s === "project" ? "Project: " + (activeProject?.name || "—") : "Organization: " + (activeOrg?.name || "—")}
            </button>
          ))}
        </div>
        <input className={inputCls} placeholder="action (e.g. env_var.*)" value={action} onChange={(e) => setAction(e.target.value)} />
        <select className={inputCls} value={resourceType} onChange={(e) => setResourceType(e.target.value)}>
          <option value="">all resources</option>
          {["organization", "project", "member", "deployment", "r2_bucket", "database", "env_var", "webhook", "upgrade_run"].map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </select>
        <input className={inputCls} placeholder="actor email or id" value={actor} onChange={(e) => setActor(e.target.value)} />
        <select className={inputCls} value={limit} onChange={(e) => setLimit(Number(e.target.value))}>
          {[25, 50, 100, 250].map((n) => (
            <option key={n} value={n}>
              {n} rows
            </option>
          ))}
        </select>
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <SkeletonTable rows={6} />
      ) : logs.length === 0 ? (
        <EmptyState icon={<ScrollText className="h-5 w-5" />} title="No audit events" description="Sensitive actions will appear here as they happen." />
      ) : (
        <div className="overflow-x-auto rounded-xl border border-[#27272a] bg-[#111113]">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-[#27272a] bg-zinc-950/60 text-[10px] uppercase tracking-wider text-zinc-500">
              <tr>
                <th className="px-4 py-2.5">Time</th>
                <th className="px-4 py-2.5">Actor</th>
                <th className="px-4 py-2.5">Action</th>
                <th className="px-4 py-2.5">Resource</th>
                <th className="px-4 py-2.5">Summary</th>
              </tr>
            </thead>
            <tbody>
              {logs.map((l) => (
                <React.Fragment key={l.id}>
                  <tr
                    className="cursor-pointer border-b border-[#27272a]/60 hover:bg-zinc-900/40"
                    onClick={() => setExpanded(expanded === l.id ? null : l.id)}
                  >
                    <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[10px] text-zinc-500">{new Date(l.created_at).toLocaleString()}</td>
                    <td className="px-4 py-2.5 font-mono text-[11px] text-zinc-200">{l.actor_email || l.actor_id || "system"}</td>
                    <td className="px-4 py-2.5">
                      <span className={"rounded border px-1.5 py-0.5 font-mono text-[10px] " + actionTone(l.action)}>{l.action}</span>
                    </td>
                    <td className="px-4 py-2.5 font-mono text-[10px] text-zinc-400">
                      {l.resource_type} <span className="text-zinc-600">{l.resource_id}</span>
                      {scope === "org" && l.project_id && <span className="ml-1 text-zinc-600">· {projectName(l.project_id)}</span>}
                    </td>
                    <td className="px-4 py-2.5 text-zinc-300">{l.summary || l.action}</td>
                  </tr>
                  {expanded === l.id && (
                    <tr className="border-b border-[#27272a]/60 bg-zinc-950/60">
                      <td colSpan={5} className="px-4 py-3">
                        <pre className="overflow-x-auto font-mono text-[10px] text-zinc-400">
                          {JSON.stringify({ id: l.id, request_id: l.request_id, project_id: l.project_id, actor_user_id: l.actor_user_id, metadata: l.metadata || {} }, null, 2)}
                        </pre>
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
  );
}
