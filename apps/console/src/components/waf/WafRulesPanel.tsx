"use client";

import { useState } from "react";
import { Plus, Trash2, ShieldAlert } from "lucide-react";
import type {
  WafEvent,
  WafMatchField,
  WafMatchOp,
  WafRule,
  WafRuleAction,
} from "@/lib/waf-api";

interface Props {
  rules: WafRule[];
  events: WafEvent[];
  onCreateRule: (input: Omit<WafRule, "id" | "org_id" | "project_id" | "created_at" | "updated_at">) => Promise<void>;
  onToggleRule: (rule: WafRule) => Promise<void>;
  onDeleteRule: (ruleId: string) => Promise<void>;
}

const ACTION_BADGE: Record<string, string> = {
  blocked: "border-red-500/40 bg-red-600/15 text-red-300",
  block: "border-red-500/40 bg-red-600/15 text-red-300",
  challenged: "border-amber-500/40 bg-amber-500/15 text-amber-300",
  challenge: "border-amber-500/40 bg-amber-500/15 text-amber-300",
  rate_limited: "border-orange-500/40 bg-orange-500/15 text-orange-300",
  rate_limit: "border-orange-500/40 bg-orange-500/15 text-orange-300",
  allowed: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300",
  allow: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300",
  logged: "border-zinc-600 bg-zinc-800 text-zinc-300",
  log: "border-zinc-600 bg-zinc-800 text-zinc-300",
};

export function WafRulesPanel({ rules, events, onCreateRule, onToggleRule, onDeleteRule }: Props) {
  const [name, setName] = useState("");
  const [priority, setPriority] = useState("10");
  const [matchField, setMatchField] = useState<WafMatchField>("path");
  const [matchOp, setMatchOp] = useState<WafMatchOp>("prefix");
  const [matchValue, setMatchValue] = useState("");
  const [action, setAction] = useState<WafRuleAction>("block");
  const [rateLimitRpm, setRateLimitRpm] = useState("30");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleAdd(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    if (!name.trim() || !matchValue.trim()) {
      setError("Rule name and match value are required.");
      return;
    }
    setSubmitting(true);
    try {
      await onCreateRule({
        name: name.trim(),
        priority: Number(priority) || 100,
        match_field: matchField,
        match_op: matchOp,
        match_value: matchValue.trim(),
        action,
        rate_limit_rpm: action === "rate_limit" ? Math.max(1, Number(rateLimitRpm) || 30) : 0,
        enabled: true,
      });
      setName("");
      setMatchValue("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create rule");
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div data-testid="waf-rules-panel" className="space-y-5">
      <form onSubmit={handleAdd} className="rounded-2xl border border-white/10 bg-[#09090b] p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-semibold text-white">Custom Priority WAF Rules</h2>
            <p className="text-xs text-zinc-400">
              Evaluated in ascending priority order (lowest number runs first) after IP/Geo/Bot Shields.
            </p>
          </div>
        </div>

        <div className="grid gap-3 md:grid-cols-6">
          <input
            type="text"
            placeholder="Rule name (e.g. Block Admin)"
            data-testid="waf-rule-name-input"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="md:col-span-2 rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
          />
          <input
            type="number"
            placeholder="Priority"
            data-testid="waf-rule-priority-input"
            value={priority}
            onChange={(e) => setPriority(e.target.value)}
            className="rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
          />
          <select
            data-testid="waf-rule-field-select"
            value={matchField}
            onChange={(e) => setMatchField(e.target.value as WafMatchField)}
            className="rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
          >
            <option value="path">Field: path</option>
            <option value="ip">Field: ip</option>
            <option value="country">Field: country</option>
            <option value="user_agent">Field: user_agent</option>
            <option value="method">Field: method</option>
            <option value="header">Field: header</option>
          </select>
          <select
            data-testid="waf-rule-op-select"
            value={matchOp}
            onChange={(e) => setMatchOp(e.target.value as WafMatchOp)}
            className="rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
          >
            <option value="prefix">Op: prefix</option>
            <option value="equals">Op: equals</option>
            <option value="contains">Op: contains</option>
            <option value="regex">Op: regex</option>
            <option value="in_cidr">Op: in_cidr</option>
          </select>
          <select
            data-testid="waf-rule-action-select"
            value={action}
            onChange={(e) => setAction(e.target.value as WafRuleAction)}
            className="rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
          >
            <option value="block">Action: Block (403)</option>
            <option value="challenge">Action: Turnstile Challenge</option>
            <option value="rate_limit">Action: Rate Limit (429)</option>
            <option value="allow">Action: Allow</option>
            <option value="log">Action: Log Only</option>
          </select>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <input
            type="text"
            placeholder="Match value (e.g. /admin, ^/internal/, 203.0.113.0/24)"
            data-testid="waf-rule-value-input"
            value={matchValue}
            onChange={(e) => setMatchValue(e.target.value)}
            className="flex-1 min-w-[220px] rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
          />
          {action === "rate_limit" && (
            <input
              type="number"
              min={1}
              placeholder="RPM"
              data-testid="waf-rule-rpm-input"
              value={rateLimitRpm}
              onChange={(e) => setRateLimitRpm(e.target.value)}
              className="w-28 rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
            />
          )}
          <button
            type="submit"
            disabled={submitting}
            data-testid="waf-create-rule-btn"
            className="inline-flex items-center gap-1.5 rounded-lg bg-[#E11D48] px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
          >
            <Plus className="h-3.5 w-3.5" />
            Add Rule
          </button>
        </div>
        {error && <p className="text-xs text-red-400">{error}</p>}
      </form>

      <div className="rounded-2xl border border-white/10 bg-[#09090b] p-5 space-y-3">
        <h3 className="text-sm font-semibold text-white">Active Rules ({rules.length})</h3>
        {rules.length === 0 ? (
          <p className="text-xs text-zinc-500">No custom rules configured yet.</p>
        ) : (
          <div data-testid="waf-rules-list" className="divide-y divide-white/10">
            {rules.map((r) => (
              <div key={r.id} className="flex flex-wrap items-center justify-between gap-3 py-3 text-xs">
                <div className="space-y-0.5">
                  <div className="flex items-center gap-2">
                    <span className="rounded bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                      P{r.priority}
                    </span>
                    <span className="font-semibold text-white">{r.name}</span>
                    <span className={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${ACTION_BADGE[r.action] || ""}`}>
                      {r.action}{r.action === "rate_limit" ? ` (${r.rate_limit_rpm} rpm)` : ""}
                    </span>
                  </div>
                  <div className="font-mono text-[11px] text-zinc-400">
                    {r.match_field} {r.match_op} &quot;{r.match_value}&quot;
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => onToggleRule(r)}
                    className={`rounded-md border px-2.5 py-1 text-[11px] font-medium transition ${
                      r.enabled
                        ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                        : "border-zinc-700 bg-zinc-900 text-zinc-400"
                    }`}
                  >
                    {r.enabled ? "Enabled" : "Disabled"}
                  </button>
                  <button
                    type="button"
                    onClick={() => onDeleteRule(r.id)}
                    className="rounded-md border border-white/10 p-1.5 text-zinc-400 hover:border-red-500/40 hover:text-red-400"
                    aria-label="Delete rule"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="rounded-2xl border border-white/10 bg-[#09090b] p-5 space-y-3">
        <div className="flex items-center gap-2">
          <ShieldAlert className="h-4 w-4 text-red-400" />
          <h3 className="text-sm font-semibold text-white">Recent Edge WAF Events ({events.length})</h3>
        </div>
        <div className="overflow-x-auto">
          <table data-testid="waf-events-table" className="w-full text-left text-xs">
            <thead className="border-b border-white/10 text-[11px] uppercase tracking-wider text-zinc-500">
              <tr>
                <th className="py-2 pr-3">Action</th>
                <th className="py-2 pr-3">Client IP / Geo</th>
                <th className="py-2 pr-3">Request</th>
                <th className="py-2 pr-3">Rule</th>
                <th className="py-2">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-white/5 text-zinc-300">
              {events.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-4 text-center text-zinc-500">
                    No WAF events recorded yet. Run the Live Request Simulator to test your policy.
                  </td>
                </tr>
              ) : (
                events.slice(0, 25).map((ev) => (
                  <tr key={ev.id}>
                    <td className="py-2 pr-3">
                      <span className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold ${ACTION_BADGE[ev.action] || ""}`}>
                        {ev.action}
                      </span>
                    </td>
                    <td className="py-2 pr-3 font-mono text-[11px]">
                      {ev.client_ip} <span className="text-zinc-500">({ev.country})</span>
                    </td>
                    <td className="py-2 pr-3 font-mono text-[11px] text-white">
                      {ev.method} {ev.path}
                    </td>
                    <td className="py-2 pr-3 text-zinc-400">{ev.rule_name || "—"}</td>
                    <td className="py-2 font-mono text-[11px]">{ev.status_code}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
