"use client";

import React, { useCallback, useEffect, useState } from "react";
import { CheckCircle2, KeyRound, ShieldCheck, Upload } from "lucide-react";
import {
  generateSamplePngBlob,
  mediaOptApi,
  type IssuedSignedUrlResponse,
  type StorageSignedToken,
} from "@/lib/mediaopt-api";
import { formatBytes } from "@/lib/demo-data";
import { ActionButton, CopyButton, ErrorBanner } from "@/components/ui";

interface Props {
  orgId: string;
  projectId: string;
  defaultBucket: string;
  onUploaded?: (bucket: string, key: string) => void;
  onNotify: (msg: string, tone?: "success" | "info" | "error") => void;
}

export function SignedR2Panel({
  orgId,
  projectId,
  defaultBucket,
  onUploaded,
  onNotify,
}: Props) {
  const [bucket, setBucket] = useState(defaultBucket || "media-assets");
  const [objectKey, setObjectKey] = useState("hero/sample-banner.png");
  const [action, setAction] = useState<"upload" | "download">("upload");
  const [contentType, setContentType] = useState("image/png");
  const [maxMB, setMaxMB] = useState(10);
  const [expiresSec, setExpiresSec] = useState(900);

  const [issuing, setIssuing] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [issued, setIssued] = useState<IssuedSignedUrlResponse | null>(null);
  const [uploadedInfo, setUploadedInfo] = useState<{ size_bytes: number; image_url: string } | null>(null);
  const [tokens, setTokens] = useState<StorageSignedToken[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (defaultBucket) setBucket(defaultBucket);
  }, [defaultBucket]);

  const loadTokens = useCallback(async () => {
    try {
      const list = await mediaOptApi.listSignedTokens(orgId, projectId);
      setTokens(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load signed tokens");
    }
  }, [orgId, projectId]);

  useEffect(() => {
    loadTokens();
  }, [loadTokens]);

  const handleIssue = async (e: React.FormEvent) => {
    e.preventDefault();
    setIssuing(true);
    setError(null);
    setUploadedInfo(null);
    try {
      const res = await mediaOptApi.createSignedUrl(orgId, projectId, {
        bucket_name: bucket.trim(),
        object_key: objectKey.trim(),
        action,
        content_type: contentType.trim(),
        max_bytes: Math.max(1, maxMB) * 1024 * 1024,
        expires_seconds: Math.max(60, expiresSec),
      });
      setIssued(res);
      await loadTokens();
      onNotify(`Issued HMAC-SHA256 signed ${action} URL`, "success");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to issue signed URL");
    } finally {
      setIssuing(false);
    }
  };

  const handleTestUpload = async () => {
    if (!issued || issued.token.action !== "upload") return;
    setUploading(true);
    setError(null);
    try {
      const blob = await generateSamplePngBlob(800, 520);
      const res = await mediaOptApi.uploadSampleViaSignedUrl(orgId, projectId, issued, blob);
      setUploadedInfo(res);
      await loadTokens();
      onUploaded?.(issued.token.bucket_name, issued.token.object_key);
      onNotify(`Uploaded sample PNG (${formatBytes(res.size_bytes)}) via signed URL`, "success");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Signed upload failed");
    } finally {
      setUploading(false);
    }
  };

  function tokenStatus(tok: StorageSignedToken): { label: string; cls: string } {
    if (tok.used_at) return { label: "USED", cls: "bg-emerald-500/15 text-emerald-400" };
    if (new Date(tok.expires_at).getTime() < Date.now()) {
      return { label: "EXPIRED", cls: "bg-zinc-700/40 text-zinc-400" };
    }
    return { label: "ACTIVE", cls: "bg-red-500/15 text-red-400" };
  }

  return (
    <div className="space-y-6" data-testid="signed-r2-panel">
      {error && <ErrorBanner message={error} onRetry={loadTokens} />}

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <form onSubmit={handleIssue} className="space-y-4 rounded-xl border border-[#27272a] bg-[#111113] p-5">
          <div className="flex items-center gap-2">
            <KeyRound className="h-4 w-4 text-red-400" />
            <h2 className="text-sm font-semibold text-white">Generate HMAC-SHA256 Signed R2 URL</h2>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Bucket Name</label>
              <input
                value={bucket}
                onChange={(e) => setBucket(e.target.value)}
                required
                data-testid="mediaopt-signed-bucket-input"
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Object Key</label>
              <input
                value={objectKey}
                onChange={(e) => setObjectKey(e.target.value)}
                required
                data-testid="mediaopt-signed-key-input"
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Action</label>
              <select
                value={action}
                onChange={(e) => setAction(e.target.value as "upload" | "download")}
                data-testid="mediaopt-signed-action-select"
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
              >
                <option value="upload">upload (single-use PUT)</option>
                <option value="download">download (GET)</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Content-Type</label>
              <input
                value={contentType}
                onChange={(e) => setContentType(e.target.value)}
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Max Size (MB)</label>
              <input
                type="number"
                min={1}
                max={100}
                value={maxMB}
                onChange={(e) => setMaxMB(Number(e.target.value))}
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Expiry (seconds)</label>
              <input
                type="number"
                min={60}
                max={86400}
                value={expiresSec}
                onChange={(e) => setExpiresSec(Number(e.target.value))}
                className="w-full rounded-lg border border-[#27272a] bg-black px-3 py-2 font-mono text-xs text-zinc-100"
              />
            </div>
          </div>

          <ActionButton type="submit" disabled={issuing} data-testid="mediaopt-issue-signed-btn">
            <ShieldCheck className="h-3.5 w-3.5" />
            {issuing ? "Signing..." : "Generate Signed URL"}
          </ActionButton>
        </form>

        <div className="space-y-4 rounded-xl border border-[#27272a] bg-[#111113] p-5">
          <h2 className="text-sm font-semibold text-white">Signed URL &amp; @popdeploy/sdk Usage</h2>
          {issued ? (
            <div className="space-y-3" data-testid="mediaopt-signed-result">
              <div className="rounded-lg border border-[#27272a] bg-black p-3 font-mono text-[11px] text-zinc-200 break-all">
                <div className="mb-1 text-[10px] uppercase text-red-400">{issued.method} Signed URL</div>
                {issued.signed_url}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <CopyButton text={issued.signed_url} label="Copy URL" />
                <CopyButton text={issued.curl_snippet} label="Copy curl" />
                <CopyButton text={issued.sdk_snippet} label="Copy SDK" />
                {issued.token.action === "upload" && (
                  <ActionButton
                    type="button"
                    onClick={handleTestUpload}
                    disabled={uploading}
                    data-testid="mediaopt-test-upload-btn"
                  >
                    <Upload className="h-3.5 w-3.5" />
                    {uploading ? "Uploading PNG..." : "Upload Sample PNG"}
                  </ActionButton>
                )}
              </div>
              {uploadedInfo && (
                <div
                  data-testid="mediaopt-upload-success"
                  className="flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300"
                >
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span>Uploaded {formatBytes(uploadedInfo.size_bytes)} — ready to optimize in Edge Image Optimizer!</span>
                </div>
              )}
            </div>
          ) : (
            <pre className="overflow-x-auto rounded-lg border border-[#27272a] bg-black p-3 font-mono text-[11px] text-zinc-300">
{`import { createClient } from "@popdeploy/sdk";

const pop = createClient(PROJECT_URL, "sk_live_...");

// 1. Direct zero-egress signed upload
await pop.storage.upload("media-assets", "hero/banner.png", file, {
  contentType: "image/png",
});

// 2. On-the-fly resized Edge image URL
const src = pop.storage.getOptimizedImageUrl("media-assets", "hero/banner.png", {
  width: 640,
  quality: 80,
  format: "auto",
  useEdgeProxy: true,
});`}
            </pre>
          )}
        </div>
      </div>

      {/* Recent Signed Tokens */}
      <div className="overflow-hidden rounded-xl border border-[#27272a] bg-[#111113]">
        <div className="border-b border-[#27272a] px-4 py-3 text-xs font-semibold uppercase tracking-wider text-zinc-400">
          Recent Signed Storage Tokens
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left font-mono text-xs">
            <thead className="border-b border-[#27272a] bg-black/40 text-[11px] text-zinc-400">
              <tr>
                <th className="px-4 py-2">Token ID</th>
                <th className="px-4 py-2">Target</th>
                <th className="px-4 py-2">Action</th>
                <th className="px-4 py-2">Max Size</th>
                <th className="px-4 py-2">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#27272a] text-zinc-300">
              {tokens.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-6 text-center text-zinc-500">
                    No signed tokens issued yet.
                  </td>
                </tr>
              ) : (
                tokens.slice(0, 10).map((tok) => {
                  const st = tokenStatus(tok);
                  return (
                    <tr key={tok.id}>
                      <td className="px-4 py-2 text-zinc-400">{tok.id}</td>
                      <td className="px-4 py-2 text-zinc-100">{tok.bucket_name}/{tok.object_key}</td>
                      <td className="px-4 py-2 uppercase">{tok.action}</td>
                      <td className="px-4 py-2">{formatBytes(tok.max_bytes)}</td>
                      <td className="px-4 py-2">
                        <span className={"rounded px-2 py-0.5 text-[10px] font-semibold " + st.cls}>
                          {st.label}
                        </span>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
