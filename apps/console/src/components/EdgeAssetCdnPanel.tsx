"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileCode2,
  Globe,
  Layers,
  Plus,
  RotateCcw,
  Shield,
  Trash2,
} from "lucide-react";
import type { SiteAssetManifest, SiteRoutingRule, SiteRoutingRuleType } from "@eco/shared-types";
import { sitesApi } from "@/lib/sites-api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton } from "@/components/ui";

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function EdgeAssetCdnPanel({
  projectId,
  canDeploy,
  onPromoted,
}: {
  projectId: string;
  canDeploy: boolean;
  onPromoted?: () => void;
}) {
  const { notify, handleError } = useConsole();
  const [manifests, setManifests] = useState<SiteAssetManifest[]>([]);
  const [rules, setRules] = useState<SiteRoutingRule[]>([]);
  const [loading, setLoading] = useState(true);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [promotingId, setPromotingId] = useState<string | null>(null);

  // New rule form state
  const [ruleType, setRuleType] = useState<SiteRoutingRuleType>("redirect");
  const [sourcePattern, setSourcePattern] = useState("/old-path");
  const [destination, setDestination] = useState("/new-path");
  const [statusCode, setStatusCode] = useState(301);
  const [headerName, setHeaderName] = useState("X-Frame-Options");
  const [headerValue, setHeaderValue] = useState("DENY");
  const [savingRule, setSavingRule] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [m, r] = await Promise.all([
        sitesApi.listManifests(projectId),
        sitesApi.listRules(projectId),
      ]);
      setManifests(m);
      setRules(r);
      if (m.length > 0 && !expandedId) {
        setExpandedId(m[0].id);
      }
    } catch (e) {
      handleError(e, "Load Edge Asset CDN");
    } finally {
      setLoading(false);
    }
  }, [projectId, handleError, expandedId]);

  useEffect(() => {
    void load();
  }, [projectId]);

  async function handlePromote(manifestId: string) {
    setPromotingId(manifestId);
    try {
      const res = await sitesApi.promoteManifest(projectId, manifestId);
      notify(`Manifest ${res.manifest.id} (${res.manifest.file_count} files) promoted to Edge CDN.`, "success");
      await load();
      onPromoted?.();
    } catch (e) {
      handleError(e, "Promote Manifest");
    } finally {
      setPromotingId(null);
    }
  }

  async function handleAddRule(e: React.FormEvent) {
    e.preventDefault();
    setSavingRule(true);
    try {
      await sitesApi.createRule(projectId, {
        rule_type: ruleType,
        source_pattern: sourcePattern.trim(),
        destination: ruleType === "header" ? "" : destination.trim(),
        status_code: ruleType === "redirect" ? statusCode : 200,
        header_name: ruleType === "header" ? headerName.trim() : "",
        header_value: ruleType === "header" ? headerValue.trim() : "",
      });
      notify(`Edge ${ruleType} rule for ${sourcePattern} saved.`, "success");
      await load();
    } catch (err) {
      handleError(err, "Add Edge Rule");
    } finally {
      setSavingRule(false);
    }
  }

  async function handleDeleteRule(ruleId: string) {
    try {
      await sitesApi.deleteRule(projectId, ruleId);
      notify("Edge rule removed.", "success");
      setRules((prev) => prev.filter((r) => r.id !== ruleId));
    } catch (err) {
      handleError(err, "Delete Edge Rule");
    }
  }

  return (
    <section
      data-testid="edge-asset-cdn-panel"
      className="rounded-2xl border border-zinc-800 bg-[#0a0a0c] p-5 space-y-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 pb-4">
        <div className="flex items-center gap-3">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-red-600/15 border border-red-500/30 text-red-400">
            <Layers className="h-5 w-5" />
          </div>
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-base font-semibold text-white">Edge Asset CDN &amp; Atomic Rollbacks</h2>
              <span className="rounded-full bg-red-600/20 border border-red-500/30 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-red-300">
                R2 + Edge Router
              </span>
            </div>
            <p className="text-xs text-zinc-400">
              Multi-file static, SPA &amp; SSR asset manifests with ETag 304, immutable caching, custom redirects/headers, and instant zero-rebuild rollbacks.
            </p>
          </div>
        </div>
        <div className="text-xs text-zinc-400">
          {manifests.length} manifest{manifests.length === 1 ? "" : "s"} · {rules.length} edge rule{rules.length === 1 ? "" : "s"}
        </div>
      </div>

      {/* Manifests */}
      <div className="space-y-3">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
          Deployed Asset Manifests
        </h3>
        {loading ? (
          <div className="rounded-xl border border-zinc-800 bg-[#050506] p-4 text-xs text-zinc-500">
            Loading edge asset manifests…
          </div>
        ) : manifests.length === 0 ? (
          <div className="rounded-xl border border-dashed border-zinc-800 bg-[#050506] p-4 text-xs text-zinc-400">
            No multi-file static/SPA asset manifests yet. Trigger a Vite, Next.js, Astro, or static site build above to publish an immutable Edge CDN manifest.
          </div>
        ) : (
          <div className="space-y-2.5">
            {manifests.map((m) => {
              const isOpen = expandedId === m.id;
              const immutableCount = (m.files || []).filter((f) => f.immutable).length;
              return (
                <div
                  key={m.id}
                  data-testid={`site-manifest-${m.id}`}
                  className={`rounded-xl border transition-colors ${
                    m.is_active
                      ? "border-red-500/40 bg-[#0d0a0b]"
                      : "border-zinc-800 bg-[#050506]"
                  }`}
                >
                  <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                    <button
                      type="button"
                      onClick={() => setExpandedId(isOpen ? null : m.id)}
                      className="flex items-center gap-2.5 text-left"
                    >
                      {isOpen ? (
                        <ChevronDown className="h-4 w-4 text-zinc-400" />
                      ) : (
                        <ChevronRight className="h-4 w-4 text-zinc-400" />
                      )}
                      <div>
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-mono text-xs font-semibold text-white">{m.id}</span>
                          <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] font-medium uppercase text-zinc-300">
                            {m.framework}
                          </span>
                          {m.spa_fallback && (
                            <span className="rounded bg-zinc-900 border border-zinc-700 px-1.5 py-0.5 text-[10px] text-zinc-300">
                              SPA Fallback
                            </span>
                          )}
                          {m.is_active && (
                            <span
                              data-testid="active-manifest-badge"
                              className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[10px] font-semibold text-emerald-300"
                            >
                              <CheckCircle2 className="h-3 w-3" /> Active on Edge
                            </span>
                          )}
                        </div>
                        <div className="mt-0.5 text-[11px] text-zinc-400">
                          {m.file_count} files ({immutableCount} immutable) · {formatBytes(m.total_bytes)} · R2:{" "}
                          <span className="font-mono text-zinc-300">{m.r2_prefix || "inline"}</span>
                        </div>
                      </div>
                    </button>

                    <div className="flex items-center gap-2">
                      {!m.is_active && canDeploy && (
                        <ActionButton
                          variant="danger"
                          size="sm"
                          disabled={promotingId === m.id}
                          onClick={() => void handlePromote(m.id)}
                          data-testid={`promote-manifest-${m.id}`}
                        >
                          <RotateCcw className="h-3.5 w-3.5" />
                          {promotingId === m.id ? "Promoting…" : "Instant Rollback / Promote"}
                        </ActionButton>
                      )}
                    </div>
                  </div>

                  {isOpen && (m.files || []).length > 0 && (
                    <div className="border-t border-zinc-800/80 px-4 py-3 overflow-x-auto">
                      <table className="w-full text-left text-xs">
                        <thead>
                          <tr className="text-[10px] uppercase tracking-wider text-zinc-500 border-b border-zinc-800/70">
                            <th className="pb-2 pr-3">Path</th>
                            <th className="pb-2 pr-3">MIME Type</th>
                            <th className="pb-2 pr-3">Size</th>
                            <th className="pb-2 pr-3">ETag (SHA-256)</th>
                            <th className="pb-2">Cache Policy</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-900">
                          {m.files.map((f) => (
                            <tr key={f.path} className="text-zinc-300">
                              <td className="py-1.5 pr-3 font-mono text-white flex items-center gap-1.5">
                                <FileCode2 className="h-3.5 w-3.5 text-red-400 shrink-0" />
                                {f.path}
                              </td>
                              <td className="py-1.5 pr-3 text-zinc-400">{f.content_type}</td>
                              <td className="py-1.5 pr-3 text-zinc-300">{formatBytes(f.size_bytes)}</td>
                              <td className="py-1.5 pr-3 font-mono text-[11px] text-zinc-400">
                                &quot;{f.sha256.slice(0, 12)}&quot;
                              </td>
                              <td className="py-1.5">
                                <span
                                  className={`rounded px-1.5 py-0.5 text-[10px] font-medium ${
                                    f.immutable
                                      ? "bg-red-600/15 text-red-300 border border-red-500/30"
                                      : "bg-zinc-800 text-zinc-300"
                                  }`}
                                >
                                  {f.immutable ? "immutable (1y)" : "must-revalidate"}
                                </span>
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Custom Redirects, Rewrites & Response Headers */}
      <div className="border-t border-zinc-800/80 pt-4 space-y-3">
        <div className="flex items-center gap-2">
          <Globe className="h-4 w-4 text-red-400" />
          <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
            Edge Redirects, Rewrites &amp; Custom Response Headers
          </h3>
        </div>

        {canDeploy && (
          <form
            onSubmit={handleAddRule}
            className="grid grid-cols-1 md:grid-cols-12 gap-2.5 rounded-xl border border-zinc-800 bg-[#050506] p-3"
          >
            <div className="md:col-span-2">
              <label className="block text-[10px] uppercase text-zinc-500 mb-1">Rule Type</label>
              <select
                value={ruleType}
                onChange={(e) => setRuleType(e.target.value as SiteRoutingRuleType)}
                data-testid="edge-rule-type"
                className="w-full rounded-lg border border-zinc-800 bg-[#0a0a0c] px-2.5 py-1.5 text-xs text-white focus:border-red-500 focus:outline-none"
              >
                <option value="redirect">Redirect (301/302)</option>
                <option value="rewrite">Rewrite (Proxy)</option>
                <option value="header">Response Header</option>
              </select>
            </div>

            <div className="md:col-span-3">
              <label className="block text-[10px] uppercase text-zinc-500 mb-1">Source Pattern</label>
              <input
                type="text"
                value={sourcePattern}
                onChange={(e) => setSourcePattern(e.target.value)}
                placeholder="/legacy/*"
                required
                data-testid="edge-rule-source"
                className="w-full rounded-lg border border-zinc-800 bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
              />
            </div>

            {ruleType === "header" ? (
              <>
                <div className="md:col-span-2">
                  <label className="block text-[10px] uppercase text-zinc-500 mb-1">Header Name</label>
                  <input
                    type="text"
                    value={headerName}
                    onChange={(e) => setHeaderName(e.target.value)}
                    placeholder="X-Frame-Options"
                    required
                    data-testid="edge-rule-header-name"
                    className="w-full rounded-lg border border-zinc-800 bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
                  />
                </div>
                <div className="md:col-span-3">
                  <label className="block text-[10px] uppercase text-zinc-500 mb-1">Header Value</label>
                  <input
                    type="text"
                    value={headerValue}
                    onChange={(e) => setHeaderValue(e.target.value)}
                    placeholder="DENY"
                    required
                    data-testid="edge-rule-header-value"
                    className="w-full rounded-lg border border-zinc-800 bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
                  />
                </div>
              </>
            ) : (
              <>
                <div className={ruleType === "redirect" ? "md:col-span-3" : "md:col-span-5"}>
                  <label className="block text-[10px] uppercase text-zinc-500 mb-1">Destination</label>
                  <input
                    type="text"
                    value={destination}
                    onChange={(e) => setDestination(e.target.value)}
                    placeholder="/app/$1"
                    required
                    data-testid="edge-rule-destination"
                    className="w-full rounded-lg border border-zinc-800 bg-[#0a0a0c] px-2.5 py-1.5 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
                  />
                </div>
                {ruleType === "redirect" && (
                  <div className="md:col-span-2">
                    <label className="block text-[10px] uppercase text-zinc-500 mb-1">Status</label>
                    <select
                      value={statusCode}
                      onChange={(e) => setStatusCode(Number(e.target.value))}
                      className="w-full rounded-lg border border-zinc-800 bg-[#0a0a0c] px-2.5 py-1.5 text-xs text-white focus:border-red-500 focus:outline-none"
                    >
                      <option value={301}>301 Permanent</option>
                      <option value={302}>302 Found</option>
                      <option value={307}>307 Temp</option>
                      <option value={308}>308 Perm</option>
                    </select>
                  </div>
                )}
              </>
            )}

            <div className="md:col-span-2 flex items-end">
              <ActionButton
                type="submit"
                variant="primary"
                size="sm"
                disabled={savingRule}
                data-testid="edge-rule-submit"
              >
                <Plus className="h-3.5 w-3.5" />
                {savingRule ? "Saving…" : "Add Rule"}
              </ActionButton>
            </div>
          </form>
        )}

        {rules.length > 0 && (
          <div className="space-y-1.5">
            {rules.map((r) => (
              <div
                key={r.id}
                data-testid={`edge-rule-row-${r.id}`}
                className="flex items-center justify-between gap-3 rounded-lg border border-zinc-800/80 bg-[#050506] px-3 py-2 text-xs"
              >
                <div className="flex flex-wrap items-center gap-2 font-mono">
                  <span
                    className={`rounded px-1.5 py-0.5 text-[10px] font-sans font-semibold uppercase ${
                      r.rule_type === "redirect"
                        ? "bg-red-600/20 text-red-300"
                        : r.rule_type === "rewrite"
                        ? "bg-zinc-800 text-white"
                        : "bg-zinc-900 border border-zinc-700 text-zinc-300"
                    }`}
                  >
                    {r.rule_type}
                    {r.rule_type === "redirect" ? ` ${r.status_code}` : ""}
                  </span>
                  <span className="text-white">{r.source_pattern}</span>
                  {r.rule_type === "header" ? (
                    <span className="inline-flex items-center gap-1 text-zinc-300">
                      <Shield className="h-3 w-3 text-red-400" />
                      {r.header_name}: <span className="text-zinc-400">{r.header_value}</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1 text-zinc-300">
                      <ArrowRight className="h-3 w-3 text-red-400" />
                      {r.destination}
                    </span>
                  )}
                </div>
                {canDeploy && (
                  <button
                    type="button"
                    onClick={() => void handleDeleteRule(r.id)}
                    data-testid={`delete-edge-rule-${r.id}`}
                    className="rounded p-1 text-zinc-500 hover:bg-red-600/15 hover:text-red-400 transition-colors"
                    title="Delete edge rule"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
