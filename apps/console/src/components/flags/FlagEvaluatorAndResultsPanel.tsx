"use client";

import { useState } from "react";
import { BarChart3, Check, Copy, Play, Sparkles, TrendingUp } from "lucide-react";
import {
  evaluateProjectFlags,
  recordFlagConversion,
  type FeatureFlag,
  type FeatureFlagEvaluation,
  type FeatureFlagResults,
  type FlagsRange,
} from "@/lib/flags-api";

interface Props {
  projectId: string;
  demoMode: boolean;
  selectedFlag: FeatureFlag | null;
  results: FeatureFlagResults | null;
  range: FlagsRange;
  onRangeChange: (r: FlagsRange) => void;
  onRefreshResults: () => Promise<void>;
}

export function FlagEvaluatorAndResultsPanel({
  projectId,
  demoMode,
  selectedFlag,
  results,
  range,
  onRangeChange,
  onRefreshResults,
}: Props) {
  const [subjectId, setSubjectId] = useState("user_gidion_42");
  const [country, setCountry] = useState("TZ");
  const [device, setDevice] = useState("mobile");
  const [lcpMs, setLcpMs] = useState("1320");
  const [evalResult, setEvalResult] = useState<FeatureFlagEvaluation | null>(null);
  const [evalBusy, setEvalBusy] = useState(false);
  const [convBusy, setConvBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [copied, setCopied] = useState(false);

  async function runEvaluate() {
    if (!selectedFlag) return;
    setEvalBusy(true);
    setNotice("");
    try {
      const lcp = Number(lcpMs) > 0 ? Number(lcpMs) : undefined;
      const out = await evaluateProjectFlags(
        projectId,
        {
          subject_id: subjectId.trim() || "anon",
          country: country.trim().toUpperCase(),
          device,
          keys: [selectedFlag.key],
          record_exposure: true,
          lcp_ms: lcp,
        },
        demoMode,
      );
      const ev = out.flags[selectedFlag.key] || out.evaluations[0] || null;
      setEvalResult(ev);
      await onRefreshResults();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Evaluation failed");
    } finally {
      setEvalBusy(false);
    }
  }

  async function fireConversion() {
    if (!selectedFlag) return;
    setConvBusy(true);
    setNotice("");
    try {
      const variant = evalResult?.variant || selectedFlag.variants?.[1]?.name || selectedFlag.default_variant;
      const lcp = Number(lcpMs) > 0 ? Number(lcpMs) : undefined;
      await recordFlagConversion(
        projectId,
        {
          flag_key: selectedFlag.key,
          variant,
          subject_id: subjectId.trim() || "anon",
          lcp_ms: lcp,
          conversion_value: 29,
        },
        demoMode,
      );
      setNotice(`Recorded conversion for "${variant}" (+$29.00)`);
      await onRefreshResults();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Conversion failed");
    } finally {
      setConvBusy(false);
    }
  }

  const sdkSnippet = `import { createClient } from "@popdeploy/sdk";

const pop = createClient("https://api.popdeploy.dev/${projectId || "prj_id"}", "pk_live_...");

// Zero-latency sticky evaluation + exposure attribution
const { data } = await pop.flags.evaluate({
  subject_id: "${subjectId}",
  country: "${country}",
  device: "${device}",
});
const variant = data?.flags["${selectedFlag?.key || "checkout_v2"}"]?.variant;

// Track A/B conversion with Upgrade 20 Core Web Vitals LCP
await pop.flags.trackConversion("${selectedFlag?.key || "checkout_v2"}", variant || "control", {
  subject_id: "${subjectId}",
  lcp_ms: 1320,
  conversion_value: 29,
});`;

  function copySnippet() {
    navigator.clipboard?.writeText(sdkSnippet).catch(() => {});
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  }

  if (!selectedFlag) {
    return (
      <div className="rounded-xl border border-white/10 bg-[#09090b] p-6 text-xs text-zinc-400">
        Select a feature flag on the left to test deterministic Edge evaluation and inspect A/B experiment results.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      {/* Live Edge Evaluator */}
      <div className="rounded-xl border border-white/10 bg-[#09090b] p-5" data-testid="flag-evaluator-panel">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-red-500" />
            <h3 className="text-sm font-bold text-white">Live Edge Evaluator</h3>
          </div>
          <span className="font-mono text-[11px] text-zinc-400">{selectedFlag.key}</span>
        </div>

        <div className="mt-3 grid gap-2 sm:grid-cols-2">
          <div>
            <label className="text-[11px] text-zinc-400">Subject / User ID</label>
            <input
              data-testid="eval-subject-input"
              value={subjectId}
              onChange={(e) => setSubjectId(e.target.value)}
              className="mt-1 w-full rounded-lg border border-white/15 bg-black px-2.5 py-1.5 font-mono text-xs text-white"
            />
          </div>
          <div className="grid grid-cols-3 gap-2">
            <div>
              <label className="text-[11px] text-zinc-400">Country</label>
              <input
                data-testid="eval-country-input"
                value={country}
                onChange={(e) => setCountry(e.target.value)}
                className="mt-1 w-full rounded-lg border border-white/15 bg-black px-2 py-1.5 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="text-[11px] text-zinc-400">Device</label>
              <select
                value={device}
                onChange={(e) => setDevice(e.target.value)}
                className="mt-1 w-full rounded-lg border border-white/15 bg-black px-1.5 py-1.5 text-xs text-white"
              >
                <option value="mobile">mobile</option>
                <option value="desktop">desktop</option>
              </select>
            </div>
            <div>
              <label className="text-[11px] text-zinc-400">LCP (ms)</label>
              <input
                value={lcpMs}
                onChange={(e) => setLcpMs(e.target.value)}
                className="mt-1 w-full rounded-lg border border-white/15 bg-black px-2 py-1.5 font-mono text-xs text-white"
              />
            </div>
          </div>
        </div>

        <div className="mt-3 flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={evalBusy}
            data-testid="run-flag-eval-btn"
            onClick={runEvaluate}
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-1.5 text-xs font-bold text-white hover:bg-red-500 disabled:opacity-50"
          >
            <Play className="h-3.5 w-3.5" />
            {evalBusy ? "Evaluating..." : "Evaluate & Log Exposure"}
          </button>
          <button
            type="button"
            disabled={convBusy}
            data-testid="track-flag-conversion-btn"
            onClick={fireConversion}
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/20 bg-white/[0.05] px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-white/10 disabled:opacity-50"
          >
            <TrendingUp className="h-3.5 w-3.5 text-red-400" />
            {convBusy ? "Recording..." : "Track Conversion"}
          </button>
        </div>

        {evalResult && (
          <div
            data-testid="flag-eval-result"
            className="mt-3 grid grid-cols-3 gap-2 rounded-lg border border-white/10 bg-black p-3 text-xs"
          >
            <div>
              <span className="block text-[10px] uppercase tracking-wider text-zinc-500">Variant</span>
              <span className="font-mono font-bold text-white">{evalResult.variant}</span>
            </div>
            <div>
              <span className="block text-[10px] uppercase tracking-wider text-zinc-500">Reason</span>
              <span className="font-mono text-red-400">{evalResult.reason}</span>
            </div>
            <div>
              <span className="block text-[10px] uppercase tracking-wider text-zinc-500">Sticky Bucket</span>
              <span className="font-mono text-zinc-200">{evalResult.bucket} / 99</span>
            </div>
          </div>
        )}
        {notice && <p className="mt-2 text-xs text-emerald-400">{notice}</p>}
      </div>

      {/* A/B Experiment Results + Upgrade 20 LCP Attribution */}
      <div className="rounded-xl border border-white/10 bg-[#09090b] p-5" data-testid="flag-ab-results-panel">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <BarChart3 className="h-4 w-4 text-red-500" />
            <h3 className="text-sm font-bold text-white">A/B Experiment Lift &amp; Core Web Vitals</h3>
          </div>
          <div className="flex items-center gap-1 rounded-lg border border-white/10 bg-black p-0.5 text-[11px]">
            {(["24h", "7d", "30d"] as FlagsRange[]).map((r) => (
              <button
                key={r}
                type="button"
                onClick={() => onRangeChange(r)}
                className={
                  "rounded px-2 py-0.5 font-mono transition " +
                  (range === r ? "bg-red-600 text-white" : "text-zinc-400 hover:text-white")
                }
              >
                {r}
              </button>
            ))}
          </div>
        </div>

        <div className="mt-3 overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-white/10 text-[11px] uppercase tracking-wider text-zinc-500">
                <th className="py-2 pr-3">Variant</th>
                <th className="py-2 pr-3">Exposures</th>
                <th className="py-2 pr-3">Conv.</th>
                <th className="py-2 pr-3">CVR</th>
                <th className="py-2 pr-3">Lift</th>
                <th className="py-2">Avg LCP</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-white/5">
              {(results?.variants || []).map((v) => (
                <tr key={v.variant} className="text-zinc-200">
                  <td className="py-2 pr-3 font-mono font-semibold text-white">
                    {v.variant}
                    {v.confidence === "baseline" && (
                      <span className="ml-1.5 rounded bg-white/10 px-1.5 py-0.5 text-[10px] text-zinc-400">ctrl</span>
                    )}
                  </td>
                  <td className="py-2 pr-3 font-mono">{v.exposures}</td>
                  <td className="py-2 pr-3 font-mono">{v.conversions}</td>
                  <td className="py-2 pr-3 font-mono">{v.conversion_rate.toFixed(1)}%</td>
                  <td className="py-2 pr-3 font-mono">
                    {v.confidence === "baseline" ? (
                      <span className="text-zinc-500">—</span>
                    ) : (
                      <span className={v.lift_pct >= 0 ? "text-emerald-400" : "text-red-400"}>
                        {v.lift_pct >= 0 ? "+" : ""}{v.lift_pct.toFixed(1)}%
                      </span>
                    )}
                  </td>
                  <td className="py-2 font-mono text-zinc-300">
                    {v.avg_lcp_ms > 0 ? `${Math.round(v.avg_lcp_ms)} ms` : "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      {/* SDK Quickstart */}
      <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
        <div className="flex items-center justify-between">
          <span className="text-xs font-semibold text-white">@popdeploy/sdk · pop.flags</span>
          <button
            type="button"
            onClick={copySnippet}
            className="inline-flex items-center gap-1 rounded border border-white/15 px-2 py-1 text-[11px] text-zinc-300 hover:text-white"
          >
            {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
        <pre className="mt-2 overflow-x-auto rounded-lg bg-black p-3 font-mono text-[11px] text-zinc-300">
          <code>{sdkSnippet}</code>
        </pre>
      </div>
    </div>
  );
}
