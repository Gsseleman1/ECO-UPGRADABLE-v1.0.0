"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  FolderOpen,
  Globe,
  HardDrive,
  Lock,
  Plus,
  Trash2,
  Upload,
} from "lucide-react";
import type { PresignResponse, R2Bucket, R2Jurisdiction, R2Object } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { formatBytes } from "@/lib/demo-data";
import { useConsole } from "@/components/ConsoleProvider";
import { BucketInsights } from "@/components/BucketInsights";
import { EdgeImageOptimizerPanel } from "@/components/storage/EdgeImageOptimizerPanel";
import { SignedR2Panel } from "@/components/storage/SignedR2Panel";
import { ConfirmUploadError } from "@/components/storage/ConfirmUploadError";
import { describeStorageConfirmError, displayObjectContentType, type ConfirmErrorView } from "@/lib/storage-confirm-errors";
import {
  ActionButton,
  CopyButton,
  EmptyState,
  ErrorBanner,
  Modal,
  SkeletonCard,
  SkeletonTable,
} from "@/components/ui";

export default function StoragePage() {
  const { activeOrg, activeProject, notify, handleError } = useConsole();
  const [activeTab, setActiveTab] = useState<"buckets" | "images" | "signed">("buckets");
  const [lastUploaded, setLastUploaded] = useState<{ bucket: string; key: string } | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [buckets, setBuckets] = useState<R2Bucket[]>([]);
  const [loadedProjectId, setLoadedProjectId] = useState<string | null>(null);
  const [selectedBucketId, setSelectedBucketId] = useState<string | null>(null);
  const [objects, setObjects] = useState<R2Object[]>([]);
  const [loadingObjects, setLoadingObjects] = useState(false);
  const activeProjectIdRef = useRef<string | null>(activeProject?.id || null);
  activeProjectIdRef.current = activeProject?.id || null;

  const [createOpen, setCreateOpen] = useState(false);
  const [bucketName, setBucketName] = useState("");
  const [jurisdiction, setJurisdiction] = useState<R2Jurisdiction>("auto");
  const [publicAccess, setPublicAccess] = useState(false);
  const [customDomain, setCustomDomain] = useState("");
  const [submittingBucket, setSubmittingBucket] = useState(false);

  const [presignOpen, setPresignOpen] = useState(false);
  const [objectKey, setObjectKey] = useState("");
  const [contentType, setContentType] = useState("application/json");
  const [sizeBytes, setSizeBytes] = useState("16384");
  const [presigning, setPresigning] = useState(false);
  const [lastPresign, setLastPresign] = useState<PresignResponse | null>(null);
  const [confirmError, setConfirmError] = useState<ConfirmErrorView | null>(null);
  const [confirming, setConfirming] = useState(false);
  const confirmingRef = useRef(false);

  const activeProjectId = activeProject?.id || null;

  // Upgrade 41: reset bucket/object/presign state immediately whenever active project switches
  // so stale bucket IDs from the previous project never fire 404s under the new project.
  useEffect(() => {
    setBuckets([]);
    setSelectedBucketId(null);
    setObjects([]);
    setLastPresign(null);
    setConfirmError(null);
    setLastUploaded(null);
    setLoadedProjectId(null);
  }, [activeProjectId]);

  const loadBuckets = useCallback(async () => {
    if (!activeProjectId) return;
    const targetProjectId = activeProjectId;
    setLoading(true);
    setError(null);
    try {
      const list = await apiClient.listBuckets(targetProjectId);
      if (activeProjectIdRef.current !== targetProjectId) return;
      setBuckets(list);
      setLoadedProjectId(targetProjectId);
      setSelectedBucketId((prev) => (list.some((b) => b.id === prev) ? prev : list[0]?.id || null));
    } catch (err) {
      if (activeProjectIdRef.current !== targetProjectId) return;
      setError(err instanceof Error ? err.message : "Failed to load R2 buckets");
    } finally {
      if (activeProjectIdRef.current === targetProjectId) {
        setLoading(false);
      }
    }
  }, [activeProjectId]);

  useEffect(() => {
    void loadBuckets();
  }, [loadBuckets]);

  const selectedBucket =
    activeProjectId && loadedProjectId === activeProjectId
      ? buckets.find((b) => b.id === selectedBucketId && (!b.project_id || b.project_id === activeProjectId)) || null
      : null;

  const loadObjects = useCallback(async (bucketId: string) => {
    if (!activeProjectId) return;
    const targetProjectId = activeProjectId;
    setLoadingObjects(true);
    try {
      const res = await apiClient.listObjects(targetProjectId, bucketId);
      if (activeProjectIdRef.current !== targetProjectId) return;
      setObjects(res.objects);
      setBuckets((prev) => prev.map((b) => (b.id === res.bucket.id ? res.bucket : b)));
    } catch (err) {
      if (activeProjectIdRef.current !== targetProjectId) return;
      handleError(err, "Failed to load bucket objects");
    } finally {
      if (activeProjectIdRef.current === targetProjectId) {
        setLoadingObjects(false);
      }
    }
  }, [activeProjectId, handleError]);

  useEffect(() => {
    if (selectedBucket && activeProjectId && loadedProjectId === activeProjectId) {
      void loadObjects(selectedBucket.id);
    } else {
      setObjects([]);
    }
  }, [selectedBucket?.id, activeProjectId, loadedProjectId, loadObjects]);

  const handleCreateBucket = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setSubmittingBucket(true);
    try {
      const created = await apiClient.createBucket(activeProject.id, {
        name: bucketName.trim().toLowerCase(),
        jurisdiction,
        public_access: publicAccess,
        custom_domain: customDomain.trim(),
      });
      setBuckets((prev) => [...prev, created]);
      setLoadedProjectId(activeProject.id);
      setSelectedBucketId(created.id);
      setCreateOpen(false);
      setBucketName("");
      setCustomDomain("");
      notify("R2 bucket created", "success", created.name + " (" + created.jurisdiction + ")");
    } catch (err) {
      handleError(err, "Failed to create R2 bucket");
    } finally {
      setSubmittingBucket(false);
    }
  };

  const handleDeleteBucket = async (bucket: R2Bucket) => {
    if (!activeProject) return;
    try {
      await apiClient.deleteBucket(activeProject.id, bucket.id);
      const remaining = buckets.filter((b) => b.id !== bucket.id);
      setBuckets(remaining);
      if (selectedBucketId === bucket.id) setSelectedBucketId(remaining[0]?.id || null);
      notify("R2 bucket deleted", "info", bucket.name);
    } catch (err) {
      handleError(err, "Failed to delete bucket");
    }
  };

  const handlePresign = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject || !selectedBucketId) return;
    setPresigning(true);
    setConfirmError(null);
    try {
      const res = await apiClient.presignObject(activeProject.id, selectedBucketId, {
        object_key: objectKey.trim(),
        content_type: contentType.trim() || "application/octet-stream",
        size_bytes: parseInt(sizeBytes, 10) || 4096,
      });
      setLastPresign(res);
      await loadObjects(selectedBucketId);
      setObjectKey("");
      notify("Presigned PUT URL generated", "success", res.object.object_key);
    } catch (err) {
      handleError(err, "Failed to presign upload URL");
    } finally {
      setPresigning(false);
    }
  };


  const closePresignModal = () => {
    setPresignOpen(false);
    setConfirmError(null);
  };

  const handleConfirmUpload = async () => {
    if (!activeProject || !selectedBucketId || !lastPresign || confirmingRef.current) return;
    const targetProjectId = activeProject.id;
    const targetBucketId = selectedBucketId;
    confirmingRef.current = true;
    setConfirming(true);
    setConfirmError(null);
    try {
      const result = await apiClient.confirmObjectUpload(targetProjectId, targetBucketId, {
        object_key: lastPresign.object.object_key,
        content_type: lastPresign.object.content_type,
        size_bytes: lastPresign.object.size_bytes,
      });
      if (!result || result.recorded === false) {
        throw new Error("The server did not record the uploaded object. Please try again.");
      }
    } catch (err) {
      const view = describeStorageConfirmError(err);
      if (activeProjectIdRef.current === targetProjectId) setConfirmError(view);
      notify(view.title, "error", view.detail || view.message);
      confirmingRef.current = false;
      setConfirming(false);
      return;
    }
    try {
      if (activeProjectIdRef.current === targetProjectId) {
        notify("Upload recorded", "success", lastPresign.object.object_key);
        await loadObjects(targetBucketId);
      }
    } finally {
      confirmingRef.current = false;
      setConfirming(false);
    }
  };

  const handleDeleteObject = async (key: string) => {
    if (!activeProject || !selectedBucketId) return;
    try {
      await apiClient.deleteObject(activeProject.id, selectedBucketId, key);
      await loadObjects(selectedBucketId);
      notify("Object deleted", "info", key);
    } catch (err) {
      handleError(err, "Failed to delete object");
    }
  };


  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">Storage (Cloudflare R2)</h1>
          <p className="mt-1 text-xs text-zinc-400">
            S3-compatible zero-egress object storage with jurisdiction routing and presigned PUT URLs.
          </p>
        </div>
        <ActionButton onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" />
          Create Bucket
        </ActionButton>
      </div>

      <div className="flex flex-wrap gap-2 border-b border-[#27272a] pb-3">
        <button
          type="button"
          onClick={() => setActiveTab("buckets")}
          data-testid="storage-tab-buckets"
          className={
            "rounded-lg px-3 py-1.5 text-xs font-medium transition " +
            (activeTab === "buckets"
              ? "bg-red-600 text-white"
              : "border border-[#27272a] bg-[#111113] text-zinc-300 hover:border-zinc-600")
          }
        >
          R2 Buckets &amp; Objects
        </button>
        <button
          type="button"
          onClick={() => setActiveTab("images")}
          data-testid="storage-tab-images"
          className={
            "rounded-lg px-3 py-1.5 text-xs font-medium transition " +
            (activeTab === "images"
              ? "bg-red-600 text-white"
              : "border border-[#27272a] bg-[#111113] text-zinc-300 hover:border-zinc-600")
          }
        >
          Edge Image Optimizer
        </button>
        <button
          type="button"
          onClick={() => setActiveTab("signed")}
          data-testid="storage-tab-signed"
          className={
            "rounded-lg px-3 py-1.5 text-xs font-medium transition " +
            (activeTab === "signed"
              ? "bg-red-600 text-white"
              : "border border-[#27272a] bg-[#111113] text-zinc-300 hover:border-zinc-600")
          }
        >
          Signed R2 SDK
        </button>
      </div>

      {activeTab === "images" && activeProject && (
        <EdgeImageOptimizerPanel
          orgId={activeOrg?.id || activeProject.org_id}
          projectId={activeProject.id}
          defaultBucket={lastUploaded?.bucket || selectedBucket?.name || "media-assets"}
          defaultKey={lastUploaded?.key || "hero/sample-banner.png"}
          onNotify={(m, tone) => notify(m, tone)}
        />
      )}

      {activeTab === "signed" && activeProject && (
        <SignedR2Panel
          orgId={activeOrg?.id || activeProject.org_id}
          projectId={activeProject.id}
          defaultBucket={selectedBucket?.name || "media-assets"}
          onUploaded={(b, k) => setLastUploaded({ bucket: b, key: k })}
          onNotify={(m, tone) => notify(m, tone)}
        />
      )}

      {activeTab === "buckets" && error && <ErrorBanner message={error} onRetry={loadBuckets} />}

      {activeTab !== "buckets" ? null : loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <SkeletonCard />
          <SkeletonCard />
        </div>
      ) : buckets.length === 0 ? (
        <EmptyState
          icon={<HardDrive className="h-5 w-5" />}
          title="No R2 buckets yet"
          description="Create a Cloudflare R2 bucket to store assets, backups, or user uploads with $0 egress."
          action={
            <ActionButton onClick={() => setCreateOpen(true)}>
              <Plus className="h-3.5 w-3.5" /> Create Bucket
            </ActionButton>
          }
        />
      ) : (
        <>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {buckets.map((b) => {
              const active = b.id === selectedBucketId;
              return (
                <div
                  key={b.id}
                  onClick={() => setSelectedBucketId(b.id)}
                  className={
                    "cursor-pointer rounded-xl border p-4 transition " +
                    (active
                      ? "border-red-500/50 bg-[#111113] ring-1 ring-red-500/20"
                      : "border-[#27272a] bg-[#111113] hover:border-zinc-600")
                  }
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <HardDrive className="h-4 w-4 text-red-400" />
                      <span className="font-mono text-sm font-semibold text-zinc-100">{b.name}</span>
                    </div>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        handleDeleteBucket(b);
                      }}
                      className="rounded p-1 text-zinc-500 hover:bg-rose-500/10 hover:text-rose-400"
                      aria-label="Delete bucket"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                  <div className="mt-3 flex flex-wrap items-center gap-2 font-mono text-[11px] text-zinc-400">
                    <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 uppercase">
                      {b.jurisdiction}
                    </span>
                    <span className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5">
                      {b.public_access ? <Globe className="h-3 w-3 text-sky-400" /> : <Lock className="h-3 w-3 text-zinc-400" />}
                      {b.public_access ? "public" : "private"}
                    </span>
                  </div>
                  <div className="mt-3 flex items-center justify-between border-t border-[#27272a] pt-3 font-mono text-[11px] text-zinc-400">
                    <span>{b.object_count} object(s)</span>
                    <span className="text-zinc-200">{formatBytes(b.total_size_bytes)}</span>
                  </div>
                </div>
              );
            })}
          </div>

          {selectedBucket && activeProject && (
            <BucketInsights key={`${activeProject.id}:${selectedBucket.id}`} projectId={activeProject.id} bucket={selectedBucket} objects={objects} />
          )}

          {selectedBucket && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <FolderOpen className="h-4 w-4 text-sky-400" />
                  <h2 className="text-sm font-semibold text-zinc-100">
                    Objects in <span className="font-mono text-red-400">{selectedBucket.name}</span>
                  </h2>
                  {selectedBucket.custom_domain && (
                    <span className="rounded border border-[#27272a] bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-sky-300">
                      https://{selectedBucket.custom_domain}
                    </span>
                  )}
                </div>
                <ActionButton size="sm" onClick={() => { setLastPresign(null); setConfirmError(null); setPresignOpen(true); }}>
                  <Upload className="h-3.5 w-3.5" />
                  Generate Presigned Upload URL
                </ActionButton>
              </div>

              {loadingObjects ? (
                <SkeletonTable rows={3} />
              ) : objects.length === 0 ? (
                <EmptyState
                  icon={<FolderOpen className="h-5 w-5" />}
                  title="Bucket is empty"
                  description="Generate a presigned S3 PUT URL to upload your first object into this R2 bucket."
                />
              ) : (
                <div className="overflow-x-auto rounded-xl border border-[#27272a] bg-[#111113]">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-[#27272a] bg-zinc-950/60 font-mono text-[11px] uppercase text-zinc-400">
                      <tr>
                        <th className="px-5 py-3">Object Key</th>
                        <th className="px-5 py-3">Content-Type</th>
                        <th className="px-5 py-3">Size</th>
                        <th className="px-5 py-3">ETag</th>
                        <th className="px-5 py-3 text-right">Actions</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[#27272a]">
                      {objects.map((o) => (
                        <tr key={o.id} className="hover:bg-zinc-900/40">
                          <td className="px-5 py-3.5 font-mono text-zinc-100">{o.object_key}</td>
                          <td className="px-5 py-3.5 font-mono text-zinc-400" data-testid="storage-object-content-type">{displayObjectContentType(o)}</td>
                          <td className="px-5 py-3.5 font-mono text-zinc-200">{formatBytes(o.size_bytes)}</td>
                          <td className="px-5 py-3.5 font-mono text-zinc-500">{o.etag}</td>
                          <td className="px-5 py-3.5 text-right">
                            <ActionButton size="sm" variant="danger" onClick={() => handleDeleteObject(o.object_key)}>
                              <Trash2 className="h-3 w-3" />
                            </ActionButton>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}
        </>
      )}

      {/* Create Bucket Modal */}
      <Modal
        open={createOpen}
        title="Create Cloudflare R2 Bucket"
        description="Requires admin role or higher."
        onClose={() => setCreateOpen(false)}
      >
        <form onSubmit={handleCreateBucket} className="space-y-4 text-xs">
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Bucket Name</label>
            <input
              type="text"
              required
              pattern={'[a-z0-9][a-z0-9\\-]{1,61}[a-z0-9]'}
              value={bucketName}
              onChange={(e) => setBucketName(e.target.value)}
              placeholder="user-avatars"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Jurisdiction</label>
              <select
                value={jurisdiction}
                onChange={(e) => setJurisdiction(e.target.value as R2Jurisdiction)}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
              >
                <option value="auto">auto (Global)</option>
                <option value="eu">eu (European Union)</option>
                <option value="fedramp">fedramp</option>
              </select>
            </div>
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Custom Domain (optional)</label>
              <input
                type="text"
                value={customDomain}
                onChange={(e) => setCustomDomain(e.target.value)}
                placeholder="assets.example.com"
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
              />
            </div>
          </div>
          <label className="flex items-center gap-2 text-zinc-300">
            <input
              type="checkbox"
              checked={publicAccess}
              onChange={(e) => setPublicAccess(e.target.checked)}
              className="h-4 w-4 rounded border-zinc-700 bg-zinc-900 accent-red-500"
            />
            Allow public read access via r2.dev / custom domain
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setCreateOpen(false)}>Cancel</ActionButton>
            <ActionButton type="submit" loading={submittingBucket}>Create Bucket</ActionButton>
          </div>
        </form>
      </Modal>

      {/* Presign Object Modal */}
      <Modal
        open={presignOpen}
        title="Generate Presigned R2 Upload URL"
        description="Creates an AWS4-HMAC-SHA256 signed PUT URL (15m TTL) and registers the object key."
        onClose={closePresignModal}
      >
        <form onSubmit={handlePresign} className="space-y-4 text-xs">
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Object Key</label>
            <input
              type="text"
              required
              value={objectKey}
              onChange={(e) => setObjectKey(e.target.value)}
              placeholder="uploads/2026/report.json"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Content-Type</label>
              <input
                type="text"
                value={contentType}
                onChange={(e) => setContentType(e.target.value)}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Size (bytes)</label>
              <input
                type="number"
                min={1}
                value={sizeBytes}
                onChange={(e) => setSizeBytes(e.target.value)}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
              />
            </div>
          </div>

          {lastPresign && (
            <div className="space-y-2 rounded-lg border border-red-500/30 bg-red-950/20 p-3">
              <div className="flex items-center justify-between">
                <span className="font-mono text-[11px] font-medium text-red-300">
                  PUT URL Ready (expires in 15m)
                </span>
                <CopyButton text={lastPresign.upload_url} label="Copy URL" />
              </div>
              <p className="break-all font-mono text-[10px] text-zinc-300">{lastPresign.upload_url}</p>
              <p className="text-[11px] text-zinc-400">The object is listed only after the upload finishes. After the PUT succeeds, record it here.</p>
              <ActionButton
                type="button"
                size="sm"
                variant="secondary"
                data-testid="confirm-upload-btn"
                loading={confirming}
                onClick={() => void handleConfirmUpload()}
              >
                Record uploaded object
              </ActionButton>
              {confirmError && <ConfirmUploadError error={confirmError} />}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={closePresignModal}>Close</ActionButton>
            <ActionButton type="submit" loading={presigning}>Generate URL</ActionButton>
          </div>
        </form>
      </Modal>
    </div>
  );
}
