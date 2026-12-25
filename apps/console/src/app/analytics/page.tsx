"use client";

import React, { useCallback, useEffect, useState } from "react";
import { BarChart3, RefreshCw, Send } from "lucide-react";
import { useConsole } from "@/components/ConsoleProvider";
import {
  fetchAnalyticsSettings,
  fetchAnalyticsSummary,
  sendTestAnalyticsBeacon,
  updateAnalyticsSettings,
  type AnalyticsRange,
  type AnalyticsSettings,
  type AnalyticsSummary,
  type UpdateAnalyticsSettingsInput,
} from "@/lib/analytics-api";
import { ExperienceGaugeCard } from "@/components/analytics/ExperienceGaugeCard";
import { WebVitalsGrid } from "@/components/analytics/WebVitalsGrid";
import { TrafficChartCard } from "@/components/analytics/TrafficChartCard";
import { AnalyticsSettingsPanel } from "@/components/analytics/AnalyticsSettingsPanel";

const RANGES: AnalyticsRange[] = ["24h", "7d", "30d"];

export default function AnalyticsPage() {
  const { projects, activeProject, setActiveProjectId, demoMode } = useConsole();
  const projectId = activeProject?.id || projects[0]?.id || "";

  const [range, setRange] = useState<AnalyticsRange>("7d");
  const [summary, setSummary] = useState<AnalyticsSummary | null>(null);
  const [settings, setSettings] = useState<AnalyticsSettings | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [sendingBeacon, setSendingBeacon] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const loadAll = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const [sum, cfg] = await Promise.all([
        fetchAnalyticsSummary(projectId, range, demoMode),
        fetchAnalyticsSettings(projectId, demoMode),
      ]);
      setSummary(sum);
      setSettings(cfg);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load analytics");
    } finally {
      setLoading(false);
    }
  }, [projectId, range, demoMode]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleSendTestBeacon = async () => {
    if (!projectId) return;
    setSendingBeacon(true);
    setError(null);
    setNotice(null);
    try {
      const res = await sendTestAnalyticsBeacon(projectId, demoMode);
      setNotice(
        `Test beacon accepted (pageview: ${res.pageview_recorded ? "recorded" : "skipped"}, ${res.vitals_recorded} Core Web Vitals ingested).`
      );
      await loadAll();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to send test beacon");
    } finally {
      setSendingBeacon(false);
    }
  };

  const handleSaveSettings = async (input: UpdateAnalyticsSettingsInput) => {
    if (!projectId) return;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const saved = await updateAnalyticsSettings(projectId, input, demoMode);
      setSettings(saved);
      setNotice("Edge Web Analytics settings saved.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to save settings");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div data-testid="analytics-page" className="mx-auto max-w-6xl space-y-6 p-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="inline-flex items-center gap-2 rounded-full border border-red-600/40 bg-red-600/10 px-3 py-1 text-xs font-semibold text-red-400">
            <BarChart3 className="h-3.5 w-3.5" />
            Privacy-First Edge Analytics &amp; Speed Insights
          </div>
          <h1 className="mt-2 text-2xl font-bold text-white">Web Analytics &amp; Core Web Vitals</h1>
          <p className="mt-1 text-sm text-zinc-400">
            Zero-cookie pageviews, Real Experience Score, and p75 Core Web Vitals automatically injected at the PopDeploy Edge.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {projects.length > 0 && (
            <select
              data-testid="analytics-project-select"
              value={projectId}
              onChange={(e) => setActiveProjectId(e.target.value)}
              className="rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-white"
            >
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          )}

          <div className="inline-flex rounded-lg border border-zinc-800 bg-zinc-950 p-0.5">
            {RANGES.map((r) => (
              <button
                key={r}
                type="button"
                data-testid={`analytics-range-${r}`}
                onClick={() => setRange(r)}
                className={`rounded-md px-3 py-1.5 text-xs font-semibold uppercase transition ${
                  range === r ? "bg-red-600 text-white" : "text-zinc-400 hover:text-white"
                }`}
              >
                {r}
              </button>
            ))}
          </div>

          <button
            type="button"
            data-testid="send-test-beacon-btn"
            disabled={!projectId || sendingBeacon}
            onClick={handleSendTestBeacon}
            className="inline-flex items-center gap-1.5 rounded-lg bg-white px-3.5 py-2 text-xs font-semibold text-black hover:bg-zinc-200 disabled:opacity-50"
          >
            <Send className="h-3.5 w-3.5" />
            {sendingBeacon ? "Sending..." : "Send Test Beacon"}
          </button>

          <button
            type="button"
            onClick={() => void loadAll()}
            disabled={loading}
            className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-200 hover:border-zinc-600"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
            Refresh
          </button>
        </div>
      </div>

      {notice && (
        <div
          data-testid="analytics-notice"
          className="rounded-lg border border-white/20 bg-white/5 px-4 py-2.5 text-xs text-white"
        >
          {notice}
        </div>
      )}
      {error && (
        <div className="rounded-lg border border-red-600/50 bg-red-600/10 px-4 py-2.5 text-xs text-red-400">
          {error}
        </div>
      )}

      {!projectId ? (
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-8 text-center text-sm text-zinc-400">
          Create or select a project to inspect Edge Web Analytics and Core Web Vitals.
        </div>
      ) : (
        <>
          {summary && (
            <>
              <ExperienceGaugeCard
                score={summary.experience_score}
                distribution={summary.rating_distribution}
                pageviews={summary.pageviews}
                uniqueVisitors={summary.unique_visitors}
              />
              <WebVitalsGrid vitals={summary.vitals} />
              <TrafficChartCard
                series={summary.time_series}
                topPages={summary.top_pages}
                topReferrers={summary.top_referrers}
                devices={summary.devices}
                countries={summary.countries}
              />
            </>
          )}
          {settings && (
            <AnalyticsSettingsPanel
              projectId={projectId}
              settings={settings}
              saving={saving}
              onSave={handleSaveSettings}
            />
          )}
        </>
      )}
    </div>
  );
}
