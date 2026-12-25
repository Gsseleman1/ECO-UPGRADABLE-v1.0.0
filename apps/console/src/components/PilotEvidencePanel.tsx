"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  CheckCircle2,
  DatabaseBackup,
  Flame,
  Play,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  XCircle,
} from "lucide-react";
import {
  fetchPlatformEvidence,
  fetchProjectEvidence,
  runLivePilotDrill,
  type PilotEvidenceRun,
  type PlatformEvidenceResponse,
} from "@/lib/evidence-api";

interface Props {
  projectId?: string;
}

const SUITE_META: Record<string, { title: string; subtitle: string; icon: React.ReactNode }> = {
  popapp_social_pilot: {
    title: "PopApp Full-Stack Pilot",
    subtitle: "Auth, SET LOCAL RLS, R2 signed media, queues, canary & budget cap",
    icon: <Flame className="h-4 w-4 text-[#ef4444]" />,
  },
  isolation_matrix: {
    title: "2×2 Tenant & User Isolation",
    subtitle: "Pooled Postgres SET LOCAL RLS, cross-project R2 & revoked JWTs",
    icon: <ShieldCheck className="h-4 w-4 text-[#ef4444]" />,
  },
  canary_rollback_drill: {
    title: "Canary & Timed Rollback RTO",
    subtitle: "5% → 25% → 100% promotion & instant rollback to last-good release",
    icon: <RotateCcw className="h-4 w-4 text-[#ef4444]" />,
  },
  backup_restore_drill: {
    title: "pg_dump Backup & Restore RTO",
    subtitle: "Timed scratch-DB restore with SHA-256 content parity checksum",
    icon: <DatabaseBackup className="h-4 w-4 text-[#ef4444]" />,
  },
};

export function PilotEvidencePanel({ projectId }: Props) {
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
              Reliability Evidence Pack &amp; PopApp Pilot Drills
            </h2>
            <span className="rounded border border-emerald-500/40 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wider text-emerald-300">
              Measured on PG 17.12
            </span>
          </div>
          <p className="mt-1 text-xs text-zinc-400">
            Real measured RTO, RPO, SHA-256 restore parity, and tenant isolation proofs published at{" "}
            <code className="rounded bg-black px-1.5 py-0.5 font-mono text-[11px] text-zinc-300">
              GET /api/v1/platform/evidence
            </code>
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void load()}
            disabled={loading}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#27272a] bg-black px-3 py-1.5 text-xs font-medium text-zinc-300 hover:border-zinc-600 hover:text-white disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
            Refresh
          </button>
          <button
            type="button"
            data-testid="run-live-pilot-btn"
            onClick={() => void handleRunPilot()}
            disabled={running}
            className="inline-flex items-center gap-1.5 rounded-lg bg-[#ef4444] px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
          >
            <Play className="h-3.5 w-3.5" />
            {running ? "Running Pilot Drill..." : "Run Live Pilot Drill"}
          </button>
        </div>
      </div>

      {error && (
        <div className="mt-3 rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-xs text-red-300">
          {error}
        </div>
      )}

      {platform && (
        <div className="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-4" data-testid="pilot-evidence-cards">
          {platform.suites.map((suite) => {
            const meta = SUITE_META[suite.suite_name] ?? {
              title: suite.suite_name,
              subtitle: suite.summary.environment || "",
              icon: <ShieldCheck className="h-4 w-4 text-[#ef4444]" />,
            };
            const passed = suite.status === "passed";
            const s = suite.summary;
            return (
              <div
                key={suite.suite_name}
                data-testid={`evidence-card-${suite.suite_name}`}
                className="flex flex-col justify-between rounded-lg border border-[#27272a] bg-[#050506] p-3.5"
              >
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      {meta.icon}
                      <span className="text-xs font-semibold text-white">{meta.title}</span>
                    </div>
                    <span
                      className={
                        "inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase " +
                        (passed
                          ? "border border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
                          : "border border-red-500/40 bg-red-500/15 text-red-300")
                      }
                    >
                      {passed ? <CheckCircle2 className="h-3 w-3" /> : <XCircle className="h-3 w-3" />}
                      {suite.status}
                    </span>
                  </div>
                  <p className="mt-1.5 text-[11px] leading-relaxed text-zinc-400">{meta.subtitle}</p>
                </div>

                <div className="mt-3 space-y-1.5 border-t border-[#1f1f23] pt-2.5 font-mono text-[11px]">
                  {suite.suite_name === "backup_restore_drill" ? (
                    <>
                      <div className="flex justify-between text-zinc-300">
                        <span className="text-zinc-500">pg_dump / Restore RTO</span>
                        <span className="font-semibold text-white">
                          {s.backup_duration_ms ?? 0}ms / {s.restore_rto_ms ?? 0}ms
                        </span>
                      </div>
                      <div className="flex justify-between text-zinc-300">
                        <span className="text-zinc-500">RPO / Verified Rows</span>
                        <span className="text-emerald-300">
                          {s.rpo_seconds}s · {s.rows_verified ?? 0} rows
                        </span>
                      </div>
                      {s.parity_checksum_sha256 && (
                        <div className="truncate text-[10px] text-zinc-500" title={s.parity_checksum_sha256}>
                          SHA-256: {s.parity_checksum_sha256.slice(0, 18)}…
                        </div>
                      )}
                    </>
                  ) : suite.suite_name === "canary_rollback_drill" ? (
                    <>
                      <div className="flex justify-between text-zinc-300">
                        <span className="text-zinc-500">Rollback RTO</span>
                        <span className="font-semibold text-white">{s.rollback_rto_ms ?? 0}ms</span>
                      </div>
                      <div className="flex justify-between text-zinc-300">
                        <span className="text-zinc-500">SLO Target</span>
                        <span className="text-emerald-300">&le; 5 min (300,000ms)</span>
                      </div>
                    </>
                  ) : (
                    <>
                      <div className="flex justify-between text-zinc-300">
                        <span className="text-zinc-500">Checks Passed</span>
                        <span className="font-semibold text-white">
                          {s.isolation_checks_passed ?? s.checks_total}/{s.checks_total}
                        </span>
                      </div>
                      <div className="flex justify-between text-zinc-300">
                        <span className="text-zinc-500">p50 / p95</span>
                        <span className="text-zinc-200">
                          {s.p50_ms}ms / {s.p95_ms}ms
                        </span>
                      </div>
                    </>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {projectRuns.length > 0 && (
        <div className="mt-4 rounded-lg border border-[#27272a] bg-[#050506] p-3.5" data-testid="pilot-runs-history">
          <div className="mb-2 flex items-center justify-between">
            <span className="text-xs font-semibold text-white">
              Recorded Project Drill Runs ({projectRuns.length})
            </span>
            <span className="font-mono text-[10px] text-zinc-500">
              Latest rollback RTO: {projectRuns[0].summary.rollback_rto_ms ?? 0}ms
            </span>
          </div>
          <div className="divide-y divide-[#1f1f23] font-mono text-[11px]">
            {projectRuns.slice(0, 5).map((run) => (
              <div key={run.id} data-testid="pilot-run-row" className="py-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="rounded border border-emerald-500/40 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] uppercase text-emerald-300">
                      {run.status}
                    </span>
                    <span className="text-white">{run.suite_name}</span>
                    <span className="text-zinc-500">({run.id})</span>
                  </div>
                  <span className="text-zinc-400">
                    {new Date(run.created_at).toLocaleTimeString()} · {run.summary.checks_total} checks
                  </span>
                </div>
                {run.summary.steps && run.summary.steps.length > 0 && (
                  <div className="mt-1.5 flex flex-wrap gap-1.5">
                    {run.summary.steps.map((st) => (
                      <span
                        key={st.name}
                        className="rounded border border-[#27272a] bg-black px-1.5 py-0.5 text-[10px] text-zinc-300"
                      >
                        {st.name}: <span className="text-emerald-400">{st.duration_ms}ms</span>
                      </span>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
