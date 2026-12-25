"use client";

import React, { useCallback, useEffect, useState } from "react";
import { CheckCircle2, RotateCcw, ShieldAlert, ShieldCheck, Sparkles, UploadCloud } from "lucide-react";
import {
  createReleaseManifest,
  listReleaseManifests,
  promoteReleaseManifest,
  rollbackReleaseManifest,
  runReleasePreflight,
  type ReleaseManifest,
} from "../lib/releases-api";

function shortHash(h: string) {
  if (!h) return "—";
  return h.length > 12 ? h.slice(0, 12) + "…" : h;
}

function randomSha256Hex() {
  const chars = "0123456789abcdef";
  let out = "";
  for (let i = 0; i < 64; i++) out += chars[Math.floor(Math.random() * 16)];
  return out;
}

export function ReleaseManifestsPanel({ projectId, canDeploy }: { projectId: string; canDeploy: boolean }) {
  const [releases, setReleases] = useState<ReleaseManifest[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [artifactDigest, setArtifactDigest] = useState(randomSha256Hex());
  const [commitSha, setCommitSha] = useState("a1b2c3d");
  const [schemaVersion, setSchemaVersion] = useState("043_release_manifests");
  const [migrationSql, setMigrationSql] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const items = await listReleaseManifests(projectId);
      setReleases(items);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load release manifests");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    setBusyId("create");
    setError(null);
    setNotice(null);
    try {
      const created = await createReleaseManifest(projectId, {
        environment: "production",
        artifact_digest: artifactDigest.trim(),
        commit_sha: commitSha.trim(),
        schema_version: schemaVersion.trim(),
      });
      setArtifactDigest(randomSha256Hex());
      setNotice(`Created immutable candidate release v${created.version_number} with locked env & flag digests.`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create release");
    } finally {
      setBusyId(null);
    }
  }

  async function handlePreflight(r: ReleaseManifest) {
    setBusyId(r.id);
    setError(null);
    setNotice(null);
    try {
      const updated = await runReleasePreflight(projectId, r.id, { migration_sql: migrationSql.trim() });
      setNotice(`Preflight for v${updated.version_number}: ${updated.preflight_status.toUpperCase()}.`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Preflight failed");
    } finally {
      setBusyId(null);
    }
  }

  async function handlePromote(r: ReleaseManifest, pct: 5 | 25 | 100) {
    setBusyId(r.id);
    setError(null);
    setNotice(null);
    try {
      const updated = await promoteReleaseManifest(projectId, r.id, pct);
      setNotice(`Release v${updated.version_number} promoted to ${updated.status} (${updated.rollout_percent}%).`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Promote blocked");
    } finally {
      setBusyId(null);
    }
  }

  async function handleRollback(r: ReleaseManifest) {
    setBusyId(r.id);
    setError(null);
    setNotice(null);
    try {
      const res = await rollbackReleaseManifest(projectId, r.id);
      setNotice(
        `Rolled back v${res.rolled_back_release.version_number} → restored v${res.restored_release.version_number} live in ${res.rollback_duration_ms} ms.`,
      );
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Rollback failed");
    } finally {
      setBusyId(null);
    }
  }

  const liveRel = releases.find((r) => r.status === "live");
  const lastRollback = releases.find((r) => r.rollback_duration_ms > 0);

  return (
    <div data-testid="release-manifests-panel" className="space-y-5">
      {/* KPI strip */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <div className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Live Production Release</div>
          <div className="mt-1 text-xl font-bold text-white">{liveRel ? `v${liveRel.version_number}` : "None"}</div>
          <div className="mt-0.5 font-mono text-[11px] text-zinc-400">
            {liveRel ? `sha256:${shortHash(liveRel.artifact_digest)}` : "Create & promote a candidate"}
          </div>
        </div>
        <div className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Release Preflight Gate</div>
          <div className="mt-1 flex items-center gap-1.5 text-xl font-bold text-white">
            <ShieldCheck className="h-5 w-5 text-red-500" /> Enforced
          </div>
          <div className="mt-0.5 text-[11px] text-zinc-400">Blocks 409 promotion unless preflight passes</div>
        </div>
        <div className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Last Timed Rollback</div>
          <div className="mt-1 text-xl font-bold text-white">
            {lastRollback ? `${lastRollback.rollback_duration_ms} ms` : "Ready"}
          </div>
          <div className="mt-0.5 text-[11px] text-zinc-400">Atomic pointer restore with audit trail</div>
        </div>
      </div>

      {error && (
        <div className="rounded-lg border border-red-500/40 bg-red-500/10 px-4 py-2.5 text-xs text-red-200">{error}</div>
      )}
      {notice && (
        <div className="rounded-lg border border-white/15 bg-white/5 px-4 py-2.5 text-xs text-zinc-100">{notice}</div>
      )}

      {/* Create Release Manifest Form */}
      <form onSubmit={handleCreate} className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-4 space-y-3">
        <div className="flex items-center justify-between">
          <div className="text-sm font-semibold text-white">Create Immutable Release Manifest</div>
          <button
            type="button"
            onClick={() => setArtifactDigest(randomSha256Hex())}
            className="inline-flex items-center gap-1 rounded-md border border-zinc-700 px-2.5 py-1 text-[11px] text-zinc-300 hover:border-red-500/50 hover:text-white"
          >
            <Sparkles className="h-3 w-3 text-red-400" /> Sample SHA-256
          </button>
        </div>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
          <div>
            <label className="block text-[11px] text-zinc-400 mb-1">Artifact SHA-256 Digest</label>
            <input
              value={artifactDigest}
              onChange={(e) => setArtifactDigest(e.target.value)}
              required
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="block text-[11px] text-zinc-400 mb-1">Commit SHA</label>
            <input
              value={commitSha}
              onChange={(e) => setCommitSha(e.target.value)}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="block text-[11px] text-zinc-400 mb-1">Schema Version</label>
            <input
              value={schemaVersion}
              onChange={(e) => setSchemaVersion(e.target.value)}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
            />
          </div>
        </div>
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div className="flex-1 min-w-[240px]">
            <label className="block text-[11px] text-zinc-400 mb-1">Optional Preflight Migration SQL (tests expand-contract safety gate)</label>
            <input
              value={migrationSql}
              onChange={(e) => setMigrationSql(e.target.value)}
              placeholder="e.g. ALTER TABLE posts ADD COLUMN IF NOT EXISTS summary TEXT;"
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
            />
          </div>
          <button
            type="submit"
            disabled={!canDeploy || busyId === "create"}
            data-testid="create-release-manifest-btn"
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
          >
            <UploadCloud className="h-3.5 w-3.5" />
            {busyId === "create" ? "Creating…" : "Create Candidate Release"}
          </button>
        </div>
      </form>

      {/* Release Manifests List */}
      <div className="space-y-3">
        {loading ? (
          <div className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-6 text-xs text-zinc-400">Loading release manifests…</div>
        ) : releases.length === 0 ? (
          <div className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-6 text-xs text-zinc-400">
            No release manifests yet. Create your first immutable full-stack release above.
          </div>
        ) : (
          releases.map((r) => (
            <div key={r.id} className="rounded-xl border border-[#27272a] bg-[#0b0b0e] p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2.5">
                  <span className="font-mono text-sm font-bold text-white">v{r.version_number}</span>
                  <span
                    className={
                      "rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase " +
                      (r.status === "live"
                        ? "bg-red-600/20 text-red-300 border border-red-500/40"
                        : r.status === "canary"
                          ? "bg-white/10 text-white border border-white/20"
                          : "bg-zinc-900 text-zinc-400 border border-zinc-800")
                    }
                  >
                    {r.status} {r.rollout_percent > 0 ? `(${r.rollout_percent}%)` : ""}
                  </span>
                  <span
                    className={
                      "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-medium uppercase " +
                      (r.preflight_status === "passed"
                        ? "bg-white/10 text-white"
                        : r.preflight_status === "failed"
                          ? "bg-red-600/25 text-red-300"
                          : "bg-zinc-900 text-zinc-400")
                    }
                  >
                    {r.preflight_status === "passed" ? (
                      <CheckCircle2 className="h-3 w-3 text-white" />
                    ) : r.preflight_status === "failed" ? (
                      <ShieldAlert className="h-3 w-3 text-red-400" />
                    ) : null}
                    preflight: {r.preflight_status}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    disabled={!canDeploy || busyId === r.id}
                    onClick={() => handlePreflight(r)}
                    className="rounded-md border border-zinc-700 px-2.5 py-1 text-[11px] text-zinc-200 hover:border-white/40 disabled:opacity-40"
                  >
                    Run Preflight
                  </button>
                  {([5, 25, 100] as const).map((pct) => (
                    <button
                      key={pct}
                      type="button"
                      disabled={!canDeploy || busyId === r.id || r.preflight_status !== "passed"}
                      title={r.preflight_status !== "passed" ? "Preflight must pass before promotion" : `Promote to ${pct}%`}
                      onClick={() => handlePromote(r, pct)}
                      className={
                        "rounded-md px-2.5 py-1 text-[11px] font-medium disabled:opacity-35 " +
                        (pct === 100
                          ? "bg-red-600 text-white hover:bg-red-500"
                          : "border border-zinc-700 text-zinc-200 hover:border-red-500/50")
                      }
                    >
                      {pct === 100 ? "Promote 100%" : `Canary ${pct}%`}
                    </button>
                  ))}
                  {r.previous_release_id && (
                    <button
                      type="button"
                      disabled={!canDeploy || busyId === r.id}
                      onClick={() => handleRollback(r)}
                      className="inline-flex items-center gap-1 rounded-md border border-red-500/40 bg-red-600/10 px-2.5 py-1 text-[11px] font-medium text-red-300 hover:bg-red-600/20 disabled:opacity-40"
                    >
                      <RotateCcw className="h-3 w-3" /> Rollback
                    </button>
                  )}
                </div>
              </div>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-4 font-mono text-[11px] text-zinc-400">
                <div>artifact: <span className="text-zinc-200">{shortHash(r.artifact_digest)}</span></div>
                <div>env_digest: <span className="text-zinc-200">{shortHash(r.env_config_digest)}</span></div>
                <div>flag_digest: <span className="text-zinc-200">{shortHash(r.flag_snapshot_digest)}</span></div>
                <div>
                  schema: <span className="text-zinc-200">{r.schema_version || "—"}</span>
                  {r.rollback_duration_ms > 0 ? ` · rolled back in ${r.rollback_duration_ms} ms` : ""}
                </div>
              </div>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
