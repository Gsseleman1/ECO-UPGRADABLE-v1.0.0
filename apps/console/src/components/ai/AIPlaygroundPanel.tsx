"use client";

import { useState } from "react";
import { runAIChatPlayground, type AIChatCompletionResult } from "@/lib/ai-gateway-api";

interface Props {
  projectId: string;
  defaultProvider: string;
  defaultModel: string;
  demoMode: boolean;
  onComplete: () => void;
}

export function AIPlaygroundPanel({ projectId, defaultProvider, defaultModel, demoMode, onComplete }: Props) {
  const [prompt, setPrompt] = useState("Explain how PopDeploy AI Edge Gateway cuts LLM bills with semantic caching.");
  const [bypassCache, setBypassCache] = useState(false);
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<AIChatCompletionResult | null>(null);
  const [history, setHistory] = useState<{ cacheHit: boolean; cost: number; latency: number; provider: string }[]>([]);
  const [error, setError] = useState<string | null>(null);

  const handleRun = async () => {
    if (!prompt.trim()) return;
    setRunning(true);
    setError(null);
    try {
      const res = await runAIChatPlayground(
        projectId,
        { provider: defaultProvider, model: defaultModel, prompt, bypass_cache: bypassCache },
        demoMode
      );
      setResult(res);
      setHistory((prev) => [
        {
          cacheHit: res.popdeploy.cache_hit,
          cost: res.popdeploy.cost_usd,
          latency: res.popdeploy.latency_ms,
          provider: res.popdeploy.provider,
        },
        ...prev.slice(0, 5),
      ]);
      onComplete();
    } catch (err) {
      setError(err instanceof Error ? err.message : "AI request failed");
    } finally {
      setRunning(false);
    }
  };

  return (
    <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4" data-testid="ai-playground-panel">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold text-white">Live Semantic Cache Playground</h3>
          <p className="text-xs text-zinc-400">
            Run the same prompt twice to see <span className="text-white font-medium">Cache MISS</span> turn into{" "}
            <span className="text-red-400 font-medium">Cache HIT ($0.00, ~1 ms)</span>.
          </p>
        </div>
        <span className="rounded-md border border-zinc-800 bg-black px-2.5 py-1 font-mono text-[11px] text-zinc-300">
          {defaultProvider} / {defaultModel}
        </span>
      </div>

      <textarea
        data-testid="ai-playground-prompt"
        rows={3}
        value={prompt}
        onChange={(e) => setPrompt(e.target.value)}
        placeholder="Enter a prompt to test OpenAI-compatible AI Edge Gateway..."
        className="w-full rounded-lg border border-zinc-800 bg-black p-3 text-xs text-white focus:border-red-500 focus:outline-none"
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <label className="flex items-center gap-2 text-xs text-zinc-400">
          <input
            type="checkbox"
            checked={bypassCache}
            onChange={(e) => setBypassCache(e.target.checked)}
            className="accent-red-600"
          />
          <span>Bypass Semantic Cache</span>
        </label>
        <button
          type="button"
          onClick={handleRun}
          disabled={running}
          data-testid="ai-playground-run-btn"
          className="rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
        >
          {running ? "Running..." : "Send Prompt via AI Gateway"}
        </button>
      </div>

      {error && (
        <div className="rounded-lg border border-red-500/40 bg-red-950/30 p-3 text-xs text-red-200">{error}</div>
      )}

      {result && (
        <div data-testid="ai-playground-result" className="rounded-lg border border-zinc-800 bg-black p-4 space-y-3">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span
              data-testid="ai-playground-cache-badge"
              className={`rounded px-2 py-0.5 font-semibold ${
                result.popdeploy.cache_hit
                  ? "border border-red-500/50 bg-red-600/20 text-red-300"
                  : "border border-zinc-700 bg-zinc-900 text-zinc-200"
              }`}
            >
              {result.popdeploy.cache_hit ? "CACHE HIT" : "CACHE MISS"}
            </span>
            <span className="font-mono text-zinc-400">Provider: {result.popdeploy.provider}</span>
            <span className="font-mono text-zinc-400">Cost: ${result.popdeploy.cost_usd.toFixed(6)}</span>
            <span className="font-mono text-zinc-400">Latency: {result.popdeploy.latency_ms} ms</span>
            <span className="font-mono text-zinc-400">Tokens: {result.usage.total_tokens}</span>
          </div>
          <p className="text-xs leading-relaxed text-zinc-200">{result.choices[0]?.message?.content}</p>
        </div>
      )}

      {history.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 pt-1 text-[11px] text-zinc-400">
          <span>Recent runs:</span>
          {history.map((h, i) => (
            <span key={i} className="rounded border border-zinc-800 bg-black px-2 py-0.5 font-mono">
              {h.cacheHit ? "HIT" : "MISS"} · ${h.cost.toFixed(5)} · {h.latency}ms
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
