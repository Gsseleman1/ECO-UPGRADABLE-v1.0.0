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
import { checkInitialHealth, rememberAuthConfig } from "@/lib/control-plane-probe";
import { ToastStack, type ToastItem } from "./Toast";

/** Upgrade 16: neutral placeholder shown before/without a session (never a demo persona). */
const EMPTY_USER: User = { id: "", email: "", name: "", created_at: "" };

// Upgrade 40: client-side navigations must not re-block an already hydrated console.
let bootstrappedOnce = false;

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
  /** Upgrade 41: optimistically insert a newly created project and select it immediately. */
  addProject: (project: Project) => void;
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
  const [ready, setReady] = useState(bootstrappedOnce);
  const [apiOnline, setApiOnline] = useState(false);
  const [apiBackend, setApiBackend] = useState("demo");
  // Upgrade 16: never start in Demo Mode or as a demo persona; bootstrap decides.
  const [demoMode, setDemoMode] = useState(false);
  const [activeRole, setActiveRole] = useState<OrgRole>("owner");
  const [user, setUser] = useState<User>(EMPTY_USER);
  const [orgs, setOrgs] = useState<Organization[]>([]);
  const [activeOrgId, setActiveOrgIdState] = useState<string>("");
  const activeOrgIdRef = useRef("");
  const [projects, setProjects] = useState<Project[]>([]);
  const [activeProjectId, setActiveProjectIdState] = useState<string>("");
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [signedIn, setSignedIn] = useState(false);
  const [sessionExpired, setSessionExpired] = useState(false);
  const [memberships, setMemberships] = useState<OrgMembership[]>([]);
  const signedInRef = useRef(false);
  const assignActiveOrgId = useCallback((id: string) => {
    activeOrgIdRef.current = id;
    setActiveOrgIdState(id);
  }, []);

  // Loading the offline demo workspace changes activeOrgId and reruns bootstrap.
  // Reuse the settled offline result so startup still probes at most twice.
  const offlineHealthRef = useRef<{ online: boolean; backend: string } | null>(null);
  /**
   * Upgrade 16: whether Demo Mode may be entered at all.
   * - live API reachable: only when /auth/config reports demo_login_enabled !== false
   * - live API unreachable: offline in-browser Demo Mode (unchanged)
   * Starts false so nothing can enter Demo Mode before bootstrap has decided.
   */
  const demoAllowedRef = useRef(false);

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
    const chosenOrg = orgList.find((o) => o.id === activeOrgIdRef.current) || orgList[0] || null;
    if (chosenOrg) {
      assignActiveOrgId(chosenOrg.id);
      const projList = await apiClient.listProjects(chosenOrg.id);
      setProjects(projList);
      setActiveProjectIdState((prev) =>
        projList.some((p) => p.id === prev) ? prev : projList[0]?.id || ""
      );
    }
  }, []);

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
      assignActiveOrgId(chosenOrg.id);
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

    // Upgrade 16: reset to a clean signed-out live state (no demo data, no demo persona).
    const resetToSignedOut = () => {
      apiClient.setMode(false);
      apiClient.setToken("");
      setDemoMode(false);
      signedInRef.current = false;
      setSignedIn(false);
      setOrgs([]);
      setProjects([]);
      setMemberships([]);
      assignActiveOrgId("");
      setActiveProjectIdState("");
      setUser(EMPTY_USER);
    };

    (async () => {
      const health = offlineHealthRef.current ?? (await checkInitialHealth(() => cancelled));
      if (cancelled) return;
      offlineHealthRef.current = health.online ? null : health;
      setApiOnline(health.online);
      setApiBackend(health.backend);
      const stored = readStoredToken();
      const storedDemo = readStoredDemoFlag();

      if (!health.online) {
        // Offline Demo Mode (e.g. Playwright ECO_E2E_DEMO=1): preserve the original behavior.
        demoAllowedRef.current = true;
        if (stored) {
          try {
            await hydrateStoredSession(stored, true);
            setDemoMode(true);
            if (!cancelled) (() => { bootstrappedOnce = true; setReady(true); })();
            return;
          } catch (err) {
            clearStoredSession();
            apiClient.setToken("");
            if (err instanceof ApiClientError && err.status === 401) setSessionExpired(true);
          }
        }
        setDemoMode(true);
        try {
          await loadWorkspace("owner", true);
        } catch {
          setDemoMode(true);
        }
        if (!cancelled) (() => { bootstrappedOnce = true; setReady(true); })();
        return;
      }

      // Live API reachable: the server decides whether Demo Mode is allowed at all.
      const authCfg = await apiClient.getAuthConfig({ forceLive: true }).catch(() => null);
      if (cancelled) return;
      if (authCfg) rememberAuthConfig(authCfg);
      const demoAllowed = authCfg ? authCfg.demo_login_enabled !== false : false;
      demoAllowedRef.current = demoAllowed;

      // A demo session is identified by its demo_jwt_* token; a real live token that merely
      // carries a stale demo flag is still a real session (only the flag is dropped).
      const storedIsDemo = Boolean(stored) && stored.startsWith("demo_jwt_");

      if (!demoAllowed) {
        // Production: demo logins disabled. Purge any stale demo flag/session immediately.
        if (storedDemo || (stored && stored.startsWith("demo_jwt_"))) {
          clearStoredDemoMode();
          if (storedIsDemo) {
            clearStoredSession();
            apiClient.setToken("");
          }
        }
        if (stored && !storedIsDemo) {
          try {
            await hydrateStoredSession(stored, false);
            setDemoMode(false);
            if (!cancelled) (() => { bootstrappedOnce = true; setReady(true); })();
            return;
          } catch (err) {
            // Expired/invalid live session: sign out. NEVER fall back to Demo Mode.
            clearStoredSession();
            clearStoredDemoMode();
            if (err instanceof ApiClientError && err.status === 401) setSessionExpired(true);
          }
        }
        resetToSignedOut();
        if (!cancelled) (() => { bootstrappedOnce = true; setReady(true); })();
        return;
      }

      // Demo logins allowed by the live API (local dev / staging).
      if (stored) {
        try {
          await hydrateStoredSession(stored, storedIsDemo);
          setDemoMode(storedIsDemo);
          if (!cancelled) (() => { bootstrappedOnce = true; setReady(true); })();
          return;
        } catch (err) {
          clearStoredSession();
          apiClient.setToken("");
          if (err instanceof ApiClientError && err.status === 401) setSessionExpired(true);
        }
      }
      // Upgrade 16: no stored session -> stay signed out ("/" renders the landing page).
      // Never silently sign in as the demo owner.
      resetToSignedOut();
      if (!cancelled) (() => { bootstrappedOnce = true; setReady(true); })();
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
        assignActiveOrgId(chosenOrg.id);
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
      // Upgrade 16: Demo Mode can never be entered while the live API disables demo logins.
      if (!demoAllowedRef.current) {
        const health = await apiClient.checkHealth();
        if (health.online) {
          const cfg = await apiClient.getAuthConfig({ forceLive: true }).catch(() => null);
          if (!cfg || cfg.demo_login_enabled === false) {
            clearStoredDemoMode();
            throw new ApiClientError(403, "demo_login_disabled", "Demo Mode is disabled on this deployment. Please sign in.");
          }
        }
        demoAllowedRef.current = true;
      }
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
        if (!demoMode || !demoAllowedRef.current) {
          // Upgrade 16: never load a demo persona outside an allowed Demo Mode session.
          apiClient.setActiveRole(role);
          return;
        }
        await loadWorkspace(role, true);
        if (signedInRef.current) storeSession("demo_jwt_" + role, DEMO_USERS[role], true);
        notify("Switched active role to " + role.toUpperCase(), "info", "Acting as " + DEMO_USERS[role].email);
      } catch (err) {
        handleError(err, "Failed to switch role");
      }
    },
    [demoMode, loadWorkspace, notify, handleError]
  );

  const setActiveOrgId = useCallback(async (id: string) => {
    assignActiveOrgId(id);
    const projList = await apiClient.listProjects(id);
    setProjects(projList);
    setActiveProjectIdState(projList[0]?.id || "");
  }, []);

  const addProject = useCallback((project: Project) => {
    setProjects((prev) => (prev.some((p) => p.id === project.id) ? prev : [...prev, project]));
    setActiveProjectIdState(project.id);
  }, []);

  const refreshWorkspace = useCallback(async () => {
    if (signedInRef.current) {
      const token = apiClient.getToken();
      await hydrateStoredSession(token, demoMode);
      return;
    }
    // Upgrade 16: a signed-out live visitor has no workspace to load; never auto-login the demo owner.
    if (!demoMode) return;
    await loadWorkspace(activeRole, true);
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
        addProject,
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
