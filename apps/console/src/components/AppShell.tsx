"use client";

import React from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  Activity,
  ArrowUpCircle,
  Cloud,
  Database,
  HardDrive,
  Layers,
  Rocket,
  ShieldCheck,
  Settings,
  KeyRound,
  ScrollText,
  Receipt,
  LogOut,
  LogIn,
} from "lucide-react";
import { useRouter } from "next/navigation";
import type { OrgRole } from "@eco/shared-types";
import { useConsole } from "./ConsoleProvider";
import { RoleBadge } from "./ui";
import { JobsDrawerButton } from "./JobsDrawer";

const NAV_ITEMS = [
  { href: "/", label: "Overview", icon: Activity },
  { href: "/deployments", label: "Deployments", icon: Rocket },
  { href: "/databases", label: "Databases", icon: Database },
  { href: "/storage", label: "Storage (R2)", icon: HardDrive },
  { href: "/upgrades", label: "Upgrade Engine", icon: ArrowUpCircle },
  { href: "/identity", label: "Identity & Access", icon: ShieldCheck },
  { href: "/env", label: "Environment Variables", icon: KeyRound },
  { href: "/audit", label: "Audit Log", icon: ScrollText },
  { href: "/usage", label: "Usage & Billing", icon: Receipt },
  { href: "/settings", label: "Settings", icon: Settings },
];

const ROLES: OrgRole[] = ["owner", "admin", "developer", "viewer"];

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const {
    ready,
    demoMode,
    apiBackend,
    activeRole,
    user,
    orgs,
    activeOrg,
    projects,
    activeProject,
    setActiveOrgId,
    setActiveProjectId,
    switchRole,
    signedIn,
    sessionExpired,
    signOut,
  } = useConsole();
  const router = useRouter();
  const isLogin = pathname === "/login";

  if (isLogin) {
    return (
      <div className="min-h-screen bg-[#09090b] px-4 text-zinc-100">
        {children}
      </div>
    );
  }

  return (
    <div className="flex min-h-screen bg-[#09090b] text-zinc-100">
      {/* Persistent Left Sidebar */}
      <aside className="hidden w-64 shrink-0 flex-col border-r border-[#27272a] bg-[#0b0b0e] md:flex">
        <div className="flex h-14 items-center gap-2.5 border-b border-[#27272a] px-5">
          <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-emerald-500/15 ring-1 ring-emerald-500/40">
            <Cloud className="h-4 w-4 text-emerald-400" />
          </div>
          <div className="leading-tight">
            <span className="block text-sm font-semibold tracking-tight text-zinc-100">
              ECO UPGRADABLE
            </span>
            <span className="block font-mono text-[10px] uppercase tracking-wider text-zinc-500">
              Cloudflare-First Plane
            </span>
          </div>
        </div>

        <nav className="flex-1 space-y-1 p-3">
          {NAV_ITEMS.map((item) => {
            const active = pathname === item.href;
            const Icon = item.icon;
            return (
              <Link
                key={item.href}
                href={item.href}
                className={
                  "flex items-center gap-2.5 rounded-lg px-3 py-2 text-xs font-medium transition " +
                  (active
                    ? "bg-zinc-900 text-emerald-400 ring-1 ring-[#27272a]"
                    : "text-zinc-400 hover:bg-zinc-900/60 hover:text-zinc-100")
                }
              >
                <Icon className="h-4 w-4 shrink-0" />
                {item.label}
              </Link>
            );
          })}
        </nav>

        <div className="border-t border-[#27272a] p-4">
          <div className="rounded-lg border border-[#27272a] bg-[#111113] p-3">
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-medium text-zinc-400">API Status</span>
              <span
                className={
                  "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 font-mono text-[10px] font-medium " +
                  (demoMode
                    ? "bg-amber-500/10 text-amber-300 ring-1 ring-amber-500/30"
                    : "bg-emerald-500/10 text-emerald-300 ring-1 ring-emerald-500/30")
                }
              >
                <span className={"h-1.5 w-1.5 rounded-full " + (demoMode ? "bg-amber-400" : "bg-emerald-400")} />
                {demoMode ? "Demo Mode" : "Live API (" + apiBackend + ")"}
              </span>
            </div>
            <p className="mt-2 truncate font-mono text-[11px] text-zinc-500">
              {user.email}
            </p>
            <div className="mt-3 flex items-center justify-between gap-2 border-t border-[#27272a] pt-2.5">
              <span
                className={
                  "rounded px-1.5 py-0.5 font-mono text-[10px] " +
                  (signedIn ? "bg-emerald-500/10 text-emerald-300" : "bg-zinc-800 text-zinc-400")
                }
              >
                {signedIn ? "signed in" : "guest session"}
              </span>
              {signedIn ? (
                <button
                  type="button"
                  onClick={() => {
                    signOut();
                    router.push("/login");
                  }}
                  className="inline-flex items-center gap-1 text-[11px] text-zinc-400 hover:text-zinc-100"
                >
                  <LogOut className="h-3 w-3" /> Sign out
                </button>
              ) : (
                <Link href="/login" className="inline-flex items-center gap-1 text-[11px] text-emerald-400 hover:text-emerald-300">
                  <LogIn className="h-3 w-3" /> Sign in
                </Link>
              )}
            </div>
          </div>
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Bar */}
        <header className="sticky top-0 z-30 flex h-14 flex-wrap items-center justify-between gap-3 border-b border-[#27272a] bg-[#09090b]/90 px-5 backdrop-blur-md">
          <div className="flex items-center gap-2 text-xs">
            <Layers className="h-4 w-4 text-zinc-500" />
            <select
              aria-label="Select organization"
              value={activeOrg?.id || ""}
              onChange={(e) => setActiveOrgId(e.target.value)}
              className="rounded-md border border-[#27272a] bg-[#111113] px-2.5 py-1.5 text-xs font-medium text-zinc-100 focus:border-emerald-500 focus:outline-none"
            >
              {orgs.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}
                </option>
              ))}
            </select>
            <span className="text-zinc-600">/</span>
            <select
              aria-label="Select project"
              value={activeProject?.id || ""}
              onChange={(e) => setActiveProjectId(e.target.value)}
              className="rounded-md border border-[#27272a] bg-[#111113] px-2.5 py-1.5 text-xs font-medium text-zinc-100 focus:border-emerald-500 focus:outline-none"
            >
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
            {activeProject && (
              <span className="hidden rounded-md border border-[#27272a] bg-zinc-900 px-2 py-1 font-mono text-[11px] text-sky-300 sm:inline-block">
                v{activeProject.platform_version}
              </span>
            )}
          </div>

          <div className="flex items-center gap-3">
            <div className="hidden items-center gap-2 md:flex">
              <span className="max-w-[180px] truncate font-mono text-[11px] text-zinc-400" title={user.email}>
                {user.email}
              </span>
              {signedIn ? (
                <button
                  type="button"
                  onClick={() => {
                    signOut();
                    router.push("/login");
                  }}
                  className="inline-flex items-center gap-1 rounded-md border border-[#27272a] px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-600"
                >
                  <LogOut className="h-3 w-3" /> Sign Out
                </button>
              ) : (
                <Link
                  href="/login"
                  className="inline-flex items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2 py-1 text-[11px] text-emerald-300 hover:bg-emerald-500/20"
                >
                  <LogIn className="h-3 w-3" /> Sign In
                </Link>
              )}
            </div>
            <JobsDrawerButton />
            <div className="flex items-center gap-2">
              <span className="hidden text-[11px] text-zinc-400 sm:inline">RBAC Role:</span>
              <select
                aria-label="Switch active RBAC role"
                value={activeRole}
                onChange={(e) => switchRole(e.target.value as OrgRole)}
                className="rounded-md border border-[#27272a] bg-[#111113] px-2 py-1 font-mono text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none"
              >
                {ROLES.map((r) => (
                  <option key={r} value={r}>
                    {r}
                  </option>
                ))}
              </select>
              <RoleBadge role={activeRole} />
            </div>
          </div>
        </header>

        {/* Mobile Nav */}
        <div className="flex gap-1 overflow-x-auto border-b border-[#27272a] bg-[#0b0b0e] px-3 py-2 md:hidden">
          {NAV_ITEMS.map((item) => {
            const active = pathname === item.href;
            return (
              <Link
                key={item.href}
                href={item.href}
                className={
                  "shrink-0 rounded-md px-2.5 py-1.5 text-xs font-medium " +
                  (active ? "bg-zinc-800 text-emerald-400" : "text-zinc-400")
                }
              >
                {item.label}
              </Link>
            );
          })}
        </div>

        {sessionExpired && (
          <div className="flex items-center justify-between gap-3 border-b border-amber-500/30 bg-amber-500/10 px-5 py-2 text-xs text-amber-200">
            <span>Your session expired or is no longer valid. Please sign in again.</span>
            <Link href="/login" className="rounded-md border border-amber-500/40 px-2 py-1 font-medium hover:bg-amber-500/20">
              Sign in again
            </Link>
          </div>
        )}
        <main className="mx-auto w-full max-w-6xl flex-1 p-5 sm:p-7">
          {!ready ? (
            <div className="flex h-64 items-center justify-center text-xs text-zinc-400">
              Initializing ECO UPGRADABLE console...
            </div>
          ) : (
            children
          )}
        </main>
      </div>
    </div>
  );
}
