"use client";

import { useCallback, useEffect, useState } from "react";
import { Flag, Plus, RefreshCw, ShieldAlert } from "lucide-react";
import { useConsole } from "@/components/ConsoleProvider";
import {
  createFeatureFlag,
  deleteFeatureFlag,
  getFeatureFlagResults,
  getFlagsManifestUrl,
  listFeatureFlags,
  toggleFlagKillSwitch,
  updateFeatureFlag,
  type CreateFeatureFlagInput,
  type FeatureFlag,
  type FeatureFlagResults,
  type FlagsRange,
} from "@/lib/flags-api";
import { FlagsListPanel } from "@/components/flags/FlagsListPanel";
import { CreateFlagModal } from "@/components/flags/CreateFlagModal";
import { FlagEvaluatorAndResultsPanel } from "@/components/flags/FlagEvaluatorAndResultsPanel";

export default function FeatureFlagsPage() {
  const { activeProject, demoMode } = useConsole();
  const [flags, setFlags] = useState<FeatureFlag[]>([]);
  const [selectedId, setSelectedId] = useState<string>("");
  const [results, setResults] = useState<FeatureFlagResults | null>(null);
  const [range, setRange] = useState<FlagsRange>("7d");
  const [loading, setLoading] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [notice, setNotice] = useState("");

  const projectId = activeProject?.id || "";
  const selectedFlag = flags.find((f) => f.id === selectedId) || flags[0] || null;

  const loadFlags = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    try {
      const list = await listFeatureFlags(projectId, demoMode);
      setFlags(list);
      setSelectedId((prev) => (prev && list.some((f) => f.id === prev) ? prev : list[0]?.id || ""));
    } catch {
      // keep state on transient error
    } finally {
      setLoading(false);
    }
  }, [projectId, demoMode]);

  const loadResults = useCallback(async () => {
    if (!projectId || !selectedFlag) {
      setResults(null);
      return;
    }
    try {
      const res = await getFeatureFlagResults(projectId, selectedFlag.id, range, demoMode);
      setResults(res);
    } catch {
      setResults(null);
    }
  }, [projectId, selectedFlag, range, demoMode]);

  useEffect(() => {
    loadFlags();
  }, [loadFlags]);

  useEffect(() => {
    loadResults();
  }, [loadResults]);

  async function handleCreate(input: CreateFeatureFlagInput) {
    if (!projectId) return;
    const created = await createFeatureFlag(projectId, input, demoMode);
    setNotice(`Created flag "${created.key}" (v${created.version})`);
    await loadFlags();
    setSelectedId(created.id);
  }

  async function handleToggleEnabled(flag: FeatureFlag) {
    setBusyId(flag.id);
    try {
      await updateFeatureFlag(projectId, flag.id, { enabled: !flag.enabled }, demoMode);
      await loadFlags();
    } finally {
      setBusyId(null);
    }
  }

  async function handleToggleKillSwitch(flag: FeatureFlag) {
    setBusyId(flag.id);
    try {
      const updated = await toggleFlagKillSwitch(projectId, flag.id, !flag.kill_switched, demoMode);
      setNotice(
        updated.kill_switched
          ? `KILL SWITCH ENGAGED for "${updated.key}" — forcing default variant "${updated.default_variant}" at the Edge (v${updated.version}).`
          : `Kill switch disarmed for "${updated.key}" (v${updated.version}).`
      );
      await loadFlags();
    } finally {
      setBusyId(null);
    }
  }

  async function handleRolloutChange(flag: FeatureFlag, pct: number) {
    setBusyId(flag.id);
    try {
      await updateFeatureFlag(projectId, flag.id, { rollout_percent: pct }, demoMode);
      await loadFlags();
    } finally {
      setBusyId(null);
    }
  }

  async function handleDelete(flag: FeatureFlag) {
    setBusyId(flag.id);
    try {
      await deleteFeatureFlag(projectId, flag.id, demoMode);
      setNotice(`Deleted flag "${flag.key}"`);
      await loadFlags();
    } finally {
      setBusyId(null);
    }
  }

  const activeKillSwitches = flags.filter((f) => f.kill_switched).length;

  return (
    <div className="space-y-6" data-testid="flags-page">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="inline-flex items-center gap-2 rounded-full border border-red-500/30 bg-red-500/10 px-3 py-1 text-xs font-semibold text-red-400">
            <Flag className="h-3.5 w-3.5" />
            Edge Feature Flags &amp; A/B Experiments
          </div>
          <h1 className="mt-2 text-2xl font-bold tracking-tight text-white">
            Feature Flags, Rollouts &amp; Instant Kill Switches
          </h1>
          <p className="mt-1 max-w-2xl text-sm text-zinc-400">
            Deterministic sticky bucketing at the Edge with zero redeploy, 1-click Instant Kill Switches, and built-in A/B conversion lift paired with Core Web Vitals (LCP).
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => { loadFlags(); loadResults(); }}
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/15 bg-white/[0.03] px-3 py-2 text-xs font-medium text-zinc-200 hover:bg-white/[0.08]"
          >
            <RefreshCw className={"h-3.5 w-3.5 " + (loading ? "animate-spin" : "")} />
            Refresh
          </button>
          <button
            type="button"
            data-testid="open-create-flag-btn"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-bold text-white hover:bg-red-500"
          >
            <Plus className="h-3.5 w-3.5" />
            New Feature Flag
          </button>
        </div>
      </div>

      {/* KPI Strip */}
      <div className="grid gap-3 sm:grid-cols-3">
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <p className="text-xs text-zinc-400">Total Flags &amp; Experiments</p>
          <p className="mt-1 font-mono text-2xl font-bold text-white">{flags.length}</p>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <p className="text-xs text-zinc-400">Active Kill Switches</p>
          <p className={"mt-1 flex items-center gap-2 font-mono text-2xl font-bold " + (activeKillSwitches > 0 ? "text-red-500" : "text-white")}>
            {activeKillSwitches > 0 && <ShieldAlert className="h-5 w-5" />}
            {activeKillSwitches}
          </p>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <p className="text-xs text-zinc-400">Edge Worker Snapshot Endpoint</p>
          <p className="mt-1 truncate font-mono text-xs text-zinc-300" title={getFlagsManifestUrl(projectId)}>
            /_popdeploy/flags · 15s ETag cache
          </p>
        </div>
      </div>

      {notice && (
        <div
          data-testid="flags-notice"
          className="rounded-xl border border-red-500/35 bg-red-500/10 px-4 py-3 text-xs font-medium text-red-200"
        >
          {notice}
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-12">
        <div className="lg:col-span-7">
          <FlagsListPanel
            flags={flags}
            selectedFlagId={selectedFlag?.id || ""}
            busyId={busyId}
            onSelect={(f) => setSelectedId(f.id)}
            onToggleEnabled={handleToggleEnabled}
            onToggleKillSwitch={handleToggleKillSwitch}
            onChangeRollout={handleRolloutChange}
            onDelete={handleDelete}
          />
        </div>
        <div className="lg:col-span-5">
          <FlagEvaluatorAndResultsPanel
            projectId={projectId}
            demoMode={demoMode}
            selectedFlag={selectedFlag}
            results={results}
            range={range}
            onRangeChange={setRange}
            onRefreshResults={loadResults}
          />
        </div>
      </div>

      <CreateFlagModal
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        onCreate={handleCreate}
      />
    </div>
  );
}
