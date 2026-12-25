"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowRight, Zap, FlaskConical, KeyRound, Loader2, ShieldCheck, Mail, UserPlus, CheckCircle2 } from "lucide-react";
import type { OrgRole } from "@eco/shared-types";
import { useConsole } from "@/components/ConsoleProvider";
import { DEMO_USERS } from "@/lib/demo-data";
import { ApiClientError, apiClient } from "@/lib/api";
import { TurnstileWidget } from "@/components/TurnstileWidget";

const PERSONAS: { role: OrgRole; label: string; hint: string }[] = [
  { role: "owner", label: "Owner", hint: "Full control incl. org deletion" },
  { role: "admin", label: "Admin", hint: "Manage members, secrets, upgrades" },
  { role: "developer", label: "Developer", hint: "Deploy, branch, run preflight" },
  { role: "viewer", label: "Viewer", hint: "Read-only access" },
];

type View = "signin" | "signup" | "forgot" | "reset";

const inputCls =
  "w-full rounded-lg border border-[#27272a] bg-[#09090b] px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-red-500 focus:outline-none";
const primaryBtn =
  "flex w-full items-center justify-center gap-2 rounded-lg bg-red-600 px-3 py-2 text-sm font-semibold text-white transition hover:bg-red-500 disabled:opacity-60";

function errMsg(err: unknown, fallback: string): string {
  return err instanceof ApiClientError ? err.message : err instanceof Error ? err.message : fallback;
}

export default function LoginPage() {
  const router = useRouter();
  const { apiOnline, demoMode, signedIn, sessionExpired, signIn, continueAsDemo, adoptSession, exitDemoMode, ready } = useConsole();
  const [view, setView] = useState<View>("signin");
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [mfaRequired, setMfaRequired] = useState(false);
  const [mfaChallengeToken, setMfaChallengeToken] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  const [turnstileEnabled, setTurnstileEnabled] = useState(false);
  const [turnstileSiteKey, setTurnstileSiteKey] = useState("");
  const [turnstileToken, setTurnstileToken] = useState("");
  const [turnstileReset, setTurnstileReset] = useState(0);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  // Upgrade 11: start hidden so production never flashes demo controls before /auth/config answers.
  const [demoLoginAllowed, setDemoLoginAllowed] = useState<boolean>(false);
  const [oauthProviders, setOAuthProviders] = useState<{ github: boolean; google: boolean }>({
    github: false,
    google: false,
  });

  // Upgrade 11: once the control plane health check has settled (`ready`), a reachable live
  // API is always the source of truth for /login, even if this browser previously saved
  // Demo Mode in localStorage. Only an unreachable API falls back to the demo defaults.
  useEffect(() => {
    if (!ready) return;
    if (!apiOnline) {
      setDemoLoginAllowed(true);
      setOAuthProviders({ github: true, google: true });
      setTurnstileEnabled(false);
      setTurnstileSiteKey("");
      return;
    }
    let cancelled = false;
    apiClient
      .getAuthConfig({ forceLive: true })
      .then((cfg) => {
        if (!cancelled) {
          const demoAllowed = cfg.demo_login_enabled !== false;
          setDemoLoginAllowed(demoAllowed);
          setOAuthProviders({
            github: Boolean(cfg.oauth_providers?.github),
            google: Boolean(cfg.oauth_providers?.google),
          });
          setTurnstileEnabled(Boolean(cfg.turnstile_enabled && cfg.turnstile_site_key));
          setTurnstileSiteKey(cfg.turnstile_site_key || "");
          if (!demoAllowed) {
            // Production has demo logins disabled: drop any stale Demo Mode flag/session.
            exitDemoMode();
          }
        }
      })
      .catch(() => {
        if (!cancelled) {
          setDemoLoginAllowed(true);
          setOAuthProviders({ github: false, google: false });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [ready, apiOnline, exitDemoMode]);

  // Sign-up fields
  const [suName, setSuName] = useState("");
  const [suEmail, setSuEmail] = useState("");
  const [suPassword, setSuPassword] = useState("");
  const [suOrg, setSuOrg] = useState("");

  // Forgot / reset fields
  const [fpEmail, setFpEmail] = useState("");
  const [resetToken, setResetToken] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [devResetToken, setDevResetToken] = useState<string | null>(null);

  useEffect(() => {
    if (ready && signedIn && !sessionExpired) {
      // already signed in; keep the form usable but hint
    }
  }, [ready, signedIn, sessionExpired]);

  // Handle email links: /login?reset_token=... and /login?verify_token=...
  useEffect(() => {
    if (typeof window === "undefined") return;
    const params = new URLSearchParams(window.location.search);
    const rt = params.get("reset_token");
    const vt = params.get("verify_token");
    if (rt) {
      setResetToken(rt);
      setView("reset");
    } else if (vt) {
      router.replace("/verify-email?verify_token=" + encodeURIComponent(vt));
    } else if (params.get("tab") === "signup" || params.get("mode") === "signup") {
      setView("signup");
    }
    const oauthErr = params.get("oauth_error");
    if (oauthErr) {
      const messages: Record<string, string> = {
        access_denied: "Sign-in was canceled at the provider.",
        invalid_state: "Your OAuth sign-in session expired or could not be verified. Please try again.",
        missing_code: "OAuth provider did not return an authorization code. Please try again.",
        unverified_email: "Your OAuth account needs a verified email address to sign in to PopDeploy.",
        oauth_not_configured: "This OAuth provider is not configured on the server yet.",
        provider_exchange_failed: "Could not complete sign-in with the OAuth provider. Please try again.",
      };
      setError(messages[oauthErr] || "OAuth sign-in failed (" + oauthErr + "). Please try again.");
    }
  }, [router]);

  const startOAuth = async (provider: "github" | "google") => {
    setBusy("oauth-" + provider);
    setError(null);
    // Upgrade 11: decide from live API reachability only, never from a saved Demo Mode flag.
    let online = apiOnline;
    if (!ready) {
      const health = await apiClient.checkHealth();
      online = health.online;
    }
    if (!online) {
      const isNewParam = view === "signup" ? "true" : "false";
      router.push("/auth/callback?code=demo_oauth_" + provider + "&provider=" + provider + "&is_new=" + isNewParam);
      return;
    }
    exitDemoMode();
    apiClient.setMode(false);
    window.location.href = apiClient.oauthStartUrl(provider);
  };

  const switchView = (v: View) => {
    setView(v);
    setError(null);
    setNotice(null);
    setTurnstileToken("");
    setTurnstileReset((n) => n + 1);
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!email.includes("@")) {
      setError("Enter a valid email address.");
      return;
    }
    setBusy("form");
    setError(null);
    try {
      if (mfaRequired && mfaChallengeToken && mfaCode.trim()) {
        apiClient.setMode(false);
        const session = await apiClient.verifyMFAChallenge(mfaChallengeToken, mfaCode.trim());
        await adoptSession(session.token, session.user);
        router.push("/");
        return;
      }
      await signIn(email, name, {
        demo: !apiOnline,
        mfaCode: mfaRequired ? mfaCode : undefined,
        password: password || undefined,
        turnstileToken: turnstileEnabled ? turnstileToken : undefined,
      });
      router.push("/");
    } catch (err) {
      if (turnstileEnabled) {
        setTurnstileToken("");
        setTurnstileReset((n) => n + 1);
      }
      if (err instanceof ApiClientError && err.code === "mfa_required") {
        setMfaRequired(true);
        const details = err.details as Record<string, unknown> | undefined;
        const chTok = typeof details?.mfa_challenge_token === "string" ? details.mfa_challenge_token : "";
        if (chTok) setMfaChallengeToken(chTok);
        setError("Enter your 6-digit authenticator TOTP code or a one-time recovery code.");
      } else if (err instanceof ApiClientError && err.code === "sso_enforced") {
        setError("SSO is enforced for this email domain. Please sign in through your organization's identity provider.");
      } else if (err instanceof ApiClientError && err.code === "password_required") {
        setError("This account has no password yet. Use “Forgot password?” to set one.");
      } else if (err instanceof ApiClientError && err.code === "invalid_credentials") {
        setError("Invalid email or password.");
      } else {
        setError(errMsg(err, "Sign in failed"));
      }
    } finally {
      setBusy(null);
    }
  };

  const submitSignup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!suName.trim()) return setError("Enter your full name.");
    if (!suEmail.includes("@")) return setError("Enter a valid email address.");
    if (suPassword.length < 8) return setError("Password must be at least 8 characters.");
    if (!apiOnline) return setError("The PopDeploy API is offline, so new accounts cannot be created right now. Use Demo Mode instead.");
    setBusy("signup");
    setError(null);
    try {
      apiClient.setMode(false);
      const res = await apiClient.signup({
        email: suEmail.trim(),
        name: suName.trim(),
        password: suPassword,
        org_name: suOrg.trim() || undefined,
        turnstile_token: turnstileEnabled ? turnstileToken : undefined,
      });
      if (typeof window !== "undefined") {
        try {
          window.sessionStorage.setItem("popdeploy_launch_tour", "1");
          if (res.verification_preview_token) {
            window.sessionStorage.setItem("popdeploy_verify_preview", res.verification_preview_token);
          }
          if (res.verification_error) {
            window.sessionStorage.setItem("popdeploy_verify_error", res.verification_error);
          } else {
            window.sessionStorage.removeItem("popdeploy_verify_error");
          }
        } catch {
          // ignore storage failures
        }
      }
      await adoptSession(res.token, res.user);
      router.push("/");
    } catch (err) {
      if (err instanceof ApiClientError && err.status === 409) {
        setError("An account with this email already exists. Sign in instead.");
      } else {
        setError(errMsg(err, "Could not create account"));
      }
    } finally {
      setBusy(null);
    }
  };

  const submitForgot = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!fpEmail.includes("@")) return setError("Enter a valid email address.");
    setBusy("forgot");
    setError(null);
    try {
      const res = await apiClient.forgotPassword(fpEmail.trim(), turnstileEnabled ? turnstileToken : undefined);
      setNotice(res.message || "If an account exists for that email, a password reset link has been sent.");
      setDevResetToken(res.reset_preview_token || null);
    } catch (err) {
      setError(errMsg(err, "Could not request password reset"));
    } finally {
      setBusy(null);
    }
  };

  const submitReset = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!resetToken.trim()) return setError("Paste the reset token from your email link.");
    if (newPassword.length < 8) return setError("Password must be at least 8 characters.");
    if (newPassword !== confirmPassword) return setError("Passwords do not match.");
    setBusy("reset");
    setError(null);
    try {
      await apiClient.resetPassword(resetToken.trim(), newPassword);
      setNotice("Your password has been reset. Sign in with your new password.");
      setPassword("");
      setView("signin");
      if (typeof window !== "undefined" && window.location.search) {
        window.history.replaceState(null, "", "/login");
      }
    } catch (err) {
      setError(errMsg(err, "Could not reset password"));
    } finally {
      setBusy(null);
    }
  };

  const persona = async (role: OrgRole) => {
    setBusy(role);
    setError(null);
    try {
      const u = DEMO_USERS[role];
      setEmail(u.email);
      setName(u.name);
      await signIn(u.email, u.name, { demo: !apiOnline, mfaCode: mfaRequired ? mfaCode : undefined });
      router.push("/");
    } catch (err) {
      if (err instanceof ApiClientError && err.code === "mfa_required") {
        setMfaRequired(true);
        setError("MFA is enabled for this account. Enter your 6-digit TOTP or recovery code below and click Sign in.");
      } else {
        setError(err instanceof Error ? err.message : "Sign in failed");
      }
    } finally {
      setBusy(null);
    }
  };

  const demo = async () => {
    setBusy("demo");
    setError(null);
    try {
      await continueAsDemo("owner");
      router.push("/");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not start Demo Mode");
    } finally {
      setBusy(null);
    }
  };

  const demoAccount = async () => {
    if (!email.includes("@")) {
      await persona("owner");
      return;
    }
    setBusy("demoacct");
    setError(null);
    try {
      await signIn(email, name, { demo: !apiOnline, mfaCode: mfaRequired ? mfaCode : undefined });
      router.push("/");
    } catch (err) {
      setError(errMsg(err, "Demo sign in failed"));
    } finally {
      setBusy(null);
    }
  };

  const heading =
    view === "signup" ? "Create your PopDeploy account" : view === "forgot" || view === "reset" ? "Reset your password" : "Sign in to PopDeploy";

  return (
    <div className="mx-auto flex min-h-[70vh] w-full max-w-md flex-col justify-center">
      <div className="mb-6 flex items-center gap-3">
        <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-red-600 shadow-[0_0_22px_rgba(239,68,68,0.35)]">
          <Zap className="h-5 w-5 fill-white text-white" />
        </div>
        <div>
          <h1 className="text-lg font-bold tracking-tight text-white">{heading}</h1>
          <p className="text-xs text-zinc-500">Cloudflare-first unified cloud console</p>
        </div>
      </div>

      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-6 shadow-2xl shadow-black/40">
        {sessionExpired && (
          <div className="mb-4 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
            Your previous session expired or was rejected. Please sign in again.
          </div>
        )}
        <div className="mb-4 flex items-center justify-between text-[11px]">
          <span className="text-zinc-500">Control plane</span>
          <span
            className={
              "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 font-mono " +
              (apiOnline ? "bg-emerald-500/10 text-emerald-300 ring-1 ring-emerald-500/30" : "bg-amber-500/10 text-amber-300 ring-1 ring-amber-500/30")
            }
          >
            <span className={"h-1.5 w-1.5 rounded-full " + (apiOnline ? "bg-emerald-400" : "bg-amber-400")} />
            {apiOnline ? "Live API reachable" : "API offline · Demo Mode"}
          </span>
        </div>

        {(view === "signin" || view === "signup") && (
          <div role="tablist" aria-label="Authentication" className="mb-4 grid grid-cols-2 gap-1 rounded-lg border border-[#27272a] bg-[#09090b] p-1">
            <button
              type="button"
              role="tab"
              aria-selected={view === "signin"}
              onClick={() => switchView("signin")}
              className={"rounded-md px-3 py-1.5 text-xs font-semibold transition " + (view === "signin" ? "bg-red-600 text-white" : "text-zinc-400 hover:text-white")}
            >
              Sign In
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={view === "signup"}
              onClick={() => switchView("signup")}
              className={"rounded-md px-3 py-1.5 text-xs font-semibold transition " + (view === "signup" ? "bg-red-600 text-white" : "text-zinc-400 hover:text-white")}
            >
              Create Account
            </button>
          </div>
        )}

        {notice && (
          <p className="mb-3 flex items-start gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-200">
            <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{notice}</span>
          </p>
        )}

        {view === "signin" && (
          <form onSubmit={submit} className="space-y-3">
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">Email</span>
              <input
                type="email"
                autoComplete="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="you@company.com"
                className={inputCls + " font-mono"}
              />
            </label>
            <label className="block">
              <span className="mb-1 flex items-center justify-between text-xs font-medium text-zinc-300">
                <span>
                  Password {demoLoginAllowed && <span className="text-zinc-600">(leave empty for demo accounts)</span>}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setFpEmail(email);
                    switchView("forgot");
                  }}
                  className="text-[11px] font-medium text-red-400 hover:text-red-300"
                >
                  Forgot password?
                </button>
              </span>
              <input
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••"
                className={inputCls}
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">
                Display name <span className="text-zinc-600">(optional)</span>
              </span>
              <input type="text" value={name} onChange={(e) => setName(e.target.value)} placeholder="Your name" className={inputCls} />
            </label>
            {mfaRequired && (
              <label className="block rounded-lg border border-red-500/30 bg-red-500/5 p-3">
                <span className="mb-1 block text-xs font-medium text-red-300">
                  Two-Factor Authentication Code (TOTP or recovery code)
                </span>
                <input
                  type="text"
                  autoComplete="one-time-code"
                  value={mfaCode}
                  onChange={(e) => setMfaCode(e.target.value)}
                  placeholder="123456 or XXXX-XXXX"
                  className={inputCls + " font-mono"}
                />
              </label>
            )}
            {error && <p className="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{error}</p>}
            {turnstileEnabled && turnstileSiteKey && !mfaRequired && (
              <TurnstileWidget siteKey={turnstileSiteKey} onToken={setTurnstileToken} resetKey={turnstileReset} />
            )}
            <button type="submit" disabled={busy !== null || (turnstileEnabled && !mfaRequired && !turnstileToken)} className={primaryBtn}>
              {busy === "form" ? <Loader2 className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
              Sign in
              <ArrowRight className="h-4 w-4" />
            </button>
            {!password && demoLoginAllowed && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={demoAccount}
                className="flex w-full items-center justify-center gap-1.5 text-[11px] font-medium text-zinc-500 transition hover:text-zinc-200 disabled:opacity-60"
              >
                {busy === "demoacct" ? <Loader2 className="h-3 w-3 animate-spin" /> : <ShieldCheck className="h-3 w-3" />}
                Continue with Demo Account
              </button>
            )}
          </form>
        )}

        {view === "signup" && (
          <form onSubmit={submitSignup} className="space-y-3">
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">Full name</span>
              <input type="text" autoComplete="name" value={suName} onChange={(e) => setSuName(e.target.value)} placeholder="Asha Mwinyi" className={inputCls} />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">Email</span>
              <input
                type="email"
                autoComplete="email"
                value={suEmail}
                onChange={(e) => setSuEmail(e.target.value)}
                placeholder="you@company.com"
                className={inputCls + " font-mono"}
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">
                Password <span className="text-zinc-600">(min. 8 characters)</span>
              </span>
              <input
                type="password"
                autoComplete="new-password"
                value={suPassword}
                onChange={(e) => setSuPassword(e.target.value)}
                placeholder="••••••••"
                className={inputCls}
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">
                Workspace name <span className="text-zinc-600">(optional)</span>
              </span>
              <input type="text" value={suOrg} onChange={(e) => setSuOrg(e.target.value)} placeholder="Defaults to “Your Name's Workspace”" className={inputCls} />
            </label>
            {error && <p className="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{error}</p>}
            {turnstileEnabled && turnstileSiteKey && (
              <TurnstileWidget siteKey={turnstileSiteKey} onToken={setTurnstileToken} resetKey={turnstileReset} />
            )}
            <button type="submit" disabled={busy !== null || (turnstileEnabled && !turnstileToken)} className={primaryBtn}>
              {busy === "signup" ? <Loader2 className="h-4 w-4 animate-spin" /> : <UserPlus className="h-4 w-4" />}
              Create account
              <ArrowRight className="h-4 w-4" />
            </button>
            <p className="text-center text-[10px] text-zinc-600">
              We&apos;ll create your workspace and a starter project, and email you a verification link.
            </p>
          </form>
        )}

        {(view === "signin" || view === "signup") && (oauthProviders.github || oauthProviders.google) && (
          <div className="mt-4 space-y-2" data-testid="oauth-providers-section">
            <div className="relative py-1">
              <div className="absolute inset-0 flex items-center">
                <span className="w-full border-t border-[#27272a]" />
              </div>
              <div className="relative flex justify-center text-[10px] uppercase tracking-wider">
                <span className="bg-[#111113] px-2 text-zinc-500">or continue with</span>
              </div>
            </div>
            {oauthProviders.github && (
              <button
                type="button"
                data-testid="oauth-btn-github"
                disabled={busy !== null}
                onClick={() => startOAuth("github")}
                className="flex w-full items-center justify-center gap-2.5 rounded-lg border border-white/15 bg-[#09090b] px-3 py-2 text-sm font-medium text-white transition hover:border-white/30 hover:bg-white/[0.06] disabled:opacity-60"
              >
                {busy === "oauth-github" ? (
                  <Loader2 className="h-4 w-4 animate-spin text-zinc-300" />
                ) : (
                  <svg viewBox="0 0 24 24" aria-hidden="true" className="h-4 w-4 fill-current text-white">
                    <path d="M12 .5C5.65.5.5 5.65.5 12c0 5.08 3.29 9.39 7.86 10.91.58.11.79-.25.79-.56 0-.28-.01-1.02-.02-2-3.2.7-3.88-1.54-3.88-1.54-.52-1.33-1.28-1.69-1.28-1.69-1.05-.72.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.77 2.7 1.26 3.36.96.1-.75.4-1.26.73-1.55-2.55-.29-5.24-1.28-5.24-5.68 0-1.26.45-2.28 1.19-3.09-.12-.29-.52-1.46.11-3.04 0 0 .97-.31 3.18 1.18a11.06 11.06 0 0 1 5.79 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.58.23 2.75.11 3.04.74.81 1.19 1.83 1.19 3.09 0 4.41-2.69 5.39-5.26 5.67.41.36.78 1.06.78 2.14 0 1.55-.01 2.8-.01 3.18 0 .31.21.68.8.56A11.51 11.51 0 0 0 23.5 12C23.5 5.65 18.35.5 12 .5Z" />
                  </svg>
                )}
                <span>Continue with GitHub</span>
              </button>
            )}
            {oauthProviders.google && (
              <button
                type="button"
                data-testid="oauth-btn-google"
                disabled={busy !== null}
                onClick={() => startOAuth("google")}
                className="flex w-full items-center justify-center gap-2.5 rounded-lg border border-white/15 bg-[#09090b] px-3 py-2 text-sm font-medium text-white transition hover:border-white/30 hover:bg-white/[0.06] disabled:opacity-60"
              >
                {busy === "oauth-google" ? (
                  <Loader2 className="h-4 w-4 animate-spin text-zinc-300" />
                ) : (
                  <svg viewBox="0 0 24 24" aria-hidden="true" className="h-4 w-4">
                    <path fill="#EA4335" d="M12 10.2v3.9h5.45c-.24 1.25-.96 2.31-2.04 3.02l3.3 2.56c1.92-1.77 3.03-4.38 3.03-7.48 0-.72-.06-1.41-.19-2.07H12Z" />
                    <path fill="#34A853" d="M12 22c2.75 0 5.06-.91 6.74-2.46l-3.3-2.56c-.91.61-2.08.97-3.44.97-2.64 0-4.88-1.78-5.68-4.18l-3.41 2.63A10.2 10.2 0 0 0 12 22Z" />
                    <path fill="#4A90E2" d="M6.32 13.77A6.13 6.13 0 0 1 6 12c0-.61.11-1.21.32-1.77L2.91 7.6A10.2 10.2 0 0 0 1.8 12c0 1.65.4 3.21 1.11 4.4l3.41-2.63Z" />
                    <path fill="#FBBC05" d="M12 6.05c1.5 0 2.84.52 3.9 1.53l2.92-2.92C17.05 3.01 14.74 2 12 2a10.2 10.2 0 0 0-9.09 5.6l3.41 2.63c.8-2.4 3.04-4.18 5.68-4.18Z" />
                  </svg>
                )}
                <span>Continue with Google</span>
              </button>
            )}
          </div>
        )}

        {view === "forgot" && (
          <form onSubmit={submitForgot} className="space-y-3">
            <p className="text-xs text-zinc-400">Enter your account email and we&apos;ll send you a link to reset your password.</p>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">Email</span>
              <input
                type="email"
                autoComplete="email"
                value={fpEmail}
                onChange={(e) => setFpEmail(e.target.value)}
                placeholder="you@company.com"
                className={inputCls + " font-mono"}
              />
            </label>
            {error && <p className="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{error}</p>}
            {turnstileEnabled && turnstileSiteKey && (
              <TurnstileWidget siteKey={turnstileSiteKey} onToken={setTurnstileToken} resetKey={turnstileReset} />
            )}
            <button type="submit" disabled={busy !== null || (turnstileEnabled && !turnstileToken)} className={primaryBtn}>
              {busy === "forgot" ? <Loader2 className="h-4 w-4 animate-spin" /> : <Mail className="h-4 w-4" />}
              Send reset link
            </button>
            {devResetToken && (
              <div className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200">
                Dev mode (no email provider configured):{" "}
                <button
                  type="button"
                  className="font-semibold underline"
                  onClick={() => {
                    setResetToken(devResetToken);
                    switchView("reset");
                  }}
                >
                  continue to reset password
                </button>
              </div>
            )}
            <div className="flex items-center justify-between text-[11px]">
              <button type="button" onClick={() => switchView("signin")} className="text-zinc-500 hover:text-white">
                ← Back to sign in
              </button>
              <button type="button" onClick={() => switchView("reset")} className="text-red-400 hover:text-red-300">
                I have a reset token
              </button>
            </div>
          </form>
        )}

        {view === "reset" && (
          <form onSubmit={submitReset} className="space-y-3">
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">Reset token</span>
              <input
                type="text"
                value={resetToken}
                onChange={(e) => setResetToken(e.target.value)}
                placeholder="From your reset email link"
                className={inputCls + " font-mono"}
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">New password</span>
              <input
                type="password"
                autoComplete="new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="At least 8 characters"
                className={inputCls}
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs font-medium text-zinc-300">Confirm new password</span>
              <input
                type="password"
                autoComplete="new-password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                placeholder="Repeat new password"
                className={inputCls}
              />
            </label>
            {error && <p className="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{error}</p>}
            <button type="submit" disabled={busy !== null} className={primaryBtn}>
              {busy === "reset" ? <Loader2 className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
              Set new password
            </button>
            <button type="button" onClick={() => switchView("signin")} className="text-[11px] text-zinc-500 hover:text-white">
              ← Back to sign in
            </button>
          </form>
        )}

        {view === "signin" && demoLoginAllowed && (
          <>
            <div className="my-5 flex items-center gap-3 text-[10px] uppercase tracking-wider text-zinc-600">
              <span className="h-px flex-1 bg-[#27272a]" />
              Demo personas
              <span className="h-px flex-1 bg-[#27272a]" />
            </div>
            <div className="grid grid-cols-2 gap-2">
              {PERSONAS.map((p) => (
                <button
                  key={p.role}
                  type="button"
                  disabled={busy !== null}
                  onClick={() => persona(p.role)}
                  className="rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2 text-left transition hover:border-red-500/40 disabled:opacity-60"
                >
                  <span className="flex items-center gap-1.5 text-xs font-medium text-zinc-100">
                    {busy === p.role ? <Loader2 className="h-3 w-3 animate-spin" /> : <ShieldCheck className="h-3 w-3 text-red-400" />}
                    {p.label}
                  </span>
                  <span className="block truncate font-mono text-[10px] text-zinc-500">{DEMO_USERS[p.role].email}</span>
                  <span className="block text-[10px] text-zinc-600">{p.hint}</span>
                </button>
              ))}
            </div>

            <button
              type="button"
              disabled={busy !== null}
              onClick={demo}
              className="mt-4 flex w-full items-center justify-center gap-2 rounded-lg border border-[#27272a] px-3 py-2 text-xs font-medium text-zinc-300 transition hover:border-amber-500/40 hover:text-amber-200 disabled:opacity-60"
            >
              {busy === "demo" ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FlaskConical className="h-3.5 w-3.5" />}
              Continue in Demo Mode
            </button>
          </>
        )}
        {!apiOnline && (
          <p className="mt-2 text-center text-[10px] text-zinc-600">
            The Go control plane is not reachable, so sign-in uses the in-browser demo dataset.
          </p>
        )}
        {demoMode && signedIn && <p className="mt-2 text-center text-[10px] text-zinc-600">Currently browsing in Demo Mode.</p>}
        {signedIn && !sessionExpired && view === "signin" && (
          <p className="mt-2 text-center text-[10px] text-zinc-600">
            Already signed in ·{" "}
            <Link href="/" className="text-red-400 hover:text-red-300">
              go to console
            </Link>
          </p>
        )}
      </div>

      {/* Upgrade 8: legal notice */}
      <p className="mt-5 text-center text-[11px] leading-relaxed text-zinc-500" data-testid="login-legal-notice">
        By continuing, you agree to PopDeploy&apos;s{" "}
        <Link href="/terms" className="text-zinc-300 underline underline-offset-2 hover:text-red-300">
          Terms of Service
        </Link>{" "}
        and{" "}
        <Link href="/privacy" className="text-zinc-300 underline underline-offset-2 hover:text-red-300">
          Privacy Policy
        </Link>
        .
      </p>
    </div>
  );
}
