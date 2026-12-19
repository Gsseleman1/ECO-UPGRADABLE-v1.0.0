"use client";

import { PreviewEnvironmentsPanel } from "@/components/PreviewEnvironmentsPanel";

import React, { useCallback, useEffect, useState } from "react";
import { ExternalLink, GitBranch, Package, Plus, Rocket, RotateCcw } from "lucide-react";
import type { Deployment, DeploymentBundle } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { hasMinRole } from "@/lib/demo-data";
import { useConsole } from "@/components/ConsoleProvider";
import {
  ActionButton,
  EmptyState,
  ErrorBanner,
  Modal,
  SkeletonTable,
  StatusPill,
} from "@/components/ui";

export default function DeploymentsPage() {
  const { activeProject, activeRole, notify, handleError } = useConsole();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [deployments, setDeployments] = useState<Deployment[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [tab, setTab] = useState<"deployments" | "previews">("deployments");
  const [rollingBackId, setRollingBackId] = useState<string | null>(null);
  const [expandedBundleDepId, setExpandedBundleDepId] = useState<string | null>(null);
  const [bundleCache, setBundleCache] = useState<Record<string, DeploymentBundle>>({});

  const [target, setTarget] = useState<"cloudflare-workers" | "cloudflare-pages">("cloudflare-workers");
  const [environment, setEnvironment] = useState<"production" | "preview">("production");
  const [branch, setBranch] = useState("main");
  const [commitMessage, setCommitMessage] = useState("");

  const canDeploy = hasMinRole(activeRole, "developer");

  const load = useCallback(async () => {
    if (!activeProject) return;
    setLoading(true);
    setError(null);
    try {
      setDeployments(await apiClient.listDeployments(activeProject.id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to fetch deployments");
    } finally {
      setLoading(false);
    }
  }, [activeProject]);

  useEffect(() => {
    load();
  }, [load]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setSubmitting(true);
    try {
      const created = await apiClient.createDeployment(activeProject.id, {
        target,
        environment,
        branch: branch.trim() || "main",
        commit_message: commitMessage.trim() || "Deploy from ECO Console",
      });
      setDeployments((prev) => [created, ...prev]);
      setModalOpen(false);
      setCommitMessage("");
      notify("Deployment ready", "success", created.preview_url);
    } catch (err) {
      handleError(err, "Deployment failed");
    } finally {
      setSubmitting(false);
    }
  };

  const toggleBundlePreview = async (dep: Deployment) => {
    if (expandedBundleDepId === dep.id) {
      setExpandedBundleDepId(null);
      return;
    }
    setExpandedBundleDepId(dep.id);
    if (activeProject && dep.bundle_id && !bundleCache[dep.id]) {
      try {
        const meta = await apiClient.getDeploymentBundle(activeProject.id, dep.id);
        setBundleCache((prev) => ({ ...prev, [dep.id]: meta }));
      } catch {
        // Fallback to inline dep.manifest_json if bundle metadata endpoint unavailable
      }
    }
  };

  const handleRollback = async (dep: Deployment) => {
    if (!activeProject) return;
    setRollingBackId(dep.id);
    try {
      const updated = await apiClient.rollbackDeployment(activeProject.id, dep.id);
      setDeployments((prev) => prev.map((d) => (d.id === updated.id ? updated : d)));
      notify("Deployment rolled back", "info", "Revision " + dep.commit_sha + " marked rolled_back");
    } catch (err) {
      handleError(err, "Rollback failed");
    } finally {
      setRollingBackId(null);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">Deployments</h1>
          <p className="mt-1 text-xs text-zinc-400">
            Edge deployments targeting Cloudflare Workers and Pages with instant rollback.
          </p>
        </div>
        <ActionButton
          onClick={() => setModalOpen(true)}
          title={!canDeploy ? "Requires developer role or higher" : undefined}
        >
          <Plus className="h-3.5 w-3.5" />
          Trigger Deployment
        </ActionButton>
      </div>

      {!canDeploy && (
        <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-200">
          Read-only view: your active role (<span className="font-mono">{activeRole}</span>) cannot trigger or roll back deployments. Switch to <span className="font-mono">developer</span> or higher to test mutations (or click anyway to observe RBAC 403 enforcement).
        </div>
      )}

      <div className="flex items-center gap-2 border-b border-[#27272a] pb-2 text-xs">
        <button type="button" onClick={() => setTab("deployments")} className={"rounded-lg px-3 py-1.5 font-medium transition-colors " + (tab === "deployments" ? "bg-zinc-800 text-zinc-100" : "text-zinc-400 hover:text-zinc-200")}>All Deployments</button>
        <button type="button" onClick={() => setTab("previews")} className={"rounded-lg px-3 py-1.5 font-medium transition-colors " + (tab === "previews" ? "bg-zinc-800 text-emerald-300" : "text-zinc-400 hover:text-zinc-200")}>Preview Environments</button>
      </div>

      {tab === "previews" && activeProject ? (
        <PreviewEnvironmentsPanel projectId={activeProject.id} />
      ) : (
      <>
      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <SkeletonTable rows={4} />
      ) : deployments.length === 0 ? (
        <EmptyState
          icon={<Rocket className="h-5 w-5" />}
          title="No deployments yet"
          description="Trigger your first Cloudflare Workers or Pages deployment for this project."
          action={
            <ActionButton onClick={() => setModalOpen(true)}>
              <Plus className="h-3.5 w-3.5" /> Trigger Deployment
            </ActionButton>
          }
        />
      ) : (
        <div className="overflow-x-auto rounded-xl border border-[#27272a] bg-[#111113]">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-[#27272a] bg-zinc-950/60 font-mono text-[11px] uppercase text-zinc-400">
              <tr>
                <th className="px-5 py-3">Revision</th>
                <th className="px-5 py-3">Target / Env</th>
                <th className="px-5 py-3">Preview URL</th>
                <th className="px-5 py-3">Status</th>
                <th className="px-5 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#27272a]">
              {deployments.map((dep) => (
                <React.Fragment key={dep.id}>
                <tr className="transition hover:bg-zinc-900/40">
                  <td className="px-5 py-4">
                    <div className="flex items-center gap-2">
                      <GitBranch className="h-3.5 w-3.5 text-zinc-500" />
                      <span className="font-mono font-medium text-zinc-100">{dep.branch}</span>
                      <span className="font-mono text-zinc-500">@{dep.commit_sha}</span>
                    </div>
                    <p className="mt-1 max-w-xs truncate text-zinc-400">{dep.commit_message}</p>
                    {dep.bundle_id && (
                      <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => toggleBundlePreview(dep)}
                          className="inline-flex items-center gap-1 rounded border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300 hover:bg-emerald-500/20"
                        >
                          <Package className="h-3 w-3" />
                          eco.json
                          {dep.bundle_sha256 ? " · " + dep.bundle_sha256.slice(0, 8) : ""}
                        </button>
                        {typeof dep.manifest_json?.entry === "string" && (
                          <span className="font-mono text-[10px] text-zinc-500">
                            entry: {dep.manifest_json.entry}
                          </span>
                        )}
                      </div>
                    )}
                  </td>
                  <td className="px-5 py-4">
                    <span className="block font-mono text-zinc-200">{dep.target}</span>
                    <span className="mt-0.5 block font-mono text-[11px] text-zinc-500">{dep.environment}</span>
                  </td>
                  <td className="px-5 py-4">
                    <a
                      href={dep.preview_url}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 font-mono text-sky-400 hover:underline"
                    >
                      {dep.preview_url.replace("https://", "")}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  </td>
                  <td className="px-5 py-4">
                    <StatusPill status={dep.status} />
                  </td>
                  <td className="px-5 py-4 text-right">
                    <ActionButton
                      size="sm"
                      variant="secondary"
                      disabled={dep.status === "rolled_back"}
                      loading={rollingBackId === dep.id}
                      onClick={() => handleRollback(dep)}
                    >
                      <RotateCcw className="h-3 w-3" />
                      Rollback
                    </ActionButton>
                  </td>
                </tr>
                {expandedBundleDepId === dep.id && dep.bundle_id && (
                  <tr className="bg-zinc-950/70">
                    <td colSpan={5} className="px-5 py-3">
                      <div className="space-y-2 text-[11px]">
                        <div className="flex flex-wrap items-center gap-4 font-mono text-zinc-400">
                          <span>bundle: <span className="text-zinc-200">{dep.bundle_id}</span></span>
                          {bundleCache[dep.id] && (
                            <>
                              <span>file: <span className="text-zinc-200">{bundleCache[dep.id].filename}</span></span>
                              <span>size: <span className="text-zinc-200">{bundleCache[dep.id].size_bytes} B</span></span>
                            </>
                          )}
                          {dep.bundle_sha256 && (
                            <span>sha256: <span className="text-zinc-200">{dep.bundle_sha256.slice(0, 16)}…</span></span>
                          )}
                        </div>
                        {bundleCache[dep.id]?.warnings && bundleCache[dep.id].warnings!.length > 0 && (
                          <div className="rounded border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-amber-200">
                            Warnings: {bundleCache[dep.id].warnings!.join("; ")}
                          </div>
                        )}
                        <pre className="overflow-x-auto rounded-lg border border-[#27272a] bg-[#0a0a0c] p-3 font-mono text-[11px] text-emerald-300">
                          {JSON.stringify(bundleCache[dep.id]?.manifest_json || dep.manifest_json || {}, null, 2)}
                        </pre>
                      </div>
                    </td>
                  </tr>
                )}
                </React.Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}

      </>
      )}

      <Modal
        open={modalOpen}
        title="Trigger Edge Deployment"
        description="Deploy a new Cloudflare Workers or Pages revision."
        onClose={() => setModalOpen(false)}
      >
        <form onSubmit={handleCreate} className="space-y-4 text-xs">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Target Runtime</label>
              <select
                value={target}
                onChange={(e) => setTarget(e.target.value as "cloudflare-workers" | "cloudflare-pages")}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-emerald-500 focus:outline-none"
              >
                <option value="cloudflare-workers">cloudflare-workers</option>
                <option value="cloudflare-pages">cloudflare-pages</option>
              </select>
            </div>
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Environment</label>
              <select
                value={environment}
                onChange={(e) => setEnvironment(e.target.value as "production" | "preview")}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-emerald-500 focus:outline-none"
              >
                <option value="production">production</option>
                <option value="preview">preview</option>
              </select>
            </div>
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Git Branch</label>
            <input
              type="text"
              required
              value={branch}
              onChange={(e) => setBranch(e.target.value)}
              placeholder="main"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Commit / Release Note</label>
            <input
              type="text"
              value={commitMessage}
              onChange={(e) => setCommitMessage(e.target.value)}
              placeholder="feat(edge): optimize cache headers"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setModalOpen(false)}>Cancel</ActionButton>
            <ActionButton type="submit" loading={submitting}>Deploy Revision</ActionButton>
          </div>
        </form>
      </Modal>
    </div>
  );
}
