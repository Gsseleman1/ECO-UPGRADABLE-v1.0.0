"use client";

import { PreviewEnvironmentsPanel } from "@/components/PreviewEnvironmentsPanel";
import { PreviewBranchesPanel } from "@/components/preview-branches/PreviewBranchesPanel";
import { GitAutoDeployPanel } from "@/components/GitAutoDeployPanel";
import { ReleaseManifestsPanel } from "@/components/ReleaseManifestsPanel";
import { BuildPipelinePanel } from "@/components/BuildPipelinePanel";
import { EdgeAssetCdnPanel } from "@/components/EdgeAssetCdnPanel";

import React, { useCallback, useEffect, useState } from "react";
import { ExternalLink, GitBranch, Package, Plus, RefreshCw, Rocket, RotateCcw, Sparkles, Terminal } from "lucide-react";
import type { Deployment, DeploymentBundle, Job, JobLogEntry } from "@eco/shared-types";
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

const STARTER_REPO_URL = "https://github.com/popdeployhq-sudo/POPDEPLOY";
const STARTER_ROOT_DIR = "examples/hello-eco-worker";

export default function DeploymentsPage() {
  const { activeProject, activeRole, notify, handleError } = useConsole();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [deployments, setDeployments] = useState<Deployment[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [tab, setTab] = useState<"deployments" | "releases" | "previews" | "git">("deployments");
  const [rollingBackId, setRollingBackId] = useState<string | null>(null);
  const [expandedBundleDepId, setExpandedBundleDepId] = useState<string | null>(null);
  const [bundleCache, setBundleCache] = useState<Record<string, DeploymentBundle>>({});
  const [expandedLogsDepId, setExpandedLogsDepId] = useState<string | null>(null);
  const [logsCache, setLogsCache] = useState<Record<string, JobLogEntry[]>>({});
  const [loadingLogsId, setLoadingLogsId] = useState<string | null>(null);

  const [target, setTarget] = useState<"cloudflare-workers" | "cloudflare-pages">("cloudflare-workers");
  const [environment, setEnvironment] = useState<"production" | "preview">("production");
  const [repoUrl, setRepoUrl] = useState("");
  const [rootDir, setRootDir] = useState("");
  const [branch, setBranch] = useState("main");
  const [commitMessage, setCommitMessage] = useState("");
  const [connectedGitRepo, setConnectedGitRepo] = useState<{ url: string; branch: string } | null>(null);

  const canDeploy = hasMinRole(activeRole, "developer");

  const load = useCallback(async () => {
    if (!activeProject) return;
    setLoading(true);
    setError(null);
    try {
      const [deps, gitResp] = await Promise.all([
        apiClient.listDeployments(activeProject.id),
        apiClient.getGitConnection(activeProject.id).catch(() => null),
      ]);
      setDeployments(deps);
      if (gitResp?.connected && gitResp.connection) {
        const host = gitResp.connection.provider === "gitlab" ? "gitlab.com" : "github.com";
        const url = "https://" + host + "/" + gitResp.connection.repo_owner + "/" + gitResp.connection.repo_name;
        setConnectedGitRepo({ url, branch: gitResp.connection.default_branch || "main" });
      } else {
        setConnectedGitRepo(null);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to fetch deployments");
    } finally {
      setLoading(false);
    }
  }, [activeProject]);

  useEffect(() => {
    load();
  }, [load]);

  const openDeployModal = () => {
    if (!repoUrl && connectedGitRepo) {
      setRepoUrl(connectedGitRepo.url);
      setBranch(connectedGitRepo.branch || "main");
    }
    setModalOpen(true);
  };

  const applyStarterWorker = () => {
    setTarget("cloudflare-workers");
    setRepoUrl(STARTER_REPO_URL);
    setBranch("main");
    setRootDir(STARTER_ROOT_DIR);
    setCommitMessage("Deploy hello-eco-worker starter to Cloudflare Edge");
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setSubmitting(true);
    try {
      const created = await apiClient.createDeployment(activeProject.id, {
        target,
        environment,
        branch: branch.trim() || "main",
        commit_message: commitMessage.trim() || "Deploy from PopDeploy Console",
        ...(repoUrl.trim() ? { repo_url: repoUrl.trim() } : {}),
        ...(rootDir.trim() ? { root_dir: rootDir.trim() } : {}),
      });
      setDeployments((prev) => [created, ...prev]);
      setModalOpen(false);
      setCommitMessage("");
      notify("Deployment triggered", "success", created.preview_url);
      // Auto-expand build logs for the newly created deployment
      setExpandedLogsDepId(created.id);
      setTimeout(() => {
        loadDeploymentLogs(created.id);
        load();
      }, 1200);
    } catch (err) {
      handleError(err, "Deployment failed");
    } finally {
      setSubmitting(false);
    }
  };

  const loadDeploymentLogs = async (depId: string) => {
    if (!activeProject) return;
    setLoadingLogsId(depId);
    try {
      const jobsResp = await apiClient.listProjectJobs(activeProject.id);
      const matchingJob: Job | undefined = jobsResp.jobs.find((j) => j.resource_id === depId);
      if (matchingJob && Array.isArray(matchingJob.logs)) {
        setLogsCache((prev) => ({ ...prev, [depId]: matchingJob.logs }));
      } else {
        setLogsCache((prev) => ({ ...prev, [depId]: [] }));
      }
    } catch {
      setLogsCache((prev) => ({ ...prev, [depId]: [] }));
    } finally {
      setLoadingLogsId(null);
    }
  };

  const toggleLogs = async (dep: Deployment) => {
    if (expandedLogsDepId === dep.id) {
      setExpandedLogsDepId(null);
      return;
    }
    setExpandedLogsDepId(dep.id);
    await loadDeploymentLogs(dep.id);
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
            Git-to-Edge deployments targeting Cloudflare Workers and Pages with live build logs and instant rollback.
          </p>
        </div>
        <ActionButton
          onClick={openDeployModal}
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

      <div className="flex flex-wrap items-center gap-2 border-b border-[#27272a] pb-2 text-xs">
        <button type="button" onClick={() => setTab("deployments")} className={"rounded-lg px-3 py-1.5 font-medium transition-colors " + (tab === "deployments" ? "bg-zinc-800 text-zinc-100" : "text-zinc-400 hover:text-zinc-200")}>All Deployments</button>
        <button type="button" data-testid="tab-release-manifests" onClick={() => setTab("releases")} className={"rounded-lg px-3 py-1.5 font-medium transition-colors " + (tab === "releases" ? "bg-red-600/20 text-red-300 border border-red-500/30" : "text-zinc-400 hover:text-zinc-200")}>Full-Stack Releases</button>
        <button type="button" data-testid="tab-preview-environments" onClick={() => setTab("previews")} className={"rounded-lg px-3 py-1.5 font-medium transition-colors " + (tab === "previews" ? "bg-zinc-800 text-red-300" : "text-zinc-400 hover:text-zinc-200")}>Preview Environments</button>
        <button type="button" onClick={() => setTab("git")} data-testid="tab-git-autodeploy" className={"rounded-lg px-3 py-1.5 font-medium transition-colors " + (tab === "git" ? "bg-red-600/20 text-red-300 border border-red-500/30" : "text-zinc-400 hover:text-zinc-200")}>Git Auto-Deploy</button>
      </div>

      {tab === "releases" && activeProject ? (
        <ReleaseManifestsPanel projectId={activeProject.id} canDeploy={canDeploy} />
      ) : tab === "git" && activeProject ? (
        <GitAutoDeployPanel
          projectId={activeProject.id}
          canDeploy={canDeploy}
          onDeploymentCreated={() => {
            void load();
          }}
        />
      ) : tab === "previews" && activeProject ? (
        <div className="space-y-6">
          <PreviewBranchesPanel projectId={activeProject.id} />
          <PreviewEnvironmentsPanel projectId={activeProject.id} />
        </div>
      ) : (
      <>
      {activeProject && (
        <BuildPipelinePanel
          projectId={activeProject.id}
          canDeploy={canDeploy}
          onBuildFinished={() => {
            void load();
          }}
        />
      )}
      {activeProject && (
        <EdgeAssetCdnPanel
          projectId={activeProject.id}
          canDeploy={canDeploy}
          onPromoted={() => {
            void load();
          }}
        />
      )}
      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <SkeletonTable rows={4} />
      ) : deployments.length === 0 ? (
        <EmptyState
          icon={<Rocket className="h-5 w-5" />}
          title="No deployments yet"
          description="Trigger your first Cloudflare Workers or Pages deployment for this project."
          action={
            <ActionButton onClick={openDeployModal}>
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
                <th className="px-5 py-3">Live URL</th>
                <th className="px-5 py-3">Status</th>
                <th className="px-5 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#27272a]">
              {deployments.map((dep) => (
                <React.Fragment key={dep.id}>
                <tr className="transition hover:bg-zinc-900/40">
                  <td className="px-5 py-4">
                    <div className="flex flex-wrap items-center gap-2">
                      <GitBranch className="h-3.5 w-3.5 text-zinc-500" />
                      <span className="font-mono font-medium text-zinc-100">{dep.git_branch || dep.branch}</span>
                      <span className="font-mono text-zinc-500">@{(dep.git_commit_sha || dep.commit_sha).slice(0, 7)}</span>
                      {dep.is_preview && (
                        <span
                          data-testid="deployment-preview-badge"
                          className="inline-flex items-center rounded border border-red-500/30 bg-red-500/15 px-1.5 py-0.5 font-mono text-[10px] font-medium text-red-300"
                        >
                          Preview
                        </span>
                      )}
                      {dep.trigger_source === "github_push" && (
                        <span className="inline-flex items-center rounded border border-[#27272a] bg-black px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                          Git Push
                        </span>
                      )}
                      {dep.trigger_source === "github_preview" && (
                        <span className="inline-flex items-center rounded border border-[#27272a] bg-black px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                          Branch Preview
                        </span>
                      )}
                    </div>
                    <p className="mt-1 max-w-xs truncate text-zinc-400">{dep.commit_message}</p>
                    {dep.bundle_id && (
                      <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => toggleBundlePreview(dep)}
                          className="inline-flex items-center gap-1 rounded border border-red-500/30 bg-red-500/10 px-1.5 py-0.5 font-mono text-[10px] text-red-300 hover:bg-red-500/20"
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
                      className="inline-flex items-center gap-1.5 rounded-md border border-[#27272a] bg-zinc-950 px-2.5 py-1 font-mono text-[11px] text-zinc-100 transition hover:border-red-500/60 hover:text-red-300"
                    >
                      <span className="max-w-[220px] truncate">{dep.preview_url.replace("https://", "")}</span>
                      <ExternalLink className="h-3 w-3 shrink-0 text-red-400" />
                    </a>
                  </td>
                  <td className="px-5 py-4">
                    <StatusPill status={dep.status} />
                  </td>
                  <td className="px-5 py-4 text-right">
                    <div className="inline-flex items-center gap-2">
                      <ActionButton
                        size="sm"
                        variant="secondary"
                        onClick={() => toggleLogs(dep)}
                      >
                        <Terminal className="h-3 w-3" />
                        Logs
                      </ActionButton>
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
                    </div>
                  </td>
                </tr>
                {expandedLogsDepId === dep.id && (
                  <tr className="bg-zinc-950/90">
                    <td colSpan={5} className="px-5 py-3">
                      <div className="space-y-2">
                        <div className="flex items-center justify-between">
                          <span className="font-mono text-[11px] uppercase tracking-wider text-zinc-400">
                            Build &amp; Edge Deploy Logs · <span className="text-zinc-200">{dep.id}</span>
                          </span>
                          <button
                            type="button"
                            onClick={() => loadDeploymentLogs(dep.id)}
                            className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-300 hover:border-red-500/50 hover:text-white"
                          >
                            <RefreshCw className={"h-2.5 w-2.5 " + (loadingLogsId === dep.id ? "animate-spin" : "")} />
                            Refresh
                          </button>
                        </div>
                        <div className="max-h-56 overflow-y-auto rounded-lg border border-[#27272a] bg-black p-3 font-mono text-[11px] leading-relaxed">
                          {loadingLogsId === dep.id && !(logsCache[dep.id]?.length) ? (
                            <p className="text-zinc-500">Loading build logs…</p>
                          ) : (logsCache[dep.id] || []).length === 0 ? (
                            <p className="text-zinc-500">No job log entries recorded for this deployment yet.</p>
                          ) : (
                            (logsCache[dep.id] || []).map((entry, idx) => (
                              <div key={idx} className="flex gap-2.5 py-0.5">
                                <span className="shrink-0 text-zinc-600">
                                  {entry.at ? new Date(entry.at).toLocaleTimeString() : ""}
                                </span>
                                <span
                                  className={
                                    entry.level === "error"
                                      ? "text-red-400"
                                      : entry.level === "warn"
                                      ? "text-amber-300"
                                      : entry.message.startsWith("[live]")
                                      ? "font-semibold text-white"
                                      : "text-zinc-300"
                                  }
                                >
                                  {entry.message}
                                </span>
                              </div>
                            ))
                          )}
                        </div>
                      </div>
                    </td>
                  </tr>
                )}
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
                        <pre className="overflow-x-auto rounded-lg border border-[#27272a] bg-[#0a0a0c] p-3 font-mono text-[11px] text-red-300">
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

      <Modal open={modalOpen} onClose={() => setModalOpen(false)} title="Trigger Edge Deployment">
        <form onSubmit={handleCreate} className="space-y-4 text-xs">
          <div className="flex items-center justify-between rounded-lg border border-red-500/25 bg-red-500/5 px-3 py-2">
            <div className="text-[11px] text-zinc-300">
              Test a real Git-to-Edge Worker deploy in 1 click:
            </div>
            <button
              type="button"
              onClick={applyStarterWorker}
              className="inline-flex items-center gap-1.5 rounded-md border border-red-500/40 bg-red-600/20 px-2.5 py-1 font-mono text-[11px] font-medium text-red-200 transition hover:bg-red-600/35 hover:text-white"
            >
              <Sparkles className="h-3 w-3" />
              Use starter Worker (examples/hello-eco-worker)
            </button>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Target</label>
              <select
                value={target}
                onChange={(e) => setTarget(e.target.value as "cloudflare-workers" | "cloudflare-pages")}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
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
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
              >
                <option value="production">production</option>
                <option value="preview">preview</option>
              </select>
            </div>
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">
              Git Repo URL <span className="font-normal text-zinc-500">(optional — uses connected repo or starter Worker if blank)</span>
            </label>
            <input
              type="url"
              value={repoUrl}
              onChange={(e) => setRepoUrl(e.target.value)}
              placeholder="https://github.com/popdeployhq-sudo/POPDEPLOY"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Git Branch</label>
              <input
                type="text"
                required
                value={branch}
                onChange={(e) => setBranch(e.target.value)}
                placeholder="main"
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">
                Root Directory <span className="font-normal text-zinc-500">(optional)</span>
              </label>
              <input
                type="text"
                value={rootDir}
                onChange={(e) => setRootDir(e.target.value)}
                placeholder="examples/hello-eco-worker"
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
              />
            </div>
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Commit / Release Note</label>
            <input
              type="text"
              value={commitMessage}
              onChange={(e) => setCommitMessage(e.target.value)}
              placeholder="feat(edge): deploy live worker"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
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
