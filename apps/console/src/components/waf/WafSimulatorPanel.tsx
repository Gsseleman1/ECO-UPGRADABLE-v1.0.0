"use client";

import { useState } from "react";
import { Play, Terminal, Zap } from "lucide-react";
import type { WafSimulateInput, WafSimulateResult } from "@/lib/waf-api";

interface Props {
  projectId: string;
  onSimulate: (input: WafSimulateInput) => Promise<WafSimulateResult>;
}

const VERDICT_STYLE: Record<string, string> = {
  blocked: "border-red-500/50 bg-red-600/20 text-red-200",
  challenged: "border-amber-500/50 bg-amber-500/20 text-amber-200",
  rate_limited: "border-orange-500/50 bg-orange-500/20 text-orange-200",
  allowed: "border-emerald-500/40 bg-emerald-500/15 text-emerald-200",
  logged: "border-zinc-500/40 bg-zinc-800 text-zinc-200",
};

export function WafSimulatorPanel({ projectId, onSimulate }: Props) {
  const [ip, setIp] = useState("198.51.100.42");
  const [country, setCountry] = useState("TZ");
  const [method, setMethod] = useState("GET");
  const [path, setPath] = useState("/admin/panel");
  const [userAgent, setUserAgent] = useState("Mozilla/5.0");
  const [burst, setBurst] = useState("1");
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<WafSimulateResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  async function handleRun(e: React.FormEvent) {
    e.preventDefault();
    setRunning(true);
    setError(null);
    try {
      const res = await onSimulate({
        ip,
        country,
        method,
        path,
        user_agent: userAgent,
        record: true,
        burst: Math.min(25, Math.max(1, Number(burst) || 1)),
      });
      setResult(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Simulation failed");
    } finally {
      setRunning(false);
    }
  }

  const sdkSnippet = `import { createClient } from "@popdeploy/sdk";

const pop = createClient("${projectId}", process.env.POPDEPLOY_SECRET_KEY!);

const { decision, headers } = await pop.waf.evaluate({
  ip: req.headers.get("cf-connecting-ip") ?? "198.51.100.42",
  country: req.headers.get("cf-ipcountry") ?? "TZ",
  method: req.method,
  path: new URL(req.url).pathname,
  userAgent: req.headers.get("user-agent") ?? "",
});

if (decision.action !== "allowed" && decision.action !== "logged") {
  return new Response(JSON.stringify(decision), { status: decision.status_code, headers });
}`;

  return (
    <div data-testid="waf-simulator-panel" className="grid gap-5 lg:grid-cols-2">
      <form onSubmit={handleRun} className="rounded-2xl border border-white/10 bg-[#09090b] p-5 space-y-4">
        <div className="flex items-center gap-2">
          <Zap className="h-4 w-4 text-red-400" />
          <h2 className="text-base font-semibold text-white">Live Edge Request Simulator</h2>
        </div>

        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            onClick={() => { setIp("198.51.100.42"); setCountry("TZ"); setPath("/admin/secrets"); setUserAgent("Mozilla/5.0"); setBurst("1"); }}
            className="rounded-md border border-white/10 bg-black px-2.5 py-1 text-[11px] text-zinc-300 hover:border-red-500/40"
          >
            Preset: /admin Path
          </button>
          <button
            type="button"
            onClick={() => { setIp("198.51.100.99"); setCountry("KP"); setPath("/"); setUserAgent("Mozilla/5.0"); setBurst("1"); }}
            className="rounded-md border border-white/10 bg-black px-2.5 py-1 text-[11px] text-zinc-300 hover:border-red-500/40"
          >
            Preset: Geo Block (KP)
          </button>
          <button
            type="button"
            onClick={() => { setIp("203.0.113.50"); setCountry("US"); setPath("/api/login"); setUserAgent("sqlmap/1.7"); setBurst("1"); }}
            className="rounded-md border border-white/10 bg-black px-2.5 py-1 text-[11px] text-zinc-300 hover:border-red-500/40"
          >
            Preset: Bad Bot (sqlmap)
          </button>
          <button
            type="button"
            onClick={() => { setIp("198.51.100.77"); setCountry("TZ"); setPath("/api/items"); setUserAgent("Mozilla/5.0"); setBurst("6"); }}
            className="rounded-md border border-white/10 bg-black px-2.5 py-1 text-[11px] text-zinc-300 hover:border-red-500/40"
          >
            Preset: 6x Burst (429)
          </button>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label className="text-[11px] text-zinc-400">Client IP</label>
            <input
              data-testid="waf-sim-ip-input"
              value={ip}
              onChange={(e) => setIp(e.target.value)}
              className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white font-mono focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="space-y-1">
            <label className="text-[11px] text-zinc-400">Country (ISO-2)</label>
            <input
              data-testid="waf-sim-country-input"
              value={country}
              onChange={(e) => setCountry(e.target.value)}
              className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white font-mono focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="space-y-1">
            <label className="text-[11px] text-zinc-400">HTTP Method</label>
            <select
              data-testid="waf-sim-method-select"
              value={method}
              onChange={(e) => setMethod(e.target.value)}
              className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
            >
              <option value="GET">GET</option>
              <option value="POST">POST</option>
              <option value="PUT">PUT</option>
              <option value="DELETE">DELETE</option>
            </select>
          </div>
          <div className="space-y-1">
            <label className="text-[11px] text-zinc-400">Burst Count (1–25)</label>
            <input
              type="number"
              min={1}
              max={25}
              data-testid="waf-sim-burst-input"
              value={burst}
              onChange={(e) => setBurst(e.target.value)}
              className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white font-mono focus:border-red-500 focus:outline-none"
            />
          </div>
        </div>

        <div className="space-y-1">
          <label className="text-[11px] text-zinc-400">Request Path</label>
          <input
            data-testid="waf-sim-path-input"
            value={path}
            onChange={(e) => setPath(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white font-mono focus:border-red-500 focus:outline-none"
          />
        </div>

        <div className="space-y-1">
          <label className="text-[11px] text-zinc-400">User-Agent</label>
          <input
            data-testid="waf-sim-ua-input"
            value={userAgent}
            onChange={(e) => setUserAgent(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-xs text-white font-mono focus:border-red-500 focus:outline-none"
          />
        </div>

        {error && <p className="text-xs text-red-400">{error}</p>}

        <button
          type="submit"
          disabled={running}
          data-testid="waf-run-sim-btn"
          className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-[#E11D48] px-4 py-2.5 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
        >
          <Play className="h-3.5 w-3.5" />
          {running ? "Evaluating at Edge..." : "Run Edge WAF Simulation"}
        </button>

        {result && (
          <div data-testid="waf-sim-result" className="rounded-xl border border-white/10 bg-black p-4 space-y-2.5">
            <div className="flex items-center justify-between">
              <span
                data-testid="waf-sim-verdict"
                className={`rounded-full border px-2.5 py-0.5 text-xs font-bold uppercase ${VERDICT_STYLE[result.decision.action] || ""}`}
              >
                {result.decision.action}
              </span>
              <span className="font-mono text-xs text-zinc-400">
                HTTP {result.decision.status_code} · {result.decision.latency_ms}ms
              </span>
            </div>
            <div className="text-xs text-white">{result.decision.reason}</div>
            <div className="font-mono text-[11px] text-zinc-400">
              Rule: {result.decision.rule_name || "default"} · Remaining: {result.decision.rate_limit.remaining}/{result.decision.rate_limit.limit}
              {result.decision.would_have_action ? ` · Monitor would have: ${result.decision.would_have_action}` : ""}
            </div>
          </div>
        )}
      </form>

      <div className="rounded-2xl border border-white/10 bg-[#09090b] p-5 space-y-3">
        <div className="flex items-center gap-2">
          <Terminal className="h-4 w-4 text-red-400" />
          <h3 className="text-sm font-semibold text-white">@popdeploy/sdk — Edge WAF Middleware</h3>
        </div>
        <p className="text-xs text-zinc-400">
          Every deployed PopDeploy Edge Router Worker automatically enforces your WAF manifest at <code className="text-zinc-200">/_popdeploy/waf</code>. You can also call <code className="text-zinc-200">pop.waf.evaluate()</code> inside custom API routes or middleware:
        </p>
        <pre className="overflow-x-auto rounded-xl border border-white/10 bg-black p-3.5 text-[11px] leading-relaxed text-zinc-200">
          <code>{sdkSnippet}</code>
        </pre>
      </div>
    </div>
  );
}
