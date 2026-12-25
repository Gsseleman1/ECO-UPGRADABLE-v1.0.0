"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  AlertTriangle,
  ArrowRight,
  ArrowRightLeft,
  Check,
  CheckCircle2,
  Copy,
  Database,
  ExternalLink,
  FileUp,
  GitBranch,
  Globe,
  HardDrive,
  KeyRound,
  Loader2,
  Plus,
  RefreshCw,
  Rocket,
  ShieldCheck,
  Sparkles,
  Terminal,
} from "lucide-react";
import type {
  MigrationEnvImportResponse,
  MigrationStateResponse,
  MigrationVerifyCutoverResponse,
  MigrationVerifyPostgresResponse,
  MigrationVerifyStorageResponse,
} from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { formatBytes } from "@/lib/demo-data";
import { useConsole } from "@/components/ConsoleProvider";
import { MigrationSafetyPanel } from "@/components/MigrationSafetyPanel";
import { ErrorBanner, PageHeader, SkeletonCards, StatusPill } from "@/components/ui";

const SAMPLE_ENV = [
  "# Exported from Vercel via: vercel env pull .env.production",
  "NEXT_PUBLIC_SUPABASE_URL=https://xyzproject.supabase.co",
  "NEXT_PUBLIC_SUPABASE_ANON_KEY=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.demo_anon",
  "SUPABASE_SERVICE_ROLE_KEY=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.demo_service_role",
  "DATABASE_URL=postgresql://postgres:your_pw@db.xyzproject.supabase.co:5432/postgres",
  "VERCEL_URL=my-storefront.vercel.app",
  "STRIPE_SECRET_KEY=sk_live_demo_placeholder_key",
  "NEXT_PUBLIC_APP_NAME=PopShop East Africa",
].join("\n");

function CopyCmd({ label, command, testId }: { label: string; command: string; testId?: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      // ignore clipboard errors in headless environments
    }
  };
  return (
    <div className="rounded-xl border border-zinc-800 bg-black/70 p-3" data-testid={testId}>
      <div className="mb-1.5 flex items-center justify-between gap-2">
        <span className="font-mono text-[11px] uppercase tracking-wider text-zinc-400">{label}</span>
        <button
          type="button"
          onClick={copy}
          className="inline-flex items-center gap-1 rounded-md border border-zinc-700 bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-200 transition hover:border-red-500/40 hover:text-white"
        >
          {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
          {copied ? "Copied" : "Copy"}
        </button>
      </div>
      <pre className="overflow-x-auto font-mono text-xs leading-relaxed text-zinc-200 whitespace-pre-wrap break-all">
        {command}
      </pre>
    </div>
  );
}

export default function MigratePage() {
  const { activeOrg, activeProject, ready , demoMode } = useConsole();
  const [state, setState] = useState<MigrationStateResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Step 1: GitHub Repo connect + .env bulk importer
  const [repoOwner, setRepoOwner] = useState("");
  const [repoName, setRepoName] = useState("");
  const [prodBranch, setProdBranch] = useState("main");
  const [connectingGit, setConnectingGit] = useState(false);

  const [rawEnv, setRawEnv] = useState("");
  const [envStage, setEnvStage] = useState<"production" | "preview" | "development">("production");
  const [overwriteEnv, setOverwriteEnv] = useState(true);
  const [envBusy, setEnvBusy] = useState(false);
  const [envResult, setEnvResult] = useState<MigrationEnvImportResponse | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // Step 2: Supabase Postgres -> PopDeploy Postgres 17
  const [selectedDbId, setSelectedDbId] = useState("");
  const [newDbName, setNewDbName] = useState("");
  const [creatingDb, setCreatingDb] = useState(false);
  const [sourcePgUrl, setSourcePgUrl] = useState("");
  const [pgBusy, setPgBusy] = useState(false);
  const [pgResult, setPgResult] = useState<MigrationVerifyPostgresResponse | null>(null);

  // Step 3: Supabase Storage -> PopDeploy R2
  const [selectedBucketId, setSelectedBucketId] = useState("");
  const [newBucketName, setNewBucketName] = useState("");
  const [creatingBucket, setCreatingBucket] = useState(false);
  const [sourceBucketName, setSourceBucketName] = useState("avatars");
  const [storageBusy, setStorageBusy] = useState(false);
  const [storageResult, setStorageResult] = useState<MigrationVerifyStorageResponse | null>(null);

  // Step 4: Zero-Downtime DNS Cutover
  const [selectedDomainId, setSelectedDomainId] = useState("");
  const [deployingNow, setDeployingNow] = useState(false);
  const [cutoverBusy, setCutoverBusy] = useState(false);
  const [cutoverResult, setCutoverResult] = useState<MigrationVerifyCutoverResponse | null>(null);

  const loadState = useCallback(async () => {
    if (!activeOrg || !activeProject) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiClient.getMigrationState(activeOrg.id, activeProject.id);
      setState(res);
      if (res.migration_run.target_database_id) {
        setSelectedDbId(res.migration_run.target_database_id);
      } else if (res.snapshot.databases.length > 0) {
        setSelectedDbId((prev) => prev || res.snapshot.databases[0].id);
      }
      if (res.migration_run.target_bucket_id) {
        setSelectedBucketId(res.migration_run.target_bucket_id);
      } else if (res.snapshot.buckets.length > 0) {
        setSelectedBucketId((prev) => prev || res.snapshot.buckets[0].id);
      }
      if (res.migration_run.target_domain_id) {
        setSelectedDomainId(res.migration_run.target_domain_id);
      } else if (res.snapshot.domains.length > 0) {
        setSelectedDomainId((prev) => prev || res.snapshot.domains[0].id);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load migration wizard state");
    } finally {
      setLoading(false);
    }
  }, [activeOrg, activeProject]);

  useEffect(() => {
    if (ready && activeOrg && activeProject) {
      void loadState();
    }
  }, [ready, activeOrg, activeProject, loadState]);

  const handleConnectGit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject || !repoOwner.trim() || !repoName.trim()) return;
    setConnectingGit(true);
    setError(null);
    setNotice(null);
    try {
      await apiClient.saveGitConnection(activeProject.id, {
        provider: "github",
        repo_owner: repoOwner.trim(),
        repo_name: repoName.trim(),
        default_branch: prodBranch.trim() || "main",
        production_branch: prodBranch.trim() || "main",
        auto_deploy_enabled: true,
        preview_deploys_enabled: true,
      });
      setNotice("Connected GitHub repository with Auto-Deploy enabled.");
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to connect GitHub repository");
    } finally {
      setConnectingGit(false);
    }
  };

  const handleEnvFileUpload = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") {
        setRawEnv(reader.result);
      }
    };
    reader.readAsText(file);
  };

  const runEnvImport = async (dryRun: boolean) => {
    if (!activeOrg || !activeProject || !rawEnv.trim()) return;
    setEnvBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiClient.importMigrationEnv(activeOrg.id, activeProject.id, {
        raw_env: rawEnv,
        environment: envStage,
        overwrite: overwriteEnv,
        dry_run: dryRun,
      });
      setEnvResult(res);
      if (!dryRun) {
        setNotice(
          `Imported ${res.imported_count} encrypted environment variable${res.imported_count === 1 ? "" : "s"} into ${res.environment}.`
        );
        await loadState();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to process .env payload");
    } finally {
      setEnvBusy(false);
    }
  };

  const handleQuickCreateDb = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject || !newDbName.trim()) return;
    setCreatingDb(true);
    setError(null);
    setNotice(null);
    try {
      const created = await apiClient.createDatabase(activeProject.id, {
        name: newDbName.trim().toLowerCase().replace(/[^a-z0-9-_]/g, "-"),
        tier: "nano",
        region: "us-east",
        pooling_enabled: true,
      });
      setNewDbName("");
      setSelectedDbId(created.id);
      setNotice(`Provisioned PopDeploy Postgres 17 database "${created.name}".`);
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to provision database");
    } finally {
      setCreatingDb(false);
    }
  };

  const handleVerifyPostgres = async () => {
    if (!activeOrg || !activeProject || !selectedDbId) return;
    setPgBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiClient.verifyMigrationPostgres(activeOrg.id, activeProject.id, {
        target_database_id: selectedDbId,
        source_connection_url: sourcePgUrl.trim() || undefined,
      });
      setPgResult(res);
      setNotice(`Verified Postgres target "${res.target_database.name}" (${res.target_inspection.mode} mode).`);
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Postgres verification failed");
    } finally {
      setPgBusy(false);
    }
  };

  const handleQuickCreateBucket = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeProject || !newBucketName.trim()) return;
    setCreatingBucket(true);
    setError(null);
    setNotice(null);
    try {
      const created = await apiClient.createBucket(activeProject.id, {
        name: newBucketName.trim().toLowerCase().replace(/[^a-z0-9-]/g, "-"),
        jurisdiction: "auto",
        public_access: false,
      });
      setNewBucketName("");
      setSelectedBucketId(created.id);
      setNotice(`Created Cloudflare R2 bucket "${created.name}".`);
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create R2 bucket");
    } finally {
      setCreatingBucket(false);
    }
  };

  const handleVerifyStorage = async () => {
    if (!activeOrg || !activeProject || !selectedBucketId) return;
    setStorageBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiClient.verifyMigrationStorage(activeOrg.id, activeProject.id, {
        target_bucket_id: selectedBucketId,
        source_bucket_name: sourceBucketName.trim() || "avatars",
      });
      setStorageResult(res);
      setNotice(`Verified R2 bucket "${res.bucket.name}" (${res.bucket.object_count} objects).`);
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Storage verification failed");
    } finally {
      setStorageBusy(false);
    }
  };

  const handleDeployNow = async () => {
    if (!activeProject) return;
    setDeployingNow(true);
    setError(null);
    setNotice(null);
    try {
      const dep = await apiClient.createDeployment(activeProject.id, {
        target: "cloudflare-workers",
        environment: "production",
        branch: state?.snapshot.git_connection.production_branch || "main",
        commit_message: "chore(migrate): initial PopDeploy cutover deployment",
      });
      setNotice(`Triggered production deployment (${dep.id}).`);
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to trigger deployment");
    } finally {
      setDeployingNow(false);
    }
  };

  const handleVerifyCutover = async () => {
    if (!activeOrg || !activeProject) return;
    setCutoverBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiClient.verifyMigrationCutover(activeOrg.id, activeProject.id, {
        target_domain_id: selectedDomainId || undefined,
        run_probe: true,
      });
      setCutoverResult(res);
      setNotice(
        res.cutover_ready
          ? "Cutover verified! Your project is ready for zero-downtime DNS switch."
          : "Cutover check complete — review deployment and custom domain readiness below."
      );
      await loadState();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Cutover verification failed");
    } finally {
      setCutoverBusy(false);
    }
  };

  if (!ready || (loading && !state)) {
    return (
      <div className="space-y-6">
        <PageHeader
          title="Migrate from Vercel & Supabase"
          description="Live 4-step migration engine wired directly to PopDeploy Git Auto-Deploy, Encrypted Secrets, Postgres 17, R2 Storage, and Custom Domains."
        />
        <SkeletonCards count={4} />
      </div>
    );
  }

  const snap = state?.snapshot;
  const readiness = state?.readiness;
  const percent = readiness?.percent ?? 0;

  return (
    <div className="space-y-6 pb-12" data-testid="migrate-wizard-page">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <PageHeader
          title="Migrate from Vercel & Supabase"
          description={
            activeProject
              ? `Move ${activeProject.name} off split Vercel + Supabase billing into one unified PopDeploy workspace — every step executes and verifies live.`
              : "Move existing Vercel + Supabase apps into PopDeploy with zero downtime."
          }
        />
        <button
          type="button"
          onClick={() => void loadState()}
          className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs font-medium text-zinc-300 transition hover:border-red-500/40 hover:text-white"
        >
          <RefreshCw className="h-3.5 w-3.5" /> Refresh Live State
        </button>
      </div>

      {error && <ErrorBanner message={error} onRetry={() => void loadState()} />}
      {notice && (
        <div
          data-testid="migrate-notice"
          className="flex items-center gap-2 rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-200"
        >
          <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
          <span>{notice}</span>
        </div>
      )}

      {/* Overall Live Readiness Progress Bar */}
      {activeProject && <MigrationSafetyPanel projectId={activeProject.id} demoMode={demoMode} />}

      <div
        data-testid="migrate-progress-card"
        className="rounded-2xl border border-zinc-800 bg-[#0b0b0e] p-5 shadow-[0_0_40px_rgba(239,68,68,0.06)]"
      >
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl border border-red-500/30 bg-red-500/10 text-red-400">
              <ArrowRightLeft className="h-5 w-5" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-base font-semibold text-white">Live Migration Readiness</h2>
                <StatusPill status={state?.migration_run.status === "completed" ? "completed" : "active"} />
              </div>
              <p className="text-xs text-zinc-400">
                {readiness?.completed_steps ?? 0} of {readiness?.total_steps ?? 4} stages verified against live PopDeploy subsystems
              </p>
            </div>
          </div>
          <div className="text-right">
            <span className="font-mono text-2xl font-bold text-white" data-testid="migrate-readiness-percent">
              {percent}%
            </span>
            <p className="text-[11px] text-zinc-500">Auto-synced with Postgres</p>
          </div>
        </div>

        <div className="mt-4 h-2 w-full overflow-hidden rounded-full bg-zinc-900">
          <div
            className="h-full rounded-full bg-gradient-to-r from-red-600 to-red-400 transition-all duration-500"
            style={{ width: `${percent}%` }}
          />
        </div>

        <div className="mt-4 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
          {[
            { id: "step-1", num: 1, title: "Vercel App & .env", done: readiness?.step1_ready, sub: `${snap?.env_var_count ?? 0} secrets stored` },
            { id: "step-2", num: 2, title: "Supabase Postgres", done: readiness?.db_verified, sub: `${snap?.databases.length ?? 0} DBs provisioned` },
            { id: "step-3", num: 3, title: "Supabase Storage -> R2", done: readiness?.storage_verified, sub: `${snap?.buckets.length ?? 0} R2 buckets` },
            { id: "step-4", num: 4, title: "Zero-Downtime Cutover", done: readiness?.cutover_verified, sub: snap?.latest_deployment ? snap.latest_deployment.status : "No deploy yet" },
          ].map((s) => (
            <a
              key={s.id}
              href={"#" + s.id}
              className={
                "flex items-center justify-between rounded-xl border px-3.5 py-2.5 text-left transition " +
                (s.done
                  ? "border-emerald-500/30 bg-emerald-500/[0.06] text-white"
                  : "border-zinc-800 bg-zinc-950/80 text-zinc-300 hover:border-red-500/40")
              }
            >
              <div>
                <div className="flex items-center gap-1.5 text-xs font-semibold">
                  <span className="font-mono text-red-400">0{s.num}</span>
                  <span>{s.title}</span>
                </div>
                <p className="mt-0.5 text-[11px] text-zinc-500">{s.sub}</p>
              </div>
              {s.done ? (
                <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
              ) : (
                <ArrowRight className="h-3.5 w-3.5 shrink-0 text-zinc-600" />
              )}
            </a>
          ))}
        </div>
      </div>

      {/* STEP 1: Vercel App & Environment Variables */}
      <section
        id="step-1"
        data-testid="migrate-step-1"
        className="scroll-mt-24 rounded-2xl border border-zinc-800 bg-[#0b0b0e] p-6"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 pb-4">
          <div className="flex items-center gap-3">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-red-600 font-mono text-xs font-bold text-white">
              01
            </span>
            <div>
              <h3 className="text-lg font-semibold text-white">Vercel App &amp; Encrypted .env Import</h3>
              <p className="text-xs text-zinc-400">
                Connect your existing GitHub repo for Auto-Deploy and bulk-import your Vercel <code className="text-zinc-200">.env</code> file into AES-256-GCM encrypted secrets.
              </p>
            </div>
          </div>
          <Link
            href="/env"
            className="inline-flex items-center gap-1 text-xs font-medium text-red-400 hover:text-red-300"
          >
            Open Env Vars <ExternalLink className="h-3 w-3" />
          </Link>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4 lg:col-span-5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm font-semibold text-white">
                <GitBranch className="h-4 w-4 text-red-400" />
                GitHub Repository (Auto-Deploy)
              </div>
              {snap?.git_connection.connected && <StatusPill status="active" />}
            </div>

            {snap?.git_connection.connected ? (
              <div className="mt-4 space-y-2 rounded-lg border border-emerald-500/25 bg-emerald-500/[0.06] p-3 text-xs">
                <p className="font-mono font-semibold text-white">
                  {snap.git_connection.repo_owner}/{snap.git_connection.repo_name}
                </p>
                <p className="text-zinc-400">
                  Production branch: <span className="font-mono text-zinc-200">{snap.git_connection.production_branch || "main"}</span> · Auto-Deploy:{" "}
                  <span className="text-emerald-300">{snap.git_connection.auto_deploy ? "Enabled" : "Manual"}</span>
                </p>
                <Link href="/deployments" className="inline-flex items-center gap-1 text-red-400 hover:text-red-300">
                  Manage Git Auto-Deploy <ArrowRight className="h-3 w-3" />
                </Link>
              </div>
            ) : (
              <form onSubmit={handleConnectGit} className="mt-4 space-y-3">
                <p className="text-xs text-zinc-400">
                  Connect the exact GitHub repository you currently deploy on Vercel. PopDeploy will deploy every push to Cloudflare Workers.
                </p>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-zinc-400">GitHub Owner / Org</label>
                    <input
                      type="text"
                      value={repoOwner}
                      onChange={(e) => setRepoOwner(e.target.value)}
                      placeholder="acme-org"
                      className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                      required
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-zinc-400">Repository Name</label>
                    <input
                      type="text"
                      value={repoName}
                      onChange={(e) => setRepoName(e.target.value)}
                      placeholder="storefront-web"
                      className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                      required
                    />
                  </div>
                </div>
                <div>
                  <label className="mb-1 block text-[11px] font-medium text-zinc-400">Production Branch</label>
                  <input
                    type="text"
                    value={prodBranch}
                    onChange={(e) => setProdBranch(e.target.value)}
                    placeholder="main"
                    className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                  />
                </div>
                <button
                  type="submit"
                  disabled={connectingGit}
                  className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
                >
                  {connectingGit ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <GitBranch className="h-3.5 w-3.5" />}
                  Connect GitHub Repo
                </button>
              </form>
            )}
          </div>

          <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4 lg:col-span-7">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-sm font-semibold text-white">
                <KeyRound className="h-4 w-4 text-red-400" />
                Bulk .env Importer &amp; Key Analyzer
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setRawEnv(SAMPLE_ENV)}
                  data-testid="migrate-load-sample-env"
                  className="inline-flex items-center gap-1 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-zinc-300 transition hover:border-red-500/40 hover:text-white"
                >
                  <Sparkles className="h-3 w-3 text-red-400" /> Load Sample .env
                </button>
                <button
                  type="button"
                  onClick={() => fileInputRef.current?.click()}
                  className="inline-flex items-center gap-1 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-zinc-300 transition hover:border-red-500/40 hover:text-white"
                >
                  <FileUp className="h-3 w-3" /> Upload .env
                </button>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".env,.txt,text/plain"
                  onChange={handleEnvFileUpload}
                  className="hidden"
                />
              </div>
            </div>

            <div className="mt-3 flex flex-wrap items-center gap-3 text-xs">
              <label className="flex items-center gap-1.5 text-zinc-400">
                Target Environment:
                <select
                  value={envStage}
                  onChange={(e) => setEnvStage(e.target.value as "production" | "preview" | "development")}
                  className="rounded-md border border-zinc-800 bg-black px-2 py-1 text-xs text-white focus:border-red-500 focus:outline-none"
                >
                  <option value="production">production</option>
                  <option value="preview">preview</option>
                  <option value="development">development</option>
                </select>
              </label>
              <label className="flex items-center gap-1.5 text-zinc-400">
                <input
                  type="checkbox"
                  checked={overwriteEnv}
                  onChange={(e) => setOverwriteEnv(e.target.checked)}
                  className="accent-red-600"
                />
                Overwrite existing keys
              </label>
              <span className="ml-auto font-mono text-[11px] text-zinc-500">
                Currently stored: {snap?.env_var_count ?? 0} keys
              </span>
            </div>

            <textarea
              data-testid="migrate-env-textarea"
              value={rawEnv}
              onChange={(e) => setRawEnv(e.target.value)}
              rows={6}
              placeholder={"Paste your .env or output of vercel env pull .env.production here...\nDATABASE_URL=postgresql://...\nNEXT_PUBLIC_SUPABASE_URL=https://..."}
              className="mt-3 w-full rounded-xl border border-zinc-800 bg-black p-3 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
            />

            <div className="mt-3 flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={envBusy || !rawEnv.trim()}
                onClick={() => void runEnvImport(true)}
                data-testid="migrate-env-preview-btn"
                className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-900 px-3.5 py-2 text-xs font-semibold text-white transition hover:border-red-500/50 disabled:opacity-50"
              >
                {envBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Terminal className="h-3.5 w-3.5 text-red-400" />}
                Preview &amp; Analyze
              </button>
              <button
                type="button"
                disabled={envBusy || !rawEnv.trim()}
                onClick={() => void runEnvImport(false)}
                data-testid="migrate-env-import-btn"
                className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
              >
                {envBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ShieldCheck className="h-3.5 w-3.5" />}
                Import into Encrypted Secrets
              </button>
            </div>

            {envResult && (
              <div className="mt-4 space-y-3 rounded-xl border border-zinc-800 bg-black/60 p-3.5" data-testid="migrate-env-results">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <span className="font-semibold text-white">
                    {envResult.dry_run ? "Dry-Run Analysis" : `Imported ${envResult.imported_count} Variables`} ({envResult.items.length} valid, {envResult.skipped.length} skipped)
                  </span>
                  {envResult.remap_hints.length > 0 && (
                    <span className="rounded-full border border-red-500/35 bg-red-500/10 px-2.5 py-0.5 text-[11px] font-medium text-red-300">
                      {envResult.remap_hints.length} Vercel/Supabase remap hint{envResult.remap_hints.length === 1 ? "" : "s"}
                    </span>
                  )}
                </div>

                <div className="max-h-56 space-y-1.5 overflow-y-auto pr-1">
                  {envResult.items.map((it) => (
                    <div
                      key={it.key}
                      className="rounded-lg border border-zinc-800/80 bg-zinc-950 px-3 py-2 text-xs"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-mono font-semibold text-white">{it.key}</span>
                        <div className="flex items-center gap-2">
                          <span className="font-mono text-[11px] text-zinc-500">{it.masked_value}</span>
                          {it.remap_hint && (
                            <span
                              className={
                                "rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase " +
                                (it.remap_hint.severity === "replace"
                                  ? "border-red-500/40 bg-red-500/15 text-red-300"
                                  : it.remap_hint.severity === "remap"
                                  ? "border-amber-500/40 bg-amber-500/15 text-amber-300"
                                  : "border-zinc-700 bg-zinc-800 text-zinc-300")
                              }
                            >
                              {it.remap_hint.severity}
                            </span>
                          )}
                        </div>
                      </div>
                      {it.remap_hint && (
                        <p className="mt-1 text-[11px] text-zinc-400">
                          <AlertTriangle className="mr-1 inline h-3 w-3 text-amber-400" />
                          {it.remap_hint.advice}
                        </p>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      </section>

      {/* STEP 2: Supabase Postgres -> PopDeploy Postgres 17 */}
      <section
        id="step-2"
        data-testid="migrate-step-2"
        className="scroll-mt-24 rounded-2xl border border-zinc-800 bg-[#0b0b0e] p-6"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 pb-4">
          <div className="flex items-center gap-3">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-red-600 font-mono text-xs font-bold text-white">
              02
            </span>
            <div>
              <h3 className="text-lg font-semibold text-white">Supabase Postgres to PopDeploy Postgres 17</h3>
              <p className="text-xs text-zinc-400">
                Select or provision a PopDeploy Postgres 17 database, copy your <code className="text-zinc-200">public</code> schema via <code className="text-zinc-200">pg_dump</code>, and run a live read-only table parity check.
              </p>
            </div>
          </div>
          <Link href="/databases" className="inline-flex items-center gap-1 text-xs font-medium text-red-400 hover:text-red-300">
            Open Databases <ExternalLink className="h-3 w-3" />
          </Link>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="space-y-4 lg:col-span-5">
            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4">
              <label className="mb-1.5 block text-xs font-semibold text-white">Target PopDeploy Postgres Database</label>
              <select
                data-testid="migrate-db-select"
                value={selectedDbId}
                onChange={(e) => setSelectedDbId(e.target.value)}
                className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
              >
                <option value="">-- Select a database --</option>
                {(snap?.databases || []).map((db) => (
                  <option key={db.id} value={db.id}>
                    {db.name} ({db.engine} {db.version} · {db.region})
                  </option>
                ))}
              </select>

              <form onSubmit={handleQuickCreateDb} className="mt-3 flex gap-2">
                <input
                  type="text"
                  value={newDbName}
                  onChange={(e) => setNewDbName(e.target.value)}
                  placeholder="new-prod-db"
                  className="flex-1 rounded-lg border border-zinc-800 bg-black px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={creatingDb || !newDbName.trim()}
                  className="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-semibold text-white transition hover:border-red-500/50 disabled:opacity-50"
                >
                  {creatingDb ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5 text-red-400" />}
                  Create DB
                </button>
              </form>
            </div>

            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4">
              <label className="mb-1 block text-xs font-semibold text-white">
                Source Supabase Direct Postgres URL <span className="font-normal text-zinc-500">(optional)</span>
              </label>
              <p className="mb-2 text-[11px] text-zinc-400">
                Read-only inspection (5s timeout) — credentials are never logged, stored, or echoed back.
              </p>
              <input
                type="password"
                data-testid="migrate-source-pg-input"
                value={sourcePgUrl}
                onChange={(e) => setSourcePgUrl(e.target.value)}
                placeholder="postgresql://postgres:[PASSWORD]@db.[REF].supabase.co:5432/postgres"
                className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 font-mono text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
              />
              <button
                type="button"
                disabled={pgBusy || !selectedDbId}
                onClick={() => void handleVerifyPostgres()}
                data-testid="migrate-verify-pg-btn"
                className="mt-3 inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
              >
                {pgBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Database className="h-3.5 w-3.5" />}
                Run Live Schema &amp; Parity Check
              </button>
            </div>
          </div>

          <div className="space-y-4 lg:col-span-7">
            {pgResult ? (
              <div className="space-y-3" data-testid="migrate-pg-results">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-950/70 p-3.5 text-xs">
                  <div>
                    <span className="font-semibold text-white">{pgResult.target_database.name}</span>
                    <span className="ml-2 text-zinc-400">
                      {pgResult.target_inspection.table_count} public tables · {pgResult.target_inspection.total_estimated_rows.toLocaleString()} est. rows
                    </span>
                  </div>
                  <StatusPill status={pgResult.target_inspection.mode === "live" ? "active" : "preview"} />
                </div>

                {pgResult.source_inspection?.warnings && pgResult.source_inspection.warnings.length > 0 && (
                  <div className="rounded-xl border border-amber-500/35 bg-amber-500/10 p-3 text-xs text-amber-200">
                    {pgResult.source_inspection.warnings.map((w, i) => (
                      <p key={i} className="flex items-start gap-2">
                        <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400" />
                        <span>{w}</span>
                      </p>
                    ))}
                  </div>
                )}

                {pgResult.parity_diff && (
                  <div className="rounded-xl border border-zinc-800 bg-black/60 p-3.5">
                    <div className="mb-2 flex items-center justify-between text-xs">
                      <span className="font-semibold text-white">Source vs Target Table Parity</span>
                      <span className="font-mono font-semibold text-red-400">{pgResult.parity_diff.parity_percent}% matched</span>
                    </div>
                    {pgResult.parity_diff.missing_in_target.length > 0 && (
                      <p className="mb-2 text-[11px] text-amber-300">
                        Missing in target: <span className="font-mono">{pgResult.parity_diff.missing_in_target.join(", ")}</span>
                      </p>
                    )}
                    <div className="overflow-x-auto">
                      <table className="w-full text-left font-mono text-[11px]">
                        <thead className="border-b border-zinc-800 text-zinc-500">
                          <tr>
                            <th className="py-1.5">Table</th>
                            <th className="py-1.5">Source Rows</th>
                            <th className="py-1.5">Target Rows</th>
                            <th className="py-1.5">Status</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-900 text-zinc-300">
                          {pgResult.parity_diff.matched_tables.map((row) => (
                            <tr key={row.table}>
                              <td className="py-1.5 text-white">{row.table}</td>
                              <td className="py-1.5">{row.source_rows}</td>
                              <td className="py-1.5">{row.target_rows}</td>
                              <td className="py-1.5">
                                <span className={row.parity_ok ? "text-emerald-400" : "text-amber-300"}>
                                  {row.parity_ok ? "Parity OK" : `Delta ${row.row_delta}`}
                                </span>
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}

                <CopyCmd
                  label="One-Command Public Schema Copy (pg_dump -> psql)"
                  command={pgResult.commands.export_and_import}
                  testId="migrate-pg-cmd"
                />
              </div>
            ) : (
              <div className="flex h-full flex-col justify-center rounded-xl border border-dashed border-zinc-800 bg-zinc-950/40 p-6 text-center">
                <Database className="mx-auto h-7 w-7 text-zinc-600" />
                <p className="mt-2 text-sm font-medium text-zinc-300">Select a PopDeploy Postgres DB &amp; run verification</p>
                <p className="mt-1 text-xs text-zinc-500">
                  We will generate tailored <code className="text-zinc-300">pg_dump --schema=public --no-owner --no-acl</code> commands and compare live table counts.
                </p>
              </div>
            )}
          </div>
        </div>
      </section>

      {/* STEP 3: Supabase Storage -> PopDeploy R2 */}
      <section
        id="step-3"
        data-testid="migrate-step-3"
        className="scroll-mt-24 rounded-2xl border border-zinc-800 bg-[#0b0b0e] p-6"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 pb-4">
          <div className="flex items-center gap-3">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-red-600 font-mono text-xs font-bold text-white">
              03
            </span>
            <div>
              <h3 className="text-lg font-semibold text-white">Supabase Storage to Cloudflare R2</h3>
              <p className="text-xs text-zinc-400">
                Mirror your Supabase Storage buckets into zero-egress PopDeploy R2 buckets while keeping every file path identical.
              </p>
            </div>
          </div>
          <Link href="/storage" className="inline-flex items-center gap-1 text-xs font-medium text-red-400 hover:text-red-300">
            Open Storage (R2) <ExternalLink className="h-3 w-3" />
          </Link>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="space-y-4 lg:col-span-5">
            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4">
              <label className="mb-1.5 block text-xs font-semibold text-white">Target PopDeploy R2 Bucket</label>
              <select
                data-testid="migrate-bucket-select"
                value={selectedBucketId}
                onChange={(e) => setSelectedBucketId(e.target.value)}
                className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
              >
                <option value="">-- Select an R2 bucket --</option>
                {(snap?.buckets || []).map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name} ({b.object_count} objects · {formatBytes(b.total_size_bytes)})
                  </option>
                ))}
              </select>

              <form onSubmit={handleQuickCreateBucket} className="mt-3 flex gap-2">
                <input
                  type="text"
                  value={newBucketName}
                  onChange={(e) => setNewBucketName(e.target.value)}
                  placeholder="media-assets"
                  className="flex-1 rounded-lg border border-zinc-800 bg-black px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={creatingBucket || !newBucketName.trim()}
                  className="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-semibold text-white transition hover:border-red-500/50 disabled:opacity-50"
                >
                  {creatingBucket ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5 text-red-400" />}
                  Create Bucket
                </button>
              </form>

              <div className="mt-3">
                <label className="mb-1 block text-[11px] font-medium text-zinc-400">Source Supabase Bucket Name</label>
                <input
                  type="text"
                  value={sourceBucketName}
                  onChange={(e) => setSourceBucketName(e.target.value)}
                  placeholder="avatars"
                  className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-1.5 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
                />
              </div>

              <button
                type="button"
                disabled={storageBusy || !selectedBucketId}
                onClick={() => void handleVerifyStorage()}
                data-testid="migrate-verify-storage-btn"
                className="mt-3 inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
              >
                {storageBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <HardDrive className="h-3.5 w-3.5" />}
                Verify Live R2 Objects
              </button>
            </div>
          </div>

          <div className="space-y-3 lg:col-span-7">
            {storageResult ? (
              <div className="space-y-3" data-testid="migrate-storage-results">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-950/70 p-3.5 text-xs">
                  <div>
                    <span className="font-semibold text-white">{storageResult.bucket.name}</span>
                    <span className="ml-2 text-zinc-400">
                      {storageResult.bucket.object_count} objects · {formatBytes(storageResult.bucket.total_size_bytes)}
                    </span>
                  </div>
                  <StatusPill status={storageResult.r2_mode === "live" ? "active" : "preview"} />
                </div>
                <CopyCmd label="Mirror via rclone (recommended)" command={storageResult.commands.rclone_copy} testId="migrate-rclone-cmd" />
                <CopyCmd label="Mirror via AWS S3 CLI" command={storageResult.commands.aws_s3_sync} />
              </div>
            ) : (
              <div className="flex h-full flex-col justify-center rounded-xl border border-dashed border-zinc-800 bg-zinc-950/40 p-6 text-center">
                <HardDrive className="mx-auto h-7 w-7 text-zinc-600" />
                <p className="mt-2 text-sm font-medium text-zinc-300">Select an R2 bucket &amp; verify live objects</p>
                <p className="mt-1 text-xs text-zinc-500">
                  We will read live R2 object counts and generate tailored <code className="text-zinc-300">rclone</code> and <code className="text-zinc-300">aws s3 sync</code> commands.
                </p>
              </div>
            )}
          </div>
        </div>
      </section>

      {/* STEP 4: Zero-Downtime DNS Cutover */}
      <section
        id="step-4"
        data-testid="migrate-step-4"
        className="scroll-mt-24 rounded-2xl border border-zinc-800 bg-[#0b0b0e] p-6"
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 pb-4">
          <div className="flex items-center gap-3">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-red-600 font-mono text-xs font-bold text-white">
              04
            </span>
            <div>
              <h3 className="text-lg font-semibold text-white">Zero-Downtime DNS Cutover &amp; Health Probe</h3>
              <p className="text-xs text-zinc-400">
                Verify your live <code className="text-zinc-200">*.popdeployhq.workers.dev</code> preview deployment and custom domain Worker binding before switching DNS.
              </p>
            </div>
          </div>
          <Link href="/domains" className="inline-flex items-center gap-1 text-xs font-medium text-red-400 hover:text-red-300">
            Open Domains <ExternalLink className="h-3 w-3" />
          </Link>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="space-y-4 lg:col-span-5">
            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4 text-xs">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-white">Latest Deployment</span>
                {snap?.latest_deployment && <StatusPill status={snap.latest_deployment.status} />}
              </div>
              {snap?.latest_deployment ? (
                <div className="mt-2 space-y-1 text-zinc-400">
                  <p className="font-mono text-zinc-200 break-all">{snap.latest_deployment.preview_url}</p>
                  <p>Env: {snap.latest_deployment.environment} · Branch: {snap.latest_deployment.branch || "main"}</p>
                </div>
              ) : (
                <p className="mt-2 text-zinc-500">No deployment yet — trigger one now to verify your live preview URL.</p>
              )}
              <button
                type="button"
                disabled={deployingNow}
                onClick={() => void handleDeployNow()}
                className="mt-3 inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-semibold text-white transition hover:border-red-500/50 disabled:opacity-50"
              >
                {deployingNow ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Rocket className="h-3.5 w-3.5 text-red-400" />}
                Deploy Now
              </button>
            </div>

            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4">
              <label className="mb-1.5 block text-xs font-semibold text-white">Custom Domain (Optional for Cutover Check)</label>
              <select
                data-testid="migrate-domain-select"
                value={selectedDomainId}
                onChange={(e) => setSelectedDomainId(e.target.value)}
                className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
              >
                <option value="">Verify Preview URL only</option>
                {(snap?.domains || []).map((dom) => (
                  <option key={dom.id} value={dom.id}>
                    {dom.hostname} ({dom.dns_verified ? "DNS verified" : "DNS pending"} · {dom.worker_route_status || "unrouted"})
                  </option>
                ))}
              </select>

              <button
                type="button"
                disabled={cutoverBusy}
                onClick={() => void handleVerifyCutover()}
                data-testid="migrate-verify-cutover-btn"
                className="mt-3 inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
              >
                {cutoverBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Globe className="h-3.5 w-3.5" />}
                Run Live Cutover &amp; Health Verification
              </button>
            </div>
          </div>

          <div className="space-y-3 lg:col-span-7">
            {cutoverResult ? (
              <div className="space-y-3" data-testid="migrate-cutover-results">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-950/70 p-4 text-xs">
                  <div>
                    <p className="text-sm font-semibold text-white">
                      {cutoverResult.cutover_ready ? "Ready for Zero-Downtime Cutover" : "Action Required Before Cutover"}
                    </p>
                    <p className="mt-0.5 text-zinc-400">
                      Deployment: {cutoverResult.deployment_ready ? "Ready" : "Not ready"} · Health Probe:{" "}
                      {cutoverResult.probe.ran
                        ? cutoverResult.probe.healthy
                          ? `HTTP ${cutoverResult.probe.status_code} (${cutoverResult.probe.latency_ms}ms)`
                          : cutoverResult.probe.error || "Probe failed"
                        : "Skipped"}
                    </p>
                  </div>
                  <StatusPill status={cutoverResult.cutover_ready ? "completed" : "pending"} />
                </div>

                <div className="rounded-xl border border-zinc-800 bg-black/60 p-4">
                  <h4 className="text-xs font-semibold uppercase tracking-wider text-red-400">Instant-Rollback Cutover Checklist</h4>
                  <ul className="mt-2.5 space-y-2 text-xs text-zinc-300">
                    {cutoverResult.rollback_checklist.map((item, idx) => (
                      <li key={idx} className="flex items-start gap-2">
                        <Check className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                        <span>{item}</span>
                      </li>
                    ))}
                  </ul>
                </div>
              </div>
            ) : (
              <div className="flex h-full flex-col justify-center rounded-xl border border-dashed border-zinc-800 bg-zinc-950/40 p-6 text-center">
                <Globe className="mx-auto h-7 w-7 text-zinc-600" />
                <p className="mt-2 text-sm font-medium text-zinc-300">Run live cutover &amp; health probe verification</p>
                <p className="mt-1 text-xs text-zinc-500">
                  Checks deployment status, probes your preview URL, validates custom domain Worker routing, and marks your migration completed.
                </p>
              </div>
            )}
          </div>
        </div>
      </section>
    </div>
  );
}
