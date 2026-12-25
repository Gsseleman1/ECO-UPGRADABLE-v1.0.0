"use client";

import { useCallback, useEffect, useState } from "react";
import type { APIToken, PATScope } from "@eco/shared-types";
import { KeyRound, Plus, Copy, Check, Trash2, ShieldAlert, Terminal } from "lucide-react";
import { apiClient } from "@/lib/api";
import { ActionButton, StatusPill, ErrorBanner, EmptyState } from "./ui";
import { useConsole } from "./ConsoleProvider";

const SCOPE_OPTIONS: { value: PATScope; label: string }[] = [
  { value: "*", label: "* (full access)" },
  { value: "read:projects", label: "read:projects" },
  { value: "write:deployments", label: "write:deployments" },
  { value: "write:databases", label: "write:databases" },
  { value: "write:storage", label: "write:storage" },
  { value: "write:env", label: "write:env" },
  { value: "admin:billing", label: "admin:billing" },
  { value: "admin:security", label: "admin:security" },
];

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

export function PersonalTokensCard() {
  const { notify } = useConsole();
  const [tokens, setTokens] = useState<APIToken[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [expiresDays, setExpiresDays] = useState("90");
  const [selectedScopes, setSelectedScopes] = useState<PATScope[]>(["*"]);
  const [creating, setCreating] = useState(false);
  const [revealed, setRevealed] = useState<{ name: string; plaintext: string } | null>(null);
  const [copied, setCopied] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await apiClient.listApiTokens();
      setTokens(res.tokens || []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load API tokens");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const toggleScope = (scope: PATScope) => {
    setSelectedScopes((prev) => {
      if (scope === "*") {
        return ["*"];
      }
      const withoutWildcard = prev.filter((s) => s !== "*");
      if (withoutWildcard.includes(scope)) {
        const next = withoutWildcard.filter((s) => s !== scope);
        return next.length > 0 ? next : ["*"];
      }
      return [...withoutWildcard, scope];
    });
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    setCreating(true);
    try {
      const days = Number(expiresDays) > 0 ? Number(expiresDays) : undefined;
      const res = await apiClient.createApiToken({
        name: name.trim(),
        expires_in_days: days,
        scopes: selectedScopes,
      });
      setRevealed({ name: res.token.name, plaintext: res.plaintext_token });
      setName("");
      setSelectedScopes(["*"]);
      notify("Personal access token created", "success", res.token.token_prefix);
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to create token", "error");
    } finally {
      setCreating(false);
    }
  };

  const handleRevoke = async (tok: APIToken) => {
    try {
      await apiClient.revokeApiToken(tok.id);
      notify("Token revoked", "success", tok.name);
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to revoke token", "error");
    }
  };

  const copyPlaintext = async () => {
    if (!revealed) return;
    try {
      await navigator.clipboard.writeText(revealed.plaintext);
      setCopied(true);
      notify("Token copied to clipboard", "success");
      setTimeout(() => setCopied(false), 1800);
    } catch {
      notify("Clipboard copy unavailable", "error");
    }
  };

  return (
    <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
            <KeyRound className="h-4 w-4 text-red-400" />
            Personal Access Tokens
          </h2>
          <p className="mt-0.5 text-xs text-zinc-400">
            Use scoped <code className="font-mono text-zinc-300">eco_pat_…</code> tokens for CI/CD and <code className="font-mono text-zinc-300">popdeploy</code>. Stored as SHA-256 hashes and shown once.
          </p>
        </div>
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {revealed && (
        <div className="rounded-lg border border-red-500/40 bg-red-500/10 p-3.5 text-xs space-y-2">
          <div className="flex items-center gap-2 font-medium text-red-300">
            <ShieldAlert className="h-4 w-4 shrink-0" />
            Copy your new token for &ldquo;{revealed.name}&rdquo; now — it will never be shown again.
          </div>
          <div className="flex items-center gap-2">
            <code className="flex-1 overflow-x-auto rounded bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-red-200 border border-red-500/20">
              {revealed.plaintext}
            </code>
            <ActionButton variant="secondary" onClick={copyPlaintext}>
              {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
              {copied ? "Copied" : "Copy"}
            </ActionButton>
            <ActionButton variant="ghost" onClick={() => setRevealed(null)}>
              Dismiss
            </ActionButton>
          </div>
        </div>
      )}

      <form onSubmit={handleCreate} className="space-y-3 text-xs">
        <div className="flex flex-wrap items-end gap-3">
          <div className="flex-1 min-w-[200px]">
            <label className="mb-1 block font-medium text-zinc-400">Token name</label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              placeholder="github-actions-prod"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="w-36">
            <label className="mb-1 block font-medium text-zinc-400">Expires (days)</label>
            <select
              value={expiresDays}
              onChange={(e) => setExpiresDays(e.target.value)}
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
            >
              <option value="30">30 days</option>
              <option value="90">90 days</option>
              <option value="365">365 days</option>
              <option value="0">No expiry</option>
            </select>
          </div>
          <ActionButton type="submit" loading={creating}>
            <Plus className="h-3.5 w-3.5" /> Create Token
          </ActionButton>
        </div>

        <div>
          <span className="mb-1.5 block font-medium text-zinc-400">Token scopes</span>
          <div className="flex flex-wrap gap-2">
            {SCOPE_OPTIONS.map((opt) => {
              const checked = selectedScopes.includes(opt.value);
              return (
                <label
                  key={opt.value}
                  className={
                    "inline-flex cursor-pointer items-center gap-1.5 rounded-md border px-2.5 py-1 font-mono text-[11px] transition-colors " +
                    (checked
                      ? "border-red-500/50 bg-red-500/15 text-red-200"
                      : "border-[#27272a] bg-zinc-950 text-zinc-400 hover:border-zinc-600")
                  }
                >
                  <input
                    type="checkbox"
                    checked={checked}
                    onChange={() => toggleScope(opt.value)}
                    className="h-3 w-3 accent-red-500"
                  />
                  {opt.label}
                </label>
              );
            })}
          </div>
        </div>
      </form>

      {loading ? (
        <div className="h-16 animate-pulse rounded-lg bg-zinc-900/60" />
      ) : tokens.length === 0 ? (
        <EmptyState title="No personal access tokens" description="Create a token above to authenticate CLI scripts or CI pipelines." />
      ) : (
        <div className="overflow-x-auto rounded-lg border border-[#27272a]">
          <table className="w-full text-left text-xs">
            <thead className="bg-zinc-950/60 text-[11px] uppercase tracking-wider text-zinc-500">
              <tr>
                <th className="px-3 py-2">Name</th>
                <th className="px-3 py-2">Prefix</th>
                <th className="px-3 py-2">Scopes</th>
                <th className="px-3 py-2">Status</th>
                <th className="px-3 py-2">Last Used</th>
                <th className="px-3 py-2 text-right">Action</th>
              </tr>
            </thead>
            <tbody>
              {tokens.map((t) => {
                const revoked = !!t.revoked_at;
                const scopes = t.scopes && t.scopes.length > 0 ? t.scopes : ["*"];
                return (
                  <tr key={t.id} className="border-t border-[#1c1c1f] text-zinc-300">
                    <td className="px-3 py-2 font-medium text-zinc-100">{t.name}</td>
                    <td className="px-3 py-2 font-mono text-[11px] text-zinc-400">{t.token_prefix}…</td>
                    <td className="px-3 py-2">
                      <div className="flex flex-wrap gap-1">
                        {scopes.map((sc) => (
                          <span
                            key={sc}
                            className="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300"
                          >
                            {sc}
                          </span>
                        ))}
                      </div>
                    </td>
                    <td className="px-3 py-2">
                      <StatusPill status={revoked ? "failed" : "active"} />
                    </td>
                    <td className="px-3 py-2 text-zinc-400">{t.last_used_at ? formatRelativeTime(t.last_used_at) : "Never"}</td>
                    <td className="px-3 py-2 text-right">
                      {!revoked && (
                        <button
                          type="button"
                          onClick={() => handleRevoke(t)}
                          className="inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] text-rose-400 hover:bg-rose-500/10"
                        >
                          <Trash2 className="h-3 w-3" /> Revoke
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {/* PopDeploy CLI Quickstart */}
      <div className="rounded-lg border border-[#27272a] bg-zinc-950/70 p-4 space-y-2.5 text-xs">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 font-semibold text-zinc-100">
            <Terminal className="h-3.5 w-3.5 text-red-400" />
            PopDeploy CLI Quickstart (<code className="font-mono text-[11px] text-red-300">@popdeploy/cli</code>)
          </div>
          <span className="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-400">
            popd_* tokens
          </span>
        </div>
        <p className="text-zinc-400">
          Authenticate once with a <code className="font-mono text-zinc-200">popd_...</code> Personal Access Token above, then inspect projects, pull env keys, and trigger deployments directly from your terminal:
        </p>
        <pre className="overflow-x-auto rounded-lg border border-[#27272a] bg-[#050506] p-3 font-mono text-[11px] leading-relaxed text-zinc-200">{`popdeploy login --api https://api.popdeploy.dev --token popd_your_token_here
popdeploy whoami
popdeploy projects
popdeploy env pull --project <project_id> --out .env.local
popdeploy deploy --project <project_id> --env production`}</pre>
      </div>
    </section>
  );
}
