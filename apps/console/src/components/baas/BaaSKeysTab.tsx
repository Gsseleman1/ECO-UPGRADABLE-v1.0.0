"use client";

import React, { useState } from "react";
import { Check, Copy, KeyRound, Plus, RotateCw, ShieldAlert, Trash2 } from "lucide-react";
import type { ProjectAPIKey, ProjectAPIKeyRole } from "@eco/shared-types";
import { baasApi } from "@/lib/baas-api";

interface Props {
  orgId: string;
  projectId: string;
  keys: ProjectAPIKey[];
  activeRawKey: string;
  onRawKeyCreated: (rawKey: string) => void;
  onRefresh: () => Promise<void>;
}

export function BaaSKeysTab({
  orgId,
  projectId,
  keys,
  activeRawKey,
  onRawKeyCreated,
  onRefresh,
}: Props) {
  const [name, setName] = useState("Web Client Key");
  const [role, setRole] = useState<ProjectAPIKeyRole>("anon");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [revealedKey, setRevealedKey] = useState("");
  const [copiedId, setCopiedId] = useState("");
  const [graceSec, setGraceSec] = useState<number>(86400);
  const [rotateMsg, setRotateMsg] = useState<string | null>(null);

  const copyText = async (id: string, val: string) => {
    try {
      await navigator.clipboard.writeText(val);
      setCopiedId(id);
      setTimeout(() => setCopiedId(""), 1800);
    } catch {
      // ignore clipboard errors in headless browsers
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const res = await baasApi.createKey(orgId, projectId, name.trim() || "Client Key", role);
      setRevealedKey(res.raw_key);
      onRawKeyCreated(res.raw_key);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create key");
    } finally {
      setBusy(false);
    }
  };

  const handleRotate = async (keyId: string) => {
    setBusy(true);
    setRotateMsg(null);
    try {
      const res = await baasApi.rotateKey(orgId, projectId, keyId, graceSec);
      setRevealedKey(res.raw_key);
      setRotateMsg(
        graceSec === 0
          ? "Rotated immediately — previous key revoked."
          : `Zero-downtime rotation active — previous key valid until ${new Date(res.old_key_expires_at).toLocaleString()}.`
      );
      await onRefresh();
    } finally {
      setBusy(false);
    }
  };

  const handleRevoke = async (keyId: string) => {
    setBusy(true);
    setError("");
    try {
      await baasApi.revokeKey(orgId, projectId, keyId);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to revoke key");
    } finally {
      setBusy(false);
    }
  };

  const endpoint = baasApi.getBaaSBaseUrl(projectId);
  const displayKey = activeRawKey || revealedKey || "pk_live_YOUR_ANON_KEY";
  const sdkSnippet = `import { createClient } from "@popdeploy/sdk";

const popdeploy = createClient(
  "${endpoint}",
  "${displayKey}"
);

// 1. End-User Sign Up
await popdeploy.auth.signUp({ email: "ada@shop.tz", password: "secret123", name: "Ada" });

// 2. Auto-REST Query (RLS Enforced)
const { data: orders } = await popdeploy
  .from("orders")
  .select("id,item,total,status")
  .eq("status", "paid")
  .limit(20);

// 3. Realtime Change Stream (SSE)
popdeploy.channel("orders").on("postgres_changes", (ev) => {
  console.log(ev.event_type, ev.record);
}).subscribe();`;

  return (
    <div className="space-y-6">
      {error && (
        <div className="rounded-lg border border-red-500/40 bg-red-950/40 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      <form
        onSubmit={handleCreate}
        className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4"
      >
        <div className="flex items-center justify-between gap-4 flex-wrap">
          <div>
            <h3 className="text-base font-semibold text-white">Create Project API Key</h3>
            <p className="text-xs text-zinc-400">
              Use <code className="text-zinc-200">anon</code> (<code>pk_live_*</code>) in browsers with RLS, and{" "}
              <code className="text-red-400">service_role</code> (<code>sk_live_*</code>) only on trusted servers.
            </p>
          </div>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Key name (e.g. Web Client)"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          />
          <select
            value={role}
            onChange={(e) => setRole(e.target.value as ProjectAPIKeyRole)}
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          >
            <option value="anon">anon (publishable pk_live_*)</option>
            <option value="service_role">service_role (admin sk_live_*)</option>
          </select>
          <button
            type="submit"
            disabled={busy}
            className="inline-flex items-center justify-center gap-2 rounded-lg bg-red-600 px-4 py-2 text-sm font-medium text-white hover:bg-red-500 disabled:opacity-50"
          >
            <Plus className="h-4 w-4" />
            Generate API Key
          </button>
        </div>

        {revealedKey && (
          <div className="rounded-lg border border-red-500/40 bg-black p-3 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-xs font-medium text-red-400 flex items-center gap-1.5">
                <ShieldAlert className="h-3.5 w-3.5" /> Copy this secret now — it is shown once:
              </div>
              <code className="block truncate text-xs text-white mt-1 font-mono">{revealedKey}</code>
            </div>
            <button
              type="button"
              onClick={() => copyText("revealed", revealedKey)}
              className="shrink-0 inline-flex items-center gap-1.5 rounded-md border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs text-white hover:bg-zinc-800"
            >
              {copiedId === "revealed" ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
              Copy
            </button>
          </div>
        )}
      </form>

      <div className="rounded-xl border border-zinc-800 bg-zinc-950 overflow-hidden">
        <div className="border-b border-zinc-800 px-5 py-3 flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <KeyRound className="h-4 w-4 text-red-500" /> Project API Keys ({keys.length})
          </h3>
          <div className="flex items-center gap-2">
            <label className="text-[11px] text-zinc-400">Rotation Grace:</label>
            <select
              aria-label="Rotation grace window"
              value={graceSec}
              onChange={(e) => setGraceSec(Number(e.target.value))}
              className="rounded border border-zinc-800 bg-black px-2 py-1 text-[11px] text-zinc-200"
            >
              <option value={3600}>1 hour</option>
              <option value={86400}>24 hours</option>
              <option value={259200}>72 hours</option>
              <option value={0}>Immediate cutover</option>
            </select>
            <span className="hidden md:inline text-xs text-zinc-400 font-mono">{endpoint}</span>
          </div>
        </div>
        {rotateMsg && (
          <div className="border-b border-emerald-500/30 bg-emerald-500/10 px-5 py-2.5 text-xs text-emerald-300">
            {rotateMsg}
          </div>
        )}
        <div className="divide-y divide-zinc-800/80">
          {keys.length === 0 ? (
            <div className="px-5 py-6 text-sm text-zinc-400">
              No API keys yet. Generate an <code className="text-zinc-200">anon</code> key above to start using @popdeploy/sdk.
            </div>
          ) : (
            keys.map((k) => (
              <div key={k.id} className="px-5 py-3.5 flex items-center justify-between gap-4">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="text-sm font-medium text-white">{k.name}</span>
                    <span
                      className={
                        k.role === "service_role"
                          ? "rounded bg-red-600/20 border border-red-500/40 px-2 py-0.5 text-[11px] font-mono text-red-300"
                          : "rounded bg-zinc-800 border border-zinc-700 px-2 py-0.5 text-[11px] font-mono text-zinc-200"
                      }
                    >
                      {k.role}
                    </span>
                    {k.revoked_at && (
                      <span className="rounded bg-zinc-900 border border-zinc-700 px-2 py-0.5 text-[11px] text-zinc-400">
                        revoked
                      </span>
                    )}
                    {!k.revoked_at && k.expires_at && (
                      <span className="rounded bg-amber-500/15 border border-amber-500/40 px-2 py-0.5 text-[11px] text-amber-300">
                        grace window
                      </span>
                    )}
                    {k.rotated_from_key_id && (
                      <span className="rounded bg-emerald-500/15 border border-emerald-500/40 px-2 py-0.5 text-[11px] text-emerald-300">
                        rotated
                      </span>
                    )}
                  </div>
                  <div className="text-xs font-mono text-zinc-400 mt-1">{k.key_prefix}••••••••</div>
                </div>
                {!k.revoked_at && (
                  <div className="flex items-center gap-2 shrink-0">
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleRotate(k.id)}
                      className="inline-flex items-center gap-1.5 rounded-md border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs text-white hover:border-red-500/60"
                    >
                      <RotateCw className="h-3.5 w-3.5 text-red-400" /> Rotate
                    </button>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleRevoke(k.id)}
                      className="inline-flex items-center gap-1.5 rounded-md border border-zinc-800 bg-black px-3 py-1.5 text-xs text-zinc-300 hover:border-red-500/50 hover:text-red-400"
                    >
                      <Trash2 className="h-3.5 w-3.5" /> Revoke
                    </button>
                  </div>
                )}
              </div>
            ))
          )}
        </div>
      </div>

      <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-3">
        <div className="flex items-center justify-between">
          <div>
            <h3 className="text-sm font-semibold text-white">@popdeploy/sdk Quickstart</h3>
            <p className="text-xs text-zinc-400">Zero-dependency TypeScript/JavaScript SDK for Auth, Auto-REST, and Realtime.</p>
          </div>
          <button
            type="button"
            onClick={() => copyText("sdk", sdkSnippet)}
            className="inline-flex items-center gap-1.5 rounded-md border border-zinc-700 bg-black px-3 py-1.5 text-xs text-white hover:bg-zinc-900"
          >
            {copiedId === "sdk" ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
            Copy Snippet
          </button>
        </div>
        <pre className="overflow-x-auto rounded-lg border border-zinc-800 bg-black p-4 text-xs text-zinc-200 font-mono leading-relaxed">
          {sdkSnippet}
        </pre>
      </div>
    </div>
  );
}
