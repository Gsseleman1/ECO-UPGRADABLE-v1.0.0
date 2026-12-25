"use client";

import { useState } from "react";
import { X, Copy, Check, Database, GitCompare, History } from "lucide-react";
import type {
  PreviewDBBranch,
  PreviewBranchSchemaDiff,
  PreviewBranchEvent,
} from "@/lib/preview-branches-api";

export function SchemaDiffModal({
  branch,
  diff,
  events,
  loading,
  onClose,
}: {
  branch: PreviewDBBranch;
  diff: PreviewBranchSchemaDiff | null;
  events: PreviewBranchEvent[];
  loading: boolean;
  onClose: () => void;
}) {
  const [copied, setCopied] = useState(false);

  const copySQL = () => {
    if (!diff?.promotion_sql) return;
    navigator.clipboard?.writeText(diff.promotion_sql).catch(() => {});
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  return (
    <div
      data-testid="schema-diff-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
    >
      <div className="w-full max-w-3xl max-h-[88vh] overflow-y-auto rounded-2xl border border-zinc-800 bg-[#09090b] p-5 text-zinc-100 shadow-2xl">
        <div className="flex items-start justify-between gap-3 border-b border-zinc-800 pb-3">
          <div>
            <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-red-400">
              <GitCompare className="h-3.5 w-3.5" />
              PR #{branch.pr_number} Schema Diff &amp; Promotion SQL
            </div>
            <h3 className="mt-0.5 text-base font-semibold text-white">
              {branch.branch_name} → {branch.parent_branch}
            </h3>
          </div>
          <button
            type="button"
            data-testid="close-schema-diff-btn"
            onClick={onClose}
            className="rounded-lg border border-zinc-800 p-1.5 text-zinc-400 hover:bg-zinc-900 hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {loading || !diff ? (
          <div className="py-10 text-center text-sm text-zinc-400">
            Inspecting PostgreSQL information_schema for {branch.branch_name}...
          </div>
        ) : (
          <div className="mt-4 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-950 px-3.5 py-2.5 text-xs">
              <div className="flex items-center gap-2">
                <Database className="h-4 w-4 text-red-400" />
                <span className="font-medium text-white" data-testid="schema-diff-summary">
                  {diff.summary}
                </span>
              </div>
              <span className="rounded bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-400">
                {diff.schema_name || branch.provider} → {diff.parent_schema}
              </span>
            </div>

            {(diff.added_tables.length > 0 || diff.added_columns.length > 0 || diff.modified_columns.length > 0) && (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 text-xs">
                <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-3">
                  <div className="font-semibold text-white mb-1.5">
                    Added Tables ({diff.added_tables.length})
                  </div>
                  {diff.added_tables.length === 0 ? (
                    <p className="text-zinc-500">None</p>
                  ) : (
                    <ul className="space-y-1 font-mono text-emerald-400">
                      {diff.added_tables.map((t) => (
                        <li key={t}>+ public.{t}</li>
                      ))}
                    </ul>
                  )}
                </div>
                <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-3">
                  <div className="font-semibold text-white mb-1.5">
                    Column Changes ({diff.added_columns.length + diff.modified_columns.length})
                  </div>
                  {diff.added_columns.length + diff.modified_columns.length === 0 ? (
                    <p className="text-zinc-500">None</p>
                  ) : (
                    <ul className="space-y-1 font-mono">
                      {diff.added_columns.map((c) => (
                        <li key={c.table + "." + c.column} className="text-emerald-400">
                          + {c.table}.{c.column} ({c.data_type})
                        </li>
                      ))}
                      {diff.modified_columns.map((c) => (
                        <li key={c.table + "." + c.column} className="text-amber-300">
                          ~ {c.table}.{c.column}: {c.parent_type} → {c.data_type}
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            )}

            <div className="rounded-xl border border-zinc-800 bg-black p-3.5">
              <div className="flex items-center justify-between gap-2 mb-2">
                <span className="text-xs font-semibold text-white">
                  Safe Promotion SQL (Ready to run in SQL Studio)
                </span>
                <button
                  type="button"
                  data-testid="copy-promotion-sql-btn"
                  onClick={copySQL}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-zinc-200 hover:bg-zinc-800"
                >
                  {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                  {copied ? "Copied SQL" : "Copy SQL"}
                </button>
              </div>
              <pre
                data-testid="promotion-sql-code"
                className="overflow-x-auto whitespace-pre-wrap rounded-lg bg-zinc-950 p-3 font-mono text-xs text-zinc-200 border border-zinc-900"
              >
                {diff.promotion_sql}
              </pre>
            </div>

            {events.length > 0 && (
              <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-3.5">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-white mb-2">
                  <History className="h-3.5 w-3.5 text-red-400" />
                  Branch Lifecycle Audit ({events.length})
                </div>
                <div className="space-y-1.5 max-h-40 overflow-y-auto text-xs">
                  {events.map((ev) => (
                    <div key={ev.id} className="flex items-start justify-between gap-2 border-b border-zinc-900 pb-1.5 last:border-0">
                      <div>
                        <span className="mr-2 rounded bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] uppercase text-red-300">
                          {ev.event_type}
                        </span>
                        <span className="text-zinc-300">{ev.message}</span>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
