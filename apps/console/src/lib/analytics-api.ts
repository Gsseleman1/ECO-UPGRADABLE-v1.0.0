import { apiClient, getApiBaseUrl } from "./api";
import { fetchWithTimeout } from "./request-policy";

export type AnalyticsRange = "24h" | "7d" | "30d";

export interface AnalyticsTimeBucket {
  bucket: string;
  pageviews: number;
  visitors: number;
}

export interface AnalyticsTopItem {
  key: string;
  count: number;
  visitors?: number;
}

export interface AnalyticsVitalSummary {
  metric: "LCP" | "INP" | "CLS" | "FCP" | "TTFB" | string;
  p75: number;
  unit: string;
  rating: "good" | "needs-improvement" | "poor" | "no-data" | string;
  good_pct: number;
  needs_improvement_pct: number;
  poor_pct: number;
  samples: number;
}

export interface AnalyticsRatingDist {
  good_pct: number;
  needs_improvement_pct: number;
  poor_pct: number;
  total_samples: number;
}

export interface AnalyticsSummary {
  project_id: string;
  range: AnalyticsRange | string;
  pageviews: number;
  unique_visitors: number;
  experience_score: number;
  time_series: AnalyticsTimeBucket[];
  top_pages: AnalyticsTopItem[];
  top_referrers: AnalyticsTopItem[];
  devices: AnalyticsTopItem[];
  countries: AnalyticsTopItem[];
  vitals: AnalyticsVitalSummary[];
  rating_distribution: AnalyticsRatingDist;
}

export interface AnalyticsSettings {
  project_id: string;
  enabled: boolean;
  vitals_enabled: boolean;
  auto_inject_beacon: boolean;
  sample_rate: number;
  updated_at: string;
}

export interface UpdateAnalyticsSettingsInput {
  enabled?: boolean;
  vitals_enabled?: boolean;
  auto_inject_beacon?: boolean;
  sample_rate?: number;
}


export function getAnalyticsBeaconUrl(projectId: string): string {
  return `${getApiBaseUrl()}/api/v1/projects/${projectId}/analytics/beacon.js`;
}

export function getAnalyticsCollectUrl(projectId: string): string {
  return `${getApiBaseUrl()}/api/v1/projects/${projectId}/analytics/collect`;
}

// --- Demo Mode state (isolated to Demo Mode only; never used in Live Mode) ---
const demoExtraBeacons: Record<string, number> = {};
const demoSettingsMap: Record<string, AnalyticsSettings> = {};

function getDemoSettings(projectId: string): AnalyticsSettings {
  if (!demoSettingsMap[projectId]) {
    demoSettingsMap[projectId] = {
      project_id: projectId,
      enabled: true,
      vitals_enabled: true,
      auto_inject_beacon: true,
      sample_rate: 1.0,
      updated_at: new Date().toISOString(),
    };
  }
  return demoSettingsMap[projectId];
}

function buildDemoSummary(projectId: string, range: AnalyticsRange): AnalyticsSummary {
  const extra = demoExtraBeacons[projectId] || 0;
  const mult = range === "24h" ? 1 : range === "7d" ? 6 : 22;
  const bucketCount = range === "24h" ? 12 : range === "7d" ? 7 : 10;
  const time_series: AnalyticsTimeBucket[] = [];
  for (let i = 0; i < bucketCount; i++) {
    const label =
      range === "24h"
        ? `${String((i * 2) % 24).padStart(2, "0")}:00`
        : `Day ${i + 1}`;
    const basePv = Math.round((180 + ((i * 53) % 140)) * (range === "24h" ? 0.45 : mult / 5));
    const add = i === bucketCount - 1 ? extra : 0;
    time_series.push({
      bucket: label,
      pageviews: basePv + add,
      visitors: Math.round(basePv * 0.68) + add,
    });
  }
  const totalPv = time_series.reduce((s, b) => s + b.pageviews, 0);
  const totalUv = time_series.reduce((s, b) => s + b.visitors, 0);
  return {
    project_id: projectId,
    range,
    pageviews: totalPv,
    unique_visitors: totalUv,
    experience_score: 94,
    time_series,
    top_pages: [
      { key: "/", count: Math.round(totalPv * 0.36) + extra, visitors: Math.round(totalUv * 0.38) + extra },
      { key: "/pricing", count: Math.round(totalPv * 0.21), visitors: Math.round(totalUv * 0.22) },
      { key: "/docs/quickstart", count: Math.round(totalPv * 0.17), visitors: Math.round(totalUv * 0.16) },
      { key: "/checkout", count: Math.round(totalPv * 0.14), visitors: Math.round(totalUv * 0.13) },
      { key: "/templates", count: Math.round(totalPv * 0.12), visitors: Math.round(totalUv * 0.11) },
    ],
    top_referrers: [
      { key: "Direct", count: Math.round(totalPv * 0.42) + extra },
      { key: "google.com", count: Math.round(totalPv * 0.28) },
      { key: "github.com", count: Math.round(totalPv * 0.18) },
      { key: "x.com", count: Math.round(totalPv * 0.12) },
    ],
    devices: [
      { key: "desktop", count: Math.round(totalPv * 0.56) + extra },
      { key: "mobile", count: Math.round(totalPv * 0.39) },
      { key: "tablet", count: Math.round(totalPv * 0.05) },
    ],
    countries: [
      { key: "TZ", count: Math.round(totalPv * 0.34) + extra },
      { key: "KE", count: Math.round(totalPv * 0.22) },
      { key: "US", count: Math.round(totalPv * 0.19) },
      { key: "GB", count: Math.round(totalPv * 0.14) },
      { key: "NG", count: Math.round(totalPv * 0.11) },
    ],
    vitals: [
      { metric: "LCP", p75: 1380, unit: "ms", rating: "good", good_pct: 91.2, needs_improvement_pct: 6.8, poor_pct: 2.0, samples: 420 + extra },
      { metric: "INP", p75: 88, unit: "ms", rating: "good", good_pct: 94.5, needs_improvement_pct: 4.1, poor_pct: 1.4, samples: 390 + extra },
      { metric: "CLS", p75: 0.03, unit: "", rating: "good", good_pct: 96.0, needs_improvement_pct: 3.0, poor_pct: 1.0, samples: 410 + extra },
      { metric: "FCP", p75: 760, unit: "ms", rating: "good", good_pct: 93.1, needs_improvement_pct: 5.4, poor_pct: 1.5, samples: 420 + extra },
      { metric: "TTFB", p75: 210, unit: "ms", rating: "good", good_pct: 95.8, needs_improvement_pct: 3.2, poor_pct: 1.0, samples: 420 + extra },
    ],
    rating_distribution: {
      good_pct: 94.1,
      needs_improvement_pct: 4.5,
      poor_pct: 1.4,
      total_samples: 2060 + extra * 5,
    },
  };
}

function authHeaders(): Record<string, string> {
  const token = apiClient.getToken();
  return token ? { Authorization: `Bearer ${token}` } : {};
}

export async function fetchAnalyticsSummary(
  projectId: string,
  range: AnalyticsRange,
  demoMode: boolean
): Promise<AnalyticsSummary> {
  if (demoMode) return buildDemoSummary(projectId, range);
  const res = await fetchWithTimeout(
    `${getApiBaseUrl()}/api/v1/projects/${projectId}/analytics/summary?range=${range}`,
    { headers: authHeaders() }
  );
  if (!res.ok) throw new Error(`Failed to load analytics summary (HTTP ${res.status})`);
  return (await res.json()) as AnalyticsSummary;
}

export async function fetchAnalyticsSettings(
  projectId: string,
  demoMode: boolean
): Promise<AnalyticsSettings> {
  if (demoMode) return { ...getDemoSettings(projectId) };
  const res = await fetchWithTimeout(
    `${getApiBaseUrl()}/api/v1/projects/${projectId}/analytics/settings`,
    { headers: authHeaders() }
  );
  if (!res.ok) throw new Error(`Failed to load analytics settings (HTTP ${res.status})`);
  return (await res.json()) as AnalyticsSettings;
}

export async function updateAnalyticsSettings(
  projectId: string,
  input: UpdateAnalyticsSettingsInput,
  demoMode: boolean
): Promise<AnalyticsSettings> {
  if (demoMode) {
    const next: AnalyticsSettings = {
      ...getDemoSettings(projectId),
      ...input,
      updated_at: new Date().toISOString(),
    };
    demoSettingsMap[projectId] = next;
    return { ...next };
  }
  const res = await fetchWithTimeout(
    `${getApiBaseUrl()}/api/v1/projects/${projectId}/analytics/settings`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...authHeaders() },
      body: JSON.stringify(input),
    }
  );
  if (!res.ok) throw new Error(`Failed to save analytics settings (HTTP ${res.status})`);
  return (await res.json()) as AnalyticsSettings;
}

export async function sendTestAnalyticsBeacon(
  projectId: string,
  demoMode: boolean
): Promise<{ accepted: boolean; pageview_recorded: boolean; vitals_recorded: number }> {
  if (demoMode) {
    demoExtraBeacons[projectId] = (demoExtraBeacons[projectId] || 0) + 1;
    return { accepted: true, pageview_recorded: true, vitals_recorded: 5 };
  }
  const res = await fetchWithTimeout(getAnalyticsCollectUrl(projectId), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      type: "both",
      path: "/_popdeploy-verify",
      referrer: "https://popdeploy.dev",
      country: "TZ",
      vitals: [
        { name: "LCP", value: 1420 },
        { name: "INP", value: 92 },
        { name: "CLS", value: 0.02 },
        { name: "FCP", value: 780 },
        { name: "TTFB", value: 195 },
      ],
    }),
  });
  if (!res.ok) throw new Error(`Test beacon failed (HTTP ${res.status})`);
  return (await res.json()) as {
    accepted: boolean;
    pageview_recorded: boolean;
    vitals_recorded: number;
  };
}
