"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Inbox, Mail } from "lucide-react";
import { useConsole } from "@/components/ConsoleProvider";
import {
  messagingApi,
  type EmailDelivery,
  type EmailTemplate,
  type JobQueue,
  type QueuesSummary,
} from "@/lib/messaging-api";
import { QueuesPanel } from "@/components/messaging/QueuesPanel";
import { EmailStudioPanel } from "@/components/messaging/EmailStudioPanel";

export default function QueuesAndEmailPage() {
  const { activeProject } = useConsole();
  const projectId = activeProject?.id || "";

  const [tab, setTab] = useState<"queues" | "emails">("queues");
  const [queues, setQueues] = useState<JobQueue[]>([]);
  const [summary, setSummary] = useState<QueuesSummary>({
    total_queues: 0,
    queued: 0,
    succeeded: 0,
    dead_letter: 0,
  });
  const [templates, setTemplates] = useState<EmailTemplate[]>([]);
  const [deliveries, setDeliveries] = useState<EmailDelivery[]>([]);
  const [loading, setLoading] = useState(true);

  const refreshAll = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    try {
      const [qRes, tRes, dRes] = await Promise.all([
        messagingApi.listQueues(projectId),
        messagingApi.listEmailTemplates(projectId),
        messagingApi.listEmailDeliveries(projectId),
      ]);
      setQueues(qRes.queues || []);
      setSummary(qRes.summary || { total_queues: 0, queued: 0, succeeded: 0, dead_letter: 0 });
      setTemplates(tRes.templates || []);
      setDeliveries(dRes.deliveries || []);
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  return (
    <div data-testid="queues-page" className="mx-auto max-w-6xl space-y-6 pb-12">
      <div className="flex flex-wrap items-start justify-between gap-4 border-b border-white/10 pb-5">
        <div>
          <span className="inline-flex items-center gap-1.5 rounded-full border border-red-500/40 bg-red-600/15 px-2.5 py-0.5 text-[11px] font-semibold uppercase tracking-wider text-red-300">
            PopDeploy Messaging
          </span>
          <h1 className="mt-2 text-2xl font-bold tracking-tight text-white">
            Durable Queues & Transactional Email Studio
          </h1>
          <p className="mt-1 text-sm text-zinc-400">
            Replace Upstash QStash, Inngest, and external email dashboards with HMAC-signed background queues,
            1-click Dead-Letter Queue (DLQ) replay, and reusable {"{{variable}}"} email templates via{" "}
            <code className="text-zinc-200">@popdeploy/sdk</code>.
          </p>
        </div>
      </div>

      {/* KPI Strip */}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4">
          <div className="text-xs text-zinc-400">Active Queues</div>
          <div className="mt-1 text-2xl font-bold text-white">{summary.total_queues}</div>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4">
          <div className="text-xs text-zinc-400">Jobs Succeeded</div>
          <div className="mt-1 text-2xl font-bold text-emerald-400">{summary.succeeded}</div>
        </div>
        <div className="rounded-xl border border-red-500/30 bg-[#0b0b0e] p-4">
          <div className="text-xs text-zinc-400">Dead-Letter Queue (DLQ)</div>
          <div className="mt-1 text-2xl font-bold text-red-400">{summary.dead_letter}</div>
        </div>
        <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4">
          <div className="text-xs text-zinc-400">Emails Logged / Sent</div>
          <div className="mt-1 text-2xl font-bold text-white">{deliveries.length}</div>
        </div>
      </div>

      {/* Tabs */}
      <div className="flex gap-2 border-b border-white/10 pb-3">
        <button
          type="button"
          data-testid="messaging-tab-queues"
          onClick={() => setTab("queues")}
          className={`inline-flex items-center gap-2 rounded-lg px-4 py-2 text-xs font-semibold transition ${
            tab === "queues"
              ? "bg-red-600 text-white"
              : "border border-white/10 bg-[#0b0b0e] text-zinc-300 hover:bg-white/5"
          }`}
        >
          <Inbox className="h-3.5 w-3.5" /> Durable Queues & DLQ ({queues.length})
        </button>
        <button
          type="button"
          data-testid="messaging-tab-emails"
          onClick={() => setTab("emails")}
          className={`inline-flex items-center gap-2 rounded-lg px-4 py-2 text-xs font-semibold transition ${
            tab === "emails"
              ? "bg-red-600 text-white"
              : "border border-white/10 bg-[#0b0b0e] text-zinc-300 hover:bg-white/5"
          }`}
        >
          <Mail className="h-3.5 w-3.5" /> Transactional Email Studio ({templates.length})
        </button>
      </div>

      {!projectId ? (
        <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-6 text-sm text-zinc-400">
          Select a project in the top bar to manage durable queues and email templates.
        </div>
      ) : loading && queues.length === 0 && templates.length === 0 ? (
        <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-6 text-sm text-zinc-400">
          Loading PopDeploy Messaging...
        </div>
      ) : tab === "queues" ? (
        <QueuesPanel projectId={projectId} queues={queues} onRefresh={refreshAll} />
      ) : (
        <EmailStudioPanel
          projectId={projectId}
          templates={templates}
          deliveries={deliveries}
          onRefresh={refreshAll}
        />
      )}
    </div>
  );
}
