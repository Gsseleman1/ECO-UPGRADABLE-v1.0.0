"use client";

import React, { useCallback, useEffect, useState } from "react";
import { KeyRound, Radio, Shield, Sparkles, Users } from "lucide-react";
import type {
  ProjectAPIKey,
  ProjectEndUser,
  ProjectRLSPolicy,
  ProjectRealtimeEvent,
} from "@eco/shared-types";
import { useConsole } from "@/components/ConsoleProvider";
import { baasApi } from "@/lib/baas-api";
import { BaaSKeysTab } from "@/components/baas/BaaSKeysTab";
import { BaaSUsersTab } from "@/components/baas/BaaSUsersTab";
import { BaaSRLSTab } from "@/components/baas/BaaSRLSTab";
import { BaaSRealtimeTab } from "@/components/baas/BaaSRealtimeTab";

type TabId = "keys" | "users" | "rls" | "realtime";

const RAW_KEY_STORAGE_PREFIX = "popdeploy_baas_raw_key_";

function readCachedRawKey(projectId: string): string {
  if (!projectId || typeof window === "undefined") return "";
  try {
    return window.sessionStorage.getItem(RAW_KEY_STORAGE_PREFIX + projectId) || "";
  } catch {
    return "";
  }
}

function writeCachedRawKey(projectId: string, key: string): void {
  if (!projectId || typeof window === "undefined") return;
  try {
    if (key) {
      window.sessionStorage.setItem(RAW_KEY_STORAGE_PREFIX + projectId, key);
    } else {
      window.sessionStorage.removeItem(RAW_KEY_STORAGE_PREFIX + projectId);
    }
  } catch {
    // ignore storage quota / private-mode errors
  }
}

export default function BaaSPage() {
  const { activeOrg, activeProject } = useConsole();
  const [tab, setTab] = useState<TabId>("keys");
  const [keys, setKeys] = useState<ProjectAPIKey[]>([]);
  const [users, setUsers] = useState<ProjectEndUser[]>([]);
  const [policies, setPolicies] = useState<ProjectRLSPolicy[]>([]);
  const [events, setEvents] = useState<ProjectRealtimeEvent[]>([]);
  const [rawKeysByProject, setRawKeysByProject] = useState<Record<string, string>>({});
  const [endUserToken, setEndUserToken] = useState("");
  const [loading, setLoading] = useState(true);

  const orgId = activeOrg?.id || "";
  const projectId = activeProject?.id || "";

  // Upgrade 41: scope cached raw API key per projectId and clear end-user token on project switch.
  useEffect(() => {
    setEndUserToken("");
    if (!projectId) return;
    const stored = readCachedRawKey(projectId);
    setRawKeysByProject((prev) =>
      prev[projectId] !== undefined ? prev : { ...prev, [projectId]: stored }
    );
  }, [projectId]);

  const activeRawKey = projectId ? rawKeysByProject[projectId] ?? "" : "";

  const handleRawKeyChange = useCallback(
    (nextKey: string) => {
      if (!projectId) return;
      setRawKeysByProject((prev) => ({ ...prev, [projectId]: nextKey }));
      writeCachedRawKey(projectId, nextKey);
    },
    [projectId]
  );

  const refreshAll = useCallback(async () => {
    if (!orgId || !projectId) return;
    setLoading(true);
    try {
      const [k, u, p, e] = await Promise.all([
        baasApi.listKeys(orgId, projectId),
        baasApi.listEndUsers(orgId, projectId),
        baasApi.listRLSPolicies(orgId, projectId),
        baasApi.listRealtimeEvents(orgId, projectId),
      ]);
      setKeys(k);
      setUsers(u);
      setPolicies(p);
      setEvents(e);
    } catch {
      // keep existing state on transient error
    } finally {
      setLoading(false);
    }
  }, [orgId, projectId]);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  const refreshEvents = useCallback(async () => {
    if (!orgId || !projectId) return;
    const e = await baasApi.listRealtimeEvents(orgId, projectId);
    setEvents(e);
  }, [orgId, projectId]);

  const tabs: Array<{ id: TabId; label: string; icon: React.ComponentType<{ className?: string }> }> = [
    { id: "keys", label: "API Keys & SDK", icon: KeyRound },
    { id: "users", label: "End-User Auth", icon: Users },
    { id: "rls", label: "Visual RLS Policies", icon: Shield },
    { id: "realtime", label: "Auto-REST & Realtime", icon: Radio },
  ];

  return (
    <div className="space-y-6">
      <div className="flex items-start justify-between gap-4 flex-wrap">
        <div>
          <div className="inline-flex items-center gap-1.5 rounded-full border border-red-500/40 bg-red-950/40 px-2.5 py-0.5 text-[11px] font-medium text-red-300 mb-2">
            <Sparkles className="h-3 w-3" /> Supabase-Class BaaS + Edge Platform
          </div>
          <h1 className="text-2xl font-bold tracking-tight text-white">Backend &amp; SDK (BaaS)</h1>
          <p className="text-sm text-zinc-400 mt-1">
            Project-scoped End-User Auth, Auto-Generated Postgres REST API, Visual Row-Level Security, Realtime SSE streams, and <code className="text-zinc-200">@popdeploy/sdk</code>.
          </p>
        </div>
      </div>

      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-xs text-zinc-400">Active API Keys</div>
          <div className="text-2xl font-bold text-white mt-1">
            {keys.filter((k) => !k.revoked_at).length}
          </div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-xs text-zinc-400">Project End-Users</div>
          <div className="text-2xl font-bold text-white mt-1">{users.length}</div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-xs text-zinc-400">RLS Policies</div>
          <div className="text-2xl font-bold text-white mt-1">{policies.length}</div>
        </div>
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4">
          <div className="text-xs text-zinc-400">Realtime Events</div>
          <div className="text-2xl font-bold text-white mt-1">{events.length}</div>
        </div>
      </div>

      <div className="flex items-center gap-2 border-b border-zinc-800 pb-3 overflow-x-auto">
        {tabs.map((t) => {
          const Icon = t.icon;
          const active = tab === t.id;
          return (
            <button
              key={t.id}
              type="button"
              onClick={() => setTab(t.id)}
              className={
                active
                  ? "inline-flex items-center gap-2 rounded-lg bg-red-600 px-3.5 py-2 text-xs font-semibold text-white"
                  : "inline-flex items-center gap-2 rounded-lg border border-zinc-800 bg-zinc-950 px-3.5 py-2 text-xs font-medium text-zinc-300 hover:border-zinc-700 hover:text-white"
              }
            >
              <Icon className="h-3.5 w-3.5" />
              {t.label}
            </button>
          );
        })}
      </div>

      {!projectId ? (
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-6 text-sm text-zinc-400">
          Select or create a project in the top bar to manage its BaaS API keys, end-users, RLS policies, and Realtime stream.
        </div>
      ) : loading && keys.length === 0 ? (
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-6 text-sm text-zinc-400">
          Loading Backend &amp; SDK configuration...
        </div>
      ) : (
        <>
          {tab === "keys" && (
            <BaaSKeysTab
              orgId={orgId}
              projectId={projectId}
              keys={keys}
              activeRawKey={activeRawKey}
              onRawKeyCreated={handleRawKeyChange}
              onRefresh={refreshAll}
            />
          )}
          {tab === "users" && (
            <BaaSUsersTab
              orgId={orgId}
              projectId={projectId}
              users={users}
              activeRawKey={activeRawKey}
              onEndUserToken={setEndUserToken}
              onRefresh={refreshAll}
            />
          )}
          {tab === "rls" && (
            <BaaSRLSTab
              orgId={orgId}
              projectId={projectId}
              policies={policies}
              onRefresh={refreshAll}
            />
          )}
          {tab === "realtime" && (
            <BaaSRealtimeTab
              orgId={orgId}
              projectId={projectId}
              activeRawKey={activeRawKey}
              onRawKeyChange={handleRawKeyChange}
              onRefreshKeys={refreshAll}
              endUserToken={endUserToken}
              events={events}
              onRefreshEvents={refreshEvents}
            />
          )}
        </>
      )}
    </div>
  );
}
