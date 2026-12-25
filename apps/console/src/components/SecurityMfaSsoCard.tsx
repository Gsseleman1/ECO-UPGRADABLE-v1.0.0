"use client";

import { useCallback, useEffect, useState } from "react";
import type { MFAEnrollResponse, MFAStatus, OrgSSOConfig, SSOAuthorizeResponse } from "@eco/shared-types";
import { ShieldCheck, Lock, Copy, Check, KeyRound, Globe } from "lucide-react";
import { apiClient } from "@/lib/api";
import { ActionButton, StatusPill, ErrorBanner } from "./ui";
import { QrCodeSvg } from "./QrCodeSvg";
import { useConsole } from "./ConsoleProvider";

export function SecurityMfaSsoCard({ orgId }: { orgId: string }) {
  const { notify } = useConsole();

  // MFA state
  const [mfa, setMfa] = useState<MFAStatus | null>(null);
  const [enrollData, setEnrollData] = useState<MFAEnrollResponse | null>(null);
  const [verifyCode, setVerifyCode] = useState("");
  const [disableCode, setDisableCode] = useState("");
  const [regenCode, setRegenCode] = useState("");
  const [regeneratedCodes, setRegeneratedCodes] = useState<string[] | null>(null);
  const [mfaBusy, setMfaBusy] = useState(false);
  const [copiedUri, setCopiedUri] = useState(false);

  // Org SSO state
  const [sso, setSso] = useState<OrgSSOConfig | null>(null);
  const [provider, setProvider] = useState<"oidc" | "saml">("oidc");
  const [issuerUrl, setIssuerUrl] = useState("");
  const [clientId, setClientId] = useState("");
  const [clientSecret, setClientSecret] = useState("");
  const [domainsText, setDomainsText] = useState("");
  const [enabled, setEnabled] = useState(false);
  const [enforced, setEnforced] = useState(false);
  const [ssoBusy, setSsoBusy] = useState(false);
  const [authPreview, setAuthPreview] = useState<SSOAuthorizeResponse | null>(null);

  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setError(null);
    try {
      const [mRes, sRes] = await Promise.all([
        apiClient.getMFAStatus(),
        orgId ? apiClient.getOrgSSO(orgId) : Promise.resolve(null),
      ]);
      setMfa(mRes);
      if (sRes) {
        setSso(sRes);
        if (sRes.provider) setProvider(sRes.provider);
        setIssuerUrl(sRes.issuer_url || "");
        setClientId(sRes.client_id || "");
        setDomainsText((sRes.sso_domains || []).join(", "));
        setEnabled(!!sRes.enabled);
        setEnforced(!!sRes.enforced);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load MFA/SSO settings");
    }
  }, [orgId]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleEnroll = async () => {
    setMfaBusy(true);
    try {
      const res = await apiClient.enrollMFA();
      setEnrollData(res);
      notify("MFA enrollment started — scan or copy the secret and verify with a 6-digit code.", "success");
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to enroll MFA", "error");
    } finally {
      setMfaBusy(false);
    }
  };

  const handleVerify = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!verifyCode.trim()) return;
    setMfaBusy(true);
    try {
      await apiClient.verifyMFA(verifyCode.trim());
      setVerifyCode("");
      setEnrollData(null);
      notify("TOTP MFA verified and enabled!", "success");
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Invalid MFA code", "error");
    } finally {
      setMfaBusy(false);
    }
  };

  const handleRegenerateCodes = async (e: React.FormEvent) => {
    e.preventDefault();
    setMfaBusy(true);
    try {
      const res = await apiClient.regenerateMFARecoveryCodes(regenCode.trim());
      setRegeneratedCodes(res.recovery_codes);
      setRegenCode("");
      notify("Generated 8 fresh recovery codes — save them now", "success");
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to regenerate recovery codes", "error");
    } finally {
      setMfaBusy(false);
    }
  };

  const handleDisable = async (e: React.FormEvent) => {
    e.preventDefault();
    setMfaBusy(true);
    try {
      await apiClient.disableMFA(disableCode.trim() || undefined);
      setDisableCode("");
      setEnrollData(null);
      notify("TOTP MFA disabled", "success");
      await load();
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to disable MFA", "error");
    } finally {
      setMfaBusy(false);
    }
  };

  const copyOtpUri = async () => {
    if (!enrollData) return;
    try {
      await navigator.clipboard.writeText(enrollData.otpauth_uri);
      setCopiedUri(true);
      notify("otpauth:// URI copied", "success");
      setTimeout(() => setCopiedUri(false), 1800);
    } catch {
      notify("Clipboard unavailable", "error");
    }
  };

  const handleSaveSso = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!orgId) return;
    setSsoBusy(true);
    try {
      const domains = domainsText
        .split(",")
        .map((d) => d.trim())
        .filter(Boolean);
      const saved = await apiClient.updateOrgSSO(orgId, {
        provider,
        issuer_url: issuerUrl.trim(),
        client_id: clientId.trim(),
        client_secret: clientSecret.trim() || undefined,
        sso_domains: domains,
        enabled,
        enforced,
      });
      setSso(saved);
      setClientSecret("");
      notify("Org SSO configuration saved", "success");
    } catch (err) {
      notify(err instanceof Error ? err.message : "Failed to save SSO config", "error");
    } finally {
      setSsoBusy(false);
    }
  };

  const handleTestSso = async () => {
    if (!orgId) return;
    setSsoBusy(true);
    try {
      const res = await apiClient.authorizeSSO({ org_id: orgId });
      setAuthPreview(res);
      notify("SSO authorize stub generated redirect URL", "success");
    } catch (err) {
      notify(err instanceof Error ? err.message : "SSO authorize failed", "error");
    } finally {
      setSsoBusy(false);
    }
  };

  return (
    <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
            <ShieldCheck className="h-4 w-4 text-red-400" />
            Security: TOTP MFA &amp; Org SSO
          </h2>
          <p className="mt-0.5 text-xs text-zinc-400">
            Protect accounts with RFC 6238 TOTP MFA (AES-256-GCM encrypted secrets) and configure organization-level OIDC/SAML SSO.
          </p>
        </div>
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {/* TOTP MFA Subsection */}
      <div className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-4 space-y-3 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Lock className="h-4 w-4 text-red-400" />
            <span className="font-semibold text-zinc-100">TOTP Multi-Factor Authentication</span>
            <StatusPill status={mfa?.enabled ? "active" : mfa?.enrolled ? "pending" : "paused"} />
          </div>
          {mfa?.enabled && (
            <span className="font-mono text-[11px] text-zinc-400">
              {mfa.recovery_codes_remaining} recovery codes remaining
            </span>
          )}
        </div>

        {!mfa?.enabled && !enrollData && (
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-zinc-400">
              Enroll an authenticator app (1Password, Google Authenticator, Authy) and store 8 one-time recovery codes.
            </p>
            <ActionButton loading={mfaBusy} onClick={handleEnroll}>
              <KeyRound className="h-3.5 w-3.5" /> Enroll TOTP MFA
            </ActionButton>
          </div>
        )}

        {enrollData && (
          <div className="space-y-3 rounded-lg border border-red-500/30 bg-red-500/5 p-3.5">
            <div className="flex flex-col gap-4 sm:flex-row sm:items-center">
              <div className="shrink-0 self-start">
                <QrCodeSvg value={enrollData.otpauth_uri} size={156} />
              </div>
              <div className="flex-1 space-y-2.5 min-w-0">
                <div className="text-[11px] text-zinc-300">
                  Scan this QR code with <span className="font-semibold text-white">Google Authenticator</span>, <span className="font-semibold text-white">1Password</span>, or <span className="font-semibold text-white">Authy</span> — or enter the Base32 key manually:
                </div>
                <div className="space-y-1">
                  <div className="text-[11px] font-medium text-red-300">Base32 Secret</div>
              <code className="block rounded bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-red-200 border border-red-500/20 break-all">
                {enrollData.secret}
              </code>
                </div>
              </div>
            </div>
            <div className="space-y-1">
              <div className="text-[11px] font-medium text-red-300">otpauth:// URI</div>
              <div className="flex items-center gap-2">
                <code className="flex-1 overflow-x-auto rounded bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-300 border border-[#27272a]">
                  {enrollData.otpauth_uri}
                </code>
                <ActionButton variant="secondary" onClick={copyOtpUri}>
                  {copiedUri ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedUri ? "Copied" : "Copy"}
                </ActionButton>
              </div>
            </div>
            <div className="space-y-1">
              <div className="text-[11px] font-medium text-amber-300">One-Time Recovery Codes (shown once — save now)</div>
              <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
                {enrollData.recovery_codes.map((rc) => (
                  <code key={rc} className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-center font-mono text-[11px] text-zinc-200">
                    {rc}
                  </code>
                ))}
              </div>
            </div>
            <form onSubmit={handleVerify} className="flex flex-wrap items-end gap-2 pt-1">
              <div className="flex-1 min-w-[180px]">
                <label className="mb-1 block text-[11px] text-zinc-400">Enter 6-digit TOTP code to verify</label>
                <input
                  value={verifyCode}
                  onChange={(e) => setVerifyCode(e.target.value)}
                  placeholder="123456"
                  required
                  className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-1.5 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
                />
              </div>
              <ActionButton type="submit" loading={mfaBusy}>
                Verify &amp; Enable MFA
              </ActionButton>
            </form>
          </div>
        )}

        {mfa?.enabled && (
          <div className="space-y-3 pt-1">
            <form onSubmit={handleRegenerateCodes} className="flex flex-wrap items-end gap-2">
              <div className="flex-1 min-w-[200px]">
                <label className="mb-1 block text-[11px] text-zinc-400">Current 6-digit TOTP code to regenerate recovery codes</label>
                <input
                  value={regenCode}
                  onChange={(e) => setRegenCode(e.target.value)}
                  placeholder="123456"
                  required
                  className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-1.5 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
                />
              </div>
              <ActionButton type="submit" variant="secondary" loading={mfaBusy}>
                Regenerate Recovery Codes
              </ActionButton>
            </form>

            {regeneratedCodes && (
              <div className="space-y-1.5 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3">
                <div className="text-[11px] font-medium text-amber-300">
                  New One-Time Recovery Codes (shown once — previous codes are invalidated)
                </div>
                <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
                  {regeneratedCodes.map((rc) => (
                    <code key={rc} className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-center font-mono text-[11px] text-zinc-200">
                      {rc}
                    </code>
                  ))}
                </div>
              </div>
            )}

            <form onSubmit={handleDisable} className="flex flex-wrap items-end gap-2">
              <div className="flex-1 min-w-[200px]">
                <label className="mb-1 block text-[11px] text-zinc-400">TOTP or recovery code to disable MFA</label>
                <input
                  value={disableCode}
                  onChange={(e) => setDisableCode(e.target.value)}
                  placeholder="123456 or XXXX-XXXX"
                  required
                  className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-1.5 font-mono text-zinc-100 focus:border-rose-500 focus:outline-none"
                />
              </div>
              <ActionButton type="submit" variant="danger" loading={mfaBusy}>
                Disable MFA
              </ActionButton>
            </form>
          </div>
        )}
      </div>

      {/* Org SSO Subsection */}
      <form onSubmit={handleSaveSso} className="rounded-lg border border-[#27272a] bg-zinc-950/60 p-4 space-y-3 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Globe className="h-4 w-4 text-red-400" />
            <span className="font-semibold text-zinc-100">Organization SSO (OIDC / SAML)</span>
            <StatusPill status={sso?.enabled ? "active" : "paused"} />
          </div>
          {sso?.client_secret_configured && (
            <span className="rounded border border-red-500/30 bg-red-500/10 px-2 py-0.5 font-mono text-[10px] text-red-300">
              client_secret encrypted
            </span>
          )}
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <div>
            <label className="mb-1 block text-zinc-400">Provider</label>
            <select
              value={provider}
              onChange={(e) => setProvider(e.target.value as "oidc" | "saml")}
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
            >
              <option value="oidc">OIDC (Okta / Entra ID / Auth0 / Google)</option>
              <option value="saml">SAML 2.0</option>
            </select>
          </div>
          <div>
            <label className="mb-1 block text-zinc-400">Issuer URL</label>
            <input
              value={issuerUrl}
              onChange={(e) => setIssuerUrl(e.target.value)}
              required
              placeholder="https://idp.company.com"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-zinc-400">Client ID</label>
            <input
              value={clientId}
              onChange={(e) => setClientId(e.target.value)}
              required
              placeholder="eco-cloud-oidc"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-zinc-400">
              Client Secret {sso?.client_secret_configured ? "(leave blank to keep current)" : "(optional)"}
            </label>
            <input
              type="password"
              value={clientSecret}
              onChange={(e) => setClientSecret(e.target.value)}
              placeholder="••••••••••••"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
          <div className="sm:col-span-2">
            <label className="mb-1 block text-zinc-400">SSO Email Domains (comma-separated)</label>
            <input
              value={domainsText}
              onChange={(e) => setDomainsText(e.target.value)}
              placeholder="company.com, company.co.tz"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-red-500 focus:outline-none"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
          <div className="flex flex-wrap items-center gap-4">
            <label className="inline-flex cursor-pointer items-center gap-2 text-zinc-300">
              <input
                type="checkbox"
                checked={enabled}
                onChange={(e) => setEnabled(e.target.checked)}
                className="h-3.5 w-3.5 accent-red-500"
              />
              Enable SSO
            </label>
            <label className="inline-flex cursor-pointer items-center gap-2 text-zinc-300">
              <input
                type="checkbox"
                checked={enforced}
                onChange={(e) => setEnforced(e.target.checked)}
                className="h-3.5 w-3.5 accent-red-500"
              />
              Enforce SSO for domain users
            </label>
          </div>
          <div className="flex items-center gap-2">
            {sso?.enabled && (
              <ActionButton type="button" variant="secondary" loading={ssoBusy} onClick={handleTestSso}>
                Test Authorize Stub
              </ActionButton>
            )}
            <ActionButton type="submit" loading={ssoBusy}>
              Save SSO Config
            </ActionButton>
          </div>
        </div>

        {authPreview && (
          <div className="rounded border border-red-500/30 bg-red-500/10 p-2.5 font-mono text-[11px] text-red-200 space-y-1">
            <div>Provider: {authPreview.provider.toUpperCase()} · State: {authPreview.state}</div>
            <div className="truncate">Redirect: {authPreview.redirect_url}</div>
          </div>
        )}
      </form>
    </section>
  );
}
