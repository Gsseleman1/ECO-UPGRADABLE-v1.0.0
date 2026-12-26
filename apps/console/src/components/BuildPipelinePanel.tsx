"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  Clock,
  ExternalLink,
  GitBranch,
  GitPullRequest,
  Play,
  RefreshCw,
  Save,
  Settings2,
  Terminal,
  XCircle,
} from "lucide-react";
import type { BuildRun, BuildRunLog, ProjectBuildConfig } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { ActionButton } from "@/components/ui";
import { useConsole } from "@/components/ConsoleProvider";

const FRAMEWORKS: { value: string; label: string }[] = [
  { value: "auto", label: "Auto-detect" },
  { value: "nextjs", label: "Next.js" },
  { value: "vite", label: "Vite / React" },
  { value: "hono", label: "Hono / Edge API" },
  { value: "astro", label: "Astro" },
  { value: "cloudflare-worker", label: "Cloudflare Worker" },
  { value: "node-api", label: "Node API" },
  { value: "static", label: "Static HTML" },
];

function stepTagClass(step: string): string {
  switch (step) {
    case "clone":
      return "border-zinc-700 bg-zinc-900 text-zinc-300";
    case "detect":
      return "border-white/20 bg-white/10 text-white";
    case "install":
      return "border-zinc-600 bg-zinc-800 text-zinc-200";
    case "build":
      return "border-red-500/40 bg-red-500/15 text-red-300";
    case "deploy":
      return "border-emerald-500/40 bg-emerald-500/15 text-emerald-300";
    case "pr-comment":
      return "border-red-500/30 bg-red-950/60 text-red-200";
    default:
      return "border-zinc-700 bg-zinc-900 text-zinc-400";
  }
}

function formatDuration(ms: number): string {
  if (!ms || ms <= 0) return "—";
  if (ms < 1000) return ms + "ms";
  return (ms / 1000).toFixed(2) + "s";
}


const TERMINAL_BUILD = new Set(["succeeded", "failed", "cancelled", "completed", "complete", "done", "ready", "live", "error"]);

function isTerminalBuildStatus(status: string | undefined | null): boolean {
  return Boolean(status && TERMINAL_BUILD.has(String(status).toLowerCase()));
}

export function BuildPipelinePanel({
  projectId,
  canDeploy,
  onBuildFinished,
}: {
  projectId: string;
  canDeploy: boolean;
  onBuildFinished?: () => void;
}) {
  const { notify, handleError, demoMode } = useConsole();

  const [config, setConfig] = useState<ProjectBuildConfig | null>(null);
  const [savingConfig, setSavingConfig] = useState(false);

  const [branch, setBranch] = useState("main");
  const [prNumber, setPrNumber] = useState("");
  const [repoOverride, setRepoOverride] = useState("");
  const [inlineStarter, setInlineStarter] = useState(false);
  const [triggering, setTriggering] = useState(false);

  const [builds, setBuilds] = useState<BuildRun[]>([]);
  const [selectedBuild, setSelectedBuild] = useState<BuildRun | null>(null);
  const [logs, setLogs] = useState<BuildRunLog[]>([]);
  const [streaming, setStreaming] = useState(false);

  const esRef = useRef<EventSource | null>(null);
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const finishedRef = useRef<string | null>(null);
  const termRef = useRef<HTMLDivElement | null>(null);

  const stopPoll = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current);
      pollRef.current = null;
    }
  }, []);

  const closeStream = useCallback(() => {
    if (esRef.current) {
      esRef.current.close();
      esRef.current = null;
    }
    stopPoll();
    setStreaming(false);
  }, [stopPoll]);

  const loadAll = useCallback(async () => {
    try {
      const [cfgRes, listRes] = await Promise.all([
        apiClient.getBuildConfig(projectId),
        apiClient.listBuilds(projectId),
      ]);
      setConfig(cfgRes.config);
      setBuilds(listRes.builds || []);
    } catch (err) {
      handleError(err, "Failed to load Git-to-Build pipeline");
    }
  }, [projectId, handleError]);

  useEffect(() => {
    closeStream();
    setSelectedBuild(null);
    setLogs([]);
    void loadAll();
    return () => closeStream();
  }, [projectId, loadAll, closeStream]);

  useEffect(() => {
    if (termRef.current) {
      termRef.current.scrollTop = termRef.current.scrollHeight;
    }
  }, [logs]);

  const openBuild = useCallback(
    async (run: BuildRun) => {
      closeStream();
      setSelectedBuild(run);
      setLogs([]);

      if (demoMode || apiClient.isDemoMode()) {
        setStreaming(run.status === "queued" || run.status === "running");
        try {
          const detail = await apiClient.getBuild(projectId, run.id);
          setSelectedBuild(detail.build);
          setLogs(detail.logs);
          if (detail.build.status === "queued" || detail.build.status === "running") {
            setTimeout(async () => {
              try {
                const refreshed = await apiClient.getBuild(projectId, run.id);
                setSelectedBuild(refreshed.build);
                setLogs(refreshed.logs);
                setBuilds((prev) =>
                  prev.map((b) => (b.id === refreshed.build.id ? refreshed.build : b))
                );
                setStreaming(false);
                if (refreshed.build.status === "succeeded" && onBuildFinished) {
                  onBuildFinished();
                }
              } catch {
                setStreaming(false);
              }
            }, 550);
          } else {
            setStreaming(false);
          }
        } catch (err) {
          setStreaming(false);
          handleError(err, "Failed to load build logs");
        }
        return;
      }

      // Live Mode: connect to real SSE endpoint /builds/{buildId}/logs/stream
      if (isTerminalBuildStatus(run.status)) {
        try {
          const detail = await apiClient.getBuild(projectId, run.id);
          setSelectedBuild(detail.build);
          setLogs(detail.logs);
        } catch (err) {
          handleError(err, "Failed to load build logs");
        }
        return;
      }

      const finishBuild = (finished?: BuildRun | null) => {
        if (finishedRef.current === run.id) return;
        finishedRef.current = run.id;
        if (esRef.current) {
          esRef.current.close();
          esRef.current = null;
        }
        stopPoll();
        setStreaming(false);
        if (finished) {
          setSelectedBuild(finished);
          setBuilds((prev) => prev.map((b) => (b.id === finished.id ? finished : b)));
        }
        void apiClient
          .getBuild(projectId, run.id)
          .then((detail) => {
            setSelectedBuild(detail.build);
            if (detail.logs?.length) setLogs(detail.logs);
            setBuilds((prev) => prev.map((b) => (b.id === detail.build.id ? detail.build : b)));
          })
          .catch(() => {});
        void loadAll();
        if (onBuildFinished) onBuildFinished();
      };

      const applyBuild = (updated: BuildRun) => {
        setSelectedBuild(updated);
        setBuilds((prev) => prev.map((b) => (b.id === updated.id ? updated : b)));
        if (isTerminalBuildStatus(updated.status)) finishBuild(updated);
      };

      finishedRef.current = null;
      const url = apiClient.getBuildLogsStreamUrl(projectId, run.id);
      const es = new EventSource(url);
      esRef.current = es;
      setStreaming(true);

      es.addEventListener("log", (evt) => {
        try {
          const entry = JSON.parse((evt as MessageEvent).data) as BuildRunLog;
          setLogs((prev) => {
            if (prev.some((l) => l.seq === entry.seq)) return prev;
            return [...prev, entry].sort((a, b) => a.seq - b.seq);
          });
        } catch {
          // ignore malformed event
        }
      });

      const onStatusFrame = (evt: Event) => {
        try {
          applyBuild(JSON.parse((evt as MessageEvent).data) as BuildRun);
        } catch {
          // ignore
        }
      };
      for (const name of ["status", "done", "complete", "completed", "succeeded", "ready", "live", "failed", "error"]) {
        es.addEventListener(name, onStatusFrame);
      }
      es.addEventListener("done", () => finishBuild());

      es.onerror = () => {
        // A proxy may close the stream after the build finishes, or drop it early.
        // Do not mark the build finished here; the fallback poll decides from the stored status.
        if (esRef.current === es) {
          es.close();
          esRef.current = null;
        }
        void apiClient
          .getBuild(projectId, run.id)
          .then((detail) => {
            setSelectedBuild(detail.build);
            if (detail.logs?.length) setLogs(detail.logs);
            setBuilds((prev) => prev.map((b) => (b.id === detail.build.id ? detail.build : b)));
            if (isTerminalBuildStatus(detail.build.status)) finishBuild(detail.build);
          })
          .catch(() => {});
      };

      stopPoll();
      pollRef.current = setInterval(() => {
        void apiClient
          .getBuild(projectId, run.id)
          .then((detail) => {
            setSelectedBuild(detail.build);
            setBuilds((prev) => prev.map((b) => (b.id === detail.build.id ? detail.build : b)));
            if (detail.logs?.length) {
              setLogs((prev) => (detail.logs.length >= prev.length ? detail.logs : prev));
            }
            if (isTerminalBuildStatus(detail.build.status)) finishBuild(detail.build);
          })
          .catch(() => {});
      }, 2000);
    },
    [projectId, demoMode, closeStream, handleError, onBuildFinished, stopPoll, loadAll]
  );

  const handleSaveConfig = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!config) return;
    setSavingConfig(true);
    try {
      const res = await apiClient.updateBuildConfig(projectId, {
        framework: config.framework,
        root_directory: config.root_directory,
        install_command: config.install_command,
        build_command: config.build_command,
        output_directory: config.output_directory,
        entry_file: config.entry_file,
        node_version: config.node_version,
        auto_detect: config.auto_detect,
        pr_comments_enabled: config.pr_comments_enabled,
      });
      setConfig(res.config);
      notify("Build configuration saved", "success", "Framework: " + res.config.framework);
    } catch (err) {
      handleError(err, "Failed to save build configuration");
    } finally {
      setSavingConfig(false);
    }
  };

  const handleTriggerBuild = async (e: React.FormEvent) => {
    e.preventDefault();
    setTriggering(true);
    try {
      const parsedPR = prNumber.trim() ? parseInt(prNumber.trim(), 10) : 0;
      const res = await apiClient.triggerBuild(projectId, {
        branch: branch.trim() || "main",
        pr_number: Number.isFinite(parsedPR) && parsedPR > 0 ? parsedPR : 0,
        repo_url: inlineStarter ? undefined : repoOverride.trim() || undefined,
        inline_starter: inlineStarter || undefined,
        trigger_source: "manual",
      });
      setBuilds((prev) => [res.build, ...prev]);
      notify("Build queued", "info", "Streaming live build logs for " + res.build.id);
      await openBuild(res.build);
    } catch (err) {
      handleError(err, "Failed to trigger build");
    } finally {
      setTriggering(false);
    }
  };

  const statusPill = (status: string, isStreaming: boolean) => {
    if (!isTerminalBuildStatus(status) && (isStreaming || status === "running" || status === "queued")) {
      return (
        <span
          data-testid="build-status-pill"
          className="inline-flex items-center gap-1.5 rounded-full border border-red-500/40 bg-red-500/15 px-2.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wider text-red-300"
        >
          <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-red-500" />
          STREAMING
        </span>
      );
    }
    if (status === "succeeded") {
      return (
        <span
          data-testid="build-status-pill"
          className="inline-flex items-center gap-1 rounded-full border border-emerald-500/40 bg-emerald-500/15 px-2.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wider text-emerald-300"
        >
          <CheckCircle2 className="h-3 w-3" />
          SUCCEEDED
        </span>
      );
    }
    return (
      <span
        data-testid="build-status-pill"
        className="inline-flex items-center gap-1 rounded-full border border-red-500/50 bg-red-600/20 px-2.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wider text-red-300"
      >
        <XCircle className="h-3 w-3" />
        {status.toUpperCase()}
      </span>
    );
  };

  return (
    <section
      data-testid="build-pipeline-panel"
      className="space-y-4 rounded-xl border border-[#27272a] bg-[#0a0a0c] p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#27272a] pb-3">
        <div>
          <div className="flex items-center gap-2">
            <Terminal className="h-4 w-4 text-red-500" />
            <h2 className="text-sm font-semibold text-white">
              Git-to-Build Pipeline &amp; Live Build Logs
            </h2>
          </div>
          <p className="mt-0.5 text-xs text-zinc-400">
            Auto-detects Next.js, Vite, Astro, Hono, and Cloudflare Workers, builds in a scrubbed sandbox, deploys to Cloudflare Edge, and posts PR preview comments.
          </p>
        </div>
        <button
          type="button"
          onClick={() => void loadAll()}
          className="inline-flex items-center gap-1.5 rounded-lg border border-[#27272a] bg-[#050506] px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-red-500/50 hover:text-white"
        >
          <RefreshCw className="h-3 w-3" />
          Refresh
        </button>
      </div>

      {/* Trigger Build & Deploy Bar */}
      <form
        onSubmit={handleTriggerBuild}
        className="grid grid-cols-1 gap-3 rounded-lg border border-[#27272a] bg-[#050506] p-3.5 md:grid-cols-12"
      >
        <div className="md:col-span-3">
          <label className="mb-1 block font-mono text-[10px] uppercase tracking-wider text-zinc-400">
            Branch
          </label>
          <input
            data-testid="build-branch-input"
            value={branch}
            onChange={(e) => setBranch(e.target.value)}
            placeholder="main"
            className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none"
          />
        </div>
        <div className="md:col-span-2">
          <label className="mb-1 block font-mono text-[10px] uppercase tracking-wider text-zinc-400">
            PR # (optional)
          </label>
          <input
            data-testid="build-pr-input"
            type="number"
            min={0}
            value={prNumber}
            onChange={(e) => setPrNumber(e.target.value)}
            placeholder="e.g. 42"
            className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none"
          />
        </div>
        <div className="md:col-span-4">
          <label className="mb-1 block font-mono text-[10px] uppercase tracking-wider text-zinc-400">
            Repo URL Override (optional)
          </label>
          <input
            data-testid="build-repo-input"
            value={repoOverride}
            disabled={inlineStarter}
            onChange={(e) => setRepoOverride(e.target.value)}
            placeholder="Connected Git repo or inline starter"
            className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-3 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none disabled:opacity-50"
          />
          <label className="mt-1.5 inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-zinc-400">
            <input
              type="checkbox"
              data-testid="build-inline-starter"
              checked={inlineStarter}
              onChange={(e) => setInlineStarter(e.target.checked)}
              className="h-3 w-3 accent-red-600"
            />
            Use inline starter workspace
          </label>
        </div>
        <div className="flex items-end md:col-span-3">
          <button
            type="submit"
            data-testid="trigger-build-btn"
            disabled={!canDeploy || triggering}
            className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-red-600 px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:cursor-not-allowed disabled:opacity-50"
          >
            <Play className="h-3.5 w-3.5" />
            {triggering ? "Starting..." : "Run Build & Deploy"}
          </button>
        </div>
      </form>

      {/* Main Split: Build Configuration + Live Build Terminal */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        {/* Build Configuration Card */}
        <form
          onSubmit={handleSaveConfig}
          data-testid="build-config-card"
          className="space-y-3 rounded-lg border border-[#27272a] bg-[#050506] p-4 lg:col-span-5"
        >
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-xs font-semibold text-white">
              <Settings2 className="h-3.5 w-3.5 text-red-500" />
              Build Configuration
            </div>
            <ActionButton
              type="submit"
              size="sm"
              disabled={!canDeploy || savingConfig || !config}
              data-testid="save-build-config-btn"
            >
              <Save className="h-3 w-3" />
              {savingConfig ? "Saving..." : "Save"}
            </ActionButton>
          </div>

          {config && (
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <div>
                <label className="mb-1 block font-mono text-[10px] uppercase text-zinc-400">
                  Framework
                </label>
                <select
                  data-testid="build-config-framework"
                  value={config.framework}
                  onChange={(e) => setConfig({ ...config, framework: e.target.value })}
                  className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 text-xs text-white focus:border-red-500 focus:outline-none"
                >
                  {FRAMEWORKS.map((f) => (
                    <option key={f.value} value={f.value}>
                      {f.label}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="mb-1 block font-mono text-[10px] uppercase text-zinc-400">
                  Root Directory
                </label>
                <input
                  data-testid="build-config-root"
                  value={config.root_directory}
                  onChange={(e) => setConfig({ ...config, root_directory: e.target.value })}
                  placeholder="(repo root)"
                  className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block font-mono text-[10px] uppercase text-zinc-400">
                  Install Command
                </label>
                <input
                  data-testid="build-config-install"
                  value={config.install_command}
                  onChange={(e) => setConfig({ ...config, install_command: e.target.value })}
                  placeholder="npm ci"
                  className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block font-mono text-[10px] uppercase text-zinc-400">
                  Build Command
                </label>
                <input
                  data-testid="build-config-build"
                  value={config.build_command}
                  onChange={(e) => setConfig({ ...config, build_command: e.target.value })}
                  placeholder="npm run build"
                  className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block font-mono text-[10px] uppercase text-zinc-400">
                  Output Directory
                </label>
                <input
                  data-testid="build-config-output"
                  value={config.output_directory}
                  onChange={(e) => setConfig({ ...config, output_directory: e.target.value })}
                  placeholder="dist"
                  className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white placeholder-zinc-600 focus:border-red-500 focus:outline-none"
                />
              </div>
              <div className="flex items-end pb-1">
                <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
                  <input
                    type="checkbox"
                    data-testid="build-config-pr-comments"
                    checked={config.pr_comments_enabled}
                    onChange={(e) =>
                      setConfig({ ...config, pr_comments_enabled: e.target.checked })
                    }
                    className="h-3.5 w-3.5 accent-red-600"
                  />
                  PR Preview Comments
                </label>
              </div>
            </div>
          )}

          {/* Recent Build Runs */}
          <div className="border-t border-[#27272a] pt-3">
            <div className="mb-2 font-mono text-[10px] uppercase tracking-wider text-zinc-400">
              Recent Build Runs ({builds.length})
            </div>
            {builds.length === 0 ? (
              <p className="text-xs text-zinc-500">
                No build runs yet. Click <span className="text-zinc-200">Run Build &amp; Deploy</span> above to stream a live build.
              </p>
            ) : (
              <div className="max-h-48 space-y-1.5 overflow-y-auto pr-1">
                {builds.map((b) => {
                  const active = selectedBuild?.id === b.id;
                  return (
                    <button
                      key={b.id}
                      type="button"
                      data-testid="build-run-row"
                      onClick={() => void openBuild(b)}
                      className={
                        "flex w-full items-center justify-between rounded-lg border px-2.5 py-2 text-left text-xs transition " +
                        (active
                          ? "border-red-500/60 bg-red-500/10 text-white"
                          : "border-[#27272a] bg-[#0a0a0c] text-zinc-300 hover:border-zinc-700")
                      }
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5 font-mono text-[11px]">
                          <GitBranch className="h-3 w-3 shrink-0 text-red-400" />
                          <span className="truncate font-medium text-white">{b.branch}</span>
                          {b.pr_number ? (
                            <span className="inline-flex items-center gap-0.5 rounded bg-red-500/15 px-1 text-[10px] text-red-300">
                              <GitPullRequest className="h-2.5 w-2.5" />#{b.pr_number}
                            </span>
                          ) : null}
                        </div>
                        <div className="mt-0.5 flex items-center gap-2 font-mono text-[10px] text-zinc-500">
                          <span>{b.framework}</span>
                          <span>·</span>
                          <span className="inline-flex items-center gap-0.5">
                            <Clock className="h-2.5 w-2.5" />
                            {formatDuration(b.duration_ms)}
                          </span>
                        </div>
                      </div>
                      <span
                        className={
                          "rounded px-1.5 py-0.5 font-mono text-[10px] uppercase " +
                          (b.status === "succeeded"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : b.status === "failed"
                            ? "bg-red-500/20 text-red-300"
                            : "bg-red-500/15 text-red-200")
                        }
                      >
                        {b.status}
                      </span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </form>

        {/* Live Build Log Terminal (SSE) */}
        <div className="flex flex-col rounded-lg border border-[#27272a] bg-[#050506] lg:col-span-7">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[#27272a] px-4 py-2.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono text-xs font-semibold text-white">
                {selectedBuild ? selectedBuild.id : "Build Log Terminal"}
              </span>
              {selectedBuild && statusPill(selectedBuild.status, streaming)}
              {selectedBuild && (
                <span
                  data-testid="build-framework-chip"
                  className="rounded border border-[#27272a] bg-[#0a0a0c] px-2 py-0.5 font-mono text-[10px] text-zinc-300"
                >
                  {selectedBuild.framework}
                </span>
              )}
              {selectedBuild && selectedBuild.duration_ms > 0 && (
                <span className="font-mono text-[10px] text-zinc-400">
                  {formatDuration(selectedBuild.duration_ms)}
                </span>
              )}
            </div>
            {selectedBuild?.preview_url && (
              <a
                href={selectedBuild.preview_url}
                target="_blank"
                rel="noreferrer"
                data-testid="build-preview-url"
                className="inline-flex items-center gap-1.5 rounded-md border border-red-500/40 bg-red-600/15 px-2.5 py-1 font-mono text-[11px] font-medium text-red-200 transition hover:bg-red-600/25"
              >
                Open Preview URL
                <ExternalLink className="h-3 w-3" />
              </a>
            )}
          </div>

          <div
            ref={termRef}
            data-testid="build-log-terminal"
            className="h-72 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed text-zinc-200"
          >
            {!selectedBuild ? (
              <div className="flex h-full items-center justify-center text-zinc-500">
                Select a build run or trigger a new build to stream live SSE logs.
              </div>
            ) : logs.length === 0 ? (
              <div className="text-zinc-500">Waiting for build output...</div>
            ) : (
              logs.map((entry) => (
                <div key={entry.seq} className="flex items-start gap-2 py-0.5">
                  <span className="w-6 shrink-0 select-none text-right text-zinc-600">
                    {entry.seq}
                  </span>
                  <span
                    className={
                      "shrink-0 rounded border px-1.5 py-0 text-[10px] uppercase " +
                      stepTagClass(entry.step)
                    }
                  >
                    {entry.step}
                  </span>
                  <span
                    className={
                      "break-all " +
                      (entry.stream === "stderr"
                        ? "text-red-400"
                        : entry.stream === "system"
                        ? "text-zinc-400"
                        : "text-zinc-100")
                    }
                  >
                    {entry.line}
                  </span>
                </div>
              ))
            )}
          </div>
        </div>
      </div>
    </section>
  );
}
