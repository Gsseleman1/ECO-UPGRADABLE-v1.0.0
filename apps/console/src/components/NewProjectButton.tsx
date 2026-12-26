"use client";

import React, { useState } from "react";
import { Plus } from "lucide-react";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";

function slugify(value: string): string {
  return value
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 48);
}

export function NewProjectButton({ compact = false }: { compact?: boolean }) {
  const { activeOrg, refreshWorkspace, setActiveProjectId, notify, handleError, activeRole } = useConsole();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [slugTouched, setSlugTouched] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  const canCreate = activeRole === "owner" || activeRole === "admin";

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrg) return;
    const trimmed = name.trim();
    const nextSlug = slugify(slug || trimmed);
    if (trimmed.length < 2) {
      setError("Project name must be at least 2 characters.");
      return;
    }
    if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(nextSlug)) {
      setError("Slug must use lowercase letters, digits, and hyphens.");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const created = await apiClient.createProject(activeOrg.id, { name: trimmed, slug: nextSlug, region: "auto" });
      await refreshWorkspace();
      setActiveProjectId(created.id);
      notify("Project created", "success", created.name);
      setOpen(false);
      setName("");
      setSlug("");
      setSlugTouched(false);
    } catch (err) {
      setError(handleError(err, "Failed to create project"));
    } finally {
      setSaving(false);
    }
  };

  if (!canCreate) return null;

  return (
    <>
      <button
        type="button"
        data-testid="new-project-btn"
        onClick={() => setOpen(true)}
        className={
          compact
            ? "mt-1 flex w-full items-center gap-1.5 rounded-md border border-red-500/40 bg-red-600/15 px-2 py-1.5 text-left text-xs font-medium text-red-200 hover:bg-red-600/25"
            : "inline-flex h-10 items-center gap-1.5 rounded-lg bg-red-600 px-3 text-sm font-medium text-white hover:bg-red-500"
        }
      >
        <Plus className="h-3.5 w-3.5" />
        New Project
      </button>
      {open && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4" role="dialog" aria-modal="true" aria-labelledby="new-project-title">
          <form
            onSubmit={(e) => void submit(e)}
            data-testid="new-project-modal"
            className="w-full max-w-md space-y-4 rounded-xl border border-white/10 bg-[#0d0d10] p-5 shadow-2xl"
          >
            <div>
              <h2 id="new-project-title" className="text-base font-semibold text-white">
                New Project
              </h2>
              <p className="mt-1 text-xs text-zinc-400">Creates a project in {activeOrg?.name || "this organization"} and switches to it.</p>
            </div>
            <label className="block text-xs text-zinc-300">
              Project name
              <input
                data-testid="new-project-name"
                value={name}
                onChange={(e) => {
                  setName(e.target.value);
                  if (!slugTouched) setSlug(slugify(e.target.value));
                }}
                required
                className="mt-1 w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
                placeholder="Checkout API"
              />
            </label>
            <label className="block text-xs text-zinc-300">
              Slug
              <input
                data-testid="new-project-slug"
                value={slug}
                onChange={(e) => {
                  setSlugTouched(true);
                  setSlug(e.target.value);
                }}
                className="mt-1 w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-sm text-white focus:border-red-500 focus:outline-none"
                placeholder="checkout-api"
              />
            </label>
            {error && <p className="text-xs text-red-300">{error}</p>}
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setOpen(false)} className="rounded-lg border border-white/10 px-3 py-1.5 text-xs text-zinc-300 hover:text-white">
                Cancel
              </button>
              <button
                type="submit"
                data-testid="new-project-submit"
                disabled={saving}
                className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500 disabled:opacity-50"
              >
                {saving ? "Creating…" : "Create Project"}
              </button>
            </div>
          </form>
        </div>
      )}
    </>
  );
}
