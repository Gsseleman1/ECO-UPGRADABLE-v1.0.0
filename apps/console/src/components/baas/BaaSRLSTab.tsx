"use client";

import React, { useMemo, useState } from "react";
import { Shield, Sparkles, Trash2 } from "lucide-react";
import type { ProjectRLSPolicy, RLSPolicyCommand } from "@eco/shared-types";
import { baasApi } from "@/lib/baas-api";

interface Props {
  orgId: string;
  projectId: string;
  policies: ProjectRLSPolicy[];
  onRefresh: () => Promise<void>;
}

const TEMPLATES = [
  {
    label: "Owner-only access",
    policy_name: "owners_manage_own_rows",
    command: "ALL" as RLSPolicyCommand,
    using_expr: "auth.uid() = user_id",
    check_expr: "auth.uid() = user_id",
    roles: ["authenticated"],
  },
  {
    label: "Public read-only",
    policy_name: "public_read_rows",
    command: "SELECT" as RLSPolicyCommand,
    using_expr: "true",
    check_expr: "",
    roles: ["public"],
  },
  {
    label: "Authenticated full access",
    policy_name: "authenticated_all_access",
    command: "ALL" as RLSPolicyCommand,
    using_expr: "auth.uid() IS NOT NULL",
    check_expr: "auth.uid() IS NOT NULL",
    roles: ["authenticated"],
  },
];

export function BaaSRLSTab({ orgId, projectId, policies, onRefresh }: Props) {
  const [tableName, setTableName] = useState("orders");
  const [policyName, setPolicyName] = useState("owners_manage_own_rows");
  const [command, setCommand] = useState<RLSPolicyCommand>("ALL");
  const [usingExpr, setUsingExpr] = useState("auth.uid() = user_id");
  const [checkExpr, setCheckExpr] = useState("auth.uid() = user_id");
  const [role, setRole] = useState("authenticated");
  const [applyNow, setApplyNow] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");

  const previewSQL = useMemo(() => {
    const tbl = tableName.trim() || "orders";
    const pol = policyName.trim() || "custom_policy";
    const parts = [
      `ALTER TABLE "public"."${tbl}" ENABLE ROW LEVEL SECURITY;`,
      `DROP POLICY IF EXISTS "${pol}" ON "public"."${tbl}";`,
      `CREATE POLICY "${pol}" ON "public"."${tbl}" FOR ${command} TO ${role}` +
        (usingExpr.trim() && command !== "INSERT" ? ` USING (${usingExpr.trim()})` : "") +
        (checkExpr.trim() && (command === "INSERT" || command === "UPDATE" || command === "ALL")
          ? ` WITH CHECK (${checkExpr.trim()})`
          : "") +
        ";",
    ];
    return parts.join("\n");
  }, [tableName, policyName, command, usingExpr, checkExpr, role]);

  const applyTemplate = (t: (typeof TEMPLATES)[number]) => {
    setPolicyName(t.policy_name);
    setCommand(t.command);
    setUsingExpr(t.using_expr);
    setCheckExpr(t.check_expr);
    setRole(t.roles[0]);
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    setNote("");
    try {
      const res = await baasApi.createRLSPolicy(orgId, projectId, {
        table_name: tableName.trim(),
        policy_name: policyName.trim(),
        command,
        using_expr: usingExpr.trim(),
        check_expr: checkExpr.trim(),
        roles: [role],
        apply_now: applyNow,
      });
      setNote(
        res.applied_live
          ? "RLS policy saved and applied directly to your live Postgres database."
          : `RLS policy saved and enforced by Auto-REST (${res.apply_note || "metadata active"}).`,
      );
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save RLS policy");
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async (id: string) => {
    setBusy(true);
    setError("");
    try {
      await baasApi.deleteRLSPolicy(orgId, projectId, id);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to delete policy");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-6">
      {error && (
        <div className="rounded-lg border border-red-500/40 bg-red-950/40 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}
      {note && (
        <div className="rounded-lg border border-emerald-500/40 bg-emerald-950/30 px-4 py-3 text-sm text-emerald-200">
          {note}
        </div>
      )}

      <form onSubmit={handleCreate} className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4">
        <div className="flex items-center justify-between flex-wrap gap-3">
          <div>
            <h3 className="text-base font-semibold text-white">Visual Row-Level Security (RLS) Builder</h3>
            <p className="text-xs text-zinc-400">
              Pick a 1-click template or customize a Postgres RLS rule — enforced automatically by Auto-REST and applied to Postgres.
            </p>
          </div>
          <div className="flex items-center gap-2 flex-wrap">
            {TEMPLATES.map((t) => (
              <button
                key={t.label}
                type="button"
                onClick={() => applyTemplate(t)}
                className="inline-flex items-center gap-1 rounded-md border border-zinc-700 bg-black px-2.5 py-1 text-xs text-zinc-200 hover:border-red-500 hover:text-white"
              >
                <Sparkles className="h-3 w-3 text-red-500" />
                {t.label}
              </button>
            ))}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <input
            value={tableName}
            onChange={(e) => setTableName(e.target.value)}
            placeholder="Table name (e.g. orders)"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          />
          <input
            value={policyName}
            onChange={(e) => setPolicyName(e.target.value)}
            placeholder="Policy name"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          />
          <select
            value={command}
            onChange={(e) => setCommand(e.target.value as RLSPolicyCommand)}
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          >
            <option value="SELECT">SELECT</option>
            <option value="INSERT">INSERT</option>
            <option value="UPDATE">UPDATE</option>
            <option value="DELETE">DELETE</option>
            <option value="ALL">ALL</option>
          </select>
          <select
            value={role}
            onChange={(e) => setRole(e.target.value)}
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          >
            <option value="authenticated">authenticated</option>
            <option value="public">public</option>
            <option value="anon">anon</option>
          </select>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <input
            value={usingExpr}
            onChange={(e) => setUsingExpr(e.target.value)}
            placeholder="USING expression (e.g. auth.uid() = user_id)"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          />
          <input
            value={checkExpr}
            onChange={(e) => setCheckExpr(e.target.value)}
            placeholder="WITH CHECK expression (optional)"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          />
        </div>

        <pre className="overflow-x-auto rounded-lg border border-zinc-800 bg-black p-3 text-xs text-zinc-300 font-mono">
          {previewSQL}
        </pre>

        <div className="flex items-center justify-between flex-wrap gap-3">
          <label className="inline-flex items-center gap-2 text-xs text-zinc-300">
            <input
              type="checkbox"
              checked={applyNow}
              onChange={(e) => setApplyNow(e.target.checked)}
              className="accent-red-600"
            />
            Apply generated SQL directly to attached live Postgres database
          </label>
          <button
            type="submit"
            disabled={busy}
            className="inline-flex items-center gap-2 rounded-lg bg-red-600 px-4 py-2 text-sm font-medium text-white hover:bg-red-500 disabled:opacity-50"
          >
            <Shield className="h-4 w-4" />
            Save &amp; Apply RLS Policy
          </button>
        </div>
      </form>

      <div className="rounded-xl border border-zinc-800 bg-zinc-950 overflow-hidden">
        <div className="border-b border-zinc-800 px-5 py-3">
          <h3 className="text-sm font-semibold text-white">Active RLS Policies ({policies.length})</h3>
        </div>
        <div className="divide-y divide-zinc-800/80">
          {policies.length === 0 ? (
            <div className="px-5 py-6 text-sm text-zinc-400">
              No RLS policies defined yet. Add a policy above to enforce per-user row security.
            </div>
          ) : (
            policies.map((p) => (
              <div key={p.id} className="px-5 py-3.5 flex items-start justify-between gap-4">
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-sm font-semibold text-white font-mono">
                      {p.schema_name}.{p.table_name}
                    </span>
                    <span className="rounded bg-red-600/20 border border-red-500/40 px-2 py-0.5 text-[11px] font-mono text-red-300">
                      {p.command}
                    </span>
                    <span className="text-xs text-zinc-300 font-mono">{p.policy_name}</span>
                  </div>
                  <div className="text-xs font-mono text-zinc-400">
                    USING ({p.using_expr || "true"}) • roles: {p.roles.join(", ")}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => handleDelete(p.id)}
                  className="shrink-0 inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-black px-2.5 py-1.5 text-xs text-zinc-300 hover:border-red-500/50 hover:text-red-400"
                >
                  <Trash2 className="h-3.5 w-3.5" /> Delete
                </button>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
