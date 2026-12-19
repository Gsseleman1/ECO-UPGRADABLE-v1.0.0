"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Copy, Eye, EyeOff, KeyRound, Lock, Pencil, Plus, Trash2 } from "lucide-react";
import type { EnvVar, EnvVarEnvironment } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, EmptyState, ErrorBanner, Modal, SkeletonTable } from "@/components/ui";

const ENVS: EnvVarEnvironment[] = ["production", "preview", "development"];
type Filter = EnvVarEnvironment | "all";

const inputCls =
  "w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none";

export default function EnvVarsPage() {
  const { activeProject, activeRole, notify, handleError, demoMode } = useConsole();
  const [filter, setFilter] = useState<Filter>("all");
  const [vars, setVars] = useState<EnvVar[]>([]);
  const [keyVersion, setKeyVersion] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [revealed, setRevealed] = useState<Record<string, string>>({});
  const [revealing, setRevealing] = useState<string | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<EnvVar | null>(null);
  const [saving, setSaving] = useState(false);
  const [form, setForm] = useState({ key: "", value: "", environment: "production" as EnvVarEnvironment, is_secret: true, description: "" });
  const [deleteTarget, setDeleteTarget] = useState<EnvVar | null>(null);

  const isAdmin = activeRole === "admin" || activeRole === "owner";

  const load = useCallback(async () => {
    if (!activeProject) return;
    setError(null);
    try {
      const res = await apiClient.listEnvVars(activeProject.id, filter);
      setVars(res.env_vars);
      setKeyVersion(res.encryption?.key_version || "");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load environment variables");
    } finally {
      setLoading(false);
    }
  }, [activeProject, filter]);

  useEffect(() => {
    setLoading(true);
    setRevealed({});
    void load();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setForm({ key: "", value: "", environment: filter === "all" ? "production" : filter, is_secret: true, description: "" });
    setModalOpen(true);
  };

  const openEdit = (v: EnvVar) => {
    setEditing(v);
    setForm({ key: v.key, value: v.is_secret ? "" : v.value, environment: v.environment, is_secret: v.is_secret, description: v.description || "" });
    setModalOpen(true);
  };

  const save = async () => {
    if (!activeProject) return;
    setSaving(true);
    try {
      if (editing) {
        const patch: { value?: string; is_secret: boolean; description: string } = { is_secret: form.is_secret, description: form.description };
        if (form.value !== "" || !editing.is_secret) patch.value = form.value;
        await apiClient.updateEnvVar(activeProject.id, editing.id, patch);
        notify("Environment variable updated", "success", editing.key);
      } else {
        await apiClient.saveEnvVar(activeProject.id, form);
        notify("Environment variable saved", "success", form.key + " (" + form.environment + ")");
      }
      setModalOpen(false);
      setRevealed({});
      await load();
    } catch (err) {
      handleError(err, "Failed to save environment variable");
    } finally {
      setSaving(false);
    }
  };

  const toggleReveal = async (v: EnvVar) => {
    if (!activeProject) return;
    if (revealed[v.id] !== undefined) {
      setRevealed((prev) => {
        const next = { ...prev };
        delete next[v.id];
        return next;
      });
      return;
    }
    setRevealing(v.id);
    try {
      const res = await apiClient.revealEnvVar(activeProject.id, v.id);
      setRevealed((prev) => ({ ...prev, [v.id]: res.value }));
      notify("Secret revealed", "info", v.key + " · recorded in the audit log");
    } catch (err) {
      handleError(err, "Failed to reveal secret");
    } finally {
      setRevealing(null);
    }
  };

  const copyValue = async (v: EnvVar) => {
    if (!activeProject) return;
    try {
      let value = v.is_secret ? revealed[v.id] : v.value;
      if (value === undefined) {
        if (!isAdmin) throw new Error("Only admins and owners can copy secret values.");
        const res = await apiClient.revealEnvVar(activeProject.id, v.id);
        value = res.value;
      }
      await navigator.clipboard.writeText(value);
      notify("Copied " + v.key, "success");
    } catch (err) {
      handleError(err, "Copy failed");
    }
  };

  const confirmDelete = async () => {
    if (!activeProject || !deleteTarget) return;
    try {
      await apiClient.deleteEnvVar(activeProject.id, deleteTarget.id);
      notify("Environment variable deleted", "success", deleteTarget.key);
      setDeleteTarget(null);
      await load();
    } catch (err) {
      handleError(err, "Failed to delete environment variable");
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight text-zinc-100">
            <KeyRound className="h-5 w-5 text-emerald-400" /> Environment Variables
          </h1>
          <p className="mt-1 text-xs text-zinc-400">
            Project-scoped configuration for <span className="font-mono text-zinc-200">{activeProject?.name || "—"}</span>. Values are encrypted at rest with
            AES-256-GCM{keyVersion ? " (key " + keyVersion + ")" : ""}; secrets stay masked until an admin reveals them.
            {demoMode && " Demo Mode simulates encryption in the browser."}
          </p>
        </div>
        <ActionButton onClick={openCreate} disabled={!isAdmin || !activeProject} title={isAdmin ? undefined : "Requires admin or owner"}>
          <Plus className="h-3.5 w-3.5" /> Add variable
        </ActionButton>
      </div>

      <div className="flex flex-wrap gap-1.5">
        {(["all", ...ENVS] as Filter[]).map((f) => (
          <button
            key={f}
            type="button"
            onClick={() => setFilter(f)}
            className={
              "rounded-full border px-3 py-1 text-[11px] font-medium capitalize transition " +
              (filter === f ? "border-emerald-500/50 bg-emerald-500/10 text-emerald-300" : "border-[#27272a] text-zinc-400 hover:text-zinc-100")
            }
          >
            {f}
          </button>
        ))}
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <SkeletonTable rows={4} />
      ) : vars.length === 0 ? (
        <EmptyState icon={<KeyRound className="h-5 w-5" />} title="No environment variables" description="Add configuration or secrets for this environment." />
      ) : (
        <div className="overflow-hidden rounded-xl border border-[#27272a] bg-[#111113]">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-[#27272a] bg-zinc-950/60 text-[10px] uppercase tracking-wider text-zinc-500">
              <tr>
                <th className="px-4 py-2.5">Key</th>
                <th className="px-4 py-2.5">Value</th>
                <th className="px-4 py-2.5">Environment</th>
                <th className="px-4 py-2.5">Updated</th>
                <th className="px-4 py-2.5 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {vars.map((v) => {
                const shown = v.is_secret ? revealed[v.id] ?? "••••••••" : v.value;
                return (
                  <tr key={v.id} className="border-b border-[#27272a]/60 last:border-0">
                    <td className="px-4 py-3 align-top">
                      <div className="flex items-center gap-1.5 font-mono font-medium text-zinc-100">
                        {v.is_secret && <Lock className="h-3 w-3 text-amber-400" />}
                        {v.key}
                      </div>
                      {v.description && <p className="mt-0.5 text-[11px] text-zinc-500">{v.description}</p>}
                    </td>
                    <td className="max-w-[280px] px-4 py-3 align-top">
                      <span className={"break-all font-mono " + (v.is_secret && revealed[v.id] === undefined ? "text-zinc-500" : "text-zinc-200")}>{shown || <em className="text-zinc-600">empty</em>}</span>
                    </td>
                    <td className="px-4 py-3 align-top">
                      <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] capitalize text-zinc-300">{v.environment}</span>
                    </td>
                    <td className="px-4 py-3 align-top font-mono text-[10px] text-zinc-500">{new Date(v.updated_at).toLocaleString()}</td>
                    <td className="px-4 py-3 align-top">
                      <div className="flex items-center justify-end gap-1">
                        {v.is_secret && (
                          <button
                            type="button"
                            disabled={!isAdmin || revealing === v.id}
                            onClick={() => toggleReveal(v)}
                            title={isAdmin ? "Reveal (audited)" : "Requires admin or owner"}
                            className="rounded p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 disabled:opacity-40"
                          >
                            {revealed[v.id] !== undefined ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                          </button>
                        )}
                        <button type="button" onClick={() => copyValue(v)} title="Copy value" className="rounded p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100">
                          <Copy className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          disabled={!isAdmin}
                          onClick={() => openEdit(v)}
                          title="Edit"
                          className="rounded p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 disabled:opacity-40"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          disabled={!isAdmin}
                          onClick={() => setDeleteTarget(v)}
                          title="Delete"
                          className="rounded p-1.5 text-zinc-400 hover:bg-rose-500/10 hover:text-rose-300 disabled:opacity-40"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {!isAdmin && <p className="text-[11px] text-zinc-500">Your role ({activeRole}) can view variables but only admins and owners can add, edit, reveal or delete them.</p>}

      <Modal open={modalOpen} onClose={() => setModalOpen(false)} title={editing ? "Edit " + editing.key : "Add environment variable"}>
        <div className="space-y-3">
          <label className="block">
            <span className="mb-1 block text-xs text-zinc-300">Key</span>
            <input className={inputCls} value={form.key} disabled={!!editing} onChange={(e) => setForm({ ...form, key: e.target.value })} placeholder="API_TOKEN" />
          </label>
          <label className="block">
            <span className="mb-1 block text-xs text-zinc-300">Environment</span>
            <select
              className={inputCls}
              value={form.environment}
              disabled={!!editing}
              onChange={(e) => setForm({ ...form, environment: e.target.value as EnvVarEnvironment })}
            >
              {ENVS.map((e) => (
                <option key={e} value={e}>
                  {e}
                </option>
              ))}
            </select>
          </label>
          <label className="block">
            <span className="mb-1 block text-xs text-zinc-300">Value {editing?.is_secret && <span className="text-zinc-600">(leave blank to keep current secret)</span>}</span>
            <textarea className={inputCls + " min-h-[72px]"} value={form.value} onChange={(e) => setForm({ ...form, value: e.target.value })} />
          </label>
          <label className="block">
            <span className="mb-1 block text-xs text-zinc-300">Description</span>
            <input className={inputCls} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          </label>
          <label className="flex items-center gap-2 text-xs text-zinc-300">
            <input type="checkbox" checked={form.is_secret} onChange={(e) => setForm({ ...form, is_secret: e.target.checked })} />
            Secret (mask value in listings)
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setModalOpen(false)}>
              Cancel
            </ActionButton>
            <ActionButton onClick={save} loading={saving} disabled={!editing && !form.key}>
              {editing ? "Save changes" : "Save variable"}
            </ActionButton>
          </div>
        </div>
      </Modal>

      <Modal open={!!deleteTarget} onClose={() => setDeleteTarget(null)} title="Delete environment variable">
        <p className="text-xs text-zinc-300">
          Delete <span className="font-mono text-zinc-100">{deleteTarget?.key}</span> from <span className="capitalize">{deleteTarget?.environment}</span>? This is recorded in the audit log.
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <ActionButton variant="secondary" onClick={() => setDeleteTarget(null)}>
            Cancel
          </ActionButton>
          <ActionButton variant="danger" onClick={confirmDelete}>
            Delete
          </ActionButton>
        </div>
      </Modal>
    </div>
  );
}
