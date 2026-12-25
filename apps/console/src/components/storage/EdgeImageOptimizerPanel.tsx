"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Save, Sparkles } from "lucide-react";
import {
  mediaOptApi,
  type ImageOptSettings,
  type ImageTransformEvent,
  type ImageTransformSummary,
} from "@/lib/mediaopt-api";
import { formatBytes } from "@/lib/demo-data";
import { ActionButton, ErrorBanner } from "@/components/ui";
import { ImageTransformTester } from "./ImageTransformTester";

interface Props {
  orgId: string;
  projectId: string;
  defaultBucket: string;
  defaultKey?: string;
  onNotify: (msg: string, tone?: "success" | "info" | "error") => void;
}

export function EdgeImageOptimizerPanel({
  orgId,
  projectId,
  defaultBucket,
  defaultKey = "hero/sample-banner.png",
  onNotify,
}: Props) {
  const [settings, setSettings] = useState<ImageOptSettings | null>(null);
  const [widthsText, setWidthsText] = useState("320, 640, 768, 1024, 1280, 1920");
  const [summary, setSummary] = useState<ImageTransformSummary | null>(null);
  const [events, setEvents] = useState<ImageTransformEvent[]>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const loadTelemetry = useCallback(async () => {
    const [sum, evs] = await Promise.all([
      mediaOptApi.getTransformSummary(orgId, projectId),
      mediaOptApi.listTransformEvents(orgId, projectId),
    ]);
    setSummary(sum);
    setEvents(evs);
  }, [orgId, projectId]);

  const loadAll = useCallback(async () => {
    setError(null);
    try {
      const cfg = await mediaOptApi.getImageSettings(orgId, projectId);
      setSettings(cfg);
      setWidthsText(cfg.allowed_widths.join(", "));
      await loadTelemetry();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load image optimizer state");
    }
  }, [orgId, projectId, loadTelemetry]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    setSaving(true);
    setError(null);
    try {
      const parsedWidths = widthsText
        .split(",")
        .map((s) => Number(s.trim()))
        .filter((n) => Number.isFinite(n) && n >= 32 && n <= 4096);
      const saved = await mediaOptApi.updateImageSettings(orgId, projectId, {
        enabled: settings.enabled,
        allowed_widths: parsedWidths.length ? parsedWidths : settings.allowed_widths,
        default_quality: settings.default_quality,
        auto_webp: settings.auto_webp,
        auto_avif: settings.auto_avif,
        max_file_size_mb: settings.max_file_size_mb,
        cache_ttl_seconds: settings.cache_ttl_seconds,
      });
      setSettings(saved);
      setWidthsText(saved.allowed_widths.join(", "));
      onNotify("Edge Image Optimization settings saved", "success");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save settings");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-6" data-testid="edge-image-optimizer-panel">
      {error && <ErrorBanner message={error} onRetry={loadAll} />}

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Total Transforms</div>
          <div className="mt-1 font-mono text-2xl font-bold text-white" data-testid="mediaopt-kpi-transforms">
            {summary?.total_transforms ?? 0}
          </div>
        </div>
        <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Edge Cache Hit Rate</div>
          <div className="mt-1 font-mono text-2xl font-bold text-red-400" data-testid="mediaopt-kpi-hitrate">
            {(summary?.cache_hit_rate_pct ?? 0).toFixed(1)}%
          </div>
        </div>
        <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Bandwidth Saved</div>
          <div className="mt-1 font-mono text-2xl font-bold text-white" data-testid="mediaopt-kpi-saved">
            {formatBytes(summary?.bandwidth_saved_bytes ?? 0)}
          </div>
          <div className="font-mono text-[11px] text-zinc-400">
            {(summary?.bandwidth_saved_pct ?? 0).toFixed(1)}% smaller payloads
          </div>
        </div>
        <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Avg Latency</div>
          <div className="mt-1 font-mono text-2xl font-bold text-white">
            {(summary?.avg_latency_ms ?? 0).toFixed(1)} ms
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {settings && (
          <form onSubmit={handleSave} className="space-y-4 rounded-xl border border-[#27272a] bg-[#111113] p-5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Sparkles className="h-4 w-4 text-red-400" />
                <h2 className="text-sm font-semibold text-white">Optimizer Policy</h2>
              </div>
              <label className="flex items-center gap-2 text-xs text-zinc-300">
                <input
                  type="checkbox"
                  checked={settings.enabled}
                  onChange={(e) => setSettings({ ...settings, enabled: e.target.checked })}
                  className="accent-red-600"
                />
                Enabled
              </label>
            </div>

            <div>
              <label className="mb-1 block text-xs text-zinc-400">Allowed Widths (px, comma-separated)</label>
              <input
                value={widthsText}
                onChange={(e) => setWidthsText(e.target.value)}
                data-testid="mediaopt-allowed-widths-input"
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100 focus:border-red-500 focus:outline-none"
              />
            </div>

            <div className="grid grid-cols-3 gap-3">
              <div>
                <label className="mb-1 block text-xs text-zinc-400">Default Quality</label>
                <input
                  type="number"
                  min={1}
                  max={100}
                  value={settings.default_quality}
                  onChange={(e) => setSettings({ ...settings, default_quality: Number(e.target.value) })}
                  data-testid="mediaopt-default-quality-input"
                  className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-zinc-400">Max File (MB)</label>
                <input
                  type="number"
                  min={1}
                  max={100}
                  value={settings.max_file_size_mb}
                  onChange={(e) => setSettings({ ...settings, max_file_size_mb: Number(e.target.value) })}
                  className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-zinc-400">Cache TTL (s)</label>
                <input
                  type="number"
                  min={60}
                  max={31536000}
                  value={settings.cache_ttl_seconds}
                  onChange={(e) => setSettings({ ...settings, cache_ttl_seconds: Number(e.target.value) })}
                  className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
                />
              </div>
            </div>

            <div className="flex flex-wrap gap-4 text-xs text-zinc-300">
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={settings.auto_webp}
                  onChange={(e) => setSettings({ ...settings, auto_webp: e.target.checked })}
                  className="accent-red-600"
                />
                Auto WebP Negotiation
              </label>
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={settings.auto_avif}
                  onChange={(e) => setSettings({ ...settings, auto_avif: e.target.checked })}
                  className="accent-red-600"
                />
                Auto AVIF Negotiation
              </label>
            </div>

            <ActionButton type="submit" disabled={saving} data-testid="mediaopt-save-settings-btn">
              <Save className="h-3.5 w-3.5" />
              {saving ? "Saving..." : "Save Optimizer Settings"}
            </ActionButton>
          </form>
        )}

        <ImageTransformTester
          orgId={orgId}
          projectId={projectId}
          allowedWidths={settings?.allowed_widths || [320, 640, 768, 1024, 1280, 1920]}
          defaultBucket={defaultBucket}
          defaultKey={defaultKey}
          onTransformed={loadTelemetry}
          onError={(m) => setError(m)}
          onNotify={onNotify}
        />
      </div>

      <div className="overflow-hidden rounded-xl border border-[#27272a] bg-[#111113]">
        <div className="border-b border-[#27272a] px-4 py-3 text-xs font-semibold uppercase tracking-wider text-zinc-400">
          Recent Edge Image Transforms
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left font-mono text-xs">
            <thead className="border-b border-[#27272a] bg-black/40 text-[11px] text-zinc-400">
              <tr>
                <th className="px-4 py-2">Object</th>
                <th className="px-4 py-2">Dims / Fmt</th>
                <th className="px-4 py-2">Bytes</th>
                <th className="px-4 py-2">Cache</th>
                <th className="px-4 py-2">Latency</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#27272a] text-zinc-300">
              {events.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-6 text-center text-zinc-500">
                    No image transforms recorded yet. Upload a sample PNG in Signed R2 SDK and run a transform test.
                  </td>
                </tr>
              ) : (
                events.slice(0, 10).map((ev) => (
                  <tr key={ev.id}>
                    <td className="px-4 py-2 text-zinc-100">{ev.bucket_name}/{ev.object_key}</td>
                    <td className="px-4 py-2">{ev.requested_width}px &middot; {ev.output_format} q={ev.quality}</td>
                    <td className="px-4 py-2">{formatBytes(ev.original_bytes)} &rarr; {formatBytes(ev.transformed_bytes)}</td>
                    <td className="px-4 py-2">
                      <span className={ev.cache_status === "HIT" ? "text-emerald-400" : "text-red-400"}>
                        {ev.cache_status}
                      </span>
                    </td>
                    <td className="px-4 py-2">{ev.latency_ms} ms</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
