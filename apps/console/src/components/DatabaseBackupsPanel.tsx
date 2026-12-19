"use client";

import { useCallback, useEffect, useState } from "react";
import type { DatabaseBackup } from "@eco/shared-types";
import { Archive, RotateCcw, Plus, ChevronDown, ChevronRight, ShieldCheck } from "lucide-react";
import { apiClient } from "@/lib/api";
import { ActionButton, StatusPill } from "./ui";
import { useConsole } from "./ConsoleProvider";

function formatRelativeTime(iso?: string): string {
  if (!iso) return "—";
  const diff = Math.max(0, Date.now() - new Date(iso).getTime());
  const s = Math.floor(diff / 1000);
  if (s < 60) return s + "s ago";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m ago";
  const h = Math.floor(m / 60);
  if (h < 24) return h + "h ago";
  return Math.floor(h / 24) + "d ago";
}

export function DatabaseBackupsPanel({
  projectId,
  dbId,
  dbName,
  lastBackupAt,
  canAdmin,
  onMutated,
}: {
  projectId: string;
  dbId: string;
  dbName: string;
  lastBackupAt?: string;
  canAdmin: boolean;
  onMutated?: () => void;
}) {
  const { notify } = useConsole();
  const [open, setOpen] = useState(false);
  const [backups, setBackups] = useState<DatabaseBackup[]>([]);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [verifyingId, setVerifyingId] = useState<string | null>(null);
  const [restoringId, setRestoringId] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiClient.listDatabaseBackups(projectId, dbId);
      setBackups(res.backups || []);
    } catch (e) {
      notify(e instanceof Error ? e.message : "Failed to load backups", "error");
    } finally {
      setLoading(false);
    }
  }, [projectId, dbId, notify]);

  useEffect(() => {
    if (open) void load();
  }, [open, load]);

  const handleCreate = async () => {
    setCreating(true);
    try {
      const res = await apiClient.createDatabaseBackup(projectId, dbId, { backup_type: "manual" });
      notify("Backup created", "success", dbName + " (" + (res.backup.wal_end_lsn || res.backup.wal_lsn) + ")");
      setOpen(true);
      await load();
      onMutated?.();
    } catch (e) {
      notify(e instanceof Error ? e.message : "Backup failed", "error");
    } finally {
      setCreating(false);
    }
  };

  const handleVerify = async (b: DatabaseBackup) => {
    setVerifyingId(b.id);
    try {
      const res = await apiClient.verifyDatabaseBackup(projectId, dbId, b.id);
      if (res.verified && res.checksum_match) {
        notify("Backup verified", "success", b.label + " · SHA-256 matched");
      } else {
        notify("Backup verification failed", "error", res.details || "Checksum mismatch");
      }
      await load();
    } catch (e) {
      notify(e instanceof Error ? e.message : "Verify failed", "error");
    } finally {
      setVerifyingId(null);
    }
  };

  const handleRestore = async (b: DatabaseBackup) => {
    setRestoringId(b.id);
    try {
      await apiClient.restoreDatabaseBackup(projectId, dbId, b.id);
      notify("Database restored from backup", "success", b.label + " (" + b.wal_lsn + ")");
      onMutated?.();
    } catch (e) {
      notify(e instanceof Error ? e.message : "Restore failed", "error");
    } finally {
      setRestoringId(null);
    }
  };

  return (
    <div className="mt-3 rounded-lg border border-[#27272a] bg-zinc-950/60 p-3 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="inline-flex items-center gap-1.5 font-medium text-zinc-200 hover:text-white"
        >
          {open ? <ChevronDown className="h-3.5 w-3.5 text-zinc-400" /> : <ChevronRight className="h-3.5 w-3.5 text-zinc-400" />}
          <Archive className="h-3.5 w-3.5 text-emerald-400" />
          Backups &amp; Point-in-Time Restore
          <span className="ml-1 font-normal text-zinc-500">
            ({lastBackupAt ? "last backup " + formatRelativeTime(lastBackupAt) : "no backups yet"})
          </span>
        </button>
        {canAdmin && (
          <ActionButton variant="secondary" loading={creating} onClick={handleCreate}>
            <Plus className="h-3 w-3" /> Create Backup
          </ActionButton>
        )}
      </div>

      {open && (
        <div className="mt-3 space-y-2">
          {loading ? (
            <div className="h-10 animate-pulse rounded bg-zinc-900/60" />
          ) : backups.length === 0 ? (
            <p className="text-[11px] text-zinc-500">No backups recorded yet. Click &ldquo;Create Backup&rdquo; to snapshot WAL LSN.</p>
          ) : (
            <div className="divide-y divide-[#1c1c1f] rounded border border-[#27272a]">
              {backups.map((b) => {
                const walRange = b.wal_start_lsn && b.wal_end_lsn ? b.wal_start_lsn + " → " + b.wal_end_lsn : b.wal_lsn || "—";
                const shortSha = b.checksum_sha256 ? b.checksum_sha256.slice(0, 12) : "";
                return (
                  <div key={b.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <div className="space-y-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium text-zinc-100">{b.label}</span>
                        <StatusPill status={b.status === "completed" ? "ready" : b.status} />
                        <span className="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">{b.backup_type}</span>
                        <span className={"rounded border px-1.5 py-0.5 font-mono text-[10px] " + (b.storage_mode === "local_fs" ? "border-sky-500/30 bg-sky-500/10 text-sky-300" : "border-zinc-700 bg-zinc-900 text-zinc-400")}>
                          {b.storage_mode || "stub"}
                        </span>
                        {b.verified_at && (
                          <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px] text-emerald-300">
                            <ShieldCheck className="h-3 w-3" /> Verified {formatRelativeTime(b.verified_at)}
                          </span>
                        )}
                      </div>
                      <div className="flex flex-wrap gap-x-2 font-mono text-[10px] text-zinc-500">
                        <span>WAL {walRange}</span>
                        <span>·</span>
                        <span>{b.size_mb.toFixed(2)} MB</span>
                        {shortSha && (
                          <>
                            <span>·</span>
                            <span title={b.checksum_sha256}>sha256:{shortSha}</span>
                          </>
                        )}
                        <span>·</span>
                        <span>{formatRelativeTime(b.created_at)}</span>
                      </div>
                    </div>
                    {canAdmin && b.status === "completed" && (
                      <div className="flex items-center gap-1.5">
                        <ActionButton variant="secondary" size="sm" loading={verifyingId === b.id} onClick={() => handleVerify(b)}>
                          <ShieldCheck className="h-3 w-3" /> Verify Backup
                        </ActionButton>
                        <ActionButton variant="ghost" size="sm" loading={restoringId === b.id} onClick={() => handleRestore(b)}>
                          <RotateCcw className="h-3 w-3" /> Restore
                        </ActionButton>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
