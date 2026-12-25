"use client";

import { useEffect, useState } from "react";
import { Shield, Save, CheckCircle2, AlertTriangle } from "lucide-react";
import type { WafMode, WafPolicy } from "@/lib/waf-api";

interface Props {
  policy: WafPolicy;
  saving: boolean;
  onSave: (patch: Partial<WafPolicy>) => Promise<void>;
}

export function WafPolicyPanel({ policy, saving, onSave }: Props) {
  const [enabled, setEnabled] = useState(policy.enabled);
  const [mode, setMode] = useState<WafMode>(policy.mode);
  const [rateReqs, setRateReqs] = useState(String(policy.rate_limit_requests));
  const [rateWin, setRateWin] = useState(String(policy.rate_limit_window_seconds));
  const [turnstile, setTurnstile] = useState(policy.turnstile_challenge_enabled);
  const [blockBots, setBlockBots] = useState(policy.block_known_bots);
  const [countries, setCountries] = useState(policy.blocked_countries.join(", "));
  const [blockedIPs, setBlockedIPs] = useState(policy.blocked_ips.join(", "));
  const [allowedIPs, setAllowedIPs] = useState(policy.allowed_ips.join(", "));
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setEnabled(policy.enabled);
    setMode(policy.mode);
    setRateReqs(String(policy.rate_limit_requests));
    setRateWin(String(policy.rate_limit_window_seconds));
    setTurnstile(policy.turnstile_challenge_enabled);
    setBlockBots(policy.block_known_bots);
    setCountries(policy.blocked_countries.join(", "));
    setBlockedIPs(policy.blocked_ips.join(", "));
    setAllowedIPs(policy.allowed_ips.join(", "));
  }, [policy]);

  const parseCSV = (raw: string, upper = false) =>
    raw
      .split(",")
      .map((s) => (upper ? s.trim().toUpperCase() : s.trim()))
      .filter(Boolean);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setNotice(null);
    setError(null);
    try {
      await onSave({
        enabled,
        mode,
        rate_limit_requests: Math.max(1, Number(rateReqs) || 120),
        rate_limit_window_seconds: Math.max(1, Number(rateWin) || 60),
        turnstile_challenge_enabled: turnstile,
        block_known_bots: blockBots,
        blocked_countries: parseCSV(countries, true),
        blocked_ips: parseCSV(blockedIPs, false),
        allowed_ips: parseCSV(allowedIPs, false),
      });
      setNotice("Edge WAF policy saved and propagated to Edge Router Workers.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save policy");
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      data-testid="waf-policy-panel"
      className="rounded-2xl border border-white/10 bg-[#09090b] p-5 space-y-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl border border-red-500/40 bg-red-600/15 text-red-400">
            <Shield className="h-4 w-4" />
          </div>
          <div>
            <h2 className="text-base font-semibold text-white">Edge WAF &amp; Geo/Bot Shield Policy</h2>
            <p className="text-xs text-zinc-400">
              Enforced at the Edge before serving assets or API routes. Switch to Monitor mode to test rules without blocking traffic.
            </p>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <label className="inline-flex items-center gap-2 rounded-lg border border-white/10 bg-black px-3 py-1.5 text-xs text-zinc-200 cursor-pointer">
            <input
              type="checkbox"
              data-testid="waf-enabled-toggle"
              checked={enabled}
              onChange={(e) => setEnabled(e.target.checked)}
              className="accent-red-600"
            />
            WAF Enabled
          </label>
          <select
            data-testid="waf-mode-select"
            value={mode}
            onChange={(e) => setMode(e.target.value as WafMode)}
            className="rounded-lg border border-white/10 bg-black px-3 py-1.5 text-xs text-white focus:border-red-500 focus:outline-none"
          >
            <option value="enforce">Mode: Enforce (Block / 429)</option>
            <option value="monitor">Mode: Monitor (Log Only)</option>
          </select>
        </div>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="space-y-1.5">
          <label className="text-xs font-medium text-zinc-300">Sliding-Window Rate Limit (Requests)</label>
          <input
            type="number"
            min={1}
            max={100000}
            data-testid="waf-rate-requests-input"
            value={rateReqs}
            onChange={(e) => setRateReqs(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          />
        </div>
        <div className="space-y-1.5">
          <label className="text-xs font-medium text-zinc-300">Sliding Window Duration (Seconds)</label>
          <input
            type="number"
            min={1}
            max={3600}
            data-testid="waf-rate-window-input"
            value={rateWin}
            onChange={(e) => setRateWin(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          />
        </div>
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <label className="flex items-start gap-2.5 rounded-xl border border-white/10 bg-black/60 p-3 cursor-pointer">
          <input
            type="checkbox"
            data-testid="waf-block-bots-toggle"
            checked={blockBots}
            onChange={(e) => setBlockBots(e.target.checked)}
            className="mt-0.5 accent-red-600"
          />
          <div>
            <div className="text-xs font-semibold text-white">Known Bad-Bot Shield</div>
            <div className="text-[11px] text-zinc-400">
              Blocks automated vulnerability scanners and scrapers (sqlmap, nikto, scrapy, masscan, headless probes).
            </div>
          </div>
        </label>
        <label className="flex items-start gap-2.5 rounded-xl border border-white/10 bg-black/60 p-3 cursor-pointer">
          <input
            type="checkbox"
            data-testid="waf-turnstile-toggle"
            checked={turnstile}
            onChange={(e) => setTurnstile(e.target.checked)}
            className="mt-0.5 accent-red-600"
          />
          <div>
            <div className="text-xs font-semibold text-white">Cloudflare Turnstile Challenge</div>
            <div className="text-[11px] text-zinc-400">
              Issue a managed Turnstile challenge instead of hard-blocking suspected bot signatures.
            </div>
          </div>
        </label>
      </div>

      <div className="grid gap-4 md:grid-cols-3">
        <div className="space-y-1.5">
          <label className="text-xs font-medium text-zinc-300">Blocked Countries (ISO-2 CSV)</label>
          <input
            type="text"
            placeholder="e.g. KP, IR"
            data-testid="waf-blocked-countries-input"
            value={countries}
            onChange={(e) => setCountries(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-sm text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
          />
        </div>
        <div className="space-y-1.5">
          <label className="text-xs font-medium text-zinc-300">Blocked IPs / CIDRs (CSV)</label>
          <input
            type="text"
            placeholder="e.g. 203.0.113.0/24"
            data-testid="waf-blocked-ips-input"
            value={blockedIPs}
            onChange={(e) => setBlockedIPs(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-sm text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
          />
        </div>
        <div className="space-y-1.5">
          <label className="text-xs font-medium text-zinc-300">Allowed IPs / CIDRs (Override)</label>
          <input
            type="text"
            placeholder="e.g. 203.0.113.10"
            data-testid="waf-allowed-ips-input"
            value={allowedIPs}
            onChange={(e) => setAllowedIPs(e.target.value)}
            className="w-full rounded-lg border border-white/10 bg-black px-3 py-2 text-sm text-white placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
          />
        </div>
      </div>

      {notice && (
        <div data-testid="waf-policy-notice" className="flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300">
          <CheckCircle2 className="h-4 w-4 shrink-0" />
          {notice}
        </div>
      )}
      {error && (
        <div className="flex items-center gap-2 rounded-lg border border-red-500/40 bg-red-600/15 px-3 py-2 text-xs text-red-300">
          <AlertTriangle className="h-4 w-4 shrink-0" />
          {error}
        </div>
      )}

      <div className="flex justify-end">
        <button
          type="submit"
          disabled={saving}
          data-testid="waf-save-policy-btn"
          className="inline-flex items-center gap-2 rounded-lg bg-[#E11D48] px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500 disabled:opacity-50"
        >
          <Save className="h-3.5 w-3.5" />
          {saving ? "Saving Policy..." : "Save WAF Policy"}
        </button>
      </div>
    </form>
  );
}
