"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Download, Globe, Plus, Save, Trash2 } from "lucide-react";
import type { PresignGetResponse, R2Bucket, R2BucketUsageResponse, R2CORSRule, R2Object } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { formatBytes } from "@/lib/demo-data";
import { useConsole } from "./ConsoleProvider";
import { ActionButton, CopyButton } from "./ui";

const splitList = (v: string) => v.split(",").map((x) => x.trim()).filter(Boolean);

/** R2 bucket usage stats, CORS policy viewer/editor and SigV4 presigned GET action. */
export function BucketInsights({ projectId, bucket, objects }: { projectId: string; bucket: R2Bucket; objects: R2Object[] }) {
  const { activeRole, notify, handleError } = useConsole();
  const isAdmin = activeRole === "admin" || activeRole === "owner";
  const [usage, setUsage] = useState<R2BucketUsageResponse | null>(null);
  const [rules, setRules] = useState<R2CORSRule[]>([]);
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [getKey, setGetKey] = useState("");
  const [presigned, setPresigned] = useState<PresignGetResponse | null>(null);
  const [signing, setSigning] = useState(false);

  const load = useCallback(async () => {
    if (!projectId || !bucket.id || (bucket.project_id && bucket.project_id !== projectId)) {
      return;
    }
    try {
      const [u, c] = await Promise.all([apiClient.getBucketUsage(projectId, bucket.id), apiClient.getBucketCORS(projectId, bucket.id)]);
      setUsage(u);
      setRules(c.rules.map((r) => ({ ...r })));
    } catch (err) {
      handleError(err, "Failed to load bucket usage / CORS");
    }
  }, [projectId, bucket.id, bucket.project_id, handleError]);

  useEffect(() => {
    setUsage(null);
    setRules([]);
    setEditing(false);
    setPresigned(null);
  }, [projectId, bucket.id]);

  useEffect(() => {
    void load();
  }, [load, objects.length]);

  useEffect(() => {
    setGetKey((prev) => (objects.some((o) => o.object_key === prev) ? prev : objects[0]?.object_key || ""));
  }, [objects]);

  const updateRule = (idx: number, patch: Partial<R2CORSRule>) => setRules((prev) => prev.map((r, i) => (i === idx ? { ...r, ...patch } : r)));

  const saveCors = async () => {
    setSaving(true);
    try {
      const res = await apiClient.updateBucketCORS(projectId, bucket.id, rules);
      setRules(res.rules);
      setEditing(false);
      notify("CORS policy updated", "success", bucket.name + " · " + res.rules.length + " rule(s)");
    } catch (err) {
      handleError(err, "Failed to update CORS policy");
    } finally {
      setSaving(false);
    }
  };

  const [toggling, setToggling] = useState(false);
  const togglePublic = async () => {
    setToggling(true);
    try {
      const next = !(pub?.r2_dev_enabled ?? bucket.public_access);
      await apiClient.updateBucketPublicAccess(projectId, bucket.id, { public_access: next });
      notify(next ? "Public r2.dev access enabled" : "Public access disabled", "success", bucket.name);
      await load();
    } catch (err) {
      handleError(err, "Failed to update public access");
    } finally {
      setToggling(false);
    }
  };

  const presignGet = async () => {
    if (!getKey) return;
    setSigning(true);
    try {
      const res = await apiClient.presignGetObject(projectId, bucket.id, getKey);
      setPresigned(res);
      notify("Presigned GET URL generated", "success", getKey);
    } catch (err) {
      handleError(err, "Failed to presign download URL");
    } finally {
      setSigning(false);
    }
  };

  const u = usage?.usage;
  const pub = usage?.public_access;

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
      {/* Usage */}
      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-semibold text-zinc-200">Bucket usage</h3>
          {usage && <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">R2 {usage.r2_mode}</span>}
        </div>
        {u ? (
          <dl className="mt-3 grid grid-cols-2 gap-2 text-[11px]">
            {[
              ["Objects", String(u.object_count)],
              ["Payload", formatBytes(u.payload_bytes)],
              ["Metadata", formatBytes(u.metadata_bytes)],
              ["Class", u.storage_class],
              ["Class A ops (est.)", u.class_a_ops_estimate.toLocaleString()],
              ["Class B ops (est.)", u.class_b_ops_estimate.toLocaleString()],
            ].map(([k, v]) => (
              <div key={k} className="rounded-md border border-[#27272a] bg-zinc-950/70 px-2.5 py-1.5">
                <dt className="text-zinc-500">{k}</dt>
                <dd className="font-mono text-zinc-100">{v}</dd>
              </div>
            ))}
          </dl>
        ) : (
          <p className="mt-3 text-[11px] text-zinc-500">Loading usage…</p>
        )}
        {pub && (
          <p className="mt-3 flex items-center gap-1.5 font-mono text-[10px] text-zinc-400">
            <Globe className="h-3 w-3 text-sky-400" />
            {pub.r2_dev_enabled ? "r2.dev: " + (pub.r2_dev_domain || "enabled") : "r2.dev disabled"}
            {pub.custom_domains && pub.custom_domains.length > 0 ? " · " + pub.custom_domains.join(", ") : ""}
          </p>
        )}
        {isAdmin && (
          <button
            type="button"
            disabled={toggling}
            onClick={togglePublic}
            className="mt-2 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-[11px] text-zinc-200 hover:border-zinc-600 disabled:opacity-60"
          >
            {(pub?.r2_dev_enabled ?? bucket.public_access) ? "Disable public access" : "Enable public r2.dev access"}
          </button>
        )}
      </div>

      {/* CORS */}
      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-semibold text-zinc-200">CORS policy</h3>
          {isAdmin && !editing && (
            <button type="button" onClick={() => setEditing(true)} className="text-[11px] text-red-300 hover:underline">
              Edit
            </button>
          )}
        </div>
        <div className="mt-3 space-y-2">
          {rules.length === 0 && !editing && <p className="text-[11px] text-zinc-500">No CORS rules configured.</p>}
          {rules.map((r, idx) =>
            editing ? (
              <div key={idx} className="space-y-1.5 rounded-md border border-[#27272a] bg-zinc-950/70 p-2 text-[11px]">
                <input aria-label="Allowed origins" placeholder="origins, comma separated" value={r.allowed_origins.join(", ")} onChange={(e) => updateRule(idx, { allowed_origins: splitList(e.target.value) })} className="w-full rounded border border-[#27272a] bg-zinc-950 px-2 py-1 font-mono text-zinc-100" />
                <input aria-label="Allowed methods" placeholder="GET, PUT, HEAD" value={r.allowed_methods.join(", ")} onChange={(e) => updateRule(idx, { allowed_methods: splitList(e.target.value).map((m) => m.toUpperCase()) })} className="w-full rounded border border-[#27272a] bg-zinc-950 px-2 py-1 font-mono text-zinc-100" />
                <input aria-label="Allowed headers" placeholder="headers, e.g. *" value={(r.allowed_headers || []).join(", ")} onChange={(e) => updateRule(idx, { allowed_headers: splitList(e.target.value) })} className="w-full rounded border border-[#27272a] bg-zinc-950 px-2 py-1 font-mono text-zinc-100" />
                <div className="flex items-center gap-2">
                  <input aria-label="Max age seconds" type="number" min={0} placeholder="max age (s)" value={r.max_age_seconds ?? ""} onChange={(e) => updateRule(idx, { max_age_seconds: Number(e.target.value) || 0 })} className="w-28 rounded border border-[#27272a] bg-zinc-950 px-2 py-1 font-mono text-zinc-100" />
                  <button type="button" aria-label="Remove rule" onClick={() => setRules((prev) => prev.filter((_, i) => i !== idx))} className="ml-auto text-zinc-500 hover:text-rose-400">
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ) : (
              <div key={idx} className="rounded-md border border-[#27272a] bg-zinc-950/70 p-2 font-mono text-[10px] text-zinc-300">
                <p><span className="text-zinc-500">origins:</span> {r.allowed_origins.join(", ")}</p>
                <p><span className="text-zinc-500">methods:</span> {r.allowed_methods.join(", ")}</p>
                {r.allowed_headers && r.allowed_headers.length > 0 && <p><span className="text-zinc-500">headers:</span> {r.allowed_headers.join(", ")}</p>}
                {r.max_age_seconds ? <p><span className="text-zinc-500">max-age:</span> {r.max_age_seconds}s</p> : null}
              </div>
            )
          )}
          {editing && (
            <div className="flex flex-wrap gap-2">
              <ActionButton size="sm" variant="secondary" onClick={() => setRules((prev) => [...prev, { allowed_origins: ["https://"], allowed_methods: ["GET"], allowed_headers: ["*"], max_age_seconds: 3600 }])}>
                <Plus className="h-3 w-3" /> Add rule
              </ActionButton>
              <ActionButton size="sm" loading={saving} onClick={saveCors}>
                <Save className="h-3 w-3" /> Save CORS
              </ActionButton>
              <ActionButton size="sm" variant="secondary" onClick={() => { setEditing(false); void load(); }}>
                Cancel
              </ActionButton>
            </div>
          )}
        </div>
      </div>

      {/* Presigned GET */}
      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-4">
        <h3 className="text-xs font-semibold text-zinc-200">Presigned download (SigV4 GET)</h3>
        <div className="mt-3 flex gap-2">
          <select aria-label="Object to presign" value={getKey} onChange={(e) => setGetKey(e.target.value)} className="min-w-0 flex-1 rounded-md border border-[#27272a] bg-zinc-950 px-2 py-1.5 font-mono text-[11px] text-zinc-100">
            {objects.length === 0 && <option value="">No objects</option>}
            {objects.map((o) => (
              <option key={o.id} value={o.object_key}>
                {o.object_key}
              </option>
            ))}
          </select>
          <ActionButton size="sm" loading={signing} disabled={!getKey} onClick={presignGet}>
            <Download className="h-3 w-3" /> Presign GET
          </ActionButton>
        </div>
        {presigned && (
          <div className="mt-3 space-y-1.5 rounded-md border border-red-500/30 bg-red-950/20 p-2">
            <div className="flex items-center justify-between">
              <span className="font-mono text-[10px] text-red-300">expires {new Date(presigned.expires_at).toLocaleTimeString()}</span>
              <CopyButton text={presigned.download_url} label="Copy URL" />
            </div>
            <p className="break-all font-mono text-[10px] text-zinc-300">{presigned.download_url}</p>
          </div>
        )}
      </div>
    </div>
  );
}
