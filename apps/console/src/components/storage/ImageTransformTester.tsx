"use client";

import React, { useEffect, useState } from "react";
import { Image as ImageIcon, Play, Zap } from "lucide-react";
import { mediaOptApi, type TransformTestResult } from "@/lib/mediaopt-api";
import { formatBytes } from "@/lib/demo-data";
import { ActionButton, CopyButton } from "@/components/ui";

interface Props {
  orgId: string;
  projectId: string;
  allowedWidths: number[];
  defaultBucket: string;
  defaultKey: string;
  onTransformed: () => Promise<void>;
  onError: (msg: string) => void;
  onNotify: (msg: string, tone?: "success" | "info" | "error") => void;
}

export function ImageTransformTester({
  orgId,
  projectId,
  allowedWidths,
  defaultBucket,
  defaultKey,
  onTransformed,
  onError,
  onNotify,
}: Props) {
  const [bucket, setBucket] = useState(defaultBucket || "media-assets");
  const [objectKey, setObjectKey] = useState(defaultKey || "hero/sample-banner.png");
  const [width, setWidth] = useState(allowedWidths[1] || allowedWidths[0] || 640);
  const [quality, setQuality] = useState(80);
  const [format, setFormat] = useState<"auto" | "jpeg" | "png" | "webp">("auto");
  const [fit, setFit] = useState<"scale-down" | "contain" | "cover">("scale-down");
  const [useEdgeProxy, setUseEdgeProxy] = useState(true);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<TransformTestResult | null>(null);

  useEffect(() => {
    if (defaultBucket) setBucket(defaultBucket);
  }, [defaultBucket]);

  useEffect(() => {
    if (defaultKey) setObjectKey(defaultKey);
  }, [defaultKey]);

  const handleRunTest = async () => {
    setTesting(true);
    try {
      const res = await mediaOptApi.testImageTransform(orgId, projectId, bucket.trim(), objectKey.trim(), {
        width,
        quality,
        format,
        fit,
      });
      setTestResult(res);
      await onTransformed();
      onNotify(`Image transform complete (${res.cacheStatus})`, "success");
    } catch (err) {
      onError(err instanceof Error ? err.message : "Transform test failed");
    } finally {
      setTesting(false);
    }
  };

  const cleanKey = objectKey.replace(/^\/+/, "");
  const builtUrl = useEdgeProxy
    ? `/_popdeploy/img/${bucket}/${cleanKey}?w=${width}&q=${quality}&fmt=${format}&fit=${fit}`
    : `${mediaOptApi.getApiBase()}/api/v1/img/${projectId}/${bucket}/${cleanKey}?w=${width}&q=${quality}&fmt=${format}&fit=${fit}`;

  const sdkSnippet = `const url = pop.storage.getOptimizedImageUrl("${bucket}", "${cleanKey}", {
  width: ${width},
  quality: ${quality},
  format: "${format}",
  fit: "${fit}",
  useEdgeProxy: ${useEdgeProxy},
});`;

  return (
    <div className="space-y-4 rounded-xl border border-[#27272a] bg-[#111113] p-5">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <ImageIcon className="h-4 w-4 text-red-400" />
          <h2 className="text-sm font-semibold text-white">Interactive Transform Tester</h2>
        </div>
        <label className="flex items-center gap-2 text-xs text-zinc-300">
          <input
            type="checkbox"
            checked={useEdgeProxy}
            onChange={(e) => setUseEdgeProxy(e.target.checked)}
            className="accent-red-600"
          />
          /_popdeploy/img proxy
        </label>
      </div>

      <div className="grid grid-cols-2 gap-3">
        <div>
          <label className="mb-1 block text-xs text-zinc-400">Bucket</label>
          <input
            value={bucket}
            onChange={(e) => setBucket(e.target.value)}
            data-testid="mediaopt-test-bucket-input"
            className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
          />
        </div>
        <div>
          <label className="mb-1 block text-xs text-zinc-400">Object Key</label>
          <input
            value={objectKey}
            onChange={(e) => setObjectKey(e.target.value)}
            data-testid="mediaopt-test-key-input"
            className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
          />
        </div>
      </div>

      <div className="grid grid-cols-4 gap-2">
        <div>
          <label className="mb-1 block text-xs text-zinc-400">Width</label>
          <select
            value={width}
            onChange={(e) => setWidth(Number(e.target.value))}
            className="w-full rounded-lg border border-[#27272a] bg-black px-2 py-2 font-mono text-xs text-zinc-100"
          >
            {allowedWidths.map((w) => (
              <option key={w} value={w}>{w}px</option>
            ))}
          </select>
        </div>
        <div>
          <label className="mb-1 block text-xs text-zinc-400">Quality</label>
          <input
            type="number"
            min={1}
            max={100}
            value={quality}
            onChange={(e) => setQuality(Number(e.target.value))}
            className="w-full rounded-lg border border-[#27272a] bg-black px-2 py-2 font-mono text-xs text-zinc-100"
          />
        </div>
        <div>
          <label className="mb-1 block text-xs text-zinc-400">Format</label>
          <select
            value={format}
            onChange={(e) => setFormat(e.target.value as "auto" | "jpeg" | "png" | "webp")}
            className="w-full rounded-lg border border-[#27272a] bg-black px-2 py-2 font-mono text-xs text-zinc-100"
          >
            <option value="auto">auto</option>
            <option value="jpeg">jpeg</option>
            <option value="png">png</option>
            <option value="webp">webp</option>
          </select>
        </div>
        <div>
          <label className="mb-1 block text-xs text-zinc-400">Fit</label>
          <select
            value={fit}
            onChange={(e) => setFit(e.target.value as "scale-down" | "contain" | "cover")}
            className="w-full rounded-lg border border-[#27272a] bg-black px-2 py-2 font-mono text-xs text-zinc-100"
          >
            <option value="scale-down">scale-down</option>
            <option value="contain">contain</option>
            <option value="cover">cover</option>
          </select>
        </div>
      </div>

      <div className="flex items-center justify-between gap-2 rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-[11px] text-zinc-300">
        <span className="truncate">{builtUrl}</span>
        <CopyButton text={builtUrl} label="Copy URL" />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <ActionButton type="button" onClick={handleRunTest} disabled={testing} data-testid="mediaopt-run-transform-btn">
          <Play className="h-3.5 w-3.5" />
          {testing ? "Optimizing..." : "Run Transform Test"}
        </ActionButton>
        <CopyButton text={sdkSnippet} label="Copy pop.storage Snippet" />
      </div>

      {testResult && (
        <div className="space-y-3 rounded-lg border border-red-500/30 bg-black/70 p-3" data-testid="mediaopt-transform-result">
          <div className="flex flex-wrap items-center justify-between gap-2 font-mono text-xs">
            <span
              data-testid="mediaopt-cache-badge"
              className={
                "inline-flex items-center gap-1 rounded px-2 py-0.5 font-semibold " +
                (testResult.cacheStatus === "HIT"
                  ? "bg-emerald-500/15 text-emerald-400"
                  : "bg-red-500/15 text-red-400")
              }
            >
              <Zap className="h-3 w-3" />
              X-PopDeploy-Image-Cache: {testResult.cacheStatus}
            </span>
            <span className="text-zinc-300">
              {formatBytes(testResult.originalBytes)} &rarr; {formatBytes(testResult.transformedBytes)} ({testResult.width}px)
            </span>
          </div>
          <img
            src={testResult.previewUrl}
            alt="Optimized preview"
            className="max-h-40 w-auto rounded border border-[#27272a] object-contain"
          />
        </div>
      )}
    </div>
  );
}
