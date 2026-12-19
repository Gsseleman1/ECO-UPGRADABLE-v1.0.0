"use client";

import React, { useCallback, useEffect, useState } from "react";
import { CheckCircle2, Globe2, ShieldAlert, ShieldCheck } from "lucide-react";
import type { DataResidency, PlacementDecision, PlacementWorkloadType, ProjectRegionPolicy, Region } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, ErrorBanner } from "@/components/ui";

const RESIDENCY_OPTIONS: { value: DataResidency; label: string }[] = [
  { value: "any", label: "Any (Global Edge + Regional)" },
  { value: "us", label: "US Only" },
  { value: "eu", label: "EU Only" },
  { value: "af", label: "Africa (AF) Only" },
  { value: "apac", label: "Asia Pacific (APAC) Only" },
];

export function RegionPolicyCard({ projectId, canAdmin }: { projectId: string; canAdmin: boolean }) {
  const { notify, handleError } = useConsole();
  const [regions, setRegions] = useState<Region[]>([]);
  const [policy, setPolicy] = useState<ProjectRegionPolicy | null>(null);
  const [primaryRegion, setPrimaryRegion] = useState("global-edge");
  const [residency, setResidency] = useState<DataResidency>("any");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [advisorWorkload, setAdvisorWorkload] = useState<PlacementWorkloadType>("postgres");
  const [advisorLoading, setAdvisorLoading] = useState(false);
  const [decision, setDecision] = useState<PlacementDecision | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!projectId) return;
    try {
      const [regRes, polRes] = await Promise.all([
        apiClient.listRegions(),
        apiClient.getProjectRegionPolicy(projectId),
      ]);
      setRegions(regRes.regions || []);
      setPolicy(polRes);
      setPrimaryRegion(polRes.primary_region || "global-edge");
      setResidency((polRes.data_residency || "any") as DataResidency);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load region policy");
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    setLoading(true);
    load();
  }, [load]);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      const updated = await apiClient.updateProjectRegionPolicy(projectId, {
        primary_region: primaryRegion,
        data_residency: residency,
      });
      setPolicy(updated);
      notify("Primary region set to " + updated.primary_region + " (" + updated.data_residency.toUpperCase() + ").", "success");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to update region policy";
      setError(msg);
      handleError(err, "Residency policy rejected");
    } finally {
      setSaving(false);
    }
  };

  const runPlacementAdvisor = async () => {
    setAdvisorLoading(true);
    try {
      const res = await apiClient.recommendPlacement(projectId, { workload_type: advisorWorkload });
      setDecision(res);
    } catch (e) {
      notify(e instanceof Error ? e.message : "Placement recommendation failed", "error");
    } finally {
      setAdvisorLoading(false);
    }
  };

  const selectedRegionObj = regions.find((r) => r.code === primaryRegion);

  return (
    <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[#18181b] pb-4">
        <div className="flex items-start gap-3">
          <div className="rounded-lg border border-sky-500/30 bg-sky-500/10 p-2 text-sky-300">
            <Globe2 className="h-4 w-4" />
          </div>
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">Region &amp; Data Residency</h2>
            <p className="mt-0.5 text-xs text-zinc-400">
              Pin primary placement and enforce jurisdiction rules when provisioning Postgres databases and R2 buckets.
            </p>
          </div>
        </div>
        {policy && (
          <span className="rounded-full border border-sky-500/30 bg-sky-500/10 px-2.5 py-0.5 font-mono text-[11px] text-sky-300">
            {policy.primary_region} · residency:{policy.data_residency}
          </span>
        )}
      </div>

      {error && (
        <div className="mt-4">
          <ErrorBanner message={error} onRetry={load} />
        </div>
      )}

      {loading && !policy ? (
        <p className="mt-4 text-xs text-zinc-500">Loading region catalog and placement audit…</p>
      ) : (
        <form onSubmit={save} className="mt-4 space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div>
              <label className="mb-1.5 block text-xs font-medium text-zinc-300">Data Residency Policy</label>
              <select
                value={residency}
                onChange={(e) => setResidency(e.target.value as DataResidency)}
                disabled={!canAdmin}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none disabled:opacity-60"
              >
                {RESIDENCY_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1.5 block text-xs font-medium text-zinc-300">Primary Region</label>
              <select
                value={primaryRegion}
                onChange={(e) => setPrimaryRegion(e.target.value)}
                disabled={!canAdmin}
                className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none disabled:opacity-60"
              >
                {regions.map((r) => (
                  <option key={r.code} value={r.code}>
                    {r.code} — {r.display_name} ({r.jurisdiction})
                  </option>
                ))}
              </select>
            </div>
          </div>

          {selectedRegionObj && (
            <div className="flex flex-wrap items-center gap-2 rounded-lg border border-[#27272a] bg-zinc-950/70 px-3 py-2 text-[11px]">
              <span className="font-mono text-zinc-400">Provider:</span>
              <span className="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-zinc-200">{selectedRegionObj.provider}</span>
              <span className="font-mono text-zinc-400">Jurisdiction:</span>
              <span className="rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 font-mono text-sky-300">{selectedRegionObj.jurisdiction}</span>
              <span className="font-mono text-zinc-400">Latency:</span>
              <span className="rounded border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-emerald-300">{selectedRegionObj.latency_tier}</span>
              <span className="font-mono text-zinc-400">Capabilities:</span>
              {selectedRegionObj.capabilities.map((cap) => (
                <span key={cap} className="rounded border border-violet-500/30 bg-violet-500/10 px-1.5 py-0.5 font-mono text-violet-300">
                  {cap}
                </span>
              ))}
            </div>
          )}

          {/* Current DB & R2 placement audit */}
          {policy && (
            <div>
              <p className="mb-2 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                Current Resource Placement ({policy.placement.length})
              </p>
              {policy.placement.length === 0 ? (
                <p className="text-xs text-zinc-500">No databases or R2 buckets provisioned in this project yet.</p>
              ) : (
                <div className="grid gap-2 sm:grid-cols-2">
                  {policy.placement.map((item) => (
                    <div
                      key={item.kind + "-" + item.id}
                      className="flex items-center justify-between rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2 text-xs"
                    >
                      <div>
                        <p className="font-mono text-zinc-200">{item.name}</p>
                        <p className="font-mono text-[10px] text-zinc-500">
                          {item.kind} · {item.location}
                        </p>
                      </div>
                      {item.compliant ? (
                        <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px] text-emerald-300">
                          <ShieldCheck className="h-3 w-3" /> compliant
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1 rounded-full border border-rose-500/30 bg-rose-500/10 px-2 py-0.5 font-mono text-[10px] text-rose-300">
                          <ShieldAlert className="h-3 w-3" /> violation
                        </span>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          <div className="flex justify-end">
            <ActionButton type="submit" disabled={!canAdmin} loading={saving}>
              <CheckCircle2 className="h-3.5 w-3.5" />
              Save Region Policy
            </ActionButton>
          </div>
        </form>
      )}

      {/* Phase 2 Batch 2: Interactive Regional Workload Placement Advisor */}
      <div className="mt-6 border-t border-[#27272a] pt-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-xs font-semibold text-zinc-100">Placement Advisor</h3>
            <p className="mt-0.5 text-[11px] text-zinc-400">
              Evaluate compliant regions, failover pairing, and latency scores for a workload under this project&rsquo;s residency policy.
            </p>
          </div>
          <div className="flex items-center gap-2">
            <select
              value={advisorWorkload}
              onChange={(e) => setAdvisorWorkload(e.target.value as PlacementWorkloadType)}
              className="rounded-lg border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none"
            >
              <option value="postgres">postgres</option>
              <option value="r2">r2</option>
              <option value="workers">workers</option>
            </select>
            <ActionButton type="button" variant="secondary" loading={advisorLoading} onClick={runPlacementAdvisor}>
              Recommend Placement
            </ActionButton>
          </div>
        </div>

        {decision && (
          <div className="mt-4 space-y-3 rounded-lg border border-[#27272a] bg-zinc-950/70 p-3.5 text-xs">
            <div className="flex flex-wrap items-center gap-3">
              <span className="font-mono text-zinc-400">Selected:</span>
              <span className="rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-emerald-300">
                {decision.selected_region}
              </span>
              <span className="font-mono text-zinc-400">Failover:</span>
              <span className="rounded border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 font-mono text-sky-300">
                {decision.failover_region || "none"}
              </span>
              <span className="font-mono text-zinc-400">Score:</span>
              <span className="rounded border border-violet-500/30 bg-violet-500/10 px-2 py-0.5 font-mono text-violet-300">
                {decision.score}/100
              </span>
            </div>
            <p className="font-mono text-[11px] text-zinc-400">{decision.reason}</p>
            <div className="overflow-x-auto rounded border border-[#27272a]">
              <table className="w-full text-left font-mono text-[11px]">
                <thead className="bg-zinc-900/80 text-[10px] uppercase text-zinc-500">
                  <tr>
                    <th className="px-2.5 py-1.5">Region</th>
                    <th className="px-2.5 py-1.5">Jurisdiction</th>
                    <th className="px-2.5 py-1.5">Status</th>
                    <th className="px-2.5 py-1.5">Score</th>
                    <th className="px-2.5 py-1.5">Reason</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[#1c1c1f]">
                  {decision.candidates.map((c) => (
                    <tr key={c.region_code} className={c.eligible ? "text-zinc-200" : "text-zinc-500"}>
                      <td className="px-2.5 py-1.5 font-medium">{c.region_code}</td>
                      <td className="px-2.5 py-1.5">{c.jurisdiction}</td>
                      <td className="px-2.5 py-1.5">{c.status}</td>
                      <td className="px-2.5 py-1.5">{c.eligible ? c.score : "—"}</td>
                      <td className="px-2.5 py-1.5 text-[10px]">{c.reason}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
