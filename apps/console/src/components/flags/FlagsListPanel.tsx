"use client";

import { AlertOctagon, Flag, ShieldAlert, Sliders, Trash2 } from "lucide-react";
import type { FeatureFlag } from "@/lib/flags-api";

interface Props {
  flags: FeatureFlag[];
  selectedFlagId: string;
  busyId: string | null;
  onSelect: (flag: FeatureFlag) => void;
  onToggleEnabled: (flag: FeatureFlag) => void;
  onToggleKillSwitch: (flag: FeatureFlag) => void;
  onChangeRollout: (flag: FeatureFlag, pct: number) => void;
  onDelete: (flag: FeatureFlag) => void;
}

export function FlagsListPanel({
  flags,
  selectedFlagId,
  busyId,
  onSelect,
  onToggleEnabled,
  onToggleKillSwitch,
  onChangeRollout,
  onDelete,
}: Props) {
  if (flags.length === 0) {
    return (
      <div className="rounded-xl border border-white/10 bg-[#09090b] p-8 text-center">
        <Flag className="mx-auto h-8 w-8 text-red-500" />
        <p className="mt-3 text-sm font-semibold text-white">No feature flags yet</p>
        <p className="mt-1 text-xs text-zinc-400">
          Create a Boolean rollout, Multivariate flag, or A/B Experiment to start targeting users at the Edge.
        </p>
      </div>
    );
  }

  return (
    <div className="space-y-3" data-testid="flags-list">
      {flags.map((flag) => {
        const selected = flag.id === selectedFlagId;
        const busy = busyId === flag.id;
        const typeLabel =
          flag.flag_type === "experiment"
            ? "A/B Experiment"
            : flag.flag_type === "multivariate"
            ? "Multivariate"
            : "Boolean";
        return (
          <div
            key={flag.id}
            data-testid={"flag-card-" + flag.key}
            onClick={() => onSelect(flag)}
            className={
              "cursor-pointer rounded-xl border p-4 transition " +
              (flag.kill_switched
                ? "border-red-500/70 bg-red-950/20"
                : selected
                ? "border-white/35 bg-[#111114]"
                : "border-white/10 bg-[#09090b] hover:border-white/25")
            }
          >
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-sm font-bold text-white">{flag.key}</span>
                  <span className="rounded-full border border-white/15 bg-white/[0.04] px-2 py-0.5 text-[11px] font-medium text-zinc-300">
                    {typeLabel}
                  </span>
                  <span className="font-mono text-[11px] text-zinc-500">v{flag.version}</span>
                  {flag.kill_switched && (
                    <span
                      data-testid={"kill-switch-badge-" + flag.key}
                      className="inline-flex items-center gap-1 rounded-full border border-red-500 bg-red-600/20 px-2.5 py-0.5 text-[11px] font-bold uppercase tracking-wider text-red-400"
                    >
                      <AlertOctagon className="h-3 w-3" />
                      KILL SWITCH ACTIVE
                    </span>
                  )}
                </div>
                <p className="mt-1 text-xs font-medium text-zinc-200">{flag.name}</p>
                {flag.description && (
                  <p className="mt-0.5 text-xs text-zinc-400">{flag.description}</p>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2" onClick={(e) => e.stopPropagation()}>
                <button
                  type="button"
                  disabled={busy}
                  data-testid={"toggle-flag-enabled-" + flag.key}
                  onClick={() => onToggleEnabled(flag)}
                  className={
                    "rounded-lg border px-2.5 py-1.5 text-xs font-semibold transition " +
                    (flag.enabled
                      ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/20"
                      : "border-white/15 bg-white/[0.04] text-zinc-400 hover:text-white")
                  }
                >
                  {flag.enabled ? "Enabled" : "Disabled"}
                </button>

                <button
                  type="button"
                  disabled={busy}
                  data-testid={"kill-switch-btn-" + flag.key}
                  onClick={() => onToggleKillSwitch(flag)}
                  className={
                    "inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-bold transition " +
                    (flag.kill_switched
                      ? "border-white/25 bg-white text-black hover:bg-zinc-200"
                      : "border-red-500 bg-red-600 text-white hover:bg-red-500")
                  }
                >
                  <ShieldAlert className="h-3.5 w-3.5" />
                  {flag.kill_switched ? "Disarm Kill Switch" : "Instant Kill Switch"}
                </button>

                <button
                  type="button"
                  disabled={busy}
                  aria-label="Delete flag"
                  onClick={() => onDelete(flag)}
                  className="rounded-lg border border-white/10 p-1.5 text-zinc-400 transition hover:border-red-500/40 hover:text-red-400"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>

            <div className="mt-3 flex flex-wrap items-center justify-between gap-3 border-t border-white/10 pt-3">
              <div className="flex items-center gap-3" onClick={(e) => e.stopPropagation()}>
                <Sliders className="h-3.5 w-3.5 text-zinc-400" />
                <span className="text-xs text-zinc-400">Rollout:</span>
                <input
                  type="range"
                  min={0}
                  max={100}
                  step={5}
                  value={flag.rollout_percent}
                  disabled={busy}
                  onChange={(e) => onChangeRollout(flag, Number(e.target.value))}
                  className="h-1.5 w-28 accent-red-600"
                />
                <span className="font-mono text-xs font-bold text-white">{flag.rollout_percent}%</span>
              </div>

              <div className="flex flex-wrap items-center gap-2 text-[11px] text-zinc-400">
                <span>
                  Variants:{" "}
                  <strong className="text-zinc-200">
                    {(flag.variants || []).map((v) => `${v.name} (${v.weight}%)`).join(" · ") || "off / on"}
                  </strong>
                </span>
                {flag.targeting_rules?.length > 0 && (
                  <span className="rounded border border-red-500/30 bg-red-500/10 px-2 py-0.5 text-red-300">
                    {flag.targeting_rules.length} targeting rule{flag.targeting_rules.length === 1 ? "" : "s"}
                  </span>
                )}
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}
