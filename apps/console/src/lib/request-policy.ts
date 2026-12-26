/**
 * Upgrade 39: Console request safety policy.
 *
 * Automatic retries are only allowed when replaying a request cannot duplicate a
 * side effect: idempotent methods (GET/HEAD/OPTIONS/PUT/DELETE) or any request that
 * carries an explicit Idempotency-Key header. POST/PATCH without a key are never retried.
 * Also provides a default per-request timeout so a hung API call cannot freeze UI state.
 */

export const CONSOLE_REQUEST_TIMEOUT_MS = 30000;
const TRANSIENT_STATUSES = new Set([429, 502, 503, 504]);
const IDEMPOTENT_METHODS = new Set(["GET", "HEAD", "OPTIONS", "PUT", "DELETE"]);

function headerValue(headers: HeadersInit | undefined, name: string): string {
  if (!headers) return "";
  const target = name.toLowerCase();
  if (typeof Headers !== "undefined" && headers instanceof Headers) return headers.get(target) || "";
  if (Array.isArray(headers)) {
    const hit = headers.find(([k]) => k.toLowerCase() === target);
    return hit ? String(hit[1] ?? "") : "";
  }
  const rec = headers as Record<string, string>;
  const key = Object.keys(rec).find((k) => k.toLowerCase() === target);
  return key ? String(rec[key] ?? "") : "";
}

export function hasIdempotencyKey(headers: HeadersInit | undefined): boolean {
  return headerValue(headers, "idempotency-key").trim() !== "";
}

export function isRetrySafeRequest(init: RequestInit | undefined): boolean {
  const method = (init?.method || "GET").toUpperCase();
  return IDEMPOTENT_METHODS.has(method) || hasIdempotencyKey(init?.headers);
}

/** Effective retry count: the requested budget for retry-safe requests, otherwise 0. */
export function effectiveRetries(init: RequestInit | undefined, requested: number): number {
  if (!Number.isFinite(requested) || requested <= 0) return 0;
  return isRetrySafeRequest(init) ? Math.floor(requested) : 0;
}

export function isTransientStatus(status: number): boolean {
  return TRANSIENT_STATUSES.has(status);
}

/** Parse Retry-After (seconds or HTTP date) into ms, capped at 10s for UI responsiveness. */
export function parseRetryAfterMs(value: string | null | undefined, now = Date.now()): number | null {
  if (!value) return null;
  const raw = value.trim();
  if (/^\d+(\.\d+)?$/.test(raw)) return Math.min(10000, Math.round(Number(raw) * 1000));
  const at = Date.parse(raw);
  if (Number.isNaN(at)) return null;
  return Math.min(10000, Math.max(0, at - now));
}

export class RequestTimeoutError extends Error {
  readonly code = "request_timeout";
  constructor(timeoutMs: number) {
    super("PopDeploy API request timed out after " + timeoutMs + " ms");
    this.name = "RequestTimeoutError";
  }
}

/**
 * fetch with a timeout. If the caller supplied its own signal, that signal is respected
 * as-is and no extra timeout is layered on.
 */
export async function fetchWithTimeout(
  url: string,
  init: RequestInit = {},
  timeoutMs = CONSOLE_REQUEST_TIMEOUT_MS
): Promise<Response> {
  if (init.signal || !timeoutMs || timeoutMs <= 0) return fetch(url, init);
  const ctrl = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    ctrl.abort();
  }, timeoutMs);
  try {
    return await fetch(url, { ...init, signal: ctrl.signal });
  } catch (err) {
    if (timedOut) throw new RequestTimeoutError(timeoutMs);
    throw err;
  } finally {
    clearTimeout(timer);
  }
}
