"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  Check,
  Copy,
  ExternalLink,
  GitBranch,
  GitCommit,
  Github,
  KeyRound,
  Play,
  RefreshCw,
  Trash2,
  Webhook,
} from "lucide-react";
import type {
  Deployment,
  GitConnection,
  GitHubWebhookDelivery,
  GitHubWebhookDeliveryStatus,
} from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, ErrorBanner } from "@/components/ui";

function formatRelativeTime(iso?: string): string {
  if (!iso) return "—";
  const diff = Math.max(0, Date.now() - new Date(iso).getTime());
  const s = Math.floor(diff / 1000);
  if (s < 60) return s + "s ago";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m ago";
  const h = Math.floor(m / 60);
  if (h < 24) return h + "h ago";
  return Math.floor(h / 24) + "d ago";
}

function deliveryStatusStyle(status: GitHubWebhookDeliveryStatus): string {
  switch (status) {
    case "processed":
      return "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
    case "ping":
      return "border-sky-500/30 bg-sky-500/10 text-sky-300";
    case "quota_exceeded":
    case "failed":
      return "border-red-500/40 bg-red-500/15 text-red-300";
    default:
      return "border-zinc-700 bg-zinc-900 text-zinc-400";
  }
}

export function GitAutoDeployPanel({
  projectId,
  canDeploy,
  onDeploymentCreated,
}: {
  projectId: string;
  canDeploy: boolean;
  onDeploymentCreated?: (dep?: Deployment) => void;
}) {
  const { notify, handleError } = useConsole();

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [connected, setConnected] = useState(false);
  const [connection, setConnection] = useState<GitConnection | null>(null);
  const [webhookUrl, setWebhookUrl] = useState("");
  const [revealedSecret, setRevealedSecret] = useState<string | null>(null);
  const [deliveries, setDeliveries] = useState<GitHubWebhookDelivery[]>([]);

  // Form fields
  const [repoInput, setRepoInput] = useState("");
  const [prodBranch, setProdBranch] = useState("main");
  const [autoDeploy, setAutoDeploy] = useState(true);
  const [previewDeploys, setPreviewDeploys] = useState(true);
  const [saving, setSaving] = useState(false);
  const [rotating, setRotating] = useState(false);
  const [disconnecting, setDisconnecting] = useState(false);

  // Simulator fields
  const [simBranch, setSimBranch] = useState("main");
  const [simMessage, setSimMessage] = useState("");
  const [simulating, setSimulating] = useState(false);

  // Copy feedback
  const [copiedField, setCopiedField] = useState<"url" | "secret" | null>(null);

  const load = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const [gitResp, delResp] = await Promise.all([
        apiClient.getGitConnection(projectId),
        apiClient.listGitWebhookDeliveries(projectId, 25).catch(() => ({ deliveries: [], count: 0 })),
      ]);
      setConnected(gitResp.connected);
      setConnection(gitResp.connection);
      setWebhookUrl(gitResp.webhook_url || "");
      setDeliveries(delResp.deliveries || []);
      if (gitResp.connected && gitResp.connection) {
        const c = gitResp.connection;
        setRepoInput(c.repo_owner + "/" + c.repo_name);
        const branch = c.production_branch || c.default_branch || "main";
        setProdBranch(branch);
        setAutoDeploy(c.auto_deploy_enabled ?? c.auto_deploy);
        setPreviewDeploys(c.preview_deploys_enabled ?? c.pr_previews);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load Git Auto-Deploy settings");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  const copyText = async (field: "url" | "secret", value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedField(field);
      setTimeout(() => setCopiedField((cur) => (cur === field ? null : cur)), 1800);
    } catch {
      notify("Copy manually", "info", "Clipboard access is unavailable in this browser context");
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleaned = repoInput.trim().replace(/^https?:\/\/github\.com\//i, "").replace(/\.git$/i, "");
    const parts = cleaned.split("/").map((s) => s.trim()).filter(Boolean);
    if (parts.length !== 2) {
      notify("Invalid repository format", "error", "Enter owner/repo (for example, popdeployhq/edge-api)");
      return;
    }
    setSaving(true);
    try {
      const res = await apiClient.saveGitConnection(projectId, {
        provider: "github",
        repo_owner: parts[0],
        repo_name: parts[1],
        production_branch: prodBranch.trim() || "main",
        auto_deploy_enabled: autoDeploy,
        preview_deploys_enabled: previewDeploys,
      });
      setConnected(res.connected);
      setConnection(res.connection);
      setWebhookUrl(res.webhook_url);
      if (res.webhook_secret) {
        setRevealedSecret(res.webhook_secret);
      }
      setSimBranch(prodBranch.trim() || "main");
      notify(
        connected ? "GitHub settings updated" : "GitHub repository connected",
        "success",
        parts[0] + "/" + parts[1] + " (" + (prodBranch.trim() || "main") + ")"
      );
      onDeploymentCreated?.();
    } catch (err) {
      handleError(err, "Failed to save GitHub connection");
    } finally {
      setSaving(false);
    }
  };

  const handleRotateSecret = async () => {
    setRotating(true);
    try {
      const res = await apiClient.rotateGitWebhookSecret(projectId);
      setConnection(res.connection);
      setWebhookUrl(res.webhook_url);
      if (res.webhook_secret) {
        setRevealedSecret(res.webhook_secret);
      }
      notify("Webhook secret rotated", "success", "Update the Secret field in your GitHub repository webhook settings");
    } catch (err) {
      handleError(err, "Failed to rotate webhook secret");
    } finally {
      setRotating(false);
    }
  };

  const handleDisconnect = async () => {
    setDisconnecting(true);
    try {
      await apiClient.deleteGitConnection(projectId);
      setConnected(false);
      setConnection(null);
      setRevealedSecret(null);
      setRepoInput("");
      notify("Repository disconnected", "info", "Inbound GitHub webhooks will no longer trigger deployments");
      onDeploymentCreated?.();
    } catch (err) {
      handleError(err, "Failed to disconnect repository");
    } finally {
      setDisconnecting(false);
    }
  };

  const handleSimulatePush = async (e: React.FormEvent) => {
    e.preventDefault();
    setSimulating(true);
    try {
      const branchToPush = simBranch.trim() || prodBranch || "main";
      const res = await apiClient.testGitWebhook(projectId, {
        branch: branchToPush,
        commit_message: simMessage.trim() || undefined,
      });
      if (res.delivery) {
        setDeliveries((prev) => [res.delivery!, ...prev.filter((d) => d.id !== res.delivery!.id)]);
      } else {
        const delResp = await apiClient.listGitWebhookDeliveries(projectId, 25);
        setDeliveries(delResp.deliveries || []);
      }
      if (res.deployment) {
        notify(
          res.deployment.is_preview ? "Branch preview deployed" : "Production auto-deploy triggered",
          "success",
          branchToPush + " -> " + res.deployment.preview_url
        );
        onDeploymentCreated?.(res.deployment);
      } else {
        notify("Webhook event processed (" + res.status + ")", "info", res.reason || "No deployment triggered");
      }
      setSimMessage("");
    } catch (err) {
      handleError(err, "Simulated push failed");
    } finally {
      setSimulating(false);
    }
  };

  if (error) return <ErrorBanner message={error} onRetry={load} />;
  if (loading) return <div className="h-48 animate-pulse rounded-xl border border-[#27272a] bg-[#111113]" />;

  const maskedSecret = connection?.webhook_secret_masked || connection?.webhook_secret_prefix || "whsec_••••••••";

  return (
    <div data-testid="git-autodeploy-panel" className="space-y-6">
      <div className="grid gap-6 lg:grid-cols-2">
        {/* Left: Connect GitHub Repository */}
        <div className="rounded-xl border border-[#27272a] bg-[#09090B] p-5">
          <div className="flex items-start justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <div className="flex h-9 w-9 items-center justify-center rounded-lg border border-red-500/30 bg-red-500/10 text-red-400">
                <Github className="h-4 w-4" />
              </div>
              <div>
                <h2 className="text-sm font-semibold text-white">GitHub Auto-Deploy</h2>
                <p className="text-xs text-zinc-400">
                  Push to production or feature branches to deploy automatically to Cloudflare Edge.
                </p>
              </div>
            </div>
            {connected && (
              <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 font-mono text-[11px] text-emerald-300">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                Connected
              </span>
            )}
          </div>

          <form onSubmit={handleSave} className="mt-5 space-y-4 text-xs">
            <div>
              <label htmlFor="git-repo-input" className="mb-1.5 block font-medium text-zinc-300">
                GitHub Repository <span className="font-normal text-zinc-500">(owner/repo)</span>
              </label>
              <input
                id="git-repo-input"
                data-testid="git-repo-input"
                type="text"
                required
                value={repoInput}
                onChange={(e) => setRepoInput(e.target.value)}
                placeholder="popdeployhq/edge-api"
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
              />
            </div>

            <div>
              <label htmlFor="git-prod-branch" className="mb-1.5 block font-medium text-zinc-300">
                Production Branch
              </label>
              <input
                id="git-prod-branch"
                data-testid="git-prod-branch"
                type="text"
                required
                value={prodBranch}
                onChange={(e) => setProdBranch(e.target.value)}
                placeholder="main"
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
              />
            </div>

            <div className="space-y-2.5 rounded-lg border border-[#27272a] bg-[#111113] p-3.5">
              <label className="flex cursor-pointer items-center justify-between gap-3">
                <div>
                  <span className="block font-medium text-zinc-100">Auto-deploy on git push</span>
                  <span className="text-[11px] text-zinc-500">
                    Automatically trigger a production deployment when commits land on {prodBranch || "main"}.
                  </span>
                </div>
                <input
                  type="checkbox"
                  checked={autoDeploy}
                  onChange={(e) => setAutoDeploy(e.target.checked)}
                  className="h-4 w-4 accent-red-600"
                />
              </label>
              <div className="border-t border-[#27272a]" />
              <label className="flex cursor-pointer items-center justify-between gap-3">
                <div>
                  <span className="block font-medium text-zinc-100">Branch Preview URLs</span>
                  <span className="text-[11px] text-zinc-500">
                    Every non-production branch push gets an isolated preview URL on Cloudflare Workers.
                  </span>
                </div>
                <input
                  type="checkbox"
                  checked={previewDeploys}
                  onChange={(e) => setPreviewDeploys(e.target.checked)}
                  className="h-4 w-4 accent-red-600"
                />
              </label>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
              <ActionButton
                type="submit"
                loading={saving}
                disabled={!canDeploy}
                data-testid="git-connect-btn"
              >
                <Github className="h-3.5 w-3.5" />
                {connected ? "Save Git Settings" : "Connect GitHub Repo"}
              </ActionButton>

              {connected && (
                <ActionButton
                  type="button"
                  variant="secondary"
                  loading={disconnecting}
                  disabled={!canDeploy}
                  onClick={handleDisconnect}
                  data-testid="git-disconnect-btn"
                >
                  <Trash2 className="h-3.5 w-3.5 text-red-400" />
                  Disconnect
                </ActionButton>
              )}
            </div>
          </form>
        </div>

        {/* Right: Webhook Setup & Simulate Git Push */}
        <div className="space-y-6">
          <div className="rounded-xl border border-[#27272a] bg-[#09090B] p-5">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Webhook className="h-4 w-4 text-red-400" />
                <h2 className="text-sm font-semibold text-white">GitHub Webhook Setup</h2>
              </div>
              {connected && (
                <ActionButton
                  type="button"
                  size="sm"
                  variant="secondary"
                  loading={rotating}
                  disabled={!canDeploy}
                  onClick={handleRotateSecret}
                  data-testid="git-rotate-secret-btn"
                >
                  <KeyRound className="h-3 w-3" />
                  Rotate Secret
                </ActionButton>
              )}
            </div>
            <p className="mt-1 text-xs text-zinc-400">
              In GitHub, open <span className="font-mono text-zinc-300">Settings → Webhooks → Add webhook</span> and paste these values:
            </p>

            <div className="mt-4 space-y-3 text-xs">
              <div>
                <span className="mb-1 block text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                  Payload URL
                </span>
                <div className="flex items-center gap-2">
                  <code
                    data-testid="git-webhook-url"
                    className="flex-1 truncate rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-[11px] text-zinc-100"
                  >
                    {webhookUrl || "Connect a repository to generate webhook URL"}
                  </code>
                  {webhookUrl && (
                    <button
                      type="button"
                      onClick={() => copyText("url", webhookUrl)}
                      className="inline-flex items-center gap-1 rounded-lg border border-[#27272a] bg-[#111113] px-2.5 py-2 text-[11px] text-zinc-200 transition hover:border-red-500/50 hover:text-white"
                    >
                      {copiedField === "url" ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                      {copiedField === "url" ? "Copied" : "Copy"}
                    </button>
                  )}
                </div>
              </div>

              <div>
                <span className="mb-1 block text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                  Webhook Secret {revealedSecret ? "(shown once — copy now)" : "(encrypted at rest)"}
                </span>
                <div className="flex items-center gap-2">
                  <code
                    data-testid="git-webhook-secret"
                    className={
                      "flex-1 truncate rounded-lg border px-3 py-2 font-mono text-[11px] " +
                      (revealedSecret
                        ? "border-red-500/50 bg-red-950/30 text-red-200"
                        : "border-[#27272a] bg-black text-zinc-400")
                    }
                  >
                    {connected ? revealedSecret || maskedSecret : "Generated automatically on connect"}
                  </code>
                  {revealedSecret && (
                    <button
                      type="button"
                      onClick={() => copyText("secret", revealedSecret)}
                      className="inline-flex items-center gap-1 rounded-lg border border-red-500/40 bg-red-500/15 px-2.5 py-2 text-[11px] text-red-200 transition hover:bg-red-500/25"
                    >
                      {copiedField === "secret" ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                      {copiedField === "secret" ? "Copied" : "Copy"}
                    </button>
                  )}
                </div>
              </div>

              <div className="grid grid-cols-2 gap-2 pt-1 text-[11px]">
                <div className="rounded-lg border border-[#27272a] bg-[#111113] px-3 py-2">
                  <span className="text-zinc-500">Content type</span>
                  <span className="mt-0.5 block font-mono text-zinc-200">application/json</span>
                </div>
                <div className="rounded-lg border border-[#27272a] bg-[#111113] px-3 py-2">
                  <span className="text-zinc-500">Events</span>
                  <span className="mt-0.5 block font-mono text-zinc-200">Just the push event</span>
                </div>
              </div>
            </div>
          </div>

          {/* Simulate Git Push */}
          {connected && (
            <div className="rounded-xl border border-[#27272a] bg-[#09090B] p-5">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Play className="h-4 w-4 text-red-400" />
                  <h2 className="text-sm font-semibold text-white">Simulate Git Push</h2>
                </div>
                <div className="flex items-center gap-1.5 text-[11px]">
                  <button
                    type="button"
                    onClick={() => setSimBranch(prodBranch || "main")}
                    className="rounded border border-[#27272a] bg-[#111113] px-2 py-0.5 font-mono text-zinc-300 hover:border-red-500/50 hover:text-white"
                  >
                    {prodBranch || "main"}
                  </button>
                  <button
                    type="button"
                    onClick={() => setSimBranch("feat/new-ui")}
                    className="rounded border border-[#27272a] bg-[#111113] px-2 py-0.5 font-mono text-zinc-300 hover:border-red-500/50 hover:text-white"
                  >
                    feat/new-ui
                  </button>
                </div>
              </div>
              <p className="mt-1 text-xs text-zinc-400">
                Test the full webhook pipeline right from the Console—push to <span className="font-mono text-zinc-200">{prodBranch || "main"}</span> for production or any other branch for a preview URL.
              </p>

              <form onSubmit={handleSimulatePush} className="mt-3.5 grid gap-3 text-xs sm:grid-cols-2">
                <div>
                  <label htmlFor="git-sim-branch" className="mb-1 block text-[11px] text-zinc-400">
                    Branch
                  </label>
                  <input
                    id="git-sim-branch"
                    data-testid="git-sim-branch"
                    type="text"
                    value={simBranch}
                    onChange={(e) => setSimBranch(e.target.value)}
                    placeholder="main or feat/new-ui"
                    className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-white focus:border-red-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label htmlFor="git-sim-msg" className="mb-1 block text-[11px] text-zinc-400">
                    Commit Message <span className="text-zinc-600">(optional)</span>
                  </label>
                  <input
                    id="git-sim-msg"
                    data-testid="git-sim-msg"
                    type="text"
                    value={simMessage}
                    onChange={(e) => setSimMessage(e.target.value)}
                    placeholder="feat: update landing hero"
                    className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                  />
                </div>
                <div className="sm:col-span-2 flex justify-end">
                  <ActionButton
                    type="submit"
                    loading={simulating}
                    disabled={!canDeploy}
                    data-testid="git-sim-push-btn"
                  >
                    <Play className="h-3.5 w-3.5" />
                    Simulate Git Push
                  </ActionButton>
                </div>
              </form>
            </div>
          )}
        </div>
      </div>

      {/* Recent Webhook Deliveries */}
      <div data-testid="git-deliveries-list" className="rounded-xl border border-[#27272a] bg-[#09090B] p-5">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-white">Recent Webhook Deliveries</h2>
            <p className="text-xs text-zinc-400">
              Latest inbound GitHub webhook events, deduplicated by delivery ID.
            </p>
          </div>
          <ActionButton type="button" size="sm" variant="secondary" onClick={load}>
            <RefreshCw className="h-3 w-3" />
            Refresh
          </ActionButton>
        </div>

        {deliveries.length === 0 ? (
          <div className="mt-4 rounded-lg border border-dashed border-[#27272a] bg-black/50 p-6 text-center text-xs text-zinc-500">
            No webhook deliveries recorded yet. Connect your repository and click <span className="text-zinc-300">Simulate Git Push</span> or push a commit on GitHub.
          </div>
        ) : (
          <div className="mt-4 divide-y divide-[#27272a] overflow-hidden rounded-lg border border-[#27272a] bg-[#111113]">
            {deliveries.map((del) => (
              <div
                key={del.id}
                data-testid="git-delivery-row"
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-xs"
              >
                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={
                        "inline-flex items-center rounded border px-1.5 py-0.5 font-mono text-[10px] uppercase " +
                        deliveryStatusStyle(del.status)
                      }
                    >
                      {del.status}
                    </span>
                    <span className="font-mono text-[11px] text-zinc-300">{del.event_type}</span>
                    {del.branch && (
                      <span className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-black px-2 py-0.5 font-mono text-[11px] text-zinc-200">
                        <GitBranch className="h-3 w-3 text-red-400" />
                        {del.branch}
                      </span>
                    )}
                    {del.commit_sha && (
                      <span className="inline-flex items-center gap-1 font-mono text-[11px] text-zinc-500">
                        <GitCommit className="h-3 w-3" />
                        {del.commit_sha.slice(0, 7)}
                      </span>
                    )}
                  </div>
                  {(del.commit_message || del.error_message) && (
                    <p className="truncate text-zinc-400">
                      {del.error_message ? del.error_message : del.commit_message}
                    </p>
                  )}
                </div>

                <div className="flex items-center gap-3">
                  {del.preview_url && (
                    <a
                      href={del.preview_url}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-black px-2 py-1 font-mono text-[10px] text-zinc-200 hover:border-red-500/50 hover:text-red-300"
                    >
                      <span className="max-w-[180px] truncate">{del.preview_url.replace("https://", "")}</span>
                      <ExternalLink className="h-3 w-3 shrink-0 text-red-400" />
                    </a>
                  )}
                  <span className="font-mono text-[11px] text-zinc-500">{formatRelativeTime(del.created_at)}</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
