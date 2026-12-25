"use client";

import { useCallback, useEffect, useState } from "react";
import { useConsole } from "@/components/ConsoleProvider";
import {
  getAIGatewayConfig,
  getAIGatewayStats,
  listVectorCollections,
  type AIGatewayConfig,
  type AIGatewayStats,
  type AIRange,
  type AIVectorCollection,
} from "@/lib/ai-gateway-api";
import { AIGatewayOverview } from "@/components/ai/AIGatewayOverview";
import { AIGatewayConfigPanel } from "@/components/ai/AIGatewayConfigPanel";
import { AIPlaygroundPanel } from "@/components/ai/AIPlaygroundPanel";
import { PgVectorStudioPanel } from "@/components/ai/PgVectorStudioPanel";

type Tab = "overview" | "playground" | "pgvector" | "config";

export default function AIGatewayPage() {
  const { activeProject, demoMode } = useConsole();
  const [tab, setTab] = useState<Tab>("overview");
  const [range, setRange] = useState<AIRange>("7d");
  const [config, setConfig] = useState<AIGatewayConfig | null>(null);
  const [stats, setStats] = useState<AIGatewayStats | null>(null);
  const [collections, setCollections] = useState<AIVectorCollection[]>([]);
  const [loading, setLoading] = useState(false);

  const projectId = activeProject?.id || "";

  const loadAll = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    try {
      const [cfg, st, cols] = await Promise.all([
        getAIGatewayConfig(projectId, demoMode),
        getAIGatewayStats(projectId, range, demoMode),
        listVectorCollections(projectId, demoMode),
      ]);
      setConfig(cfg);
      setStats(st);
      setCollections(cols);
    } catch {
      // keep existing UI state on transient error
    } finally {
      setLoading(false);
    }
  }, [projectId, range, demoMode]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  if (!projectId) {
    return (
      <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-6 text-sm text-zinc-400">
        Select or create a project to configure your AI Edge Gateway and pgvector Studio.
      </div>
    );
  }

  return (
    <div className="space-y-6" data-testid="ai-gateway-page">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <span className="inline-flex items-center rounded-full border border-red-500/40 bg-red-600/10 px-2.5 py-0.5 text-[11px] font-semibold text-red-400">
            AI Edge Gateway &amp; pgvector Studio
          </span>
          <h1 className="mt-2 text-2xl font-bold tracking-tight text-white">
            Unified LLM Proxy, Semantic Cache &amp; Vector Search
          </h1>
          <p className="mt-1 text-sm text-zinc-400">
            Route OpenAI-compatible traffic across xAI, OpenAI, Anthropic, and Gemini with Redis semantic caching,
            hard monthly spend caps, and built-in Postgres <code className="text-zinc-200">pgvector</code> search.
          </p>
        </div>
      </div>

      {/* Tabs */}
      <div className="flex flex-wrap gap-2 border-b border-zinc-800 pb-3">
        {(
          [
            { id: "overview", label: "Telemetry & Spend" },
            { id: "playground", label: "AI Playground" },
            { id: "pgvector", label: "pgvector Studio" },
            { id: "config", label: "Routing & Guardrails" },
          ] as { id: Tab; label: string }[]
        ).map((t) => (
          <button
            key={t.id}
            type="button"
            data-testid={`ai-tab-${t.id}`}
            onClick={() => setTab(t.id)}
            className={`rounded-lg px-3.5 py-2 text-xs font-semibold transition ${
              tab === t.id
                ? "bg-red-600 text-white"
                : "border border-zinc-800 bg-zinc-950 text-zinc-400 hover:border-zinc-700 hover:text-white"
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <AIGatewayOverview
          stats={stats}
          range={range}
          onRangeChange={setRange}
          onRefresh={loadAll}
          loading={loading}
        />
      )}

      {tab === "playground" && (
        <AIPlaygroundPanel
          projectId={projectId}
          defaultProvider={config?.default_provider || "xai"}
          defaultModel={config?.default_model || "grok-3-mini"}
          demoMode={demoMode}
          onComplete={loadAll}
        />
      )}

      {tab === "pgvector" && (
        <PgVectorStudioPanel
          projectId={projectId}
          collections={collections}
          demoMode={demoMode}
          onRefresh={loadAll}
        />
      )}

      {tab === "config" && (
        <AIGatewayConfigPanel
          projectId={projectId}
          config={config}
          demoMode={demoMode}
          onSaved={(cfg) => {
            setConfig(cfg);
            loadAll();
          }}
        />
      )}
    </div>
  );
}
