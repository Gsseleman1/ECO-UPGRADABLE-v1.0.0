"use client";

import { useCallback, useEffect, useState } from "react";
import type { GitConnectionResponse, GitProvider } from "@eco/shared-types";
import { GitBranch, Copy, Check, Unlink, Play, Save } from "lucide-react";
import { apiClient } from "@/lib/api";
import { ActionButton, StatusPill, ErrorBanner } from "./ui";
import { useConsole } from "./ConsoleProvider";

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

export function GitIntegrationCard({ projectId, canAdmin }: { projectId: string; canAdmin: boolean }) {
  const { notify } = useConsole();
  const [data, setData] = useState<GitConnectionResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [provider, setProvider] = useState<GitProvider>("github");
  const [owner, setOwner] = useState("acme-cloud");
  const [repo, setRepo] = useState("edge-commerce-api");
  const [branch, setBranch] = useState("main");
  const [autoDeploy, setAutoDeploy] = useState(true);
  const [prPreviews, setPrPreviews] = useState(true);
  const [saving, setSaving] = useState(false);
  const [lastSecret, setLastSecret] = useState<string | null>(null);
  const [copiedUrl, setCopiedUrl] = useState(false);
  const [simulating, setSimulating] = useState(false);

  const load = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiClient.getGitConnection(projectId);
      setData(res);
      if (res.connection) {
        setProvider(res.connection.provider);
        setOwner(res.connection.repo_owner);
        setRepo(res.connection.repo_name);
        setBranch(res.connection.default_branch);
        setAutoDeploy(res.connection.auto_deploy);
        setPrPreviews(res.connection.pr_previews);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load Git integration");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const res = await apiClient.saveGitConnection(projectId, {
        provider,
        repo_owner: owner,
        repo_name: repo,
        default_branch: branch,
        auto_deploy: autoDeploy,
        pr_previews: prPreviews,
      });
      setData(res);
      if (res.webhook_secret) setLastSecret(res.webhook_secret);
      notify("Git repository connected", "success", owner + "/" + repo);
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to save Git connection", "error");
    } finally {
      setSaving(false);
    }
  };

  const handleDisconnect = async () => {
    try {
      await apiClient.deleteGitConnection(projectId);
      setLastSecret(null);
      notify("Git repository disconnected", "success");
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to disconnect", "error");
    }
  };

  const handleSimulatePR = async () => {
    setSimulating(true);
    try {
      const prNum = Math.floor(40 + Math.random() * 60);
      await apiClient.simulateGitPRWebhook(projectId, prNum, "opened", lastSecret || undefined);
      notify("Simulated PR #" + prNum + " preview created", "success", "Check Deployments -> Preview Environments");
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Simulate PR failed (save repo first to capture webhook secret in Live mode)", "error");
    } finally {
      setSimulating(false);
    }
  };

  const copyWebhook = async () => {
    if (!data?.webhook_url) return;
    try {
      await navigator.clipboard.writeText(data.webhook_url);
      setCopiedUrl(true);
      notify("Webhook path copied", "success");
      setTimeout(() => setCopiedUrl(false), 1600);
    } catch {
      notify("Clipboard unavailable", "error");
    }
  };

  return (
    <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
            <GitBranch className="h-4 w-4 text-emerald-400" />
            Git Integration &amp; PR Previews
          </h2>
          <p className="mt-0.5 text-xs text-zinc-400">
            Connect GitHub, GitLab, or Cursor Origin for auto-deployments on push and isolated PR preview URLs.
          </p>
        </div>
        {data?.connected ? (
          <StatusPill status="ready" />
        ) : (
          <StatusPill status="paused" />
        )}
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <div className="h-20 animate-pulse rounded-lg bg-zinc-900/60" />
      ) : (
        <>
          {data?.webhook_url && (
            <div className="flex flex-wrap items-center gap-2 rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-xs">
              <span className="text-zinc-500">Webhook receiver:</span>
              <code className="flex-1 font-mono text-[11px] text-zinc-200">{data.webhook_url}</code>
              {data.connection?.webhook_secret_prefix && (
                <span className="font-mono text-[11px] text-zinc-500">Secret: {data.connection.webhook_secret_prefix}</span>
              )}
              <ActionButton variant="ghost" onClick={copyWebhook}>
                {copiedUrl ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                Copy
              </ActionButton>
            </div>
          )}

          {lastSecret && (
            <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
              Webhook signing secret (shown once): <code className="font-mono">{lastSecret}</code>
            </div>
          )}

          <form onSubmit={handleSave} className="grid gap-3 sm:grid-cols-4 text-xs">
            <div>
              <label className="mb-1 block font-medium text-zinc-400">Provider</label>
              <select
                value={provider}
                disabled={!canAdmin}
                onChange={(e) => setProvider(e.target.value as GitProvider)}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-emerald-500 focus:outline-none"
              >
                <option value="github">GitHub</option>
                <option value="gitlab">GitLab</option>
                <option value="origin">Cursor Origin</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-400">Repo owner</label>
              <input
                value={owner}
                disabled={!canAdmin}
                onChange={(e) => setOwner(e.target.value)}
                required
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-400">Repo name</label>
              <input
                value={repo}
                disabled={!canAdmin}
                onChange={(e) => setRepo(e.target.value)}
                required
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-400">Default branch</label>
              <input
                value={branch}
                disabled={!canAdmin}
                onChange={(e) => setBranch(e.target.value)}
                required
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>
            <div className="sm:col-span-4 flex flex-wrap items-center justify-between gap-3 pt-1">
              <div className="flex flex-wrap items-center gap-4 text-zinc-300">
                <label className="flex items-center gap-2">
                  <input type="checkbox" disabled={!canAdmin} checked={autoDeploy} onChange={(e) => setAutoDeploy(e.target.checked)} className="h-3.5 w-3.5 accent-emerald-500" />
                  Auto-deploy pushes to default branch
                </label>
                <label className="flex items-center gap-2">
                  <input type="checkbox" disabled={!canAdmin} checked={prPreviews} onChange={(e) => setPrPreviews(e.target.checked)} className="h-3.5 w-3.5 accent-emerald-500" />
                  Create PR preview environments
                </label>
                {data?.connection?.last_sync_at && (
                  <span className="text-[11px] text-zinc-500">Last sync {formatRelativeTime(data.connection.last_sync_at)}</span>
                )}
              </div>
              <div className="flex items-center gap-2">
                {data?.connected && (
                  <>
                    <ActionButton type="button" variant="secondary" loading={simulating} onClick={handleSimulatePR}>
                      <Play className="h-3.5 w-3.5" /> Simulate PR Preview
                    </ActionButton>
                    {canAdmin && (
                      <ActionButton type="button" variant="ghost" onClick={handleDisconnect}>
                        <Unlink className="h-3.5 w-3.5 text-rose-400" /> Disconnect
                      </ActionButton>
                    )}
                  </>
                )}
                {canAdmin && (
                  <ActionButton type="submit" loading={saving}>
                    <Save className="h-3.5 w-3.5" /> {data?.connected ? "Update Git" : "Connect Repo"}
                  </ActionButton>
                )}
              </div>
            </div>
          </form>
        </>
      )}
    </section>
  );
}
