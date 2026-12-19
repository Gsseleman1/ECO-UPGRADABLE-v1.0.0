"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowUpCircle,
  CheckCircle2,
  FastForward,
  Pause,
  PlayCircle,
  RotateCcw,
  ShieldAlert,
  Sparkles,
  Info,
} from "lucide-react";
import type {
  Job,
  PreflightResult,
  UpgradeRelease,
  UpgradeRun,
  UpgradeStrategy,
} from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { usePolling } from "@/lib/use-polling";
import { useConsole } from "@/components/ConsoleProvider";
import { PollingControls } from "@/components/PollingControls";
import {
  ActionButton,
  ErrorBanner,
  SkeletonCard,
  SkeletonTable,
  StatusPill, PageHeader } from "@/components/ui";

const ACTIVE = ["pending", "running", "paused"];

function parseSemver(v: string): [number, number, number, string] {
  const [core, pre = ""] = v.split("-");
  const [a = 0, b = 0, c = 0] = core.split(".").map((n) => Number(n) || 0);
  return [a, b, c, pre];
}

function semverDiff(from: string, to: string): string {
  if (!from || !to) return "";
  if (from === to) return "installed";
  const [fa, fb, fc] = parseSemver(from);
  const [ta, tb, tc] = parseSemver(to);
  if (ta !== fa) return ta > fa ? "major" : "downgrade";
  if (tb !== fb) return tb > fb ? "minor" : "downgrade";
  if (tc !== fc) return tc > fc ? "patch" : "downgrade";
  return parseSemver(to)[3] ? "pre-release" : "same";
}

function fmtTime(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleTimeString();
}

function TrafficBar({ percent, strategy }: { percent: number; strategy: string }) {
  const marks = strategy === "canary" ? [0, 10, 50, 100] : [0, 100];
  return (
    <div>
      <div className="flex items-center justify-between text-[11px] text-zinc-400">
        <span>Traffic on new version</span>
        <span className="font-mono text-emerald-300">{percent}%</span>
      </div>
      <div className="relative mt-1.5 h-2.5 w-full overflow-hidden rounded-full bg-zinc-800">
        <div className="h-full rounded-full bg-gradient-to-r from-sky-500 to-emerald-400 transition-all duration-500" style={{ width: percent + "%" }} />
      </div>
      <div className="relative mt-1 h-4 font-mono text-[10px] text-zinc-500">
        {marks.map((m) => (
          <span key={m} className={"absolute -translate-x-1/2 " + (percent >= m ? "text-emerald-300" : "")} style={{ left: Math.max(2, Math.min(98, m)) + "%" }}>
            {m}%
          </span>
        ))}
      </div>
    </div>
  );
}

function stepTone(status: string): string {
  if (status === "completed") return "border-emerald-500/40 bg-emerald-500/5";
  if (status === "running") return "border-sky-500/50 bg-sky-500/5";
  if (status === "paused") return "border-amber-500/50 bg-amber-500/5";
  if (status === "rolled_back" || status === "failed") return "border-rose-500/40 bg-rose-500/5";
  return "border-[#27272a] bg-zinc-950/60 opacity-80";
}


const PRIORITY_EVIDENCE_KEYS = [
  "current_version",
  "target_version",
  "pending_migrations",
  "r2_buckets_checked",
  "db_instances_checked",
  "active_deployments_count",
  "compat_date",
  "snapshot_target",
  "estimated_downtime_ms",
];

function fmtEvidence(v: unknown): string {
  if (v === null || v === undefined) return "—";
  if (Array.isArray(v)) return v.length ? v.map((x) => (typeof x === "string" ? x : JSON.stringify(x))).join(", ") : "[]";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

function EvidenceDrawer({ evidence }: { evidence: Record<string, unknown> }) {
  const keys = Object.keys(evidence).sort((a, b) => {
    const ia = PRIORITY_EVIDENCE_KEYS.indexOf(a);
    const ib = PRIORITY_EVIDENCE_KEYS.indexOf(b);
    if (ia === -1 && ib === -1) return a.localeCompare(b);
    if (ia === -1) return 1;
    if (ib === -1) return -1;
    return ia - ib;
  });
  return (
    <details className="group mt-2 rounded-md border border-[#27272a] bg-[#0b0b0e]">
      <summary className="cursor-pointer select-none px-2.5 py-1.5 font-mono text-[10px] text-zinc-400 hover:text-zinc-200">
        Evidence · {keys.length} diagnostic field{keys.length === 1 ? "" : "s"}
      </summary>
      <dl className="grid grid-cols-[minmax(140px,max-content)_1fr] gap-x-4 gap-y-1 border-t border-[#27272a] px-2.5 py-2 font-mono text-[10px]">
        {keys.map((k) => (
          <React.Fragment key={k}>
            <dt className={PRIORITY_EVIDENCE_KEYS.includes(k) ? "text-sky-300" : "text-zinc-500"}>{k}</dt>
            <dd className="break-all text-zinc-300">{fmtEvidence(evidence[k])}</dd>
          </React.Fragment>
        ))}
      </dl>
    </details>
  );
}

function channelBadge(channel: string): string {
  if (channel === "lts") return "border-violet-500/30 bg-violet-500/10 text-violet-300";
  if (channel === "candidate" || channel === "canary") return "border-amber-500/30 bg-amber-500/10 text-amber-300";
  return "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
}

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
}

function ReleaseCatalog({
  releases,
  currentVersion,
  busy,
  onPreflight,
}: {
  releases: UpgradeRelease[];
  currentVersion: string;
  busy: boolean;
  onPreflight: (version: string) => void;
}) {
  return (
    <div className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="text-sm font-semibold text-zinc-100">Release Catalog</h2>
          <p className="mt-0.5 text-[11px] text-zinc-500">Channels, changelogs, bundled migrations and compatibility requirements for every published platform release.</p>
        </div>
        <span className="font-mono text-[10px] text-zinc-500">{releases.length} releases</span>
      </div>
      <div className="mt-4 space-y-3">
        {releases.map((rel) => {
          const channel = rel.channel === "canary" ? "candidate" : rel.channel;
          const isCurrent = rel.version === currentVersion;
          return (
            <div key={rel.version} className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="whitespace-nowrap font-mono text-sm font-semibold text-zinc-100">v{rel.version}</span>
                  <span className={"rounded border px-1.5 py-0.5 font-mono text-[10px] uppercase " + channelBadge(rel.channel)}>{channel}</span>
                  {rel.breaking && <span className="rounded border border-rose-500/30 bg-rose-500/10 px-1.5 py-0.5 font-mono text-[10px] uppercase text-rose-300">breaking</span>}
                  {isCurrent && <span className="rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] uppercase text-sky-300">installed</span>}
                </div>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => onPreflight(rel.version)}
                  className="rounded-md border border-emerald-500/40 bg-emerald-500/10 px-2.5 py-1 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/20 disabled:opacity-50"
                >
                  Run Preflight for v{rel.version}
                </button>
              </div>
              <p className="mt-2 text-xs text-zinc-300">{rel.summary}</p>
              <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-3">
                <div>
                  <p className="text-[10px] uppercase tracking-wider text-zinc-500">Changelog</p>
                  <ul className="mt-1 list-disc space-y-0.5 pl-4 text-[11px] text-zinc-400">
                    {(rel.changelog && rel.changelog.length ? rel.changelog : [rel.release_notes]).map((c, i) => (
                      <li key={i}>{c}</li>
                    ))}
                  </ul>
                </div>
                <div>
                  <p className="text-[10px] uppercase tracking-wider text-zinc-500">Migrations included</p>
                  <ul className="mt-1 space-y-0.5 font-mono text-[10px] text-zinc-400">
                    {(rel.migrations_included || []).map((m, i) => (
                      <li key={i}>{m}</li>
                    ))}
                    {(!rel.migrations_included || rel.migrations_included.length === 0) && <li className="text-zinc-600">—</li>}
                  </ul>
                </div>
                <div className="space-y-1 font-mono text-[10px] text-zinc-400">
                  <p><span className="text-zinc-500">released:</span> {fmtDate(rel.released_at)}</p>
                  <p><span className="text-zinc-500">min from:</span> v{rel.min_from_version || rel.min_compatible_version}</p>
                  <p><span className="text-zinc-500">worker compat:</span> {rel.worker_compat_date || "—"}</p>
                  {(rel.deprecation_notes || []).length > 0 && (
                    <div className="pt-1">
                      <p className="text-amber-400/80">deprecations:</p>
                      <ul className="list-disc pl-4 text-amber-200/70">
                        {(rel.deprecation_notes || []).map((d, i) => (
                          <li key={i}>{d}</li>
                        ))}
                      </ul>
                    </div>
                  )}
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

export default function UpgradesPage() {
  const { activeProject, activeRole, refreshWorkspace, notify, handleError } = useConsole();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [currentVersion, setCurrentVersion] = useState("");
  const [releases, setReleases] = useState<UpgradeRelease[]>([]);
  const [runs, setRuns] = useState<UpgradeRun[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [selectedVersion, setSelectedVersion] = useState<string>("");
  const [strategy, setStrategy] = useState<UpgradeStrategy>("canary");
  const [autoAdvance, setAutoAdvance] = useState(false);

  const [preflight, setPreflight] = useState<PreflightResult | null>(null);
  const [runningPreflight, setRunningPreflight] = useState(false);
  const [applying, setApplying] = useState(false);
  const [controlBusy, setControlBusy] = useState<string | null>(null);
  const [focusedRunId, setFocusedRunId] = useState<string | null>(null);
  const [view, setView] = useState<"rollouts" | "catalog">("rollouts");
  const preflightAnchor = useRef<HTMLDivElement | null>(null);

  const isAdmin = activeRole === "admin" || activeRole === "owner";

  const load = useCallback(async () => {
    if (!activeProject) return;
    setError(null);
    try {
      const [rels, projUpg, jobList] = await Promise.all([
        apiClient.listUpgradeReleases(),
        apiClient.listProjectUpgrades(activeProject.id),
        apiClient.listProjectJobs(activeProject.id).catch(() => null),
      ]);
      setReleases(rels);
      setCurrentVersion((prev) => {
        if (prev && prev !== projUpg.current_version) void refreshWorkspace();
        return projUpg.current_version;
      });
      setRuns(projUpg.runs.map((r) => ({ ...r })));
      if (jobList) setJobs(jobList.jobs);
      setSelectedVersion((prev) => prev || rels.find((r) => r.version !== projUpg.current_version)?.version || rels[0]?.version || "");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load Upgrade Engine data");
    } finally {
      setLoading(false);
    }
  }, [activeProject, refreshWorkspace]);

  useEffect(() => {
    setPreflight(null);
    setFocusedRunId(null);
    setLoading(true);
  }, [activeProject]);

  const hasActiveRun = runs.some((r) => ACTIVE.includes(r.status)) || jobs.some((j) => j.status === "queued" || j.status === "running");
  const polling = usePolling(load, { enabled: !!activeProject, active: hasActiveRun, intervalMs: 2500, idleIntervalMs: 15000 });

  const activeRun = useMemo(() => {
    if (focusedRunId) {
      const f = runs.find((r) => r.id === focusedRunId);
      if (f) return f;
    }
    return runs.find((r) => ACTIVE.includes(r.status)) || runs[0] || null;
  }, [runs, focusedRunId]);

  const selectedRelease = releases.find((r) => r.version === selectedVersion);
  const diff = semverDiff(currentVersion, selectedVersion);

  const handlePreflight = async (version: string) => {
    if (!activeProject) return;
    setSelectedVersion(version);
    setRunningPreflight(true);
    try {
      const res = await apiClient.runUpgradePreflight(activeProject.id, version);
      setPreflight(res);
      notify(
        res.compatible ? "Preflight checks passed" : "Preflight found blockers",
        res.compatible ? "success" : "error",
        res.current_version + " -> " + res.target_version
      );
    } catch (err) {
      handleError(err, "Preflight failed");
    } finally {
      setRunningPreflight(false);
    }
  };

  const handleApply = async () => {
    if (!activeProject || !selectedVersion) return;
    setApplying(true);
    try {
      const run = await apiClient.applyUpgrade(activeProject.id, selectedVersion, strategy, autoAdvance);
      setFocusedRunId(run.id);
      setRuns((prev) => [run, ...prev.filter((r) => r.id !== run.id)]);
      setPreflight(null);
      notify("Upgrade run queued", "success", "v" + run.from_version + " → v" + run.to_version + " · " + strategy + (autoAdvance ? " · auto-advance" : " · manual gates"));
      await polling.refreshNow();
    } catch (err) {
      handleError(err, "Upgrade failed");
    } finally {
      setApplying(false);
    }
  };

  const control = async (run: UpgradeRun, action: "pause" | "advance" | "rollback") => {
    if (!activeProject) return;
    setControlBusy(action);
    try {
      const updated =
        action === "pause"
          ? await apiClient.pauseUpgrade(activeProject.id, run.id)
          : action === "advance"
            ? await apiClient.advanceUpgrade(activeProject.id, run.id)
            : await apiClient.rollbackUpgrade(activeProject.id, run.id);
      setFocusedRunId(updated.id);
      setRuns((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
      notify(
        action === "pause" ? "Pause requested" : action === "advance" ? "Advancing to next stage" : "Rollback requested",
        action === "rollback" ? "info" : "success",
        "Run " + updated.id
      );
      setTimeout(() => void polling.refreshNow(), 600);
      if (action === "rollback") setTimeout(() => void refreshWorkspace(), 1200);
    } catch (err) {
      handleError(err, "Could not " + action + " upgrade run");
    } finally {
      setControlBusy(null);
    }
  };

  const pipeline =
    strategy === "canary"
      ? "preflight → snapshot → migrate → canary_10 → canary_50 → rollout_100 → verify → completed"
      : "preflight → snapshot → migrate → green_deploy → health_gate → traffic_cutover → verify → completed";

  const runJob = activeRun?.job_id ? jobs.find((j) => j.id === activeRun.job_id) : undefined;

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={(activeProject?.name || "Project") + " / Upgrade Engine"}
        title="Upgrade Engine"
        description="Preflight checks, staged canary / blue-green rollouts with operator gates, and clean rollback."
        actions={<>
        <div className="flex flex-col items-end gap-2">
          <div className="flex items-center gap-2 rounded-lg border border-[#27272a] bg-[#111113] px-3.5 py-2">
            <Sparkles className="h-4 w-4 text-emerald-400" />
            <span className="text-xs text-zinc-400">Active Runtime:</span>
            <span className="whitespace-nowrap font-mono text-sm font-semibold text-emerald-400">v{currentVersion || "—"}</span>
          </div>
          <PollingControls polling={polling} intervalLabel={hasActiveRun ? "live 2.5s" : "idle 15s"} />
          </div>
        </>}
      />

      {error && <ErrorBanner message={error} onRetry={load} />}

      <div className="flex gap-1 rounded-lg border border-[#27272a] bg-[#111113] p-1 w-fit">
        {(["rollouts", "catalog"] as const).map((t) => (
          <button
            key={t}
            type="button"
            onClick={() => setView(t)}
            className={"rounded-md px-3 py-1.5 text-xs font-medium " + (view === t ? "bg-zinc-800 text-emerald-300" : "text-zinc-400 hover:text-zinc-100")}
          >
            {t === "rollouts" ? "Rollouts & Preflight" : "Release Catalog"}
          </button>
        ))}
      </div>

      {view === "catalog" && !loading && (
        <ReleaseCatalog
          releases={releases}
          currentVersion={currentVersion}
          busy={runningPreflight}
          onPreflight={(v) => {
            setView("rollouts");
            void handlePreflight(v);
            setTimeout(() => preflightAnchor.current?.scrollIntoView({ behavior: "smooth", block: "start" }), 50);
          }}
        />
      )}

      {/* Release picker */}
      {loading ? (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          <SkeletonCard />
          <SkeletonCard />
          <SkeletonCard />
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          {releases.map((rel) => {
            const isCurrent = rel.version === currentVersion;
            const isSelected = rel.version === selectedVersion;
            const d = semverDiff(currentVersion, rel.version);
            return (
              <button
                type="button"
                key={rel.version}
                onClick={() => {
                  setSelectedVersion(rel.version);
                  setPreflight(null);
                }}
                className={
                  "rounded-xl border p-5 text-left transition " +
                  (isSelected ? "border-emerald-500/50 bg-[#111113] ring-1 ring-emerald-500/20" : "border-[#27272a] bg-[#111113] hover:border-zinc-600")
                }
              >
                <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
                  <span className="whitespace-nowrap font-mono text-base font-semibold text-zinc-100">v{rel.version}</span>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <StatusPill status={rel.channel} />
                    {rel.breaking && <StatusPill status="breaking" />}
                  </div>
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-1.5">
                  <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                    {isCurrent ? "installed" : d + " upgrade"}
                  </span>
                  {!isCurrent && (
                    <span className="font-mono text-[10px] text-zinc-500">
                      v{currentVersion} → v{rel.version}
                    </span>
                  )}
                </div>
                <p className="mt-2 text-xs font-medium text-zinc-200">{rel.summary}</p>
                <p className="mt-1.5 text-[11px] leading-relaxed text-zinc-400">{rel.release_notes}</p>
                <div className="mt-4 flex items-center justify-between border-t border-[#27272a] pt-3">
                  <span className="font-mono text-[10px] text-zinc-500">min: v{rel.min_compatible_version}</span>
                  {isCurrent ? <span className="font-mono text-[11px] text-emerald-400">Installed</span> : isSelected ? <span className="font-mono text-[11px] text-emerald-300">Selected</span> : null}
                </div>
              </button>
            );
          })}
        </div>
      )}

      {/* Preflight & staged rollout controls */}
      <div ref={preflightAnchor} className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
        <div className="flex flex-wrap items-center justify-between gap-4 border-b border-[#27272a] pb-4">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">
              Preflight & Staged Rollout {selectedVersion ? "(Target: v" + selectedVersion + ")" : ""}
            </h2>
            <p className="mt-0.5 text-xs text-zinc-400">
              Pipeline: <span className="font-mono text-zinc-300">{pipeline}</span>
            </p>
            {selectedRelease && (
              <p className="mt-1 text-[11px] text-zinc-500">
                Semver diff: <span className="font-mono text-zinc-300">{diff}</span>
                {selectedRelease.breaking && <span className="ml-2 rounded border border-rose-500/30 bg-rose-500/10 px-1.5 py-0.5 text-rose-300">breaking changes</span>}
              </p>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="inline-flex rounded-lg border border-[#27272a] bg-zinc-950 p-0.5" role="radiogroup" aria-label="Rollout strategy">
              {(["canary", "blue-green"] as UpgradeStrategy[]).map((s) => (
                <button
                  key={s}
                  type="button"
                  role="radio"
                  aria-checked={strategy === s}
                  onClick={() => setStrategy(s)}
                  className={"rounded-md px-2.5 py-1 font-mono text-xs " + (strategy === s ? "bg-emerald-500/15 text-emerald-300" : "text-zinc-400 hover:text-zinc-200")}
                >
                  {s}
                </button>
              ))}
            </div>
            <label className="inline-flex cursor-pointer items-center gap-2 rounded-lg border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-300">
              <input type="checkbox" checked={autoAdvance} onChange={(e) => setAutoAdvance(e.target.checked)} className="accent-emerald-500" />
              Auto-advance stages
            </label>
            <ActionButton variant="secondary" loading={runningPreflight} disabled={!selectedVersion} onClick={() => handlePreflight(selectedVersion)}>
              <PlayCircle className="h-3.5 w-3.5" />
              Run Preflight Checks
            </ActionButton>
            <ActionButton
              loading={applying}
              disabled={!selectedVersion || selectedVersion === currentVersion || runs.some((r) => ACTIVE.includes(r.status)) || (!!preflight && !preflight.compatible)}
              onClick={handleApply}
            >
              <ArrowUpCircle className="h-3.5 w-3.5" />
              Apply Upgrade
            </ActionButton>
          </div>
        </div>

        {preflight ? (
          <div className="mt-4 space-y-2.5">
            <div className="flex flex-wrap items-center gap-2 text-[11px] text-zinc-400">
              <StatusPill status={preflight.compatible ? "passed" : "failed"} />
              <span>
                {preflight.checks.length} checks · {preflight.checks.reduce((s, c) => s + (c.duration_ms || 0), 0)}ms total · checked {fmtTime(preflight.checked_at)}
              </span>
            </div>
            {preflight.checks.map((chk) => (
              <div key={chk.name} className="rounded-lg border border-[#27272a] bg-zinc-950/70 px-4 py-3 text-xs">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="flex items-start gap-2.5">
                    {chk.status === "passed" && <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />}
                    {chk.status === "warning" && <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />}
                    {chk.status === "failed" && <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />}
                    <div>
                      <p className="font-mono font-medium text-zinc-100">
                        {chk.name}
                        {chk.severity && (
                          <span
                            className={
                              "ml-2 rounded border px-1.5 py-0.5 text-[10px] uppercase " +
                              (chk.severity === "blocker"
                                ? "border-rose-500/30 text-rose-300"
                                : chk.severity === "warning"
                                  ? "border-amber-500/30 text-amber-300"
                                  : "border-zinc-700 text-zinc-400")
                            }
                          >
                            {chk.severity}
                          </span>
                        )}
                        {chk.duration_ms !== undefined && <span className="ml-2 font-mono text-[10px] text-zinc-500">{chk.duration_ms}ms</span>}
                      </p>
                      <p className="mt-0.5 text-zinc-400">{chk.detail}</p>
                      {chk.remediation && (
                        <p className="mt-1 flex items-start gap-1 text-amber-300/90">
                          <Info className="mt-0.5 h-3 w-3 shrink-0" />
                          {chk.remediation}
                        </p>
                      )}
                      {chk.evidence && Object.keys(chk.evidence).length > 0 && <EvidenceDrawer evidence={chk.evidence} />}
                    </div>
                  </div>
                  <StatusPill status={chk.status === "passed" ? "pass" : chk.status === "warning" ? "warn" : "fail"} />
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className="mt-4 text-xs text-zinc-500">
            Select a release above and click <span className="font-medium text-zinc-300">Run Preflight Checks</span> to verify the version path, schema migrations,
            Worker runtime compatibility, R2 bindings, database health, active deployments and rollback snapshot.
          </p>
        )}
      </div>

      {/* Live active rollout */}
      <div className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-zinc-100">
            {activeRun && ACTIVE.includes(activeRun.status) ? "Live Active Rollout" : "Latest Rollout"}
          </h2>
          {runs.length > 1 && (
            <select
              aria-label="Select upgrade run"
              value={activeRun?.id || ""}
              onChange={(e) => setFocusedRunId(e.target.value)}
              className="rounded-md border border-[#27272a] bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-200"
            >
              {runs.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.id} · {r.status}
                </option>
              ))}
            </select>
          )}
        </div>
        {loading ? (
          <SkeletonTable rows={2} />
        ) : !activeRun ? (
          <div className="rounded-xl border border-[#27272a] bg-[#111113] p-6 text-center text-xs text-zinc-500">No upgrade runs recorded for this project yet.</div>
        ) : (
          <div className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2.5">
                <span className="font-mono text-sm font-semibold text-zinc-100">
                  v{activeRun.from_version} → v{activeRun.to_version}
                </span>
                <StatusPill status={activeRun.status} />
                <span className="rounded border border-[#27272a] bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-sky-300">{activeRun.strategy}</span>
                {activeRun.current_stage && (
                  <span className="rounded border border-[#27272a] bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-300">stage: {activeRun.current_stage}</span>
                )}
                <span className="font-mono text-[11px] text-zinc-500">{activeRun.auto_advance === false ? "manual gates" : "auto-advance"}</span>
                <span className="font-mono text-[11px] text-zinc-600">{activeRun.id}</span>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <ActionButton
                  size="sm"
                  variant="secondary"
                  disabled={!isAdmin || activeRun.status !== "running"}
                  loading={controlBusy === "pause"}
                  onClick={() => control(activeRun, "pause")}
                >
                  <Pause className="h-3 w-3" />
                  Pause
                </ActionButton>
                <ActionButton
                  size="sm"
                  disabled={!isAdmin || activeRun.status !== "paused"}
                  loading={controlBusy === "advance"}
                  onClick={() => control(activeRun, "advance")}
                >
                  <FastForward className="h-3 w-3" />
                  Advance Stage
                </ActionButton>
                <ActionButton
                  size="sm"
                  variant="secondary"
                  disabled={!isAdmin || activeRun.status === "rolled_back" || activeRun.status === "failed"}
                  loading={controlBusy === "rollback"}
                  onClick={() => control(activeRun, "rollback")}
                >
                  <RotateCcw className="h-3 w-3" />
                  Rollback
                </ActionButton>
              </div>
            </div>

            {activeRun.status === "paused" && (
              <p className="mt-3 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
                Rollout paused{activeRun.awaiting_advance ? " at a traffic gate" : " by operator"}. Inspect health metrics, then click <b>Advance Stage</b> or <b>Rollback</b>.
              </p>
            )}
            {!isAdmin && <p className="mt-3 text-[11px] text-zinc-500">Pause, Advance and Rollback require the admin role (current: {activeRole}).</p>}

            <div className="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-3">
              <div className="lg:col-span-2">
                <TrafficBar percent={activeRun.status === "rolled_back" ? 0 : activeRun.traffic_percent ?? 0} strategy={activeRun.strategy} />
              </div>
              <div className="rounded-lg border border-[#27272a] bg-zinc-950/70 p-3 text-[11px]">
                <p className="font-semibold text-zinc-300">Health metrics (stub)</p>
                {activeRun.health ? (
                  <div className="mt-1.5 grid grid-cols-3 gap-2 font-mono">
                    <div>
                      <p className="text-zinc-500">error rate</p>
                      <p className="text-zinc-100">{activeRun.health.error_rate_pct}%</p>
                    </div>
                    <div>
                      <p className="text-zinc-500">p95</p>
                      <p className="text-zinc-100">{activeRun.health.p95_latency_ms}ms</p>
                    </div>
                    <div>
                      <p className="text-zinc-500">status</p>
                      <p className={activeRun.health.healthy ? "text-emerald-300" : "text-rose-300"}>{activeRun.health.healthy ? "healthy" : "degraded"}</p>
                    </div>
                  </div>
                ) : (
                  <p className="mt-1.5 text-zinc-500">No samples yet.</p>
                )}
                {runJob && (
                  <p className="mt-2 font-mono text-zinc-500">
                    job {runJob.id} · {runJob.subject} · <span className="text-zinc-300">{runJob.status}</span> · attempt {runJob.attempts}/{runJob.max_attempts}
                  </p>
                )}
              </div>
            </div>

            {/* Timeline */}
            <ol className="mt-5 space-y-2">
              {activeRun.steps.map((step, idx) => (
                <li key={step.name + idx} className={"rounded-lg border px-3 py-2.5 " + stepTone(step.status)}>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-[11px] text-zinc-500">{idx + 1}.</span>
                      <span className="font-mono text-xs font-semibold text-zinc-100">{step.name}</span>
                      {step.traffic_percent !== undefined && step.traffic_percent > 0 && (
                        <span className="font-mono text-[10px] text-sky-300">{step.traffic_percent}% traffic</span>
                      )}
                    </div>
                    <div className="flex items-center gap-2 font-mono text-[10px] text-zinc-500">
                      <span>
                        {fmtTime(step.started_at)} → {fmtTime(step.completed_at)}
                      </span>
                      {step.duration_ms > 0 && <span>{step.duration_ms}ms</span>}
                      <StatusPill status={step.status} />
                    </div>
                  </div>
                  <p className="mt-1 text-[11px] text-zinc-400">{step.message}</p>
                  {step.logs && step.logs.length > 0 && (
                    <ul className="mt-1 space-y-0.5 font-mono text-[10px] text-zinc-500">
                      {step.logs.map((l, i) => (
                        <li key={i}>{l}</li>
                      ))}
                    </ul>
                  )}
                </li>
              ))}
            </ol>

            {activeRun.logs && activeRun.logs.length > 0 && (
              <div className="mt-4 rounded-lg border border-[#27272a] bg-black/40 p-3">
                <p className="mb-1.5 text-[11px] font-semibold text-zinc-400">Run logs</p>
                <pre className="max-h-48 overflow-auto whitespace-pre-wrap font-mono text-[10px] leading-relaxed text-zinc-400">{activeRun.logs.join("\n")}</pre>
              </div>
            )}
          </div>
        )}
      </div>

      {/* History */}
      {runs.length > 1 && (
        <div className="space-y-3">
          <h2 className="text-sm font-semibold text-zinc-100">Upgrade History</h2>
          <div className="overflow-x-auto rounded-xl border border-[#27272a] bg-[#111113]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[#27272a] text-[11px] uppercase text-zinc-500">
                <tr>
                  <th className="px-4 py-2">Run</th>
                  <th className="px-4 py-2">Path</th>
                  <th className="px-4 py-2">Strategy</th>
                  <th className="px-4 py-2">Status</th>
                  <th className="px-4 py-2">Traffic</th>
                  <th className="px-4 py-2">Started</th>
                </tr>
              </thead>
              <tbody>
                {runs.map((r) => (
                  <tr key={r.id} className="cursor-pointer border-b border-[#27272a]/60 hover:bg-zinc-900/50" onClick={() => setFocusedRunId(r.id)}>
                    <td className="px-4 py-2 font-mono text-zinc-300">{r.id}</td>
                    <td className="px-4 py-2 font-mono">
                      v{r.from_version} → v{r.to_version}
                    </td>
                    <td className="px-4 py-2 font-mono text-sky-300">{r.strategy}</td>
                    <td className="px-4 py-2">
                      <StatusPill status={r.status} />
                    </td>
                    <td className="px-4 py-2 font-mono">{r.status === "rolled_back" ? 0 : r.traffic_percent ?? (r.status === "completed" ? 100 : 0)}%</td>
                    <td className="px-4 py-2 font-mono text-zinc-500">{fmtTime(r.started_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
