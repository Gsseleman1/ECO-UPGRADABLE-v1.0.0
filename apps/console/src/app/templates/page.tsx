"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  Check,
  ChevronDown,
  ChevronUp,
  Clock,
  Code2,
  Database,
  ExternalLink,
  HardDrive,
  KeyRound,
  LayoutTemplate,
  Loader2,
  Minus,
  Rocket,
  Sparkles,
  X,
  Zap,
} from "lucide-react";
import type { StarterTemplate, StarterTemplateDeployResponse, TemplateLaunch } from "@eco/shared-types";
import { apiClient, ApiClientError } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";

const CATEGORIES: { key: string; label: string }[] = [
  { key: "all", label: "All" },
  { key: "fullstack", label: "Full-Stack" },
  { key: "api", label: "API" },
  { key: "storage", label: "Storage" },
  { key: "automation", label: "Automation" },
];

const CATEGORY_LABEL: Record<string, string> = { fullstack: "Full-Stack", api: "API", storage: "Storage", automation: "Automation" };

function stackIcon(chip: string) {
  if (chip.includes("Postgres")) return Database;
  if (chip.includes("R2")) return HardDrive;
  if (chip.includes("AES")) return KeyRound;
  return Zap;
}

function errorMessage(err: unknown): string {
  if (err instanceof ApiClientError) return err.message;
  if (err instanceof Error) return err.message;
  return "Something went wrong.";
}

function timeAgo(iso: string) {
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return iso;
  const s = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (s < 60) return s + "s ago";
  const m = Math.round(s / 60);
  if (m < 60) return m + "m ago";
  const h = Math.round(m / 60);
  if (h < 24) return h + "h ago";
  return Math.round(h / 24) + "d ago";
}

const CHECKLIST = [
  { key: "project", label: "Project" },
  { key: "database", label: "Postgres DB" },
  { key: "bucket", label: "R2 Bucket" },
  { key: "env_vars", label: "Encrypted Secrets" },
  { key: "deployment", label: "Edge Worker Deploy" },
];

export default function TemplatesPage() {
  const { activeOrg, ready, setActiveProjectId, refreshWorkspace } = useConsole();
  const [templates, setTemplates] = useState<StarterTemplate[]>([]);
  const [launches, setLaunches] = useState<TemplateLaunch[]>([]);
  const [category, setCategory] = useState("all");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [selected, setSelected] = useState<StarterTemplate | null>(null);
  const [projectName, setProjectName] = useState("");
  const [environment, setEnvironment] = useState<"production" | "preview">("production");
  const [deploying, setDeploying] = useState(false);
  const [deployError, setDeployError] = useState<string | null>(null);
  const [result, setResult] = useState<StarterTemplateDeployResponse | null>(null);
  const [progress, setProgress] = useState(0);

  const loadLaunches = useCallback(async () => {
    if (!activeOrg) return;
    try {
      setLaunches(await apiClient.listTemplateLaunches(activeOrg.id));
    } catch {
      setLaunches([]);
    }
  }, [activeOrg]);

  useEffect(() => {
    if (!ready) return;
    let cancelled = false;
    setLoading(true);
    apiClient
      .listStarterTemplates()
      .then((list) => {
        if (!cancelled) setTemplates(list);
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [ready]);

  useEffect(() => {
    if (ready) void loadLaunches();
  }, [ready, loadLaunches]);

  // Deep link: /templates?deploy=<template_id> opens the deploy drawer.
  useEffect(() => {
    if (templates.length === 0 || typeof window === "undefined") return;
    const id = new URLSearchParams(window.location.search).get("deploy");
    const tpl = id ? templates.find((t) => t.id === id) : undefined;
    if (tpl) openDeploy(tpl);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [templates]);

  useEffect(() => {
    if (!deploying) return;
    setProgress(0);
    const timer = window.setInterval(() => setProgress((p) => Math.min(p + 1, 4)), 450);
    return () => window.clearInterval(timer);
  }, [deploying]);

  const visible = useMemo(() => (category === "all" ? templates : templates.filter((t) => t.category === category)), [templates, category]);

  function openDeploy(tpl: StarterTemplate) {
    setSelected(tpl);
    setProjectName("");
    setEnvironment("production");
    setDeployError(null);
    setResult(null);
  }

  function closeDeploy() {
    if (deploying) return;
    setSelected(null);
    setResult(null);
  }

  async function deploy() {
    if (!selected || !activeOrg) return;
    setDeploying(true);
    setDeployError(null);
    try {
      const res = await apiClient.deployStarterTemplate(activeOrg.id, {
        template_id: selected.id,
        project_name: projectName.trim() || undefined,
        environment,
      });
      setResult(res);
      await loadLaunches();
      try {
        await refreshWorkspace();
        setActiveProjectId(res.project.id);
      } catch {
        /* workspace refresh is best effort */
      }
    } catch (err) {
      setDeployError(errorMessage(err));
    } finally {
      setDeploying(false);
    }
  }

  async function openProject(projectId: string, href: string) {
    try {
      await refreshWorkspace();
    } catch {
      /* ignore */
    }
    setActiveProjectId(projectId);
    window.location.href = href;
  }

  return (
    <div className="space-y-6" data-testid="templates-page">
      <div className="relative overflow-hidden rounded-2xl border border-white/[0.08] bg-gradient-to-br from-[#101014] via-[#0a0a0c] to-[#050506] p-6 sm:p-8">
        <span aria-hidden className="pointer-events-none absolute -right-16 -top-20 h-64 w-64 rounded-full bg-red-600/[0.16] blur-3xl" />
        <div className="relative flex flex-wrap items-start justify-between gap-4">
          <div>
            <span className="inline-flex items-center gap-1.5 rounded-full border border-red-500/30 bg-red-500/10 px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wider text-red-300">
              <Sparkles className="h-3 w-3" /> One-Click Starters
            </span>
            <h1 className="mt-3 text-3xl font-bold tracking-tight text-white">Starter Templates</h1>
            <p className="mt-1.5 max-w-2xl text-sm text-zinc-400">
              Launch a production-ready project in seconds. Each starter creates a real project, provisions its Postgres database and R2 bucket,
              seals encrypted env vars, and deploys a genuine Cloudflare Worker to the edge.
            </p>
          </div>
          <div className="flex items-center gap-2 rounded-xl border border-white/10 bg-black/40 px-3 py-2 text-xs text-zinc-400">
            <LayoutTemplate className="h-4 w-4 text-red-400" />
            <span data-testid="templates-count">{templates.length} templates</span>
          </div>
        </div>
      </div>

      <div className="flex flex-wrap gap-2" data-testid="template-category-filters">
        {CATEGORIES.map((c) => (
          <button
            key={c.key}
            type="button"
            data-testid={"template-filter-" + c.key}
            onClick={() => setCategory(c.key)}
            className={
              "rounded-full border px-3.5 py-1.5 text-xs font-medium transition " +
              (category === c.key
                ? "border-red-500 bg-red-600 text-white shadow-[0_6px_18px_-8px_rgba(239,68,68,0.8)]"
                : "border-white/10 bg-[#0d0d10] text-zinc-400 hover:border-red-500/40 hover:text-white")
            }
          >
            {c.label}
          </button>
        ))}
      </div>

      {error && <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-4 py-3 text-sm text-red-200">{error}</div>}

      {loading ? (
        <div className="grid gap-4 md:grid-cols-2">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="h-64 animate-pulse rounded-2xl border border-white/[0.06] bg-white/[0.02]" />
          ))}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2" data-testid="template-grid">
          {visible.map((tpl) => {
            const open = !!expanded[tpl.id];
            return (
              <article
                key={tpl.id}
                data-testid={"template-card-" + tpl.id}
                className="group relative flex flex-col overflow-hidden rounded-2xl border border-white/[0.08] bg-gradient-to-b from-[#101014] to-[#0a0a0c] p-5 transition hover:border-red-500/35"
              >
                <span aria-hidden className="pointer-events-none absolute -right-12 -top-14 h-36 w-36 rounded-full bg-red-600/[0.08] blur-2xl transition group-hover:bg-red-600/[0.16]" />
                <div className="relative flex items-start justify-between gap-3">
                  <div className="flex items-center gap-3">
                    <span className="flex h-11 w-11 items-center justify-center rounded-xl bg-gradient-to-br from-red-500 to-red-600 text-white shadow-[0_6px_18px_-6px_rgba(239,68,68,0.7)]">
                      {tpl.category === "storage" ? <HardDrive className="h-5 w-5" /> : tpl.category === "automation" ? <Zap className="h-5 w-5" /> : tpl.category === "api" ? <Code2 className="h-5 w-5" /> : <Rocket className="h-5 w-5" />}
                    </span>
                    <div>
                      <h2 className="text-lg font-semibold text-white">{tpl.name}</h2>
                      <p className="text-xs text-zinc-500">{tpl.tagline}</p>
                    </div>
                  </div>
                  <span className="shrink-0 rounded-full border border-white/10 bg-white/[0.04] px-2 py-0.5 text-[11px] font-medium text-zinc-300">
                    {CATEGORY_LABEL[tpl.category] || tpl.category}
                  </span>
                </div>
                <p className="relative mt-4 text-sm leading-relaxed text-zinc-400">{tpl.description}</p>
                <div className="relative mt-4 flex flex-wrap gap-1.5">
                  {tpl.stack.map((chip) => {
                    const Icon = stackIcon(chip);
                    return (
                      <span key={chip} className="inline-flex items-center gap-1 rounded-md border border-white/10 bg-black/40 px-2 py-1 text-[11px] text-zinc-300">
                        <Icon className="h-3 w-3 text-red-400" /> {chip}
                      </span>
                    );
                  })}
                </div>
                {tpl.highlights && tpl.highlights.length > 0 && (
                  <ul className="relative mt-3 space-y-1">
                    {tpl.highlights.map((h) => (
                      <li key={h} className="flex items-center gap-2 text-xs text-zinc-400">
                        <Check className="h-3.5 w-3.5 text-red-400" /> {h}
                      </li>
                    ))}
                  </ul>
                )}
                <div className="relative mt-4 flex items-center gap-3 text-xs text-zinc-500">
                  <span className="inline-flex items-center gap-1">
                    <Clock className="h-3.5 w-3.5" /> ~{tpl.estimated_seconds}s
                  </span>
                  {tpl.includes_database && (
                    <span className="inline-flex items-center gap-1">
                      <Database className="h-3.5 w-3.5" /> {tpl.database_name}
                    </span>
                  )}
                  {tpl.includes_bucket && (
                    <span className="inline-flex items-center gap-1">
                      <HardDrive className="h-3.5 w-3.5" /> {tpl.bucket_name}
                    </span>
                  )}
                </div>

                <button
                  type="button"
                  data-testid={"template-inspect-" + tpl.id}
                  onClick={() => setExpanded((e) => ({ ...e, [tpl.id]: !open }))}
                  className="relative mt-4 inline-flex items-center gap-1.5 self-start text-xs font-medium text-zinc-300 transition hover:text-white"
                >
                  <Code2 className="h-3.5 w-3.5 text-red-400" /> Inspect Worker Code {open ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                </button>
                {open && (
                  <pre
                    data-testid={"template-code-" + tpl.id}
                    className="relative mt-2 max-h-72 overflow-auto rounded-lg border border-white/10 bg-[#050506] p-3 font-mono text-[11px] leading-relaxed text-zinc-300"
                  >
                    {tpl.worker_script_preview}
                  </pre>
                )}

                <div className="relative mt-5 flex items-center justify-end border-t border-white/[0.06] pt-4">
                  <button
                    type="button"
                    data-testid={"template-deploy-" + tpl.id}
                    onClick={() => openDeploy(tpl)}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition hover:bg-red-500"
                  >
                    <Rocket className="h-4 w-4" /> Deploy in 1 Click
                  </button>
                </div>
              </article>
            );
          })}
        </div>
      )}

      <section className="rounded-2xl border border-white/[0.08] bg-[#0a0a0c] p-5" data-testid="template-launches">
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold text-white">Recent Launches</h2>
          <span className="text-xs text-zinc-500">{launches.length} in this organization</span>
        </div>
        {launches.length === 0 ? (
          <p className="mt-3 text-sm text-zinc-500">No starter templates deployed yet. Pick one above and click Deploy in 1 Click.</p>
        ) : (
          <ul className="mt-3 divide-y divide-white/[0.06]">
            {launches.map((l) => (
              <li key={l.id} data-testid="template-launch-row" className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium text-white">
                    {l.project_name || l.project_slug || l.project_id} <span className="text-zinc-500">· {l.template_name}</span>
                  </p>
                  <p className="truncate text-xs text-zinc-500">
                    {l.project_slug ? l.project_slug + " · " : ""}
                    {timeAgo(l.created_at)}
                    {l.database_id ? " · Postgres" : ""}
                    {l.bucket_id ? " · R2" : ""}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  {l.live_url && (
                    <a href={l.live_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-xs text-red-300 hover:text-red-200">
                      {l.live_url.replace(/^https?:\/\//, "")} <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                  <button
                    type="button"
                    onClick={() => openProject(l.project_id, "/deployments")}
                    className="rounded-md border border-white/10 px-2.5 py-1 text-xs text-zinc-300 hover:border-red-500/40 hover:text-white"
                  >
                    Open
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

      {selected && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-sm" role="dialog" aria-modal="true" data-testid="template-deploy-modal">
          <div className="relative w-full max-w-lg overflow-hidden rounded-2xl border border-white/10 bg-[#0a0a0c] shadow-2xl">
            <div className="flex items-start justify-between border-b border-white/[0.08] px-5 py-4">
              <div>
                <p className="text-[11px] font-semibold uppercase tracking-wider text-red-400">{result ? "Deployed" : "Deploy Starter"}</p>
                <h3 className="text-lg font-semibold text-white">{selected.name}</h3>
              </div>
              <button type="button" onClick={closeDeploy} aria-label="Close" className="rounded-md p-1 text-zinc-400 hover:bg-white/5 hover:text-white">
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-4 px-5 py-5">
              {!result && (
                <>
                  <label className="block text-xs font-medium text-zinc-400">
                    Project name <span className="text-zinc-600">(optional)</span>
                    <input
                      data-testid="template-project-name"
                      value={projectName}
                      onChange={(e) => setProjectName(e.target.value)}
                      placeholder={selected.name}
                      disabled={deploying}
                      className="mt-1.5 w-full rounded-lg border border-white/10 bg-[#050506] px-3 py-2 text-sm text-white outline-none placeholder:text-zinc-600 focus:border-red-500/60"
                    />
                  </label>
                  <div className="flex items-center gap-2 text-xs">
                    <span className="text-zinc-400">Environment</span>
                    {(["production", "preview"] as const).map((env) => (
                      <button
                        key={env}
                        type="button"
                        disabled={deploying}
                        onClick={() => setEnvironment(env)}
                        className={
                          "rounded-md border px-2.5 py-1 capitalize " +
                          (environment === env ? "border-red-500 bg-red-500/15 text-white" : "border-white/10 text-zinc-400 hover:text-white")
                        }
                      >
                        {env}
                      </button>
                    ))}
                  </div>
                </>
              )}

              <ol className="space-y-2" data-testid="template-steps">
                {CHECKLIST.map((c, idx) => {
                  const step = result?.steps.find((s) => s.key === c.key);
                  const skippedByTemplate =
                    (c.key === "database" && !selected.includes_database) || (c.key === "bucket" && !selected.includes_bucket);
                  const status = step ? step.status : skippedByTemplate ? "skipped" : deploying && idx <= progress ? "running" : "pending";
                  return (
                    <li key={c.key} className="flex items-center gap-3 rounded-lg border border-white/[0.06] bg-white/[0.02] px-3 py-2">
                      <span
                        className={
                          "flex h-6 w-6 items-center justify-center rounded-full border " +
                          (status === "completed"
                            ? "border-red-500 bg-red-600 text-white"
                            : status === "skipped"
                              ? "border-white/10 text-zinc-600"
                              : status === "running"
                                ? "border-red-500/50 text-red-300"
                                : "border-white/10 text-zinc-600")
                        }
                      >
                        {status === "completed" ? (
                          <Check className="h-3.5 w-3.5" />
                        ) : status === "skipped" ? (
                          <Minus className="h-3.5 w-3.5" />
                        ) : status === "running" ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <span className="text-[10px]">{idx + 1}</span>
                        )}
                      </span>
                      <div className="min-w-0 flex-1">
                        <p className={"text-sm " + (status === "skipped" ? "text-zinc-500" : "text-white")}>{c.label}</p>
                        {step?.detail && <p className="truncate text-xs text-zinc-500">{step.detail}</p>}
                      </div>
                    </li>
                  );
                })}
              </ol>

              {deployError && (
                <div data-testid="template-deploy-error" className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-200">
                  {deployError}
                </div>
              )}

              {result && (
                <div data-testid="template-success" className="rounded-xl border border-red-500/30 bg-gradient-to-br from-red-600/[0.12] to-transparent p-4">
                  <p className="text-xs font-semibold uppercase tracking-wider text-red-300">Live URL</p>
                  <a
                    href={result.live_url}
                    target="_blank"
                    rel="noreferrer"
                    data-testid="template-live-url"
                    className="mt-1 inline-flex items-center gap-1.5 break-all text-sm font-medium text-white hover:text-red-200"
                  >
                    {result.live_url} <ExternalLink className="h-3.5 w-3.5" />
                  </a>
                  <p className="mt-1 text-xs text-zinc-400">
                    Project <span className="text-white">{result.project.name}</span> ({result.project.slug}) · {result.env_vars_created.length} encrypted env var(s)
                    {result.adapter_mode ? " · adapter: " + result.adapter_mode : ""}
                  </p>
                  <div className="mt-3 flex flex-wrap gap-2">
                    <button
                      type="button"
                      data-testid="template-open-overview"
                      onClick={() => openProject(result.project.id, "/")}
                      className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500"
                    >
                      Open Overview
                    </button>
                    {result.database && (
                      <button
                        type="button"
                        data-testid="template-open-sql-studio"
                        onClick={() => openProject(result.project.id, "/databases")}
                        className="rounded-lg border border-white/10 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-red-500/40 hover:text-white"
                      >
                        Open SQL Studio
                      </button>
                    )}
                    <button
                      type="button"
                      data-testid="template-open-deployments"
                      onClick={() => openProject(result.project.id, "/deployments")}
                      className="rounded-lg border border-white/10 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:border-red-500/40 hover:text-white"
                    >
                      Open Deployments
                    </button>
                  </div>
                </div>
              )}
            </div>

            <div className="flex items-center justify-end gap-2 border-t border-white/[0.08] px-5 py-4">
              <button type="button" onClick={closeDeploy} disabled={deploying} className="rounded-lg border border-white/10 px-3 py-2 text-sm text-zinc-300 hover:text-white disabled:opacity-50">
                {result ? "Done" : "Cancel"}
              </button>
              {!result && (
                <button
                  type="button"
                  data-testid="template-deploy-confirm"
                  onClick={deploy}
                  disabled={deploying || !activeOrg}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-sm font-semibold text-white hover:bg-red-500 disabled:opacity-60"
                >
                  {deploying ? <Loader2 className="h-4 w-4 animate-spin" /> : <Rocket className="h-4 w-4" />}
                  {deploying ? "Deploying…" : "Deploy Starter"}
                </button>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
