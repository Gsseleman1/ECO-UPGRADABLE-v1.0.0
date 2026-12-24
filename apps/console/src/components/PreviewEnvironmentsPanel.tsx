"use client";

import { useCallback, useEffect, useState } from "react";
import type { Deployment } from "@eco/shared-types";
import { GitPullRequest, ExternalLink, Archive } from "lucide-react";
import { apiClient } from "@/lib/api";
import { StatusPill, EmptyState, ErrorBanner } from "./ui";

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

export function PreviewEnvironmentsPanel({ projectId }: { projectId: string }) {
  const [previews, setPreviews] = useState<Deployment[]>([]);
  const [counts, setCounts] = useState({ active: 0, archived: 0 });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiClient.listPreviews(projectId);
      setPreviews(res.previews || []);
      setCounts({ active: res.active_count, archived: res.archived_count });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load preview environments");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  if (error) return <ErrorBanner message={error} onRetry={load} />;
  if (loading) return <div className="h-32 animate-pulse rounded-xl bg-zinc-900/60" />;
  if (previews.length === 0) {
    return (
      <EmptyState
        title="No PR preview environments yet"
        description="Connect a Git repository in Settings and open a Pull Request (or click Simulate PR Preview) to spin up an isolated preview URL."
      />
    );
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-3 text-xs text-zinc-400">
        <span>Active previews: <strong className="text-red-400">{counts.active}</strong></span>
        <span>·</span>
        <span>Archived: <strong className="text-zinc-300">{counts.archived}</strong></span>
      </div>
      <div className="grid gap-3">
        {previews.map((p) => {
          const isArchived = p.status === "archived" || !!p.archived_at;
          return (
            <div
              key={p.id}
              className={"rounded-xl border p-4 transition-colors " + (isArchived ? "border-[#27272a] bg-[#0e0e10] opacity-75" : "border-[#27272a] bg-[#111113]")}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span className="inline-flex items-center gap-1 rounded-md border border-red-500/30 bg-red-500/10 px-2 py-0.5 font-mono text-xs font-medium text-red-300">
                    <GitPullRequest className="h-3 w-3" />
                    {p.pr_number ? "PR #" + p.pr_number : "Branch Preview"}
                  </span>
                  <span className="font-mono text-xs text-zinc-200">{p.branch}</span>
                  <StatusPill status={isArchived ? "paused" : p.status} />
                </div>
                <span className="text-[11px] text-zinc-500">
                  {isArchived && p.archived_at ? (
                    <span className="inline-flex items-center gap-1"><Archive className="h-3 w-3" /> archived {formatRelativeTime(p.archived_at)}</span>
                  ) : (
                    formatRelativeTime(p.created_at)
                  )}
                </span>
              </div>
              <p className="mt-1.5 text-xs text-zinc-400">{p.commit_message || "Pull request preview deployment"}</p>
              <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                <a
                  href={p.preview_url}
                  target="_blank"
                  rel="noreferrer"
                  className={"inline-flex items-center gap-1.5 font-mono text-[11px] " + (isArchived ? "text-zinc-500 line-through" : "text-red-400 hover:underline")}
                >
                  {p.preview_url}
                  <ExternalLink className="h-3 w-3" />
                </a>
                <span className="font-mono text-[11px] text-zinc-500">commit {p.commit_sha.slice(0, 7)}</span>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
