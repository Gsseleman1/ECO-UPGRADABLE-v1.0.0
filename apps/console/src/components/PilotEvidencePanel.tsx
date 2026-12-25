"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  fetchPlatformEvidence,
  fetchProjectEvidence,
  runLivePilotDrill,
  type EnvironmentClass,
  type PilotEvidenceRun,
  type PlatformEvidenceResponse,
} from "@/lib/evidence-api";

const SUITE_LABELS: Record<string, string> = {
  popapp_social_pilot: "PopApp Social Pilot",
  adversarial_security: "Adversarial Security Suite",
  popapp_load_ledger: "10/50/100-User PopApp Load & Ledger",
  backup_restore_drill: "Scaled Backup/Restore + Reconciliation",
  canary_rollback_drill: "Canary Rollback Drill",
  isolation_matrix: "2x2 Isolation Matrix",
};

const ENV_CLASS_META: Record<EnvironmentClass, { label: string; tone: string }> = {
  integration_fixture: {
    label: "Integration Fixture",
    tone: "border-zinc-700 bg-zinc-900 text-zinc-200",
  },
  staging_drill: {
    label: "Staging Drill",
    tone: "border-red-500/40 bg-red-950/40 text-red-200",
  },
  production_observation: {
    label: "Production Observation",
    tone: "border-emerald-500/40 bg-emerald-950/40 text-emerald-200",
  },
};

function formatBytes(n?: number): string {
  if (!n || n <= 0) return "";
  if (n >= 1024 * 1024) return (n / (1024 * 1024)).toFixed(2) + " MB";
  return (n / 1024).toFixed(1) + " KB";
}

function SuiteCard({ run }: { run: PilotEvidenceRun }) {
  const s = run.summary;
  const envClass: EnvironmentClass = s.environment_class || "integration_fixture";
  const envMeta = ENV_CLASS_META[envClass] || ENV_CLASS_META.integration_fixture;
  const passed = run.status === "passed";

  return (
    <div
      data-testid={"evidence-card-" + run.suite_name}
      className="flex flex-col justify-between rounded-xl border border-[#27272a] bg-[#050506] p-4"
    >
      <div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white">
            {SUITE_LABELS[run.suite_name] || run.suite_name}
          </h3>
          <div className="flex items-center gap-1.5">
            <span
              data-testid={"evidence-env-pill-" + run.suite_name}
              className={"rounded-full border px-2 py-0.5 text-[10px] font-medium " + envMeta.tone}
            >
              {envMeta.label}
            </span>
            <span
              className={
                "rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase " +
                (passed ? "bg-emerald-500/15 text-emerald-400" : "bg-red-500/20 text-red-400")
              }
            >
              {run.status}
            </span>
          </div>
        </div>

        <div className="mt-3 grid grid-cols-2 gap-2 text-xs">
          {s.restore_rto_ms !== undefined && (
            <div className="rounded-lg border border-[#1f1f23] bg-[#0a0a0c] p-2">
              <div className="text-[10px] text-zinc-400">Backup / Restore RTO</div>
              <div className="font-mono font-semibold text-white">
                {s.backup_duration_ms}ms / {s.restore_rto_ms}ms
              </div>
            </div>
          )}
          {s.rollback_rto_ms !== undefined && (
            <div className="rounded-lg border border-[#1f1f23] bg-[#0a0a0c] p-2">
              <div className="text-[10px] text-zinc-400">Rollback RTO</div>
              <div className="font-mono font-semibold text-white">{s.rollback_rto_ms}ms</div>
            </div>
          )}
          <div className="rounded-lg border border-[#1f1f23] bg-[#0a0a0c] p-2">
            <div className="text-[10px] text-zinc-400">Latency (p50 / p95{s.p99_ms ? " / p99" : ""})</div>
            <div className="font-mono font-semibold text-white">
              {s.p50_ms}ms / {s.p95_ms}ms{s.p99_ms ? " / " + s.p99_ms + "ms" : ""}
            </div>
          </div>
          <div className="rounded-lg border border-[#1f1f23] bg-[#0a0a0c] p-2">
            <div className="text-[10px] text-zinc-400">
              {s.rows_verified ? "Verified Rows" : "Checks Passed"}
            </div>
            <div className="font-mono font-semibold text-white">
              {s.rows_verified
                ? s.rows_verified.toLocaleString()
                : (s.isolation_checks_passed ?? s.checks_total) + " / " + s.checks_total}
            </div>
          </div>
        </div>

        {(s.dataset_bytes || s.concurrency || s.indexes_verified) && (
          <div className="mt-2 flex flex-wrap gap-1.5 text-[11px] text-zinc-300">
            {s.dataset_bytes ? (
              <span className="rounded border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono">
                {formatBytes(s.dataset_bytes)}
              </span>
            ) : null}
            {s.concurrency ? (
              <span className="rounded border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono">
                {s.concurrency} VUs/workers
              </span>
            ) : null}
            {s.indexes_verified ? (
              <span className="rounded border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono">
                {s.indexes_verified} idx · {s.constraints_verified} fk/chk · {s.sequences_verified} seq · {s.rls_policies_verified} RLS
              </span>
            ) : null}
          </div>
        )}

        {s.notes && <p className="mt-2.5 text-xs leading-relaxed text-zinc-400">{s.notes}</p>}
      </div>

      <div className="mt-3 space-y-2 border-t border-[#1f1f23] pt-2.5 text-[11px]">
        {s.known_omissions && s.known_omissions.length > 0 && (
          <div
            data-testid={"evidence-omissions-" + run.suite_name}
            className="rounded-lg border border-red-500/20 bg-red-950/15 p-2 text-zinc-300"
          >
            <div className="text-[10px] font-semibold uppercase tracking-wide text-red-400">
              Known Omissions
            </div>
            <ul className="mt-1 list-disc space-y-0.5 pl-4 text-[11px] text-zinc-400">
              {s.known_omissions.map((o, i) => (
                <li key={i}>{o}</li>
              ))}
            </ul>
          </div>
        )}

        {(s.artifact_sha256 || s.parity_checksum_sha256 || s.rerun_command) && (
          <div className="space-y-1 font-mono text-[10px] text-zinc-500">
            {s.artifact_sha256 && (
              <div className="truncate" title={s.artifact_sha256}>
                artifact: {s.artifact_sha256.slice(0, 16)}…
              </div>
            )}
            {s.parity_checksum_sha256 && (
              <div className="truncate" title={s.parity_checksum_sha256}>
                parity: {s.parity_checksum_sha256.slice(0, 16)}…
              </div>
            )}
            {s.rerun_command && (
              <div className="truncate text-zinc-400" title={s.rerun_command}>
                $ {s.rerun_command}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

export function PilotEvidencePanel({ projectId }: { projectId?: string }) {
  const [platform, setPlatform] = useState<PlatformEvidenceResponse | null>(null);
  const [projectRuns, setProjectRuns] = useState<PilotEvidenceRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [plat, runs] = await Promise.all([
        fetchPlatformEvidence(),
        projectId ? fetchProjectEvidence(projectId) : Promise.resolve([]),
      ]);
      setPlatform(plat);
      setProjectRuns(runs);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load reliability evidence");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleRunPilot = async () => {
    setRunning(true);
    setError(null);
    try {
      const run = await runLivePilotDrill(projectId || "");
      setProjectRuns((prev) => [run, ...prev.filter((r) => r.id !== run.id)].slice(0, 12));
      if (!projectId) {
        setPlatform((prev) =>
          prev
            ? {
                ...prev,
                suites: prev.suites.map((s) => (s.suite_name === run.suite_name ? run : s)),
              }
            : prev
        );
      } else {
        const refreshed = await fetchPlatformEvidence();
        setPlatform(refreshed);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Live pilot drill failed");
    } finally {
      setRunning(false);
    }
  };

  return (
    <section
      data-testid="pilot-evidence-panel"
      className="rounded-xl border border-[#27272a] bg-[#0a0a0c] p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#1f1f23] pb-4">
        <div>
          <div className="flex items-center gap-2">
            <span className="inline-flex h-2 w-2 rounded-full bg-[#ef4444]" />
            <h2 className="text-base font-semibold text-white">
              Reproducible Qualification &amp; Reliability Evidence Pack
            </h2>
          </div>
          <p className="mt-1 text-xs text-zinc-400">
            {platform?.slo_targets.note ||
              "Measured PostgreSQL 17.12 integration fixtures, adversarial security proofs, scaled backup/restore parity, and 10/50/100-VU load drills with explicit known omissions."}
          </p>
        </div>
        <button
          type="button"
          data-testid="run-live-pilot-btn"
          onClick={handleRunPilot}
          disabled={running}
          className="rounded-lg bg-[#ef4444] px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
        >
          {running ? "Running Live Pilot Drill..." : "Run Live Pilot Drill"}
        </button>
      </div>

      {error && (
        <div className="mt-3 rounded-lg border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200">
          {error}
        </div>
      )}

      {loading ? (
        <div className="py-8 text-center text-xs text-zinc-400">Loading qualification evidence...</div>
      ) : (
        <div className="mt-4 grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {(platform?.suites || []).map((run) => (
            <SuiteCard key={run.suite_name} run={run} />
          ))}
        </div>
      )}

      {projectRuns.length > 0 && (
        <div data-testid="pilot-runs-history" className="mt-4 border-t border-[#1f1f23] pt-3">
          <div className="text-xs font-medium text-zinc-300">
            Recent Project Drill Runs ({projectRuns.length})
          </div>
          <div className="mt-2 flex flex-wrap gap-2">
            {projectRuns.slice(0, 6).map((r) => (
              <span
                key={r.id}
                data-testid="pilot-run-row"
                className="rounded-md border border-[#27272a] bg-[#050506] px-2.5 py-1 font-mono text-[11px] text-zinc-300"
              >
                {r.suite_name} · {r.status} ({r.summary.p95_ms}ms p95)
              </span>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
