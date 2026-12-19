"use client";

import React, { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { ArrowRight, Cloud, FlaskConical, KeyRound, Loader2, ShieldCheck } from "lucide-react";
import type { OrgRole } from "@eco/shared-types";
import { useConsole } from "@/components/ConsoleProvider";
import { DEMO_USERS } from "@/lib/demo-data";
import { ApiClientError } from "@/lib/api";

const PERSONAS: { role: OrgRole; label: string; hint: string }[] = [
  { role: "owner", label: "Owner", hint: "Full control incl. org deletion" },
  { role: "admin", label: "Admin", hint: "Manage members, secrets, upgrades" },
  { role: "developer", label: "Developer", hint: "Deploy, branch, run preflight" },
  { role: "viewer", label: "Viewer", hint: "Read-only access" },
];

export default function LoginPage() {
  const router = useRouter();
  const { apiOnline, demoMode, signedIn, sessionExpired, signIn, continueAsDemo, ready } = useConsole();
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [mfaRequired, setMfaRequired] = useState(false);
  const [mfaCode, setMfaCode] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (ready && signedIn && !sessionExpired) {
      // already signed in; keep the form usable but hint
    }
  }, [ready, signedIn, sessionExpired]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!email.includes("@")) {
      setError("Enter a valid email address.");
      return;
    }
    setBusy("form");
    setError(null);
    try {
      await signIn(email, name, { demo: !apiOnline, mfaCode: mfaRequired ? mfaCode : undefined });
      router.push("/");
    } catch (err) {
      if (err instanceof ApiClientError && err.code === "mfa_required") {
        setMfaRequired(true);
        setError("Enter your 6-digit authenticator TOTP code or a one-time recovery code.");
      } else if (err instanceof ApiClientError && err.code === "sso_enforced") {
        setError("SSO is enforced for this email domain. Please sign in through your organization's identity provider.");
      } else {
        setError(err instanceof ApiClientError ? err.message : err instanceof Error ? err.message : "Sign in failed");
      }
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

  return (
    <div className="mx-auto flex min-h-[70vh] w-full max-w-md flex-col justify-center">
      <div className="mb-6 flex items-center gap-3">
        <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/15 ring-1 ring-emerald-500/40">
          <Cloud className="h-5 w-5 text-emerald-400" />
        </div>
        <div>
          <h1 className="text-lg font-semibold tracking-tight text-zinc-100">Sign in to ECO UPGRADABLE</h1>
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

        <form onSubmit={submit} className="space-y-3">
          <label className="block">
            <span className="mb-1 block text-xs font-medium text-zinc-300">Email</span>
            <input
              type="email"
              autoComplete="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="you@acmecloud.dev"
              className="w-full rounded-lg border border-[#27272a] bg-[#09090b] px-3 py-2 font-mono text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-emerald-500 focus:outline-none"
            />
          </label>
          <label className="block">
            <span className="mb-1 block text-xs font-medium text-zinc-300">
              Display name <span className="text-zinc-600">(optional)</span>
            </span>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Your name"
              className="w-full rounded-lg border border-[#27272a] bg-[#09090b] px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-emerald-500 focus:outline-none"
            />
          </label>
          {mfaRequired && (
            <label className="block rounded-lg border border-emerald-500/30 bg-emerald-500/5 p-3">
              <span className="mb-1 block text-xs font-medium text-emerald-300">
                Two-Factor Authentication Code (TOTP or recovery code)
              </span>
              <input
                type="text"
                autoComplete="one-time-code"
                value={mfaCode}
                onChange={(e) => setMfaCode(e.target.value)}
                placeholder="123456 or XXXX-XXXX"
                className="w-full rounded-lg border border-[#27272a] bg-[#09090b] px-3 py-2 font-mono text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-emerald-500 focus:outline-none"
              />
            </label>
          )}
          {error && <p className="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{error}</p>}
          <button
            type="submit"
            disabled={busy !== null}
            className="flex w-full items-center justify-center gap-2 rounded-lg bg-emerald-500 px-3 py-2 text-sm font-semibold text-zinc-950 transition hover:bg-emerald-400 disabled:opacity-60"
          >
            {busy === "form" ? <Loader2 className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
            Sign in
            <ArrowRight className="h-4 w-4" />
          </button>
        </form>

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
              className="rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2 text-left transition hover:border-emerald-500/40 disabled:opacity-60"
            >
              <span className="flex items-center gap-1.5 text-xs font-medium text-zinc-100">
                {busy === p.role ? <Loader2 className="h-3 w-3 animate-spin" /> : <ShieldCheck className="h-3 w-3 text-emerald-400" />}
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
        {!apiOnline && (
          <p className="mt-2 text-center text-[10px] text-zinc-600">
            The Go control plane is not reachable, so sign-in uses the in-browser demo dataset.
          </p>
        )}
        {demoMode && signedIn && <p className="mt-2 text-center text-[10px] text-zinc-600">Currently browsing in Demo Mode.</p>}
      </div>
    </div>
  );
}
