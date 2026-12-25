"use client";

import { useState, useEffect } from "react";
import {
  getAIGatewayEndpoint,
  updateAIGatewayConfig,
  type AIGatewayConfig,
  type AIProviderName,
} from "@/lib/ai-gateway-api";

interface Props {
  projectId: string;
  config: AIGatewayConfig | null;
  demoMode: boolean;
  onSaved: (cfg: AIGatewayConfig) => void;
}

const PROVIDERS: { id: AIProviderName; label: string; defaultModel: string }[] = [
  { id: "xai", label: "xAI (Grok)", defaultModel: "grok-3-mini" },
  { id: "openai", label: "OpenAI", defaultModel: "gpt-4o-mini" },
  { id: "anthropic", label: "Anthropic (Claude)", defaultModel: "claude-3-5-haiku-latest" },
  { id: "gemini", label: "Google Gemini", defaultModel: "gemini-2.5-flash" },
];

export function AIGatewayConfigPanel({ projectId, config, demoMode, onSaved }: Props) {
  const [defaultProvider, setDefaultProvider] = useState("xai");
  const [defaultModel, setDefaultModel] = useState("grok-3-mini");
  const [fallbacks, setFallbacks] = useState<string[]>(["openai", "anthropic"]);
  const [cacheEnabled, setCacheEnabled] = useState(true);
  const [cacheTTL, setCacheTTL] = useState(3600);
  const [monthlyBudget, setMonthlyBudget] = useState(25);
  const [rateLimitRPM, setRateLimitRPM] = useState(60);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!config) return;
    setDefaultProvider(config.default_provider || "xai");
    setDefaultModel(config.default_model || "grok-3-mini");
    setFallbacks(config.fallback_providers || []);
    setCacheEnabled(config.cache_enabled);
    setCacheTTL(config.cache_ttl_seconds || 3600);
    setMonthlyBudget(config.monthly_budget_usd ?? 25);
    setRateLimitRPM(config.rate_limit_rpm || 60);
  }, [config]);

  const toggleFallback = (id: string) => {
    setFallbacks((prev) => (prev.includes(id) ? prev.filter((p) => p !== id) : [...prev, id]));
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setNotice(null);
    try {
      const saved = await updateAIGatewayConfig(
        projectId,
        {
          enabled: true,
          default_provider: defaultProvider,
          default_model: defaultModel,
          fallback_providers: fallbacks.filter((p) => p !== defaultProvider),
          cache_enabled: cacheEnabled,
          cache_ttl_seconds: Number(cacheTTL) || 3600,
          monthly_budget_usd: Number(monthlyBudget) || 0,
          rate_limit_rpm: Number(rateLimitRPM) || 60,
        },
        demoMode
      );
      onSaved(saved);
      setNotice("Saved AI Gateway routing, semantic cache & spend cap.");
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Failed to save AI Gateway config");
    } finally {
      setSaving(false);
    }
  };

  const endpoint = getAIGatewayEndpoint(projectId);
  const sdkSnippet = `import { createClient } from "@popdeploy/sdk";

const pop = createClient("${endpoint.replace(/\/api\/v1\/ai\/.*/, "")}/api/v1/baas/${projectId}", "pk_live_...");

// OpenAI-compatible AI Edge Gateway with Semantic Cache + Fallback
const { data } = await pop.ai.chat([
  { role: "user", content: "Explain edge semantic caching." }
], { provider: "${defaultProvider}", model: "${defaultModel}" });

// Built-in pgvector Similarity Search
const matches = await pop.ai.vectors("COLLECTION_ID").search("edge caching", 5);`;

  return (
    <div className="grid gap-5 lg:grid-cols-2" data-testid="ai-config-panel">
      <form onSubmit={handleSave} className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4">
        <div>
          <h3 className="text-sm font-semibold text-white">Routing, Fallback &amp; Guardrails</h3>
          <p className="text-xs text-zinc-400">
            Configure multi-provider fallback, Redis semantic caching, and hard monthly spend caps.
          </p>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <label className="space-y-1 text-xs text-zinc-300">
            <span>Default Provider</span>
            <select
              data-testid="ai-config-provider"
              value={defaultProvider}
              onChange={(e) => {
                const next = e.target.value;
                setDefaultProvider(next);
                const found = PROVIDERS.find((p) => p.id === next);
                if (found) setDefaultModel(found.defaultModel);
              }}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
            >
              {PROVIDERS.map((p) => (
                <option key={p.id} value={p.id}>{p.label}</option>
              ))}
            </select>
          </label>
          <label className="space-y-1 text-xs text-zinc-300">
            <span>Default Model</span>
            <input
              data-testid="ai-config-model"
              value={defaultModel}
              onChange={(e) => setDefaultModel(e.target.value)}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white font-mono"
            />
          </label>
        </div>

        <div className="space-y-1.5">
          <div className="text-xs text-zinc-300">Automatic Fallback Chain</div>
          <div className="flex flex-wrap gap-2">
            {PROVIDERS.filter((p) => p.id !== defaultProvider).map((p) => (
              <button
                key={p.id}
                type="button"
                onClick={() => toggleFallback(p.id)}
                className={`rounded-lg border px-2.5 py-1 text-xs transition ${
                  fallbacks.includes(p.id)
                    ? "border-red-500 bg-red-600/20 text-red-200"
                    : "border-zinc-800 bg-black text-zinc-400 hover:text-white"
                }`}
              >
                {fallbacks.includes(p.id) ? "✓ " : "+ "}{p.label}
              </button>
            ))}
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <label className="space-y-1 text-xs text-zinc-300">
            <span>Cache TTL (sec)</span>
            <input
              type="number"
              min={30}
              max={604800}
              value={cacheTTL}
              onChange={(e) => setCacheTTL(Number(e.target.value))}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
            />
          </label>
          <label className="space-y-1 text-xs text-zinc-300">
            <span>Monthly Spend Cap ($)</span>
            <input
              data-testid="ai-config-budget"
              type="number"
              min={0}
              step="0.5"
              value={monthlyBudget}
              onChange={(e) => setMonthlyBudget(Number(e.target.value))}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
            />
          </label>
          <label className="space-y-1 text-xs text-zinc-300">
            <span>Rate Limit (RPM)</span>
            <input
              type="number"
              min={1}
              value={rateLimitRPM}
              onChange={(e) => setRateLimitRPM(Number(e.target.value))}
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
            />
          </label>
        </div>

        <label className="flex items-center gap-2 text-xs text-zinc-300">
          <input
            type="checkbox"
            checked={cacheEnabled}
            onChange={(e) => setCacheEnabled(e.target.checked)}
            className="accent-red-600"
          />
          <span>Enable Semantic Prompt Caching (SHA-256 + Redis TTL)</span>
        </label>

        {notice && (
          <div data-testid="ai-config-notice" className="rounded-lg border border-red-500/40 bg-red-950/30 px-3 py-2 text-xs text-red-200">
            {notice}
          </div>
        )}

        <button
          type="submit"
          disabled={saving}
          data-testid="ai-config-save-btn"
          className="rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
        >
          {saving ? "Saving..." : "Save AI Gateway Config"}
        </button>
      </form>

      <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h3 className="text-sm font-semibold text-white">OpenAI-Compatible Endpoint &amp; SDK</h3>
            <p className="text-xs text-zinc-400">Drop-in proxy URL for OpenAI SDKs or <code className="text-zinc-200">@popdeploy/sdk</code>.</p>
          </div>
          <button
            type="button"
            onClick={() => {
              navigator.clipboard?.writeText(sdkSnippet);
              setCopied(true);
              setTimeout(() => setCopied(false), 1800);
            }}
            className="rounded-lg border border-zinc-700 px-2.5 py-1 text-xs text-zinc-200 hover:border-red-500"
          >
            {copied ? "Copied!" : "Copy SDK"}
          </button>
        </div>

        <div className="rounded-lg border border-zinc-800 bg-black p-3 font-mono text-[11px] text-red-300 break-all">
          POST {endpoint}
        </div>

        <pre className="overflow-x-auto rounded-lg border border-zinc-800 bg-black p-3 text-[11px] leading-relaxed text-zinc-200">
          {sdkSnippet}
        </pre>
      </div>
    </div>
  );
}
