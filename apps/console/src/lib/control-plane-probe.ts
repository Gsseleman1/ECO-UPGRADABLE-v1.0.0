import type { AuthConfig } from "@eco/shared-types";
import { apiClient, getApiBaseUrl, isPopdeployProductionHost } from "@/lib/api";

export const CONTROL_PLANE_RETRY_DELAY_MS = 700;

export type ControlPlaneState = "checking" | "online" | "offline";

// Remember the last live auth config so a later failed probe still respects disabled demo logins.
let knownDemoLoginEnabled: boolean | null = null;

export function rememberAuthConfig(cfg: AuthConfig): void {
  knownDemoLoginEnabled = cfg.demo_login_enabled !== false;
}

export function isProductionControlPlane(): boolean {
  if (typeof window === "undefined") return false;
  if (isPopdeployProductionHost()) return true;
  try {
    const host = new URL(getApiBaseUrl(), window.location.href).hostname.toLowerCase();
    return host === "popdeploy.dev" || host.endsWith(".popdeploy.dev");
  } catch {
    return false;
  }
}

export function isDemoLoginDisabled(): boolean {
  return knownDemoLoginEnabled === false;
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** Retry a failed startup health probe once, before the console chooses offline Demo Mode. */
export async function checkInitialHealth(isCancelled: () => boolean = () => false) {
  const first = await apiClient.checkHealth();
  if (first.online || isCancelled()) return first;
  await delay(CONTROL_PLANE_RETRY_DELAY_MS);
  if (isCancelled()) return first;
  return apiClient.checkHealth();
}

/** Read the live auth config, retrying exactly once after a short delay. */
export async function getLoginAuthConfig(isCancelled: () => boolean = () => false): Promise<AuthConfig> {
  try {
    const cfg = await apiClient.getAuthConfig({ forceLive: true, retries: 0 });
    rememberAuthConfig(cfg);
    return cfg;
  } catch (err) {
    if (isCancelled()) throw err;
    await delay(CONTROL_PLANE_RETRY_DELAY_MS);
    if (isCancelled()) throw err;
    const cfg = await apiClient.getAuthConfig({ forceLive: true, retries: 0 });
    rememberAuthConfig(cfg);
    return cfg;
  }
}
