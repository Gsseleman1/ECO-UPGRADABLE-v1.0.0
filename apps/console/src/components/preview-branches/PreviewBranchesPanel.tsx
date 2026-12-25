"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  Database,
  ExternalLink,
  GitBranch,
  GitCompare,
  Plus,
  RefreshCw,
  Trash2,
  Copy,
  Check,
  ShieldCheck,
} from "lucide-react";
import { useConsole } from "@/components/ConsoleProvider";
import {
  listPreviewDBBranches,
  createPreviewDBBranch,
  fetchPreviewBranchDiff,
  reseedPreviewDBBranch,
  destroyPreviewDBBranch,
  listPreviewBranchEvents,
  type PreviewDBBranch,
  type PreviewBranchSchemaDiff,
  type PreviewBranchEvent,
  type CreatePreviewDBBranchInput,
} from "@/lib/preview-branches-api";
import { CreatePreviewBranchModal } from "./CreatePreviewBranchModal";
import { SchemaDiffModal } from "./SchemaDiffModal";

function parseDiffSummary(raw: string): string {
  try {
    const parsed = JSON.parse(raw || "{}");
    return parsed.summary || "In sync with parent branch";
  } catch {
    return "In sync with parent branch";
  }
}

export function PreviewBranchesPanel({ projectId }: { projectId: string }) {
  const { demoMode } = useConsole();
  const [branches, setBranches] = useState<PreviewDBBranch[]>([]);
  const [activeCount, setActiveCount] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const [diffBranch, setDiffBranch] = useState<PreviewDBBranch | null>(null);
  const [diffData, setDiffData] = useState<PreviewBranchSchemaDiff | null>(null);
  const [diffEvents, setDiffEvents] = useState<PreviewBranchEvent[]>([]);
  const [diffLoading, setDiffLoading] = useState(false);

  const load = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await listPreviewDBBranches(projectId, demoMode);
      setBranches(res.branches || []);
      setActiveCount(res.active_count || 0);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load preview DB branches");
    } finally {
      setLoading(false);
    }
  }, [projectId, demoMode]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleCreate = async (input: CreatePreviewDBBranchInput) => {
    setSubmitting(true);
    setError(null);
    try {
      const created = await createPreviewDBBranch(projectId, input, demoMode);
      setCreateOpen(false);
      setNotice(
        "Provisioned isolated DB branch " +
          created.branch_name +
          " and auto-injected DATABASE_URL for PR #" +
          created.pr_number +
          "."
      );
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to provision preview DB branch");
    } finally {
      setSubmitting(false);
    }
  };

  const openDiff = async (b: PreviewDBBranch) => {
    setDiffBranch(b);
    setDiffData(null);
    setDiffEvents([]);
    setDiffLoading(true);
    try {
      const [diff, events] = await Promise.all([
        fetchPreviewBranchDiff(projectId, b.id, demoMode),
        listPreviewBranchEvents(projectId, b.id, demoMode),
      ]);
      setDiffData(diff);
      setDiffEvents(events);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to compute schema diff");
      setDiffBranch(null);
    } finally {
      setDiffLoading(false);
    }
  };

  const handleReseed = async (b: PreviewDBBranch) => {
    setBusyId(b.id);
    setError(null);
    try {
      await reseedPreviewDBBranch(projectId, b.id, demoMode);
      setNotice("Reseeded preview branch " + b.branch_name + " cleanly from " + b.parent_branch + ".");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to reseed preview branch");
    } finally {
      setBusyId(null);
    }
  };

  const handleDestroy = async (b: PreviewDBBranch) => {
    setBusyId(b.id);
    setError(null);
    try {
      await destroyPreviewDBBranch(projectId, b.id, demoMode);
      setNotice("Destroyed isolated preview DB branch " + b.branch_name + ".");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to destroy preview branch");
    } finally {
      setBusyId(null);
    }
  };

  const copyUri = (b: PreviewDBBranch) => {
    navigator.clipboard?.writeText(b.connection_uri_masked).catch(() => {});
    setCopiedId(b.id);
    setTimeout(() => setCopiedId(null), 1600);
  };

  return (
    <section
      data-testid="preview-db-branches-panel"
      className="rounded-2xl border border-zinc-800 bg-[#0b0b0e] p-5 space-y-4"
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-red-400">
            <GitBranch className="h-3.5 w-3.5" />
            Full-Stack PR Preview Branches
          </div>
          <h2 className="mt-1 text-base font-semibold text-white">
            Edge Preview URL + Isolated Postgres DB Branch
          </h2>
          <p className="mt-0.5 text-xs text-zinc-400">
            Every PR gets its own isolated Postgres branch, auto-injected{" "}
            <code className="text-zinc-200">DATABASE_URL</code>, live schema diffing, and automatic teardown on merge.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Link
            href="/databases"
            className="rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 text-xs font-medium text-zinc-300 hover:bg-zinc-900"
          >
            Open SQL Studio
          </Link>
          <button
            type="button"
            data-testid="open-create-preview-branch-btn"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-red-500"
          >
            <Plus className="h-3.5 w-3.5" />
            Create PR Preview Branch
          </button>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 text-xs">
        <div className="rounded-xl border border-zinc-800 bg-black p-3">
          <div className="text-zinc-500">Active DB Branches</div>
          <div className="mt-1 text-lg font-bold text-white" data-testid="preview-branches-active-count">
            {activeCount}
          </div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-black p-3">
          <div className="text-zinc-500">Total Tracked PRs</div>
          <div className="mt-1 text-lg font-bold text-white">{branches.length}</div>
        </div>
        <div className="col-span-2 sm:col-span-1 rounded-xl border border-zinc-800 bg-black p-3">
          <div className="text-zinc-500">Webhook Auto-Teardown</div>
          <div className="mt-1 flex items-center gap-1.5 text-sm font-semibold text-emerald-400">
            <ShieldCheck className="h-4 w-4" /> Enabled on PR Close
          </div>
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-500/10 px-3.5 py-2.5 text-xs text-red-300">
          {error}
        </div>
      )}
      {notice && (
        <div
          data-testid="preview-branches-notice"
          className="rounded-xl border border-emerald-500/40 bg-emerald-500/10 px-3.5 py-2.5 text-xs text-emerald-300"
        >
          {notice}
        </div>
      )}

      {loading ? (
        <div className="py-8 text-center text-xs text-zinc-500">Loading preview DB branches...</div>
      ) : branches.length === 0 ? (
        <div className="rounded-xl border border-dashed border-zinc-800 bg-black/40 p-6 text-center text-xs text-zinc-400">
          No isolated PR database branches yet. Open a GitHub Pull Request or click{" "}
          <strong className="text-white">Create PR Preview Branch</strong> above.
        </div>
      ) : (
        <div className="space-y-3">
          {branches.map((b) => {
            const isDestroyed = b.status === "destroyed";
            return (
              <div
                key={b.id}
                data-testid={"preview-branch-card-" + b.pr_number}
                className={
                  "rounded-xl border p-4 transition-colors " +
                  (isDestroyed
                    ? "border-zinc-900 bg-black/40 opacity-65"
                    : "border-zinc-800 bg-black/80 hover:border-red-500/40")
                }
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="rounded bg-red-600/20 px-2 py-0.5 font-mono text-xs font-semibold text-red-300 border border-red-500/30">
                        PR #{b.pr_number}
                      </span>
                      <span className="text-sm font-semibold text-white">{b.git_branch}</span>
                      <span
                        className={
                          "rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase " +
                          (isDestroyed
                            ? "bg-zinc-800 text-zinc-400"
                            : "bg-emerald-500/15 text-emerald-300 border border-emerald-500/30")
                        }
                      >
                        {b.status}
                      </span>
                      <span className="rounded bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-300 border border-zinc-800">
                        {b.provider === "neon_live" ? "Neon Branch" : "Isolated Schema"}
                      </span>
                      {b.auto_delete_on_close && (
                        <span className="rounded bg-zinc-900 px-2 py-0.5 text-[10px] text-zinc-400">
                          Auto-cleanup
                        </span>
                      )}
                    </div>

                    <div className="flex flex-wrap items-center gap-3 text-xs text-zinc-400">
                      <a
                        href={b.preview_url}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 text-red-400 hover:text-red-300 underline"
                      >
                        {b.preview_url}
                        <ExternalLink className="h-3 w-3" />
                      </a>
                      <span>•</span>
                      <span className="inline-flex items-center gap-1">
                        <Database className="h-3 w-3 text-zinc-500" />
                        {parseDiffSummary(b.last_diff_summary_json)}
                      </span>
                    </div>

                    <div className="flex items-center gap-2 pt-1">
                      <code className="max-w-full truncate rounded bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-300 border border-zinc-900">
                        DATABASE_URL={b.connection_uri_masked}
                      </code>
                      <button
                        type="button"
                        onClick={() => copyUri(b)}
                        className="rounded border border-zinc-800 p-1 text-zinc-400 hover:bg-zinc-900 hover:text-white"
                        title="Copy masked DATABASE_URL"
                      >
                        {copiedId === b.id ? (
                          <Check className="h-3.5 w-3.5 text-emerald-400" />
                        ) : (
                          <Copy className="h-3.5 w-3.5" />
                        )}
                      </button>
                    </div>
                  </div>

                  {!isDestroyed && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <button
                        type="button"
                        data-testid={"diff-preview-branch-" + b.pr_number}
                        onClick={() => void openDiff(b)}
                        className="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
                      >
                        <GitCompare className="h-3.5 w-3.5 text-red-400" />
                        Schema Diff
                      </button>
                      <button
                        type="button"
                        data-testid={"reseed-preview-branch-" + b.pr_number}
                        disabled={busyId === b.id}
                        onClick={() => void handleReseed(b)}
                        className="inline-flex items-center gap-1 rounded-lg border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-xs font-medium text-zinc-300 hover:bg-zinc-900 disabled:opacity-50"
                      >
                        <RefreshCw className="h-3.5 w-3.5" />
                        Reseed
                      </button>
                      <button
                        type="button"
                        data-testid={"destroy-preview-branch-" + b.pr_number}
                        disabled={busyId === b.id}
                        onClick={() => void handleDestroy(b)}
                        className="inline-flex items-center gap-1 rounded-lg border border-red-500/30 bg-red-600/10 px-2.5 py-1.5 text-xs font-medium text-red-300 hover:bg-red-600/20 disabled:opacity-50"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                        Destroy
                      </button>
                    </div>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {createOpen && (
        <CreatePreviewBranchModal
          submitting={submitting}
          onClose={() => setCreateOpen(false)}
          onSubmit={handleCreate}
        />
      )}

      {diffBranch && (
        <SchemaDiffModal
          branch={diffBranch}
          diff={diffData}
          events={diffEvents}
          loading={diffLoading}
          onClose={() => setDiffBranch(null)}
        />
      )}
    </section>
  );
}
