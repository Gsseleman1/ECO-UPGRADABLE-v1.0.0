"use client";

import React, { useState } from "react";
import { Database, Plus, Send, ShieldCheck, Trash2 } from "lucide-react";
import type { DBEventWebhook } from "@eco/shared-types";
import { automationApi } from "@/lib/automation-api";

const ALL_EVENTS: Array<"INSERT" | "UPDATE" | "DELETE"> = ["INSERT", "UPDATE", "DELETE"];

interface Props {
  projectId: string;
  webhooks: DBEventWebhook[];
  onRefresh: () => Promise<void>;
}

export function DBWebhooksTab({ projectId, webhooks, onRefresh }: Props) {
  const [name, setName] = useState("");
  const [tableName, setTableName] = useState("orders");
  const [targetUrl, setTargetUrl] = useState("https://example.com/api/hooks/db");
  const [events, setEvents] = useState<Array<"INSERT" | "UPDATE" | "DELETE">>(["INSERT", "UPDATE"]);
  const [submitting, setSubmitting] = useState(false);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [notice, setNotice] = useState<{ kind: "ok" | "err"; text: string } | null>(null);

  function toggleEvent(ev: "INSERT" | "UPDATE" | "DELETE") {
    setEvents((prev) =>
      prev.includes(ev) ? (prev.length > 1 ? prev.filter((e) => e !== ev) : prev) : [...prev, ev]
    );
  }

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    if (!projectId || !name.trim() || !tableName.trim() || !targetUrl.trim()) return;
    setSubmitting(true);
    setNotice(null);
    try {
      const created = await automationApi.createDBWebhook(projectId, {
        name: name.trim(),
        table_name: tableName.trim(),
        events,
        target_url: targetUrl.trim(),
      });
      setName("");
      setNotice({
        kind: "ok",
        text: `Bound "${created.name}" to table ${created.table_name} (${created.events.join(", ")}) with automatic HMAC-SHA256 signing.`,
      });
      await onRefresh();
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Failed to create webhook" });
    } finally {
      setSubmitting(false);
    }
  }

  async function handleTest(wh: DBEventWebhook) {
    setTestingId(wh.id);
    setNotice(null);
    try {
      const res = await automationApi.testDBWebhook(projectId, wh.id);
      setNotice({
        kind: res.delivery.status === "delivered" ? "ok" : "err",
        text: `Test event for "${wh.name}" -> ${res.delivery.status.toUpperCase()} (HTTP ${res.delivery.http_status}, ${res.delivery.duration_ms}ms, delivery ${res.delivery.delivery_id})`,
      });
      await onRefresh();
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Test delivery failed" });
    } finally {
      setTestingId(null);
    }
  }

  async function handleDelete(wh: DBEventWebhook) {
    setNotice(null);
    try {
      await automationApi.deleteDBWebhook(projectId, wh.id);
      await onRefresh();
    } catch (err) {
      setNotice({ kind: "err", text: err instanceof Error ? err.message : "Delete failed" });
    }
  }

  return (
    <div className="space-y-5" data-testid="db-webhooks-panel">
      {notice && (
        <div
          data-testid="db-webhook-notice"
          className={`rounded-xl border px-4 py-2.5 text-xs ${
            notice.kind === "ok"
              ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-200"
              : "border-red-500/35 bg-red-500/10 text-red-200"
          }`}
        >
          {notice.text}
        </div>
      )}

      <form
        onSubmit={handleCreate}
        className="rounded-2xl border border-white/10 bg-[#0a0a0c] p-5 space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-white">Create Database Event Webhook</h2>
            <p className="text-xs text-zinc-400">
              Automatically trigger any Edge Worker or HTTPS endpoint when rows change via Auto-REST.
            </p>
          </div>
          <div className="flex items-center gap-1.5">
            {ALL_EVENTS.map((ev) => (
              <button
                key={ev}
                type="button"
                data-testid={`db-event-toggle-${ev}`}
                onClick={() => toggleEvent(ev)}
                className={`rounded-lg border px-2.5 py-1 text-[11px] font-semibold transition ${
                  events.includes(ev)
                    ? "border-red-500/60 bg-red-600/20 text-white"
                    : "border-white/10 bg-black/60 text-zinc-400 hover:border-white/25"
                }`}
              >
                {ev}
              </button>
            ))}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <input
            data-testid="db-webhook-name-input"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Trigger name (e.g. Order Fulfiller)"
            required
            className="rounded-xl border border-white/10 bg-black/70 px-3 py-2 text-xs text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
          <input
            data-testid="db-webhook-table-input"
            value={tableName}
            onChange={(e) => setTableName(e.target.value)}
            placeholder="Table name (e.g. orders or *)"
            required
            className="rounded-xl border border-white/10 bg-black/70 px-3 py-2 font-mono text-xs text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
          <input
            data-testid="db-webhook-url-input"
            value={targetUrl}
            onChange={(e) => setTargetUrl(e.target.value)}
            placeholder="https://my-worker.popdeploy.app/hooks/db"
            required
            className="rounded-xl border border-white/10 bg-black/70 px-3 py-2 font-mono text-xs text-white placeholder-zinc-500 focus:border-red-500/60 focus:outline-none"
          />
          <button
            type="submit"
            data-testid="db-webhook-create-btn"
            disabled={submitting}
            className="inline-flex items-center justify-center gap-1.5 rounded-xl bg-red-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
          >
            <Plus className="h-3.5 w-3.5" />
            {submitting ? "Binding..." : "Add DB Trigger"}
          </button>
        </div>
      </form>

      <div className="rounded-2xl border border-white/10 bg-[#0a0a0c] overflow-hidden">
        <div className="flex items-center justify-between border-b border-white/10 px-5 py-3">
          <span className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
            Database Event Triggers ({webhooks.length})
          </span>
          <span className="inline-flex items-center gap-1 text-[11px] text-zinc-500">
            <ShieldCheck className="h-3.5 w-3.5 text-red-400" /> Signed with X-PopDeploy-Signature
          </span>
        </div>

        {webhooks.length === 0 ? (
          <div className="p-8 text-center text-xs text-zinc-500">
            No database event webhooks bound yet. Bind any Postgres table above to fan out INSERT/UPDATE/DELETE events.
          </div>
        ) : (
          <div className="divide-y divide-white/5">
            {webhooks.map((wh) => (
              <div
                key={wh.id}
                data-testid={`db-webhook-row-${wh.id}`}
                className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 hover:bg-white/[0.02]"
              >
                <div className="space-y-1 min-w-[240px]">
                  <div className="flex flex-wrap items-center gap-2">
                    <Database className="h-3.5 w-3.5 text-red-400" />
                    <span className="text-sm font-semibold text-white">{wh.name}</span>
                    <code className="rounded bg-white/5 px-1.5 py-0.5 text-[11px] text-zinc-200">
                      public.{wh.table_name}
                    </code>
                    {wh.events.map((ev) => (
                      <span
                        key={ev}
                        className="rounded bg-red-600/20 px-1.5 py-0.5 text-[10px] font-semibold text-red-300"
                      >
                        {ev}
                      </span>
                    ))}
                    <span className="rounded-full bg-white/5 px-2 py-0.5 text-[10px] text-zinc-300">
                      {wh.total_deliveries} deliveries · {wh.last_status}
                    </span>
                  </div>
                  <div className="font-mono text-[11px] text-zinc-400 truncate max-w-xl">
                    POST {wh.target_url}
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    data-testid={`db-webhook-test-${wh.id}`}
                    disabled={testingId === wh.id}
                    onClick={() => handleTest(wh)}
                    className="inline-flex items-center gap-1 rounded-lg border border-red-500/40 bg-red-600/15 px-2.5 py-1.5 text-xs font-medium text-red-200 hover:bg-red-600/25 disabled:opacity-50"
                  >
                    <Send className="h-3 w-3" />
                    {testingId === wh.id ? "Sending..." : "Send Test Event"}
                  </button>
                  <button
                    type="button"
                    data-testid={`db-webhook-delete-${wh.id}`}
                    onClick={() => handleDelete(wh)}
                    className="rounded-lg border border-white/10 bg-black/60 p-1.5 text-zinc-400 hover:border-red-500/50 hover:text-red-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
