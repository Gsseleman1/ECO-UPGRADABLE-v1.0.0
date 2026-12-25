"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  FileCheck2,
  Play,
  RotateCcw,
  ShieldCheck,
  Sparkles,
} from "lucide-react";
import {
  type MigrationSafetyRun,
  type PortableExportBundle,
  type SourceMode,
  upgrade30Api,
} from "@/lib/upgrade30-api";

const MODES: { id: SourceMode; label: string; badge: string; desc: string }[] = [
  {
    id: "popdeploy_hosting_existing_supabase",
    label: "PopDeploy Hosting + Existing Supabase",
    badge: "Recommended Wedge",
    desc: "Move Vercel frontend to PopDeploy Edge first while keeping your existing Supabase Auth/DB untouched.",
  },
  {
    id: "supabase_plus_vercel",
    label: "Full Supabase + Vercel Migration",
    badge: "Full Stack",
    desc: "Consolidate frontend, Postgres 17 + RLS, and R2 storage with SHA-256 parity verification.",
  },
  {
    id: "vercel",
    label: "Vercel Hosting Only",
    badge: "Frontend",
    desc: "Migrate static/SSR frontend, env vars, and custom domains to Cloudflare Edge.",
  },
  {
    id: "supabase",
    label: "Supabase Backend Only",
    badge: "Postgres + R2",
    desc: "Migrate Postgres 17 schema, RLS policies, and storage buckets with parity checks.",
  },
];

const STAGES = ["discover", "plan", "rehearse", "cutover_approved", "cutover_live", "exported"] as const;

export function MigrationSafetyPanel({
  projectId,
  demoMode,
}: {
  projectId: string;
  demoMode: boolean;
}) {
  const [runs, setRuns] = useState<MigrationSafetyRun[]>([]);
  const [active, setActive] = useState<MigrationSafetyRun | null>(null);
  const [sourceMode, setSourceMode] = useState<SourceMode>("popdeploy_hosting_existing_supabase");
  const [existingSupabaseUrl, setExistingSupabaseUrl] = useState("https://my-app.supabase.co");
  const [bundle, setBundle] = useState<PortableExportBundle | null>(null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const loadRuns = useCallback(async () => {
    try {
      const list = await upgrade30Api.listMigrationRuns(projectId, demoMode);
      setRuns(list);
      if (list.length > 0) {
        setActive((prev) => list.find((r) => r.id === prev?.id) || list[0]);
      }
    } catch {
      // ignore initial load error
    }
  }, [projectId, demoMode]);

  useEffect(() => {
    void loadRuns();
  }, [loadRuns]);

  const runAction = async (label: string, fn: () => Promise<MigrationSafetyRun>) => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const updated = await fn();
      setActive(updated);
      setRuns((prev) => [updated, ...prev.filter((r) => r.id !== updated.id)]);
      setNotice(label);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Action failed");
    } finally {
      setBusy(false);
    }
  };

  const handleExport = async () => {
    if (!active) return;
    setBusy(true);
    setError(null);
    try {
      const exp = await upgrade30Api.exportBundle(projectId, active.id, demoMode);
      setBundle(exp);
      setNotice("Portable Exit Bundle generated (lock_in_free: true, SHA-256 verified).");
      const blob = new Blob([JSON.stringify(exp, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = "popdeploy-portable-exit-" + active.id + ".json";
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Export failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section
      data-testid="migration-safety-panel"
      className="rounded-2xl border border-red-500/30 bg-[#0b0b0e] p-5 space-y-5"
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="inline-flex items-center gap-1.5 rounded-full border border-red-500/40 bg-red-500/10 px-2.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-red-400">
            <ShieldCheck className="h-3 w-3" /> 6-Step Migration Safety System
          </div>
          <h2 className="mt-2 text-lg font-semibold text-white">
            Zero-Downtime Migration, Parity Checksums &amp; Portable Exit Bundle
          </h2>
          <p className="mt-1 text-xs text-zinc-400">
            Start with the low-risk <strong className="text-white">PopDeploy Hosting + Existing Supabase</strong> wedge,
            rehearse row-count + SHA-256 checksum parity, require explicit operator cutover approval, and export a
            lock-in-free bundle anytime.
          </p>
        </div>
        {active && (
          <span
            data-testid="migration-safety-stage-badge"
            className="rounded-lg border border-white/15 bg-black px-3 py-1.5 font-mono text-xs uppercase text-red-400"
          >
            Stage: {active.stage}
          </span>
        )}
      </div>

      <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
        {MODES.map((m) => (
          <button
            key={m.id}
            type="button"
            data-testid={"migration-mode-" + m.id}
            onClick={() => setSourceMode(m.id)}
            className={
              "rounded-xl border p-3 text-left transition " +
              (sourceMode === m.id
                ? "border-red-500 bg-red-500/10 text-white"
                : "border-zinc-800 bg-black/70 text-zinc-300 hover:border-zinc-700")
            }
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold">{m.label}</span>
              <span className="rounded border border-red-500/30 bg-red-500/10 px-1.5 py-0.5 font-mono text-[10px] text-red-300">
                {m.badge}
              </span>
            </div>
            <p className="mt-1 text-[11px] text-zinc-400">{m.desc}</p>
          </button>
        ))}
      </div>

      {sourceMode === "popdeploy_hosting_existing_supabase" && (
        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-zinc-800 bg-black/60 p-3">
          <label className="font-mono text-[11px] text-zinc-400">Existing Supabase URL:</label>
          <input
            value={existingSupabaseUrl}
            onChange={(e) => setExistingSupabaseUrl(e.target.value)}
            data-testid="migration-existing-supabase-input"
            className="flex-1 min-w-[220px] rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
            placeholder="https://your-ref.supabase.co"
          />
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          disabled={busy}
          data-testid="migration-start-discover-btn"
          onClick={() =>
            runAction("Stage 1 (Discover) completed — inventory SHA-256 captured.", () =>
              upgrade30Api.startMigrationRun(
                projectId,
                {
                  source_mode: sourceMode,
                  existing_supabase_url:
                    sourceMode === "popdeploy_hosting_existing_supabase" ? existingSupabaseUrl : undefined,
                },
                demoMode
              )
            )
          }
          className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
        >
          <Sparkles className="h-3.5 w-3.5" /> 1. Discover
        </button>

        <button
          type="button"
          disabled={busy || !active}
          data-testid="migration-plan-btn"
          onClick={() =>
            active &&
            runAction("Stage 2 (Plan) generated — zero-downtime sequence ready.", () =>
              upgrade30Api.planRun(projectId, active.id, demoMode)
            )
          }
          className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-2 text-xs font-medium text-white hover:border-red-500/60 disabled:opacity-40"
        >
          <FileCheck2 className="h-3.5 w-3.5" /> 2. Plan
        </button>

        <button
          type="button"
          disabled={busy || !active}
          data-testid="migration-rehearse-btn"
          onClick={() =>
            active &&
            runAction("Stage 3 (Rehearse) passed — row counts & SHA-256 checksums match 100%.", () =>
              upgrade30Api.rehearseRun(projectId, active.id, false, demoMode)
            )
          }
          className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-2 text-xs font-medium text-white hover:border-red-500/60 disabled:opacity-40"
        >
          <Play className="h-3.5 w-3.5" /> 3. Rehearse Parity
        </button>

        <button
          type="button"
          disabled={busy || !active}
          data-testid="migration-approve-btn"
          onClick={() =>
            active &&
            runAction("Stage 4 (Cutover Approval Gate) signed off by operator.", () =>
              upgrade30Api.approveCutover(projectId, active.id, demoMode)
            )
          }
          className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/20 disabled:opacity-40"
        >
          <CheckCircle2 className="h-3.5 w-3.5" /> 4. Approve Cutover
        </button>

        <button
          type="button"
          disabled={busy || !active}
          data-testid="migration-cutover-btn"
          onClick={() =>
            active &&
            runAction("Stage 5 (Cutover) live — traffic routed to PopDeploy Edge.", () =>
              upgrade30Api.cutover(projectId, active.id, demoMode)
            )
          }
          className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/50 bg-red-600/20 px-3 py-2 text-xs font-semibold text-red-200 hover:bg-red-600/30 disabled:opacity-40"
        >
          5. Cutover Live
        </button>

        <button
          type="button"
          disabled={busy || !active}
          data-testid="migration-rollback-btn"
          onClick={() =>
            active &&
            runAction("Rolled back cleanly to source infrastructure.", () =>
              upgrade30Api.rollback(projectId, active.id, "Operator initiated instant rollback", demoMode)
            )
          }
          className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-black px-3 py-2 text-xs font-medium text-zinc-300 hover:border-amber-500/60 disabled:opacity-40"
        >
          <RotateCcw className="h-3.5 w-3.5" /> Rollback
        </button>

        <button
          type="button"
          disabled={busy || !active}
          data-testid="migration-export-btn"
          onClick={handleExport}
          className="inline-flex items-center gap-1.5 rounded-lg border border-white/20 bg-white/10 px-3 py-2 text-xs font-semibold text-white hover:bg-white/20 disabled:opacity-40"
        >
          <Download className="h-3.5 w-3.5" /> 6. Portable Exit Bundle
        </button>
      </div>

      {notice && (
        <div
          data-testid="migration-safety-notice"
          className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300"
        >
          {notice}
        </div>
      )}
      {error && (
        <div
          data-testid="migration-safety-error"
          className="flex items-center gap-2 rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-xs text-red-300"
        >
          <AlertTriangle className="h-4 w-4 shrink-0" /> {error}
        </div>
      )}

      {active && (
        <div className="space-y-3 rounded-xl border border-zinc-800 bg-black/70 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="font-mono text-zinc-400">
              Run <span className="text-white">{active.id}</span> · Mode:{" "}
              <span className="text-red-400">{active.source_mode}</span>
            </span>
            <span
              data-testid="migration-parity-status"
              className={
                "rounded px-2 py-0.5 font-mono text-[11px] " +
                (active.parity_passed
                  ? "bg-emerald-500/15 text-emerald-300 border border-emerald-500/30"
                  : "bg-zinc-900 text-zinc-400 border border-zinc-700")
              }
            >
              Parity: {active.parity_passed ? "PASSED (SHA-256 MATCH)" : "PENDING"}
            </span>
          </div>
          <div className="grid grid-cols-3 gap-1.5 sm:grid-cols-6">
            {STAGES.map((st, idx) => {
              const reached = STAGES.indexOf(active.stage as (typeof STAGES)[number]) >= idx;
              return (
                <div
                  key={st}
                  className={
                    "rounded-md border px-2 py-1 text-center font-mono text-[10px] uppercase " +
                    (reached
                      ? "border-red-500/50 bg-red-500/15 text-white"
                      : "border-zinc-800 bg-zinc-950 text-zinc-500")
                  }
                >
                  {idx + 1}. {st.replace("_", " ")}
                </div>
              );
            })}
          </div>
          {bundle && (
            <div
              data-testid="migration-export-preview"
              className="rounded-lg border border-white/10 bg-zinc-950 p-3 font-mono text-[11px] text-zinc-300"
            >
              <div className="text-emerald-400">
                Portable Exit Bundle ready · lock_in_free: true · SHA-256: {bundle.checksum_sha256.slice(0, 20)}…
              </div>
            </div>
          )}
        </div>
      )}

      {runs.length > 1 && (
        <div className="text-[11px] text-zinc-500">
          {runs.length} recorded migration safety runs for this project.
        </div>
      )}
    </section>
  );
}
