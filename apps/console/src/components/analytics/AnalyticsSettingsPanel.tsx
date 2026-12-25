"use client";

import React, { useState } from "react";
import { Check, Copy, ShieldCheck } from "lucide-react";
import {
  getAnalyticsBeaconUrl,
  type AnalyticsSettings,
  type UpdateAnalyticsSettingsInput,
} from "@/lib/analytics-api";

interface Props {
  projectId: string;
  settings: AnalyticsSettings;
  saving: boolean;
  onSave: (input: UpdateAnalyticsSettingsInput) => Promise<void>;
}

export function AnalyticsSettingsPanel({ projectId, settings, saving, onSave }: Props) {
  const [enabled, setEnabled] = useState(settings.enabled);
  const [vitalsEnabled, setVitalsEnabled] = useState(settings.vitals_enabled);
  const [autoInject, setAutoInject] = useState(settings.auto_inject_beacon);
  const [sampleRate, setSampleRate] = useState(settings.sample_rate);
  const [copied, setCopied] = useState(false);

  React.useEffect(() => {
    setEnabled(settings.enabled);
    setVitalsEnabled(settings.vitals_enabled);
    setAutoInject(settings.auto_inject_beacon);
    setSampleRate(settings.sample_rate);
  }, [settings]);

  const beaconUrl = getAnalyticsBeaconUrl(projectId);
  const snippet = `<script defer src="${beaconUrl}"></script>`;

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(snippet);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      // ignore clipboard errors in headless mode
    }
  };

  return (
    <div
      data-testid="analytics-settings-panel"
      className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div className="flex items-center gap-2 text-sm font-semibold text-white">
            <ShieldCheck className="h-4 w-4 text-red-500" />
            Edge Beacon &amp; Privacy Settings
          </div>
          <p className="text-xs text-zinc-400">
            Auto-injected into deployed PopDeploy Edge CDN HTML responses via first-party <code className="text-zinc-200">/_popdeploy/beacon.js</code>.
          </p>
        </div>
        <button
          type="button"
          data-testid="analytics-save-settings-btn"
          disabled={saving}
          onClick={() =>
            onSave({
              enabled,
              vitals_enabled: vitalsEnabled,
              auto_inject_beacon: autoInject,
              sample_rate: sampleRate,
            })
          }
          className="rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
        >
          {saving ? "Saving..." : "Save Settings"}
        </button>
      </div>

      <div className="grid gap-3 md:grid-cols-4">
        <label className="flex items-center justify-between rounded-lg border border-zinc-800 bg-black p-3 text-xs text-zinc-200">
          <span>Analytics Enabled</span>
          <input
            type="checkbox"
            data-testid="analytics-toggle-enabled"
            checked={enabled}
            onChange={(e) => setEnabled(e.target.checked)}
            className="h-4 w-4 accent-red-600"
          />
        </label>

        <label className="flex items-center justify-between rounded-lg border border-zinc-800 bg-black p-3 text-xs text-zinc-200">
          <span>Core Web Vitals</span>
          <input
            type="checkbox"
            data-testid="analytics-toggle-vitals"
            checked={vitalsEnabled}
            onChange={(e) => setVitalsEnabled(e.target.checked)}
            className="h-4 w-4 accent-red-600"
          />
        </label>

        <label className="flex items-center justify-between rounded-lg border border-zinc-800 bg-black p-3 text-xs text-zinc-200">
          <span>Auto-Inject Edge Beacon</span>
          <input
            type="checkbox"
            data-testid="analytics-toggle-autoinject"
            checked={autoInject}
            onChange={(e) => setAutoInject(e.target.checked)}
            className="h-4 w-4 accent-red-600"
          />
        </label>

        <label className="flex items-center justify-between gap-2 rounded-lg border border-zinc-800 bg-black p-3 text-xs text-zinc-200">
          <span>Sample Rate</span>
          <select
            data-testid="analytics-sample-rate-select"
            value={String(sampleRate)}
            onChange={(e) => setSampleRate(Number(e.target.value))}
            className="rounded border border-zinc-700 bg-zinc-900 px-2 py-1 text-xs text-white"
          >
            <option value="1">100%</option>
            <option value="0.75">75%</option>
            <option value="0.5">50%</option>
            <option value="0.25">25%</option>
            <option value="0.1">10%</option>
          </select>
        </label>
      </div>

      <div className="rounded-lg border border-zinc-800 bg-black p-3">
        <div className="mb-1.5 flex items-center justify-between">
          <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
            Manual Script Tag (for external or custom sites)
          </span>
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1 rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-200 hover:border-red-500"
          >
            {copied ? <Check className="h-3 w-3 text-white" /> : <Copy className="h-3 w-3" />}
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
        <code data-testid="analytics-beacon-snippet" className="block overflow-x-auto font-mono text-xs text-red-400">
          {snippet}
        </code>
      </div>
    </div>
  );
}
