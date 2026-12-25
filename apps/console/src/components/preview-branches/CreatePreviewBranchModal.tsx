"use client";

import { useState } from "react";
import { X, GitPullRequest } from "lucide-react";
import type { CreatePreviewDBBranchInput } from "@/lib/preview-branches-api";

export function CreatePreviewBranchModal({
  submitting,
  onClose,
  onSubmit,
}: {
  submitting: boolean;
  onClose: () => void;
  onSubmit: (input: CreatePreviewDBBranchInput) => Promise<void>;
}) {
  const [prNumber, setPrNumber] = useState("214");
  const [gitBranch, setGitBranch] = useState("feat/pr-preview-db");
  const [parentBranch, setParentBranch] = useState("main");
  const [autoDelete, setAutoDelete] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const num = parseInt(prNumber, 10);
    if (!Number.isFinite(num) || num <= 0) {
      setError("PR number must be a positive integer.");
      return;
    }
    setError(null);
    await onSubmit({
      pr_number: num,
      git_branch: gitBranch.trim() || "pr-" + num,
      parent_branch: parentBranch.trim() || "main",
      auto_delete_on_close: autoDelete,
    });
  };

  return (
    <div
      data-testid="create-preview-branch-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
    >
      <div className="w-full max-w-lg rounded-2xl border border-zinc-800 bg-[#09090b] p-5 text-zinc-100 shadow-2xl">
        <div className="flex items-center justify-between border-b border-zinc-800 pb-3">
          <div className="flex items-center gap-2">
            <GitPullRequest className="h-4 w-4 text-red-500" />
            <h3 className="text-sm font-semibold text-white">
              Provision Full-Stack PR Preview Branch
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-zinc-800 p-1 text-zinc-400 hover:bg-zinc-900 hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="mt-4 space-y-3.5 text-xs">
          {error && (
            <div className="rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-red-300">
              {error}
            </div>
          )}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="block space-y-1">
              <span className="text-zinc-400">GitHub PR Number</span>
              <input
                type="number"
                min={1}
                required
                data-testid="preview-branch-pr-input"
                value={prNumber}
                onChange={(e) => setPrNumber(e.target.value)}
                className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-zinc-100 outline-none focus:border-red-500"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-zinc-400">Parent DB Branch</span>
              <input
                type="text"
                data-testid="preview-branch-parent-input"
                value={parentBranch}
                onChange={(e) => setParentBranch(e.target.value)}
                className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-zinc-100 outline-none focus:border-red-500"
              />
            </label>
          </div>

          <label className="block space-y-1">
            <span className="text-zinc-400">Git Branch Name</span>
            <input
              type="text"
              required
              data-testid="preview-branch-git-input"
              value={gitBranch}
              onChange={(e) => setGitBranch(e.target.value)}
              placeholder="feat/new-checkout"
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-zinc-100 outline-none focus:border-red-500"
            />
          </label>

          <label className="flex items-center gap-2.5 rounded-xl border border-zinc-800 bg-zinc-950 px-3 py-2.5">
            <input
              type="checkbox"
              checked={autoDelete}
              onChange={(e) => setAutoDelete(e.target.checked)}
              className="h-4 w-4 accent-red-600"
            />
            <span className="text-zinc-300">
              Auto-destroy isolated DB branch when GitHub PR closes or merges
            </span>
          </label>

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-zinc-800 px-3.5 py-2 font-medium text-zinc-300 hover:bg-zinc-900"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              data-testid="submit-create-preview-branch-btn"
              className="rounded-lg bg-red-600 px-4 py-2 font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              {submitting ? "Provisioning..." : "Provision PR Branch"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
