"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Check, Code2, GitBranch, Copy, Database, Eye, EyeOff, GitFork, Pause, Play, Plus, Terminal, Trash2 } from "lucide-react";
import type { DatabaseConnectionInfo, DatabaseInstance, DatabaseProvisionerStatus, DatabaseTier, Job } from "@eco/shared-types";
import { apiClient, NEON_REGIONS } from "@/lib/api";
import { usePolling } from "@/lib/use-polling";
import { useConsole } from "@/components/ConsoleProvider";
import { PollingControls } from "@/components/PollingControls";
import { DatabaseBackupsPanel } from "@/components/DatabaseBackupsPanel";
import { SqlStudioPanel } from "@/components/SqlStudioPanel";
import { PreviewBranchesPanel } from "@/components/preview-branches/PreviewBranchesPanel";
import { ActionButton, EmptyState, ErrorBanner, Modal, SkeletonTable } from "@/components/ui";

type ConnMode = "pooled" | "direct";

function withPort(uri: string, port: number): string {
  return uri.replace(/(@[^/:?]+):\d+/, "$1:" + port);
}

function maskUri(uri: string): string {
  return uri.replace(/(:\/\/[^:/@]+:)([^@]+)(@)/, "$1••••••••••••$3");
}

function ProviderBadge({ db }: { db: DatabaseInstance }) {
  const provider = db.provider || db.provision_mode || "stub";
  if (provider === "neon") {
    return (
      <span data-testid="db-provider-badge" className="rounded border border-red-500/40 bg-red-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold text-red-300">
        Neon Live
      </span>
    );
  }
  if (provider === "local_postgres") {
    return (
      <span data-testid="db-provider-badge" className="rounded border border-red-500/30 bg-red-500/10 px-2 py-0.5 font-mono text-[10px] text-red-300">
        local_postgres
      </span>
    );
  }
  return (
    <span data-testid="db-provider-badge" className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-400">
      Stub
    </span>
  );
}

function DbStatusBadge({ status }: { status: string }) {
  const s = status.toLowerCase();
  const label = s === "running" ? "ready" : s;
  let cls = "border-zinc-700 bg-zinc-800/80 text-zinc-300";
  let dot = "bg-zinc-400";
  let pulse = false;
  if (s === "running" || s === "ready") {
    cls = "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
    dot = "bg-emerald-400";
  } else if (s === "provisioning" || s === "branching" || s === "pausing" || s === "resuming") {
    cls = "border-sky-500/30 bg-sky-500/10 text-sky-300";
    dot = "bg-sky-400";
    pulse = true;
  } else if (s === "paused") {
    cls = "border-amber-500/30 bg-amber-500/10 text-amber-300";
    dot = "bg-amber-400";
  } else if (s === "error" || s === "failed" || s === "deleting") {
    cls = "border-rose-500/30 bg-rose-500/10 text-rose-300";
    dot = "bg-rose-400";
  }
  return (
    <span className={"inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium " + cls}>
      <span className="relative flex h-1.5 w-1.5">
        {pulse && <span className={"absolute inline-flex h-full w-full animate-ping rounded-full opacity-75 " + dot} />}
        <span className={"relative inline-flex h-1.5 w-1.5 rounded-full " + dot} />
      </span>
      {label}
    </span>
  );
}

function CopyBtn({ text, label, onCopied }: { text: string; label: string; onCopied: () => void }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
        } catch {
          /* clipboard may be unavailable; still confirm intent */
        }
        setCopied(true);
        onCopied();
        setTimeout(() => setCopied(false), 1500);
      }}
      className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-600 hover:text-zinc-100"
    >
      {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
      {copied ? "Copied" : label}
    </button>
  );
}

function JobStrip({ job, kind }: { job?: Job; kind: string }) {
  const pct = !job ? 15 : job.status === "queued" ? 20 : job.status === "running" ? 65 : 100;
  return (
    <div className="mt-3 rounded-lg border border-sky-500/20 bg-sky-500/5 px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2 font-mono text-[10px] text-sky-200">
        <span>
          {kind} in progress{job ? " · " + job.subject + " · " + job.status : ""}
          {job ? " · attempt " + job.attempts + "/" + job.max_attempts : ""}
        </span>
        {job && <span className="text-sky-300/70">{job.id}</span>}
      </div>
      <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
        <div className="h-full animate-pulse rounded-full bg-sky-400 transition-all duration-500" style={{ width: pct + "%" }} />
      </div>
      {job && job.logs.length > 0 && <p className="mt-1 truncate font-mono text-[10px] text-zinc-500">{job.logs[job.logs.length - 1].message}</p>}
    </div>
  );
}

export default function DatabasesPage() {
  const { activeProject, notify, handleError } = useConsole();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [databases, setDatabases] = useState<DatabaseInstance[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [revealed, setRevealed] = useState<Record<string, boolean>>({});
  const [modes, setModes] = useState<Record<string, ConnMode>>({});
  const [busyId, setBusyId] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState("");
  const [tier, setTier] = useState<DatabaseTier>("micro");
  const [region, setRegion] = useState("iad-us-east");
  const [pooling, setPooling] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [neonRegion, setNeonRegion] = useState("aws-us-east-1");
  const [provisioner, setProvisioner] = useState<DatabaseProvisionerStatus | null>(null);
  const [connInfo, setConnInfo] = useState<Record<string, DatabaseConnectionInfo>>({});
  const [revealBusy, setRevealBusy] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!activeProject) return;
    setError(null);
    try {
      const [dbs, jobList] = await Promise.all([
        apiClient.listDatabases(activeProject.id),
        apiClient.listProjectJobs(activeProject.id).catch(() => null),
      ]);
      setDatabases(dbs.map((d) => ({ ...d })));
      if (jobList) setJobs(jobList.jobs);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load databases");
    } finally {
      setLoading(false);
    }
  }, [activeProject]);

  useEffect(() => {
    setLoading(true);
  }, [activeProject]);

  useEffect(() => {
    let cancelled = false;
    apiClient
      .getDatabaseProvisionerStatus()
      .then((st) => {
        if (cancelled) return;
        setProvisioner(st);
        if (st.default_region) setNeonRegion(st.default_region);
      })
      .catch(() => {
        if (!cancelled) setProvisioner(null);
      });
    return () => {
      cancelled = true;
    };
  }, [activeProject]);

  const toggleReveal = async (db: DatabaseInstance) => {
    if (!activeProject) return;
    if (revealed[db.id]) {
      setRevealed((p) => ({ ...p, [db.id]: false }));
      return;
    }
    if (db.provider === "neon" && !connInfo[db.id]?.revealed) {
      setRevealBusy(db.id);
      try {
        const info = await apiClient.getDatabaseConnection(activeProject.id, db.id, true);
        setConnInfo((p) => ({ ...p, [db.id]: info }));
      } catch (err) {
        handleError(err, "Could not reveal connection strings");
        return;
      } finally {
        setRevealBusy(null);
      }
    }
    setRevealed((p) => ({ ...p, [db.id]: true }));
  };

  const dbJobs = jobs.filter((j) => j.subject === "eco.jobs.databases");
  const activeDbJobs = dbJobs.filter((j) => j.status === "queued" || j.status === "running");
  const isTransitional = (st: string) => st === "provisioning" || st === "branching" || st === "pausing" || st === "resuming";
  const isActive = databases.some((d) => isTransitional(d.status)) || activeDbJobs.length > 0;
  const polling = usePolling(load, { enabled: !!activeProject, active: isActive, intervalMs: 2500, idleIntervalMs: 15000 });

  const handleProvision = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject) return;
    setSubmitting(true);
    try {
      const db = await apiClient.createDatabase(activeProject.id, { name: name.trim().toLowerCase(), tier, region, pooling_enabled: pooling, neon_region: neonRegion });
      setDatabases((prev) => [...prev.filter((d) => d.id !== db.id), db]);
      setCreateOpen(false);
      setName("");
      notify(
        db.status === "provisioning" ? "Provisioning Postgres 17" : "Postgres 17 provisioned",
        "success",
        db.name + (db.status === "provisioning" ? " is provisioning in " : " is ready in ") + db.region
      );
      void polling.refreshNow();
    } catch (err) {
      handleError(err, "Provisioning failed");
    } finally {
      setSubmitting(false);
    }
  };

  const handleTogglePause = async (db: DatabaseInstance) => {
    if (!activeProject) return;
    setBusyId(db.id);
    try {
      const pausing = db.status === "running" || db.status === "ready";
      const updated = pausing ? await apiClient.pauseDatabase(activeProject.id, db.id) : await apiClient.resumeDatabase(activeProject.id, db.id);
      setDatabases((prev) => prev.map((d) => (d.id === updated.id ? updated : d)));
      const transitional = updated.status === "pausing" || updated.status === "resuming";
      notify(
        transitional ? (pausing ? "Pausing database" : "Resuming database") : updated.status === "paused" ? "Database paused" : "Database resumed",
        "info",
        updated.name + (transitional ? " · lifecycle job " + (updated.job_id || "") : "")
      );
      void polling.refreshNow();
    } catch (err) {
      handleError(err, "Status update failed");
    } finally {
      setBusyId(null);
    }
  };

  const [branchSource, setBranchSource] = useState<DatabaseInstance | null>(null);
  const [branchName, setBranchName] = useState("");
  const [branchPIT, setBranchPIT] = useState("");
  const [branching, setBranching] = useState(false);
  const [activeTab, setActiveTab] = useState<"manage" | "studio" | "pr-branches">("manage");
  const [studioDbId, setStudioDbId] = useState<string>("");

  const openSqlStudio = (dbId: string) => {
    setStudioDbId(dbId);
    setActiveTab("studio");
  };

  const openBranch = (db: DatabaseInstance) => {
    setBranchSource(db);
    setBranchName(db.name + "-br-" + Math.random().toString(16).slice(2, 6));
    setBranchPIT("");
  };

  const handleBranch = async (e: React.FormEvent) => {
    e.preventDefault();
    const db = branchSource;
    if (!activeProject || !db) return;
    setBranching(true);
    setBusyId(db.id);
    const branchName2 = branchName.trim().toLowerCase();
    let pit: string | undefined;
    if (branchPIT) {
      const d = new Date(branchPIT);
      if (Number.isNaN(d.getTime())) {
        notify("Invalid point in time", "error");
        setBranching(false);
        setBusyId(null);
        return;
      }
      pit = d.toISOString();
    }
    try {
      const branched = await apiClient.branchDatabase(activeProject.id, db.id, branchName2, pit);
      setDatabases((prev) => [...prev, branched]);
      notify("Database branch created", "success", branched.name + " forked from " + db.name + (branched.branch_point_lsn ? " at LSN " + branched.branch_point_lsn : ""));
      setBranchSource(null);
      void polling.refreshNow();
    } catch (err) {
      handleError(err, "Branching failed");
    } finally {
      setBranching(false);
      setBusyId(null);
    }
  };

  const handleDelete = async (db: DatabaseInstance) => {
    if (!activeProject) return;
    setBusyId(db.id);
    try {
      await apiClient.deleteDatabase(activeProject.id, db.id);
      setDatabases((prev) => prev.filter((d) => d.id !== db.id));
      notify("Database deleted", "info", db.name + " removed");
    } catch (err) {
      handleError(err, "Delete failed");
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">Databases (Postgres 17)</h1>
          <p className="mt-1 text-xs text-zinc-400">Managed Postgres 17 instances with PgBouncer pooling, instant branching, and Hyperdrive-ready URIs.</p>
        </div>
        <div className="flex flex-col items-end gap-2">
          <ActionButton onClick={() => setCreateOpen(true)}>
            <Plus className="h-3.5 w-3.5" />
            Provision Database
          </ActionButton>
          {provisioner && (
            <span
              data-testid="db-provisioner-status"
              title={provisioner.note || (provisioner.live ? "New databases are provisioned as live Neon projects" : "Databases use the built-in stub provisioner")}
              className={"rounded-full border px-2.5 py-0.5 font-mono text-[10px] " + (provisioner.live ? "border-red-500/40 bg-red-500/10 text-red-300" : "border-zinc-700 bg-zinc-900 text-zinc-400")}
            >
              Provisioner: {provisioner.live ? "Neon Live" : "Stub"}
            </span>
          )}
          <PollingControls polling={polling} intervalLabel={isActive ? "live 2.5s" : "idle 15s"} />
        </div>
      </div>

      <div className="flex items-center gap-2 border-b border-[#27272a] pb-2">
        <button
          type="button"
          data-testid="tab-databases-manage"
          onClick={() => setActiveTab("manage")}
          className={
            "inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition-colors " +
            (activeTab === "manage"
              ? "bg-red-600 text-white"
              : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100")
          }
        >
          <Database className="h-3.5 w-3.5" /> Databases ({databases.length})
        </button>
        <button
          type="button"
          data-testid="tab-sql-studio"
          onClick={() => {
            if (!studioDbId && databases[0]) setStudioDbId(databases[0].id);
            setActiveTab("studio");
          }}
          className={
            "inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition-colors " +
            (activeTab === "studio"
              ? "bg-red-600 text-white"
              : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100")
          }
        >
          <Code2 className="h-3.5 w-3.5" /> SQL Studio
        </button>
        <button
          type="button"
          data-testid="tab-pr-preview-branches"
          onClick={() => setActiveTab("pr-branches")}
          className={
            "inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition-colors " +
            (activeTab === "pr-branches"
              ? "bg-red-600 text-white"
              : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100")
          }
        >
          <GitBranch className="h-3.5 w-3.5" /> PR Preview Branches
        </button>
      </div>

            {error && <ErrorBanner message={error} onRetry={load} />}

      {activeTab === "pr-branches" && activeProject ? (
        <PreviewBranchesPanel projectId={activeProject.id} />
      ) : activeTab === "studio" && activeProject ? (
        <SqlStudioPanel
          projectId={activeProject.id}
          databases={databases}
          selectedDatabaseId={studioDbId || databases[0]?.id || ""}
          onSelectDatabase={setStudioDbId}
          onNotify={notify}
        />
      ) : loading ? (
        <SkeletonTable rows={3} />
      ) : databases.length === 0 ? (
        <EmptyState
          icon={<Database className="h-5 w-5" />}
          title="No databases provisioned"
          description="Create a managed Postgres 17 instance with built-in connection pooling."
          action={
            <ActionButton onClick={() => setCreateOpen(true)}>
              <Plus className="h-3.5 w-3.5" /> Provision Database
            </ActionButton>
          }
        />
      ) : (
        <div className="space-y-4">
          {databases.map((db) => {
            const isRevealed = Boolean(revealed[db.id]);
            const mode: ConnMode = modes[db.id] || (db.pooling_enabled ? "pooled" : "direct");
            const isNeon = db.provider === "neon";
            const info = connInfo[db.id];
            const uri = isNeon
              ? info?.revealed
                ? mode === "pooled"
                  ? info.pooled_uri
                  : info.direct_uri
                : db.connection_uri
              : withPort(db.connection_uri, mode === "pooled" ? 6543 : 5432);
            const shownUri = isRevealed ? uri : maskUri(uri);
            const psql = 'psql "' + uri + '"';
            const inProgress = isTransitional(db.status);
            const isRunning = db.status === "running" || db.status === "ready";
            const parent = db.parent_id || db.parent_db_id ? databases.find((p) => p.id === (db.parent_id || db.parent_db_id)) : undefined;
            const job = dbJobs.find((j) => j.resource_id === db.id);
            const transitional = db.status !== "running" && db.status !== "paused";
            return (
              <div key={db.id} className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <div className="flex flex-wrap items-start justify-between gap-4">
                  <div>
                    <div className="flex items-center gap-2.5">
                      <Database className="h-4 w-4 text-sky-400" />
                      <h2 className="font-mono text-sm font-semibold text-zinc-100">{db.name}</h2>
                      <DbStatusBadge status={db.status} />
                      <ProviderBadge db={db} />
                      {db.parent_db_id && <span className="rounded border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 font-mono text-[10px] text-sky-300">branch</span>}
                    </div>
                    <div className="mt-2 flex flex-wrap gap-3 font-mono text-[11px] text-zinc-400">
                      <span>PostgreSQL {db.version}</span>
                      <span>·</span>
                      <span>
                        tier: {db.tier} ({db.storage_gb} GB)
                      </span>
                      <span>·</span>
                      <span>region: {db.region}</span>
                      {db.failover_region && (
                        <>
                          <span>·</span>
                          <span>failover: {db.failover_region}</span>
                        </>
                      )}
                      {db.tenant_schema && (
                        <>
                          <span>·</span>
                          <span className="text-red-300">schema: {db.tenant_schema}</span>
                        </>
                      )}
                      <span>·</span>
                      <span>pooling: {db.pooling_enabled ? "enabled" : "disabled"}</span>
                    </div>
                    {db.placement_reason && (
                      <div className="mt-1.5 flex flex-wrap items-center gap-2 font-mono text-[10px] text-zinc-400">
                        {typeof db.placement_score === "number" && db.placement_score > 0 && (
                          <span className="rounded border border-violet-500/30 bg-violet-500/10 px-1.5 py-0.5 text-violet-300">
                            placement {db.placement_score}/100
                          </span>
                        )}
                        <span className="text-zinc-500">{db.placement_reason}</span>
                      </div>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <ActionButton size="sm" variant="secondary" disabled={inProgress || (!isRunning && db.status !== "paused")} loading={busyId === db.id} onClick={() => handleTogglePause(db)}>
                      {isRunning || db.status === "pausing" ? (
                        <>
                          <Pause className="h-3 w-3" /> Pause
                        </>
                      ) : (
                        <>
                          <Play className="h-3 w-3" /> Resume
                        </>
                      )}
                    </ActionButton>
                    <ActionButton size="sm" variant="secondary" data-testid="open-sql-studio-btn" onClick={() => openSqlStudio(db.id)} title="Open in-browser SQL Editor & Table Explorer">
                      <Code2 className="h-3 w-3 text-red-400" /> Open SQL Studio
                    </ActionButton>
                    <ActionButton size="sm" variant="secondary" disabled={!isRunning} loading={busyId === db.id} onClick={() => openBranch(db)} title={isRunning ? "Create a copy-on-write branch" : "Branches require a running parent"}>
                      <GitFork className="h-3 w-3" /> Branch
                    </ActionButton>
                    <ActionButton size="sm" variant="danger" loading={busyId === db.id} onClick={() => handleDelete(db)}>
                      <Trash2 className="h-3 w-3" />
                    </ActionButton>
                  </div>
                </div>

                {inProgress && (
                  <JobStrip
                    job={job}
                    kind={db.status === "pausing" ? "Pausing" : db.status === "resuming" ? "Resuming" : db.parent_id || db.parent_db_id || db.status === "branching" ? "Branching" : "Provisioning"}
                  />
                )}

                {(db.parent_id || db.parent_db_id || db.paused_at || db.resumed_at) && (
                  <div className="mt-3 flex flex-wrap gap-x-4 gap-y-1 rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2 font-mono text-[11px] text-zinc-400">
                    {(db.parent_id || db.parent_db_id) && (
                      <span className="inline-flex items-center gap-1 text-sky-300">
                        <GitFork className="h-3 w-3" /> branched from {parent ? parent.name : db.parent_id || db.parent_db_id}
                      </span>
                    )}
                    {db.branch_name && <span>branch: {db.branch_name}</span>}
                    {db.branch_point_lsn && <span>branch point LSN: <span className="text-zinc-200">{db.branch_point_lsn}</span></span>}
                    {db.branch_point_in_time && <span>as of {new Date(db.branch_point_in_time).toLocaleString()}</span>}
                    {db.paused_at && <span>paused at {new Date(db.paused_at).toLocaleString()}</span>}
                    {db.resumed_at && <span>resumed at {new Date(db.resumed_at).toLocaleString()}</span>}
                    {db.wal_lsn && <span>WAL LSN: {db.wal_lsn}</span>}
                  </div>
                )}

                <div className="mt-4 rounded-lg border border-[#27272a] bg-zinc-950 px-3.5 py-2.5" data-testid="db-connection-panel">
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <span className="text-[11px] font-semibold uppercase tracking-wide text-zinc-300">Connection Strings (Pooled &amp; Direct)</span>
                    {isNeon && (
                      <span className="font-mono text-[10px] text-zinc-500">
                        Neon{db.neon_region ? " · " + db.neon_region : ""}
                        {db.neon_database ? " · db " + db.neon_database : ""}
                        {db.neon_role ? " · role " + db.neon_role : ""}
                      </span>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="inline-flex rounded-md border border-[#27272a] bg-zinc-900 p-0.5" role="radiogroup" aria-label="Connection mode">
                      {(["pooled", "direct"] as ConnMode[]).map((m) => (
                        <button
                          key={m}
                          type="button"
                          role="radio"
                          aria-checked={mode === m}
                          onClick={() => setModes((p) => ({ ...p, [db.id]: m }))}
                          className={"rounded px-2 py-0.5 font-mono text-[10px] " + (mode === m ? "bg-red-500/15 text-red-300" : "text-zinc-400 hover:text-zinc-200")}
                        >
                          {isNeon ? (m === "pooled" ? "Pooled (-pooler)" : "Direct") : m === "pooled" ? "Pooled :6543" : "Direct :5432"}
                        </button>
                      ))}
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => void toggleReveal(db)}
                        disabled={revealBusy === db.id}
                        aria-label={(isRevealed ? "Hide" : "Reveal") + " connection string for " + db.name}
                        className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-600 hover:text-zinc-100"
                      >
                        {isRevealed ? <EyeOff className="h-3 w-3" /> : <Eye className="h-3 w-3" />}
                        {isRevealed ? "Hide" : "Reveal"}
                      </button>
                      <CopyBtn text={uri} label="Copy URI" onCopied={() => notify("Connection URI copied", "success", db.name + " · " + mode)} />
                    </div>
                  </div>
                  <code className={"mt-2 block break-all font-mono text-[11px] " + (transitional ? "text-zinc-500" : "text-zinc-300")}>{shownUri}</code>
                  <div className="mt-2 flex flex-wrap items-center justify-between gap-2 border-t border-[#27272a] pt-2">
                    <code className="flex min-w-0 items-center gap-1.5 break-all font-mono text-[10px] text-zinc-500">
                      <Terminal className="h-3 w-3 shrink-0" />
                      {isRevealed ? psql : 'psql "' + maskUri(uri) + '"'}
                    </code>
                    <CopyBtn text={psql} label="Copy psql" onCopied={() => notify("psql command copied", "success", db.name)} />
                  </div>
                </div>
                {activeProject && (
                  <DatabaseBackupsPanel
                    projectId={activeProject.id}
                    dbId={db.id}
                    dbName={db.name}
                    lastBackupAt={db.last_backup_at}
                    canAdmin={true}
                    onMutated={() => {}}
                  />
                )}
              </div>
            );
          })}
        </div>
      )}

      <Modal open={createOpen} title="Provision Postgres 17 Instance" description="Requires admin role or higher." onClose={() => setCreateOpen(false)}>
        <form onSubmit={handleProvision} className="space-y-4 text-xs">
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Instance Name</label>
            <input
              type="text"
              required
              pattern={'[a-z0-9][a-z0-9\\-]{1,46}[a-z0-9]'}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="analytics-primary"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Compute Tier</label>
              <select value={tier} onChange={(e) => setTier(e.target.value as DatabaseTier)} className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none">
                <option value="nano">nano (10 GB)</option>
                <option value="micro">micro (20 GB)</option>
                <option value="small">small (50 GB)</option>
                <option value="medium">medium (100 GB)</option>
              </select>
            </div>
              <div>
                <label className="mb-1.5 block font-medium text-zinc-300" htmlFor="neon-region-select">
                  Neon Region
                </label>
                <select
                  id="neon-region-select"
                  data-testid="neon-region-select"
                  value={neonRegion}
                  onChange={(e) => setNeonRegion(e.target.value)}
                  className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
                >
                  {(provisioner?.regions?.length ? provisioner.regions : NEON_REGIONS).map((rg) => (
                    <option key={rg} value={rg}>
                      {rg}
                    </option>
                  ))}
                </select>
              </div>
            <div>
              <label className="mb-1.5 block font-medium text-zinc-300">Region</label>
              <select value={region} onChange={(e) => setRegion(e.target.value)} className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none">
                <option value="iad-us-east">iad-us-east</option>
                <option value="fra-eu-central">fra-eu-central</option>
                <option value="sin-ap-southeast">sin-ap-southeast</option>
                <option value="jnb-af-south">jnb-af-south</option>
              </select>
            </div>
          </div>
          <label className="flex items-center gap-2 text-zinc-300">
            <input type="checkbox" checked={pooling} onChange={(e) => setPooling(e.target.checked)} className="h-4 w-4 rounded border-zinc-700 bg-zinc-900 accent-red-500" />
            Enable PgBouncer transaction pooling (recommended for Cloudflare Workers)
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setCreateOpen(false)}>
              Cancel
            </ActionButton>
            <ActionButton type="submit" loading={submitting}>
              Provision Instance
            </ActionButton>
          </div>
        </form>
      </Modal>

      <Modal open={!!branchSource} title="Create database branch" description={branchSource ? "Copy-on-write branch of " + branchSource.name + " (inherits tier, region and Postgres version)" : ""} onClose={() => setBranchSource(null)}>
        <form onSubmit={handleBranch} className="space-y-4 text-xs">
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Branch name</label>
            <input value={branchName} onChange={(e) => setBranchName(e.target.value)} required className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none" />
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Point in time (optional)</label>
            <input type="datetime-local" value={branchPIT} onChange={(e) => setBranchPIT(e.target.value)} className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none" />
            <p className="mt-1 text-[11px] text-zinc-500">Leave empty to branch from the current WAL position. The branch point LSN is recorded for lineage.</p>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setBranchSource(null)}>
              Cancel
            </ActionButton>
            <ActionButton type="submit" loading={branching}>
              <GitFork className="h-3.5 w-3.5" /> Create Branch
            </ActionButton>
          </div>
        </form>
      </Modal>
    </div>
  );
}
