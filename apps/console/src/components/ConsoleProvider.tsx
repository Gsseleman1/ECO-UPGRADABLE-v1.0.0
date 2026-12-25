"use client";

import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import type { Organization, OrgMembership, OrgRole, Project, User } from "@eco/shared-types";
import {
  apiClient,
  ApiClientError,
  clearStoredDemoMode,
  clearStoredSession,
  hasStoredDemoSession,
  onUnauthorized,
  readStoredDemoFlag,
  readStoredToken,
  readStoredUser,
  storeSession,
} from "@/lib/api";
import { DEMO_USERS } from "@/lib/demo-data";
import { ToastStack, type ToastItem } from "./Toast";

interface ConsoleContextValue {
  ready: boolean;
  apiOnline: boolean;
  apiBackend: string;
  demoMode: boolean;
  activeRole: OrgRole;
  user: User;
  orgs: Organization[];
  activeOrg: Organization | null;
  projects: Project[];
  activeProject: Project | null;
  setActiveOrgId: (id: string) => void;
  setActiveProjectId: (id: string) => void;
  switchRole: (role: OrgRole) => Promise<void>;
  refreshWorkspace: () => Promise<void>;
  notify: (title: string, variant?: ToastItem["variant"], description?: string) => void;
  handleError: (err: unknown, fallback?: string) => string;
  // Batch 5 auth
  signedIn: boolean;
  sessionExpired: boolean;
  memberships: OrgMembership[];
  signIn: (email: string, name: string | undefined, opts: { demo: boolean; mfaCode?: string; password?: string; turnstileToken?: string }) => Promise<void>;
  /** Milestone 1: adopt a session token returned by /auth/signup (or another auth flow). */
  adoptSession: (token: string, user: User) => Promise<void>;
  /** Milestone 1: reload the current user from /auth/me (e.g. after email verification). */
  refreshUser: () => Promise<void>;
  signOut: () => void;
  continueAsDemo: (role?: OrgRole) => Promise<void>;
  /**
   * Upgrade 11: leave Demo Mode and clear the persisted demo flag/session from localStorage
   * so live sign-in and OAuth are never hijacked by a stale demo flag. When a demo session
   * was active it is signed out locally.
   */
  exitDemoMode: () => void;
}

const ConsoleContext = createContext<ConsoleContextValue | null>(null);

function roleForUser(memberships: OrgMembership[], orgId?: string): OrgRole {
  const m = (orgId && memberships.find((x) => x.org_id === orgId)) || memberships[0];
  return m?.role || "viewer";
}

export function ConsoleProvider({ children }: { children: React.ReactNode }) {
  const [ready, setReady] = useState(false);
  const [apiOnline, setApiOnline] = useState(false);
  const [apiBackend, setApiBackend] = useState("demo");
  const [demoMode, setDemoMode] = useState(true);
  const [activeRole, setActiveRole] = useState<OrgRole>("owner");
  const [user, setUser] = useState<User>(DEMO_USERS.owner);
  const [orgs, setOrgs] = useState<Organization[]>([]);
  const [activeOrgId, setActiveOrgIdState] = useState<string>("org_acme_01");
  const [projects, setProjects] = useState<Project[]>([]);
  const [activeProjectId, setActiveProjectIdState] = useState<string>("prj_edge_01");
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [signedIn, setSignedIn] = useState(false);
  const [sessionExpired, setSessionExpired] = useState(false);
  const [memberships, setMemberships] = useState<OrgMembership[]>([]);
  const signedInRef = useRef(false);

  const notify = useCallback(
    (title: string, variant: ToastItem["variant"] = "info", description?: string) => {
      const id = Math.random().toString(16).slice(2, 10);
      setToasts((prev) => [...prev, { id, title, variant, description }]);
      setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id));
      }, 4200);
    },
    []
  );

  const handleError = useCallback(
    (err: unknown, fallback = "Operation failed"): string => {
      const msg =
        err instanceof ApiClientError
          ? err.message
          : err instanceof Error
          ? err.message
          : fallback;
      notify(fallback, "error", msg);
      return msg;
    },
    [notify]
  );

  const loadWorkspace = useCallback(async (role: OrgRole, useDemo: boolean) => {
    apiClient.setMode(useDemo);
    apiClient.setActiveRole(role);
    const demoUser = DEMO_USERS[role];
    const session = await apiClient.login(demoUser.email, demoUser.name);
    setUser(session.user);
    setMemberships(session.memberships || []);
    const orgList = await apiClient.listOrgs();
    setOrgs(orgList);
    const chosenOrg = orgList.find((o) => o.id === activeOrgId) || orgList[0] || null;
    if (chosenOrg) {
      setActiveOrgIdState(chosenOrg.id);
      const projList = await apiClient.listProjects(chosenOrg.id);
      setProjects(projList);
      setActiveProjectIdState((prev) =>
        projList.some((p) => p.id === prev) ? prev : projList[0]?.id || ""
      );
    }
  }, [activeOrgId]);

  // Hydrate a stored JWT session via /auth/me.
  const hydrateStoredSession = useCallback(async (token: string, useDemo: boolean) => {
    apiClient.setMode(useDemo);
    apiClient.setToken(token);
    const me = await apiClient.me();
    const ms = me.memberships || [];
    const role = roleForUser(ms);
    apiClient.setActiveRole(role);
    setActiveRole(role);
    setUser(me.user);
    setMemberships(ms);
    storeSession(token, me.user, useDemo);
    const orgList = await apiClient.listOrgs();
    setOrgs(orgList);
    const chosenOrg = orgList.find((o) => o.id === ms[0]?.org_id) || orgList[0] || null;
    if (chosenOrg) {
      setActiveOrgIdState(chosenOrg.id);
      const projList = await apiClient.listProjects(chosenOrg.id);
      setProjects(projList);
      setActiveProjectIdState((prev) => (projList.some((p) => p.id === prev) ? prev : projList[0]?.id || ""));
    } else {
      setProjects([]);
    }
    signedInRef.current = true;
    setSignedIn(true);
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const health = await apiClient.checkHealth();
      if (cancelled) return;
      setApiOnline(health.online);
      setApiBackend(health.backend);
      const stored = readStoredToken();
      const storedDemo = readStoredDemoFlag();
      if (stored && (!storedDemo || !health.online || stored.startsWith("demo_jwt_"))) {
        const useDemo = storedDemo || !health.online || stored.startsWith("demo_jwt_");
        try {
          await hydrateStoredSession(stored, useDemo);
          setDemoMode(useDemo);
          if (!cancelled) setReady(true);
          return;
        } catch (err) {
          clearStoredSession();
          apiClient.setToken("");
          if (err instanceof ApiClientError && err.status === 401) setSessionExpired(true);
        }
      } else if (stored && storedDemo && health.online) {
        // A demo session was stored but the live API is reachable: keep it as demo.
        try {
          await hydrateStoredSession(stored, true);
          setDemoMode(true);
          if (!cancelled) setReady(true);
          return;
        } catch {
          clearStoredSession();
        }
      }
      const useDemo = !health.online;
      setDemoMode(useDemo);
      try {
        await loadWorkspace("owner", useDemo);
      } catch {
        setDemoMode(true);
        await loadWorkspace("owner", true);
      }
      if (!cancelled) setReady(true);
    })();
    return () => {
      cancelled = true;
    };
  }, [loadWorkspace, hydrateStoredSession]);

  useEffect(() => {
    return onUnauthorized(() => {
      if (!signedInRef.current) return;
      signedInRef.current = false;
      setSignedIn(false);
      setSessionExpired(true);
      notify("Session expired", "error", "Your session is no longer valid. Please sign in again.");
    });
  }, [notify]);

  const signIn = useCallback(
    async (email: string, name: string | undefined, opts: { demo: boolean; mfaCode?: string; password?: string; turnstileToken?: string }) => {
      const useDemo = opts.demo || !apiOnline;
      apiClient.setMode(useDemo);
      apiClient.setToken("");
      const session = await apiClient.login(
        email.trim(),
        name?.trim() || undefined,
        opts.mfaCode || opts.password || opts.turnstileToken
          ? {
              ...(opts.mfaCode ? { mfa_code: opts.mfaCode.trim() } : {}),
              ...(opts.password ? { password: opts.password } : {}),
              ...(opts.turnstileToken ? { turnstile_token: opts.turnstileToken } : {}),
            }
          : undefined
      );
      storeSession(session.token, session.user, useDemo);
      apiClient.setToken(session.token);
      const me = await apiClient.me().catch(() => session);
      const ms = me.memberships || session.memberships || [];
      const role = roleForUser(ms);
      apiClient.setActiveRole(role);
      setActiveRole(role);
      setUser(me.user || session.user);
      setMemberships(ms);
      setDemoMode(useDemo);
      const orgList = await apiClient.listOrgs();
      setOrgs(orgList);
      const chosenOrg = orgList.find((o) => o.id === ms[0]?.org_id) || orgList[0] || null;
      if (chosenOrg) {
        setActiveOrgIdState(chosenOrg.id);
        const projList = await apiClient.listProjects(chosenOrg.id);
        setProjects(projList);
        setActiveProjectIdState(projList[0]?.id || "");
      } else {
        setProjects([]);
        setActiveProjectIdState("");
      }
      signedInRef.current = true;
      setSignedIn(true);
      setSessionExpired(false);
      notify("Signed in", "success", (me.user || session.user).email + (useDemo ? " (Demo Mode)" : ""));
    },
    [apiOnline, notify]
  );

  const adoptSession = useCallback(
    async (token: string, user: User) => {
      apiClient.setMode(false);
      storeSession(token, user, false);
      apiClient.setToken(token);
      await hydrateStoredSession(token, false);
      setDemoMode(false);
      setSessionExpired(false);
      notify("Welcome to PopDeploy", "success", user.email);
    },
    [hydrateStoredSession, notify]
  );

  const refreshUser = useCallback(async () => {
    try {
      const me = await apiClient.me();
      if (me?.user) setUser(me.user);
    } catch {
      // ignore; the unauthorized handler deals with expired sessions
    }
  }, []);

  const continueAsDemo = useCallback(
    async (role: OrgRole = "owner") => {
      apiClient.setToken("");
      setActiveRole(role);
      await loadWorkspace(role, true);
      setDemoMode(true);
      const u = DEMO_USERS[role];
      storeSession("demo_jwt_" + role, u, true);
      signedInRef.current = true;
      setSignedIn(true);
      setSessionExpired(false);
      notify("Continuing in Demo Mode", "info", "Acting as " + u.email);
    },
    [loadWorkspace, notify]
  );

  const exitDemoMode = useCallback(() => {
    const wasDemoSession = hasStoredDemoSession() || apiClient.getToken().startsWith("demo_jwt_");
    clearStoredDemoMode();
    apiClient.setMode(false);
    setDemoMode(false);
    if (wasDemoSession && signedInRef.current) {
      // The active session was an in-browser demo session; drop it so the console
      // does not keep showing Acme Cloud demo data after leaving Demo Mode.
      apiClient.setToken("");
      signedInRef.current = false;
      setSignedIn(false);
    } else if (apiClient.getToken().startsWith("demo_jwt_")) {
      apiClient.setToken("");
    }
  }, []);

  const signOut = useCallback(() => {
    clearStoredSession();
    clearStoredDemoMode();
    apiClient.setToken("");
    signedInRef.current = false;
    setSignedIn(false);
    setSessionExpired(false);
    // Upgrade 11: after signing out, only stay in Demo Mode when the live API is unreachable.
    if (apiOnline) {
      apiClient.setMode(false);
      setDemoMode(false);
    }
    notify("Signed out", "info");
  }, [notify, apiOnline]);

  const switchRole = useCallback(
    async (role: OrgRole) => {
      setActiveRole(role);
      try {
        if (signedInRef.current && !demoMode) {
          // Signed-in live sessions keep their real identity; the switcher only previews UI gating.
          apiClient.setActiveRole(role);
          notify("Previewing UI as " + role.toUpperCase(), "info", "API permissions still follow your signed-in membership.");
          return;
        }
        await loadWorkspace(role, demoMode);
        if (signedInRef.current) storeSession("demo_jwt_" + role, DEMO_USERS[role], true);
        notify("Switched active role to " + role.toUpperCase(), "info", "Acting as " + DEMO_USERS[role].email);
      } catch (err) {
        handleError(err, "Failed to switch role");
      }
    },
    [demoMode, loadWorkspace, notify, handleError]
  );

  const setActiveOrgId = useCallback(async (id: string) => {
    setActiveOrgIdState(id);
    const projList = await apiClient.listProjects(id);
    setProjects(projList);
    setActiveProjectIdState(projList[0]?.id || "");
  }, []);

  const refreshWorkspace = useCallback(async () => {
    if (signedInRef.current) {
      const token = apiClient.getToken();
      await hydrateStoredSession(token, demoMode);
      return;
    }
    await loadWorkspace(activeRole, demoMode);
  }, [activeRole, demoMode, loadWorkspace, hydrateStoredSession]);

  const activeOrg = orgs.find((o) => o.id === activeOrgId) || orgs[0] || null;
  const activeProject = projects.find((p) => p.id === activeProjectId) || projects[0] || null;

  return (
    <ConsoleContext.Provider
      value={{
        ready,
        apiOnline,
        apiBackend,
        demoMode,
        activeRole,
        user,
        orgs,
        activeOrg,
        projects,
        activeProject,
        setActiveOrgId,
        setActiveProjectId: setActiveProjectIdState,
        switchRole,
        refreshWorkspace,
        notify,
        handleError,
        signedIn,
        sessionExpired,
        memberships,
        signIn,
        signOut,
        continueAsDemo,
        exitDemoMode,
        adoptSession,
        refreshUser,
      }}
    >
      {children}
      <ToastStack toasts={toasts} onDismiss={(id) => setToasts((prev) => prev.filter((t) => t.id !== id))} />
    </ConsoleContext.Provider>
  );
}

export function useConsole() {
  const ctx = useContext(ConsoleContext);
  if (!ctx) throw new Error("useConsole must be used inside ConsoleProvider");
  return ctx;
}

export { readStoredUser };
