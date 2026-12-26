"use client";

import React, { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  Activity,
  ArrowRightLeft,
  BarChart3,
  BookOpen,
  Check,
  Clock,
  Compass,
  ChevronDown,
  ChevronRight,
  Database,
  ExternalLink,
  Flag,
  Globe,
  HardDrive,
  KeyRound,
  Layers,
  LayoutTemplate,
  LogIn,
  LogOut,
  Mail,
  Receipt,
  Rocket,
  ScrollText,
  Settings,
  Shield,
  ShieldCheck,
  Sparkles,
  Terminal,
  Zap,
} from "lucide-react";
import type { OrgRole } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "./ConsoleProvider";
import { NewProjectButton } from "./NewProjectButton";
import { EmailVerificationBanner } from "./EmailVerificationBanner";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { JobsDrawerButton } from "./JobsDrawer";
import { GuidedTourModal } from "./GuidedTourModal";
import { openGuidedTour } from "@/lib/tutorial-steps";

const NAV_ITEMS = [
  { href: "/", label: "Overview", icon: Activity },
  { href: "/templates", label: "Templates", icon: LayoutTemplate },
  { href: "/deployments", label: "Deployments", icon: Rocket },
  { href: "/databases", label: "Databases", icon: Database },
  { href: "/baas", label: "Backend & SDK", icon: Zap },
  { href: "/ai", label: "AI Gateway", icon: Sparkles },
  { href: "/flags", label: "Feature Flags", icon: Flag },
  { href: "/automation", label: "Cron & Triggers", icon: Clock },
  { href: "/queues", label: "Queues & Email", icon: Mail },
  { href: "/storage", label: "Storage (R2)", icon: HardDrive },
  { href: "/waf", label: "Edge WAF", icon: Shield },
  { href: "/domains", label: "Domains", icon: Globe },
  { href: "/observability", label: "Observability", icon: Terminal },
  { href: "/analytics", label: "Web Analytics", icon: BarChart3 },
  { href: "/upgrades", label: "Upgrade Engine", icon: Layers },
  { href: "/identity", label: "Identity & Access", icon: ShieldCheck },
  { href: "/env", label: "Env Vars", icon: KeyRound },
  { href: "/audit", label: "Audit Log", icon: ScrollText },
  { href: "/usage", label: "Usage & Billing", icon: Receipt },
  { href: "/settings", label: "Settings", icon: Settings },
  { href: "/migrate", label: "Migrate", icon: ArrowRightLeft },
  { href: "/guide", label: "Guide", icon: BookOpen },
];

const ROLES: OrgRole[] = ["owner", "admin", "developer", "viewer"];

/**
 * Upgrade 16: routes anyone may open without a session. Every other console route
 * redirects signed-out live visitors (Demo Mode disabled) to /login.
 */
const PUBLIC_ROUTES = new Set([
  "/",
  "/welcome",
  "/login",
  "/verify-email",
  "/auth/callback",
  "/privacy",
  "/terms",
  "/status",
  "/guide",
]);

function isPublicRoute(pathname: string | null): boolean {
  if (!pathname) return true;
  const clean = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  return PUBLIC_ROUTES.has(clean);
}

function useOutsideClose(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, close]);
  return ref;
}

function initials(name?: string, email?: string) {
  const src = (name || email || "?").trim();
  const parts = src.split(/[\s@._-]+/).filter(Boolean);
  return ((parts[0]?.[0] || "") + (parts[1]?.[0] || "")).toUpperCase() || "?";
}

function titleCase(s: string) {
  return s ? s.charAt(0).toUpperCase() + s.slice(1) : s;
}

/** Sidebar footer plan card: live org subscription + billing period reset. */
function PlanCard() {
  const { activeOrg, ready } = useConsole();
  const [planName, setPlanName] = useState<string | null>(null);
  const [periodEnd, setPeriodEnd] = useState<string | null>(null);
  const [unlimited, setUnlimited] = useState(false);

  useEffect(() => {
    let cancelled = false;
    if (!ready || !activeOrg) return;
    setPlanName(activeOrg.plan ? titleCase(activeOrg.plan) : null);
    apiClient
      .getOrgSubscription(activeOrg.id)
      .then((res) => {
        if (cancelled) return;
        setPlanName(res.plan?.name || titleCase(res.subscription?.plan_id || activeOrg.plan || "free"));
        setPeriodEnd(res.subscription?.current_period_end || null);
        const quotas = res.quotas || [];
        setUnlimited(res.plan?.id === "enterprise" || (quotas.length > 0 && quotas.every((q) => !q.included || q.included < 0)));
      })
      .catch(() => {
        /* plan card falls back to the org record */
      });
    return () => {
      cancelled = true;
    };
  }, [activeOrg, ready]);

  let resetNote = "Billed monthly";
  if (periodEnd) {
    const ms = new Date(periodEnd).getTime() - Date.now();
    if (!Number.isNaN(ms)) {
      const days = Math.max(0, Math.ceil(ms / 86_400_000));
      resetNote = days === 0 ? "Usage resets today" : "Usage resets in " + days + " day" + (days === 1 ? "" : "s");
    }
  }

  const label = planName ? (/plan$/i.test(planName) ? planName : planName + " Plan") : "Plan";
  const badge = unlimited ? "Unlimited" : planName || "—";

  return (
    <div className="mx-3 mb-4 rounded-xl border border-white/10 bg-[#0d0d10] p-3.5">
      <div className="flex items-center justify-between gap-2">
        <span className="whitespace-nowrap text-[13px] font-semibold text-white">{label}</span>
        <span className="shrink-0 rounded-full bg-red-600 px-2 py-0.5 text-[11px] font-semibold text-white">{badge}</span>
      </div>
      <p className="mt-2 text-xs text-zinc-500">{resetNote}</p>
      <Link
        href="/usage"
        className="mt-4 flex w-full items-center justify-between rounded-lg border border-white/10 bg-white/[0.02] px-3 py-2 text-xs font-medium text-zinc-200 transition hover:border-white/20 hover:bg-white/[0.05] hover:text-white"
      >
        View Usage
        <ChevronRight className="h-3.5 w-3.5 text-zinc-400" />
      </Link>
    </div>
  );
}

/** Project selector pill (red dot + project name) with org + project switching inside the dropdown. */
function ProjectSwitcher() {
  const { orgs, activeOrg, projects, activeProject, setActiveOrgId, setActiveProjectId } = useConsole();
  const [open, setOpen] = useState(false);
  const ref = useOutsideClose(open, React.useCallback(() => setOpen(false), []));

  return (
    <div className="relative" ref={ref}>
      <button
        type="button"
        aria-label="Select project"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="inline-flex h-10 items-center gap-2.5 rounded-lg border border-white/10 bg-[#111114] px-3.5 text-sm font-medium text-white transition hover:border-white/20"
      >
        <span className="relative flex h-2.5 w-2.5">
          <span className="absolute inline-flex h-full w-full rounded-full bg-red-500 opacity-60 blur-[2px]" />
          <span className="relative inline-flex h-2.5 w-2.5 rounded-full bg-red-500" />
        </span>
        <span className="max-w-[200px] truncate">{activeProject?.name || "Select a project"}</span>
        <ChevronDown className={"h-4 w-4 text-zinc-400 transition " + (open ? "rotate-180" : "")} />
      </button>

      {open && (
        <div
          role="menu"
          className="absolute left-0 top-12 z-40 w-72 overflow-hidden rounded-xl border border-white/10 bg-[#0d0d10] shadow-2xl shadow-black/60"
        >
          <div className="border-b border-white/10 p-2">
            <p className="px-2 pb-1.5 pt-1 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">Organization</p>
            <label className="sr-only" htmlFor="org-switcher">
              Select organization
            </label>
            <div className="space-y-0.5" role="group" aria-label="Select organization">
              {orgs.map((o) => {
                const active = o.id === activeOrg?.id;
                return (
                  <button
                    key={o.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={active}
                    onClick={() => {
                      if (!active) setActiveOrgId(o.id);
                    }}
                    className={
                      "flex w-full items-center justify-between rounded-md px-2 py-1.5 text-left text-xs transition " +
                      (active ? "bg-white/[0.06] text-white" : "text-zinc-400 hover:bg-white/[0.04] hover:text-white")
                    }
                  >
                    <span className="truncate">{o.name}</span>
                    {active && <Check className="h-3.5 w-3.5 text-red-500" />}
                  </button>
                );
              })}
              {/* Native select kept for keyboard/screen-reader and automation compatibility */}
              <select
                id="org-switcher"
                aria-label="Select organization"
                value={activeOrg?.id || ""}
                onChange={(e) => setActiveOrgId(e.target.value)}
                className="sr-only"
                tabIndex={-1}
              >
                {orgs.map((o) => (
                  <option key={o.id} value={o.id}>
                    {o.name}
                  </option>
                ))}
              </select>
            </div>
          </div>
          <div className="p-2">
            <p className="px-2 pb-1.5 pt-1 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">Projects</p>
            <div className="space-y-0.5">
              {projects.map((p) => {
                const active = p.id === activeProject?.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={active}
                    onClick={() => {
                      setActiveProjectId(p.id);
                      setOpen(false);
                    }}
                    className={
                      "flex w-full items-center justify-between rounded-md px-2 py-1.5 text-left text-xs transition " +
                      (active ? "bg-white/[0.06] text-white" : "text-zinc-400 hover:bg-white/[0.04] hover:text-white")
                    }
                  >
                    <span className="min-w-0">
                      <span className="block truncate">{p.name}</span>
                      <span className="block truncate font-mono text-[10px] text-zinc-500">
                        {p.id} · {p.region} · v{p.platform_version}
                      </span>
                    </span>
                    {active && <Check className="h-3.5 w-3.5 shrink-0 text-red-500" />}
                  </button>
                );
              })}
              {projects.length === 0 && <p className="px-2 py-1.5 text-xs text-zinc-500">No projects in this organization.</p>}
            </div>
            <NewProjectButton compact />
            <select
              aria-label="Select project"
              value={activeProject?.id || ""}
              onChange={(e) => setActiveProjectId(e.target.value)}
              className="sr-only"
              tabIndex={-1}
            >
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          </div>
        </div>
      )}
    </div>
  );
}

function ApiStatusPill() {
  const { demoMode, apiOnline, apiBackend } = useConsole();
  const live = !demoMode && apiOnline;
  const dot = demoMode ? "bg-amber-400" : live ? "bg-emerald-500" : "bg-rose-500";
  const label = demoMode ? "Demo" : live ? "Live" : "Offline";
  const title = demoMode
    ? "Demo Mode fallback (control plane unreachable) — open Upgrade Engine"
    : live
      ? "Control plane API live (" + apiBackend + ") — open Upgrade Engine"
      : "Control plane API offline — open Upgrade Engine";
  return (
    <Link
      href="/upgrades"
      title={title}
      aria-label={"API Status: " + label}
      className="hidden h-10 items-center gap-2.5 rounded-lg border border-white/10 bg-[#111114] px-3.5 text-sm transition hover:border-white/20 sm:inline-flex"
    >
      <span className={"h-2.5 w-2.5 rounded-full " + dot} />
      <span className="font-medium text-white">{label}</span>
      <span className="text-zinc-300">API Status</span>
      <ExternalLink className="h-3.5 w-3.5 text-zinc-500" />
    </Link>
  );
}

function ProfileMenu() {
  const { user, signedIn, demoMode, activeRole, switchRole, signOut, orgs, activeOrg, setActiveOrgId, memberships } = useConsole();
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const ref = useOutsideClose(open, React.useCallback(() => setOpen(false), []));
  const shortName = (user.name || "").split(" ")[0] || user.email?.split("@")[0] || "Account";

  return (
    <div className="relative" ref={ref}>
      <button
        type="button"
        aria-label="Open account menu"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="inline-flex h-10 items-center gap-2 rounded-lg px-1.5 transition hover:bg-white/[0.05]"
      >
        <span className="flex h-8 w-8 items-center justify-center rounded-full bg-gradient-to-br from-zinc-600 to-zinc-800 text-[11px] font-semibold text-white ring-1 ring-white/15">
          {initials(user.name, user.email)}
        </span>
        <span className="hidden max-w-[120px] truncate text-sm font-medium text-white sm:inline">{shortName}</span>
        <ChevronDown className={"h-4 w-4 text-zinc-400 transition " + (open ? "rotate-180" : "")} />
      </button>

      {open && (
        <div
          role="menu"
          className="absolute right-0 top-12 z-40 w-72 overflow-hidden rounded-xl border border-white/10 bg-[#0d0d10] shadow-2xl shadow-black/60"
        >
          <div className="border-b border-white/10 px-4 py-3">
            <p className="truncate text-sm font-semibold text-white">{user.name || "Guest"}</p>
            <p className="truncate font-mono text-[11px] text-zinc-500">{user.email}</p>
            <div className="mt-2 flex items-center gap-1.5">
              <span
                className={
                  "rounded px-1.5 py-0.5 font-mono text-[10px] " +
                  (signedIn ? "bg-red-500/10 text-red-300" : "bg-zinc-800 text-zinc-400")
                }
              >
                {signedIn ? (demoMode ? "demo session" : "signed in") : "guest session"}
              </span>
              <span className="rounded border border-red-500/30 bg-red-500/15 px-1.5 py-0.5 font-mono text-[10px] uppercase text-red-300">
                {activeRole}
              </span>
            </div>
          </div>

          <div className="border-b border-white/10 p-3">
            <label htmlFor="profile-org" className="mb-1.5 block text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
              Organization
            </label>
            <select
              id="profile-org"
              aria-label="Switch organization"
              value={activeOrg?.id || ""}
              onChange={(e) => setActiveOrgId(e.target.value)}
              className="w-full rounded-md border border-white/10 bg-[#111114] px-2 py-1.5 text-xs text-zinc-100 focus:border-red-500 focus:outline-none"
            >
              {orgs.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}
                </option>
              ))}
            </select>
            {memberships.length > 0 && (
              <p className="mt-1.5 text-[10px] text-zinc-500">
                Member of {memberships.length} organization{memberships.length === 1 ? "" : "s"}
              </p>
            )}
          </div>

          <div className="border-b border-white/10 p-3">
            <label htmlFor="profile-role" className="mb-1.5 block text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
              RBAC Role{demoMode ? " (Demo Mode)" : " (UI preview)"}
            </label>
            <select
              id="profile-role"
              aria-label="Switch active RBAC role"
              value={activeRole}
              onChange={(e) => switchRole(e.target.value as OrgRole)}
              className="w-full rounded-md border border-white/10 bg-[#111114] px-2 py-1.5 font-mono text-xs text-zinc-100 focus:border-red-500 focus:outline-none"
            >
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {r}
                </option>
              ))}
            </select>
          </div>

          <div className="p-2">
            {signedIn ? (
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  setOpen(false);
                  signOut();
                  router.push("/login");
                }}
                className="flex w-full items-center gap-2 rounded-md px-2 py-2 text-left text-xs text-zinc-300 transition hover:bg-white/[0.05] hover:text-white"
              >
                <LogOut className="h-3.5 w-3.5" /> Sign Out
              </button>
            ) : (
              <Link
                href="/login"
                role="menuitem"
                onClick={() => setOpen(false)}
                className="flex w-full items-center gap-2 rounded-md px-2 py-2 text-left text-xs text-red-300 transition hover:bg-red-500/10"
              >
                <LogIn className="h-3.5 w-3.5" /> Sign In
              </Link>
            )}
            <Link
              href="/settings"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex w-full items-center gap-2 rounded-md px-2 py-2 text-left text-xs text-zinc-300 transition hover:bg-white/[0.05] hover:text-white"
            >
              <Settings className="h-3.5 w-3.5" /> Settings
            </Link>
          </div>
        </div>
      )}
    </div>
  );
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const { ready, signedIn, sessionExpired } = useConsole();
  const isLogin = pathname === "/login" || pathname === "/auth/callback";
  // Upgrade 8: public legal pages render standalone (no sidebar/top bar, no auth redirect).
  const isLegalPage = pathname === "/privacy" || pathname === "/terms" || pathname === "/status";
  const { demoMode } = useConsole();
  // Upgrade 1: public landing page renders without the console sidebar/top bar.
  const isPublicLanding =
    pathname === "/welcome" || (pathname === "/" && (!ready || (!signedIn && !demoMode)));

  // Upgrade 16: on live deployments a signed-out visitor (and never Demo Mode) who opens a
  // protected console route is sent to /login instead of seeing an empty shell.
  // Offline Demo Mode keeps demoMode=true, so the offline demo console is unaffected.
  const requiresSignIn = ready && !signedIn && !demoMode && !isPublicRoute(pathname);
  useEffect(() => {
    if (requiresSignIn) {
      const next = pathname && pathname !== "/" ? "?next=" + encodeURIComponent(pathname) : "";
      router.replace("/login" + next);
    }
  }, [requiresSignIn, pathname, router]);

  if (isLogin) {
    return <div className="min-h-screen bg-[#09090b] px-4 text-zinc-100">{children}</div>;
  }

  if (isLegalPage) {
    return <div className="min-h-screen bg-[#050506] text-white">{children}</div>;
  }

  if (isPublicLanding) {
    return <div className="min-h-screen bg-[#050506] text-white">{children}</div>;
  }

  if (requiresSignIn) {
    return (
      <div
        data-testid="auth-redirect-gate"
        className="flex min-h-screen items-center justify-center bg-[#09090b] px-4 text-xs text-zinc-400"
      >
        Redirecting to sign in...
      </div>
    );
  }

  return (
    <div className="flex min-h-screen bg-[#09090b] text-white">
      {/* Persistent Left Sidebar */}
      <aside className="sticky top-0 hidden h-screen w-[236px] shrink-0 flex-col border-r border-white/10 bg-[#050506] md:flex">
        <div className="flex h-[72px] items-center gap-2.5 px-5">
          <Zap className="h-7 w-7 fill-red-500 text-red-500 drop-shadow-[0_0_10px_rgba(239,68,68,0.45)]" strokeWidth={1.5} />
          <span className="text-xl font-bold tracking-tight text-white">PopDeploy</span>
        </div>

        <nav className="flex-1 space-y-1 overflow-y-auto px-3 py-2">
          {NAV_ITEMS.map((item) => {
            const active = pathname === item.href;
            const Icon = item.icon;
            return (
              <Link
                key={item.href}
                href={item.href}
                aria-current={active ? "page" : undefined}
                className={
                  "relative flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm transition " +
                  (active
                    ? "bg-white/[0.06] font-medium text-white"
                    : "text-zinc-400 hover:bg-white/[0.03] hover:text-white")
                }
              >
                {active && <span aria-hidden className="absolute inset-y-1.5 left-0 w-[3px] rounded-r bg-red-500" />}
                <Icon className={"h-[18px] w-[18px] shrink-0 " + (active ? "text-white" : "text-zinc-400")} />
                {item.label}
              </Link>
            );
          })}
        </nav>

        <PlanCard />
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Bar */}
        <header className="sticky top-0 z-30 flex h-[72px] items-center justify-between gap-3 border-b border-white/10 bg-[#09090b]/90 px-4 backdrop-blur-md sm:px-6">
          <div className="flex min-w-0 items-center gap-3">
            <Link href="/" className="flex items-center gap-1.5 md:hidden" aria-label="PopDeploy home">
              <Zap className="h-5 w-5 fill-red-500 text-red-500" />
            </Link>
            <ProjectSwitcher />
            <ApiStatusPill />
          </div>

          <div className="flex items-center gap-2 sm:gap-3">
            {!signedIn && (
              <Link
                href="/login"
                className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-red-500/30 bg-red-500/10 px-3 text-xs font-medium text-red-300 hover:bg-red-500/20"
              >
                <LogIn className="h-3.5 w-3.5" /> Sign In
              </Link>
            )}
            <button
              type="button"
              onClick={openGuidedTour}
              data-testid="open-guided-tour-btn"
              className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-white/10 bg-[#0d0d10] px-3 text-xs font-medium text-zinc-200 transition hover:border-red-500/40 hover:bg-red-500/10 hover:text-white"
            >
              <Compass className="h-3.5 w-3.5 text-red-400" />
              <span className="hidden sm:inline">Guided Tour</span>
            </button>
            <JobsDrawerButton variant="bell" />
            <ProfileMenu />
          </div>
        </header>

        {/* Mobile Nav */}
        <div className="flex gap-1 overflow-x-auto border-b border-white/10 bg-[#0b0b0e] px-3 py-2 md:hidden">
          {NAV_ITEMS.map((item) => {
            const active = pathname === item.href;
            return (
              <Link
                key={item.href}
                href={item.href}
                className={
                  "shrink-0 rounded-md px-2.5 py-1.5 text-xs font-medium " +
                  (active ? "border-b-2 border-red-500 bg-white/[0.07] text-white" : "text-zinc-400 hover:text-white")
                }
              >
                {item.label}
              </Link>
            );
          })}
        </div>

        <EmailVerificationBanner />
        {sessionExpired && (
          <div className="flex items-center justify-between gap-3 border-b border-amber-500/30 bg-amber-500/10 px-5 py-2 text-xs text-amber-200">
            <span>Your session expired or is no longer valid. Please sign in again.</span>
            <Link href="/login" className="rounded-md border border-amber-500/40 px-2 py-1 font-medium hover:bg-amber-500/20">
              Sign in again
            </Link>
          </div>
        )}
        <main className="mx-auto w-full max-w-[1440px] flex-1 px-4 py-6 sm:px-7">
          {!ready ? (
            <div className="flex h-64 items-center justify-center text-xs text-zinc-400">Initializing PopDeploy console...</div>
          ) : (
            <ErrorBoundary>{children}</ErrorBoundary>
          )}
        </main>
      </div>
      <GuidedTourModal />
    </div>
  );
}
