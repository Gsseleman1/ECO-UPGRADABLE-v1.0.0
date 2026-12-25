"use client";

import { useCallback, useEffect, useState } from "react";
import { Shield, RefreshCw } from "lucide-react";
import { useConsole } from "@/components/ConsoleProvider";
import {
  createWafRule,
  deleteWafRule,
  getWafPolicy,
  getWafSummary,
  listWafEvents,
  listWafRules,
  simulateWafRequest,
  updateWafPolicy,
  updateWafRule,
  type WafEvent,
  type WafPolicy,
  type WafRule,
  type WafSimulateInput,
  type WafSummary,
} from "@/lib/waf-api";
import { WafPolicyPanel } from "@/components/waf/WafPolicyPanel";
import { WafRulesPanel } from "@/components/waf/WafRulesPanel";
import { WafSimulatorPanel } from "@/components/waf/WafSimulatorPanel";

type WafTab = "policy" | "rules" | "simulator";

export default function EdgeWafPage() {
  const { activeOrg, activeProject } = useConsole();
  const orgId = activeOrg?.id || "org_demo";
  const projectId = activeProject?.id || "proj_demo";

  const [tab, setTab] = useState<WafTab>("policy");
  const [policy, setPolicy] = useState<WafPolicy | null>(null);
  const [rules, setRules] = useState<WafRule[]>([]);
  const [events, setEvents] = useState<WafEvent[]>([]);
  const [summary, setSummary] = useState<WafSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [p, r, e, s] = await Promise.all([
        getWafPolicy(orgId, projectId),
        listWafRules(orgId, projectId),
        listWafEvents(orgId, projectId, "", 50),
        getWafSummary(orgId, projectId),
      ]);
      setPolicy(p);
      setRules(r);
      setEvents(e);
      setSummary(s);
    } finally {
      setLoading(false);
    }
  }, [orgId, projectId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  async function handleSavePolicy(patch: Partial<WafPolicy>) {
    setSaving(true);
    try {
      const saved = await updateWafPolicy(orgId, projectId, patch);
      setPolicy(saved);
    } finally {
      setSaving(false);
    }
  }

  async function handleCreateRule(input: Omit<WafRule, "id" | "org_id" | "project_id" | "created_at" | "updated_at">) {
    await createWafRule(orgId, projectId, input);
    const updated = await listWafRules(orgId, projectId);
    setRules(updated);
  }

  async function handleToggleRule(rule: WafRule) {
    await updateWafRule(orgId, projectId, rule.id, { enabled: !rule.enabled });
    const updated = await listWafRules(orgId, projectId);
    setRules(updated);
  }

  async function handleDeleteRule(ruleId: string) {
    await deleteWafRule(orgId, projectId, ruleId);
    const updated = await listWafRules(orgId, projectId);
    setRules(updated);
  }

  async function handleSimulate(input: WafSimulateInput) {
    const res = await simulateWafRequest(orgId, projectId, input);
    const [e, s] = await Promise.all([
      listWafEvents(orgId, projectId, "", 50),
      getWafSummary(orgId, projectId),
    ]);
    setEvents(e);
    setSummary(s);
    return res;
  }

  return (
    <div data-testid="waf-page" className="mx-auto max-w-6xl space-y-6 p-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl border border-red-500/40 bg-red-600/15 text-red-400">
            <Shield className="h-5 w-5" />
          </div>
          <div>
            <h1 className="text-xl font-bold tracking-tight text-white">
              Edge WAF, Rate Limiting &amp; Geo/Bot Shield
            </h1>
            <p className="text-xs text-zinc-400">
              Per-project sliding-window rate limiting, CIDR/Geo blocking, Turnstile bot challenges, and custom priority rules.
            </p>
          </div>
        </div>
        <button
          type="button"
          onClick={() => void loadAll()}
          className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#09090b] px-3 py-1.5 text-xs text-zinc-300 hover:border-red-500/40 hover:text-white"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
          Refresh
        </button>
      </div>

      {/* KPI Strip */}
      <div data-testid="waf-kpi-strip" className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Evaluated</div>
          <div className="mt-1 text-2xl font-bold text-white">{summary?.total_requests ?? 0}</div>
        </div>
        <div className="rounded-xl border border-red-500/30 bg-[#09090b] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Blocked (403)</div>
          <div className="mt-1 text-2xl font-bold text-red-400">{summary?.blocked ?? 0}</div>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Challenged</div>
          <div className="mt-1 text-2xl font-bold text-amber-400">{summary?.challenged ?? 0}</div>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Rate Limited (429)</div>
          <div className="mt-1 text-2xl font-bold text-orange-400">{summary?.rate_limited ?? 0}</div>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#09090b] p-4">
          <div className="text-[11px] uppercase tracking-wider text-zinc-500">Mitigation Rate</div>
          <div className="mt-1 text-2xl font-bold text-white">{summary?.block_rate_pct ?? 0}%</div>
        </div>
      </div>

      {/* Tabs */}
      <div className="flex flex-wrap gap-2 border-b border-white/10 pb-3">
        {(
          [
            { id: "policy", label: "Policy & Geo/Bot Shield" },
            { id: "rules", label: `Custom Rules & Events (${rules.length})` },
            { id: "simulator", label: "Live Request Simulator" },
          ] as const
        ).map((t) => (
          <button
            key={t.id}
            type="button"
            data-testid={`waf-tab-${t.id}`}
            onClick={() => setTab(t.id)}
            className={`rounded-lg px-3.5 py-2 text-xs font-semibold transition ${
              tab === t.id
                ? "bg-[#E11D48] text-white"
                : "border border-white/10 bg-[#09090b] text-zinc-400 hover:text-white"
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {policy && tab === "policy" && (
        <WafPolicyPanel policy={policy} saving={saving} onSave={handleSavePolicy} />
      )}
      {tab === "rules" && (
        <WafRulesPanel
          rules={rules}
          events={events}
          onCreateRule={handleCreateRule}
          onToggleRule={handleToggleRule}
          onDeleteRule={handleDeleteRule}
        />
      )}
      {tab === "simulator" && (
        <WafSimulatorPanel projectId={projectId} onSimulate={handleSimulate} />
      )}
    </div>
  );
}
