"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Clock, Database, Sparkles, Webhook } from "lucide-react";
import type { CronJob, DBEventWebhook } from "@eco/shared-types";
import { useConsole } from "@/components/ConsoleProvider";
import { automationApi } from "@/lib/automation-api";
import { CronJobsTab } from "@/components/automation/CronJobsTab";
import { DBWebhooksTab } from "@/components/automation/DBWebhooksTab";

type TabId = "crons" | "webhooks";

export default function AutomationPage() {
  const { activeProject } = useConsole();
  const [tab, setTab] = useState<TabId>("crons");
  const [crons, setCrons] = useState<CronJob[]>([]);
  const [webhooks, setWebhooks] = useState<DBEventWebhook[]>([]);
  const [loading, setLoading] = useState(true);

  const projectId = activeProject?.id || "";

  const refreshAll = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    try {
      const [c, w] = await Promise.all([
        automationApi.listCrons(projectId),
        automationApi.listDBWebhooks(projectId),
      ]);
      setCrons(c);
      setWebhooks(w);
    } catch {
      // keep existing state on transient error
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  const totalDeliveries = webhooks.reduce((acc, w) => acc + (w.total_deliveries || 0), 0);
  const activeCrons = crons.filter((c) => c.enabled).length;

  return (
    <div className="space-y-6" data-testid="automation-page">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="inline-flex items-center gap-1.5 rounded-full border border-red-500/35 bg-red-600/10 px-2.5 py-0.5 text-[11px] font-semibold text-red-300">
            <Sparkles className="h-3 w-3" /> Native Edge Automation
          </div>
          <h1 className="mt-2 text-2xl font-bold tracking-tight text-white">
            Cron Workers &amp; DB Event Webhooks
          </h1>
          <p className="mt-1 text-sm text-zinc-400">
            Replace external cron runners, <code className="text-zinc-200">pg_cron</code>, and Upstash QStash with HMAC-signed Edge schedules and real-time Postgres table triggers.
          </p>
        </div>

        <div className="grid grid-cols-3 gap-2.5 text-center">
          <div className="rounded-xl border border-white/10 bg-[#0a0a0c] px-4 py-2.5">
            <div className="text-lg font-bold text-white">{activeCrons}</div>
            <div className="text-[11px] text-zinc-400">Active Crons</div>
          </div>
          <div className="rounded-xl border border-white/10 bg-[#0a0a0c] px-4 py-2.5">
            <div className="text-lg font-bold text-white">{webhooks.length}</div>
            <div className="text-[11px] text-zinc-400">DB Triggers</div>
          </div>
          <div className="rounded-xl border border-white/10 bg-[#0a0a0c] px-4 py-2.5">
            <div className="text-lg font-bold text-red-400">{totalDeliveries}</div>
            <div className="text-[11px] text-zinc-400">Events Sent</div>
          </div>
        </div>
      </div>

      <div className="flex flex-wrap gap-2 border-b border-white/10 pb-3">
        <button
          type="button"
          data-testid="tab-crons"
          onClick={() => setTab("crons")}
          className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-semibold transition ${
            tab === "crons"
              ? "bg-red-600 text-white"
              : "border border-white/10 bg-[#0a0a0c] text-zinc-300 hover:border-white/25"
          }`}
        >
          <Clock className="h-3.5 w-3.5" /> Scheduled Cron Workers ({crons.length})
        </button>
        <button
          type="button"
          data-testid="tab-db-webhooks"
          onClick={() => setTab("webhooks")}
          className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-semibold transition ${
            tab === "webhooks"
              ? "bg-red-600 text-white"
              : "border border-white/10 bg-[#0a0a0c] text-zinc-300 hover:border-white/25"
          }`}
        >
          <Webhook className="h-3.5 w-3.5" /> Database Event Webhooks ({webhooks.length})
        </button>
      </div>

      {!projectId ? (
        <div className="rounded-2xl border border-white/10 bg-[#0a0a0c] p-8 text-center text-sm text-zinc-400">
          Select or create a project in the top bar to manage Cron Workers and Database Event Webhooks.
        </div>
      ) : loading && crons.length === 0 && webhooks.length === 0 ? (
        <div className="rounded-2xl border border-white/10 bg-[#0a0a0c] p-8 text-center text-xs text-zinc-400">
          Loading automation schedules &amp; database triggers...
        </div>
      ) : tab === "crons" ? (
        <CronJobsTab projectId={projectId} crons={crons} onRefresh={refreshAll} />
      ) : (
        <DBWebhooksTab projectId={projectId} webhooks={webhooks} onRefresh={refreshAll} />
      )}
    </div>
  );
}
