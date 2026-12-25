"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import {
  ArrowRight,
  ArrowUpCircle,
  Check,
  ChevronDown,
  ChevronUp,
  Circle,
  Database,
  EyeOff,
  HardDrive,
  KeyRound,
  RefreshCw,
  Rocket,
  Sparkles,
  UserCheck,
  X,
} from "lucide-react";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { CopyButton } from "@/components/ui";
import { openGuidedTour } from "@/lib/tutorial-steps";

const DISMISS_KEY = "eco.onboarding.dismissed";

interface StepState {
  id: string;
  title: string;
  description: string;
  done: boolean;
  href: string;
  hrefLabel: string;
  icon: React.ComponentType<{ className?: string }>;
  command?: string;
  detail?: string;
}

/**
 * Overview v2: the checklist is collapsed/hidden by default so the dashboard
 * (KPI row, Recent Deployments, System Health) matches the approved layout.
 * It is only shown when the user explicitly re-opens it via "Quickstart"
 * (stored as "0"); any other value, or no stored value, keeps it hidden.
 */
function readDismissed(): boolean {
  try {
    return window.localStorage.getItem(DISMISS_KEY) !== "0";
  } catch {
    return true;
  }
}

function writeDismissed(v: boolean) {
  try {
    window.localStorage.setItem(DISMISS_KEY, v ? "1" : "0");
  } catch {
    // localStorage may be unavailable (private mode); the toggle still works for this session
  }
}

/**
 * Getting Started / Developer Onboarding checklist (Batch 9).
 * Every checkmark is computed from live (or Demo Mode) project data:
 * databases, R2 buckets, env vars, Git connection, deployments, and the
 * project audit trail (upgrade.preflight) / upgrade runs.
 */
export function OnboardingChecklist() {
  const { activeProject, activeOrg, demoMode, signedIn, ready } = useConsole();
  const [dismissed, setDismissed] = useState(false);
  const [hydrated, setHydrated] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  const [loading, setLoading] = useState(true);
  const [counts, setCounts] = useState({ dbs: 0, buckets: 0, envVars: 0, deployments: 0, upgradeRuns: 0, preflights: 0 });
  const [gitConnected, setGitConnected] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);

  useEffect(() => {
    setDismissed(readDismissed());
    setHydrated(true);
    const onOpen = () => {
      setDismissed(false);
      writeDismissed(false);
      setCollapsed(false);
    };
    window.addEventListener("popdeploy:quickstart", onOpen);
    return () => window.removeEventListener("popdeploy:quickstart", onOpen);
  }, []);

  const projectId = activeProject?.id;

  const refresh = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setLoadError(null);
    const safe = async <T,>(p: Promise<T>, fallback: T): Promise<T> => {
      try {
        return await p;
      } catch {
        return fallback;
      }
    };
    try {
      const [dbs, buckets, env, deps, git, upgrades, audit] = await Promise.all([
        safe(apiClient.listDatabases(projectId), []),
        safe(apiClient.listBuckets(projectId), []),
        safe(apiClient.listEnvVars(projectId, "all"), { env_vars: [], environment: "", encryption: { algorithm: "", key_version: "" } }),
        safe(apiClient.listDeployments(projectId), []),
        safe(apiClient.getGitConnection(projectId), { connected: false, connection: null, webhook_url: "" }),
        safe(apiClient.listProjectUpgrades(projectId), { project_id: projectId, current_version: "", runs: [] }),
        safe(apiClient.listProjectAuditLogs(projectId, { action: "upgrade.preflight", limit: 5 }), { audit_logs: [], count: 0, scope: "project", scope_id: projectId }),
      ]);
      setCounts({
        dbs: dbs.length,
        buckets: buckets.length,
        envVars: env.env_vars.length,
        deployments: deps.length,
        upgradeRuns: upgrades.runs.length,
        preflights: audit.audit_logs.filter((l) => l.action === "upgrade.preflight").length,
      });
      setGitConnected(!!git.connected);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : "Could not load onboarding state");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    refresh();
  }, [refresh]);

  // Re-check when the tab regains focus (e.g. after completing a step on another page).
  useEffect(() => {
    const onFocus = () => refresh();
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [refresh]);

  const pid = projectId || "<projectId>";
  const steps: StepState[] = useMemo(() => {
    const authed = (signedIn || demoMode) && !!activeProject;
    return [
      {
        id: "signin",
        title: "Sign in & select a project",
        description: demoMode
          ? "You are exploring in Demo Mode" + (activeOrg ? " as " + activeOrg.name : "") + "."
          : "Authenticate with the control plane and pick an organization project.",
        done: authed,
        href: "/login",
        hrefLabel: "Sign in",
        icon: UserCheck,
        command: "popdeploy login --email you@example.com && popdeploy whoami",
      },
      {
        id: "db",
        title: "Create a Postgres 17 database",
        description: "Provision a pooled Postgres 17 instance for your project.",
        done: counts.dbs > 0,
        detail: counts.dbs + " database(s)",
        href: "/databases",
        hrefLabel: "Open Databases",
        icon: Database,
        command: "popdeploy db create --project " + pid + " --name primary --wait",
      },
      {
        id: "storage",
        title: "Provision an R2 storage bucket",
        description: "Create a zero-egress Cloudflare R2 bucket for assets and objects.",
        done: counts.buckets > 0,
        detail: counts.buckets + " bucket(s)",
        href: "/storage",
        hrefLabel: "Open Storage",
        icon: HardDrive,
        command: "popdeploy storage bucket create --project " + pid + " --name assets",
      },
      {
        id: "env",
        title: "Set an encrypted environment variable",
        description: "Store configuration or secrets with AES-256-GCM encryption at rest.",
        done: counts.envVars > 0,
        detail: counts.envVars + " env var(s)",
        href: "/env",
        hrefLabel: "Open Env Vars",
        icon: KeyRound,
        command: 'popdeploy env set --project ' + pid + ' --key API_GREETING --value "Hello from PopDeploy"',
      },
      {
        id: "deploy",
        title: "Connect Git or trigger a deployment",
        description: "Link a repository for push / PR previews, or ship a deployment directly.",
        done: gitConnected || counts.deployments > 0,
        detail: (gitConnected ? "Git connected" : "no Git connection") + " · " + counts.deployments + " deployment(s)",
        href: gitConnected ? "/deployments" : "/settings",
        hrefLabel: gitConnected ? "Open Deployments" : "Git & Deploy",
        icon: Rocket,
        command: "popdeploy deploy --project " + pid + " --target workers --wait",
      },
      {
        id: "preflight",
        title: "Run an Upgrade Engine preflight check",
        description: "Validate compatibility before a staged canary or blue-green upgrade.",
        done: counts.preflights > 0 || counts.upgradeRuns > 0,
        detail: counts.preflights + " preflight(s) recorded · " + counts.upgradeRuns + " upgrade run(s)",
        href: "/upgrades",
        hrefLabel: "Open Upgrades",
        icon: ArrowUpCircle,
        command: "popdeploy upgrade preflight --project " + pid + " --target 2.5.0",
      },
    ];
  }, [signedIn, demoMode, activeProject, activeOrg, counts, gitConnected, pid]);

  const complete = steps.filter((s) => s.done).length;
  const pct = Math.round((complete / steps.length) * 100);
  const quickstart = [
    "popdeploy login --email you@example.com --api http://localhost:8080",
    "popdeploy db create --project " + pid + " --name primary --wait",
    "popdeploy storage bucket create --project " + pid + " --name assets",
    'popdeploy env set --project ' + pid + ' --key API_GREETING --value "Hello from PopDeploy"',
    "popdeploy deploy --project " + pid + " --target workers --wait",
    "popdeploy upgrade preflight --project " + pid + " --target 2.5.0",
  ].join("\n");

  const hide = () => {
    setDismissed(true);
    writeDismissed(true);
  };
  const show = () => {
    setDismissed(false);
    writeDismissed(false);
  };

  if (!ready || !hydrated) return null;

  if (dismissed) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[#27272a] bg-[#111113] px-4 py-3">
        <div className="flex items-center gap-2 text-xs text-zinc-400">
          <Sparkles className="h-4 w-4 text-red-400" />
          <span>
            Getting Started checklist hidden
            {activeProject && !loading ? " · " + complete + " of " + steps.length + " steps complete" : ""}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={openGuidedTour}
            className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-red-500"
          >
            Start Guided Tour
          </button>
          <button
            type="button"
            onClick={show}
            data-testid="onboarding-show"
            className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-1.5 text-xs font-medium text-red-300 transition hover:bg-red-500/20"
          >
            <Sparkles className="h-3.5 w-3.5" />
            Quickstart · Show onboarding
          </button>
        </div>
      </div>
    );
  }

  return (
    <section
      aria-label="Getting Started checklist"
      data-testid="onboarding-checklist"
      className="overflow-hidden rounded-xl border border-red-500/25 bg-gradient-to-b from-red-500/[0.06] to-[#111113]"
    >
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[#27272a] px-5 py-4">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-red-400" />
            <h2 className="text-sm font-semibold text-zinc-100">Getting Started</h2>
            <span className="rounded border border-[#27272a] bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
              {demoMode ? "Demo Mode" : "Live"}
            </span>
          </div>
          <p className="mt-1 text-xs text-zinc-400">
            {activeProject
              ? "Developer onboarding checklist for " + activeProject.name + " (" + activeProject.id + ")"
              : "Select a project from the top bar to track onboarding progress."}
          </p>
        </div>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={refresh}
            title="Refresh progress"
            className="rounded-md border border-[#27272a] bg-zinc-900 p-1.5 text-zinc-400 transition hover:text-zinc-100"
          >
            <RefreshCw className={"h-3.5 w-3.5 " + (loading ? "animate-spin" : "")} />
          </button>
          <button
            type="button"
            onClick={() => setCollapsed((c) => !c)}
            className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1.5 text-[11px] text-zinc-300 transition hover:text-zinc-100"
          >
            {collapsed ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronUp className="h-3.5 w-3.5" />}
            {collapsed ? "Expand" : "Collapse"}
          </button>
          <button
            type="button"
            onClick={hide}
            data-testid="onboarding-hide"
            className="inline-flex items-center gap-1 rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1.5 text-[11px] text-zinc-300 transition hover:text-zinc-100"
          >
            <EyeOff className="h-3.5 w-3.5" />
            Hide checklist
          </button>
        </div>
      </div>

      <div className="px-5 pt-4">
        <div className="flex items-center justify-between text-xs">
          <span className="font-medium text-zinc-200" data-testid="onboarding-progress">
            {complete} of {steps.length} steps complete
          </span>
          <span className="font-mono text-[11px] text-zinc-500">{pct}%</span>
        </div>
        <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-zinc-800" role="progressbar" aria-valuenow={complete} aria-valuemin={0} aria-valuemax={steps.length}>
          <div
            className="h-full rounded-full bg-gradient-to-r from-red-500 to-sky-400 transition-all duration-500"
            style={{ width: pct + "%" }}
          />
        </div>
        {loadError && <p className="mt-2 text-xs text-amber-400">{loadError}</p>}
        {complete === steps.length && !loading && (
          <p className="mt-2 inline-flex items-center gap-1.5 text-xs text-red-400">
            <Check className="h-3.5 w-3.5" /> All onboarding steps complete — you are ready to build on PopDeploy.
          </p>
        )}
      </div>

      {!collapsed && (
        <div className="grid grid-cols-1 gap-5 p-5 lg:grid-cols-5">
          <ol className="space-y-2 lg:col-span-3">
            {steps.map((s, i) => {
              const Icon = s.icon;
              return (
                <li
                  key={s.id}
                  data-step={s.id}
                  data-done={s.done ? "true" : "false"}
                  className={
                    "flex items-start gap-3 rounded-lg border px-3 py-2.5 " +
                    (s.done ? "border-red-500/25 bg-red-500/[0.05]" : "border-[#27272a] bg-zinc-950/50")
                  }
                >
                  <span
                    className={
                      "mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full border " +
                      (s.done ? "border-red-600 bg-red-600 text-white" : "border-zinc-700 text-zinc-600")
                    }
                    aria-label={s.done ? "complete" : "incomplete"}
                  >
                    {s.done ? <Check className="h-3 w-3" /> : <Circle className="h-2 w-2 fill-current" />}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Icon className="h-3.5 w-3.5 text-zinc-400" />
                      <span className={"text-sm font-medium " + (s.done ? "text-zinc-300 line-through decoration-zinc-600" : "text-zinc-100")}>
                        {i + 1}. {s.title}
                      </span>
                      {s.detail && activeProject && !loading && (
                        <span className="font-mono text-[10px] text-zinc-500">{s.detail}</span>
                      )}
                    </div>
                    <p className="mt-0.5 text-xs text-zinc-500">{s.description}</p>
                    {s.command && !s.done && (
                      <div className="mt-1.5 flex items-center gap-2">
                        <code className="truncate rounded bg-zinc-900 px-2 py-1 font-mono text-[10.5px] text-zinc-300">{s.command}</code>
                        <CopyButton text={s.command} />
                      </div>
                    )}
                  </div>
                  {!(s.id === "signin" && s.done) && (
                    <Link
                      href={s.href}
                      className="mt-0.5 inline-flex shrink-0 items-center gap-1 text-[11px] font-medium text-red-400 hover:underline"
                    >
                      {s.hrefLabel}
                      <ArrowRight className="h-3 w-3" />
                    </Link>
                  )}
                </li>
              );
            })}
          </ol>

          <div className="lg:col-span-2">
            <div className="rounded-lg border border-[#27272a] bg-zinc-950/70">
              <div className="flex items-center justify-between border-b border-[#27272a] px-3 py-2">
                <span className="text-xs font-medium text-zinc-200">popdeploy quickstart</span>
                <CopyButton text={quickstart} label="Copy all" />
              </div>
              <pre className="overflow-x-auto whitespace-pre px-3 py-2.5 font-mono text-[10.5px] leading-5 text-zinc-300">{quickstart}</pre>
            </div>
            <p className="mt-2 text-[11px] leading-4 text-zinc-500">
              New here? Scaffold a starter with <code className="font-mono text-zinc-300">popdeploy init</code> and deploy{" "}
              <code className="font-mono text-zinc-300">examples/hello-eco-worker</code>. See <code className="font-mono text-zinc-300">docs/QUICKSTART.md</code>.
            </p>
            <button
              type="button"
              onClick={hide}
              className="mt-2 inline-flex items-center gap-1 text-[11px] text-zinc-500 hover:text-zinc-300"
            >
              <X className="h-3 w-3" /> Dismiss — reopen anytime with “Quickstart”
            </button>
          </div>
        </div>
      )}
    </section>
  );
}

export default OnboardingChecklist;
