// Upgrade 39: timeout + idempotent exponential-backoff retry transport for @popdeploy/sdk.

export const DEFAULT_TIMEOUT_MS = 30000;
export const DEFAULT_MAX_RETRIES = 3;
const BASE_BACKOFF_MS = 200;
const MAX_BACKOFF_MS = 5000;
const MAX_RETRY_AFTER_MS = 30000;
const TRANSIENT_STATUSES = new Set([429, 502, 503, 504]);
// PUT and DELETE are idempotent per RFC 9110; POST/PATCH are only safe with an Idempotency-Key.
const IDEMPOTENT_METHODS = new Set(["GET", "HEAD", "OPTIONS", "PUT", "DELETE"]);

export interface TransportOptions {
  /** Per-attempt timeout in milliseconds (default 30000, 0 disables). */
  timeoutMs?: number;
  /** Maximum retry attempts after the first try (default 3). */
  maxRetries?: number;
}

export class PopDeployTimeoutError extends Error {
  readonly code = "request_timeout";
  readonly timeoutMs: number;
  constructor(timeoutMs: number) {
    super(`PopDeploy request timed out after ${timeoutMs} ms`);
    this.name = "PopDeployTimeoutError";
    this.timeoutMs = timeoutMs;
  }
}

function nonNegativeInt(value: unknown, fallback: number): number {
  if (value === undefined || value === null || value === "") return fallback;
  const n = Number(value);
  if (!Number.isFinite(n) || n < 0) return fallback;
  return Math.floor(n);
}

export function hasIdempotencyKey(headers: HeadersInit | undefined): boolean {
  if (!headers) return false;
  if (typeof Headers !== "undefined" && headers instanceof Headers) {
    return (headers.get("idempotency-key") || "").trim() !== "";
  }
  if (Array.isArray(headers)) {
    return headers.some(([k, v]) => k.toLowerCase() === "idempotency-key" && String(v || "").trim() !== "");
  }
  return Object.entries(headers as Record<string, string>).some(
    ([k, v]) => k.toLowerCase() === "idempotency-key" && String(v || "").trim() !== ""
  );
}

/** True when replaying the request cannot duplicate side effects. */
export function isRetrySafe(method: string | undefined, headers: HeadersInit | undefined): boolean {
  const m = (method || "GET").toUpperCase();
  return IDEMPOTENT_METHODS.has(m) || hasIdempotencyKey(headers);
}

export function isTransientStatus(status: number): boolean {
  return TRANSIENT_STATUSES.has(status);
}

/** Parse Retry-After (delta-seconds or HTTP-date) to ms, capped at 30s. */
export function parseRetryAfterMs(value: string | null | undefined, now = Date.now()): number | null {
  if (value === undefined || value === null) return null;
  const raw = String(value).trim();
  if (!raw) return null;
  if (/^\d+(\.\d+)?$/.test(raw)) return Math.min(MAX_RETRY_AFTER_MS, Math.round(Number(raw) * 1000));
  const at = Date.parse(raw);
  if (Number.isNaN(at)) return null;
  return Math.min(MAX_RETRY_AFTER_MS, Math.max(0, at - now));
}

/** Exponential backoff with jitter, bounded by 5s. */
export function backoffDelayMs(attempt: number, random: () => number = Math.random): number {
  const exp = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** attempt);
  return Math.round(exp / 2 + random() * (exp / 2));
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

async function fetchOnce(
  fetchImpl: typeof fetch,
  input: RequestInfo | URL,
  init: RequestInit | undefined,
  timeoutMs: number
): Promise<Response> {
  if (!timeoutMs || timeoutMs <= 0) return fetchImpl(input, init);
  const ctrl = new AbortController();
  const caller = init?.signal;
  const onCallerAbort = () => ctrl.abort();
  if (caller) {
    if (caller.aborted) ctrl.abort();
    else caller.addEventListener("abort", onCallerAbort, { once: true });
  }
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    ctrl.abort();
  }, timeoutMs);
  try {
    return await fetchImpl(input, { ...(init || {}), signal: ctrl.signal });
  } catch (err) {
    if (timedOut && !(caller && caller.aborted)) throw new PopDeployTimeoutError(timeoutMs);
    throw err;
  } finally {
    clearTimeout(timer);
    if (caller) caller.removeEventListener("abort", onCallerAbort);
  }
}

/**
 * Wrap a fetch implementation with per-attempt timeouts and bounded retries for
 * transient failures (429/502/503/504, network errors, timeouts). Retries are
 * restricted to retry-safe requests (see isRetrySafe).
 */
export function createResilientFetch(fetchImpl: typeof fetch, options: TransportOptions = {}): typeof fetch {
  const timeoutMs = nonNegativeInt(options.timeoutMs, DEFAULT_TIMEOUT_MS);
  const maxRetries = nonNegativeInt(options.maxRetries, DEFAULT_MAX_RETRIES);

  const resilient = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const method = init?.method ?? (typeof Request !== "undefined" && input instanceof Request ? input.method : "GET");
    const headers = init?.headers ?? (typeof Request !== "undefined" && input instanceof Request ? input.headers : undefined);
    const budget = isRetrySafe(method, headers) ? maxRetries : 0;

    for (let attempt = 0; ; attempt++) {
      let resp: Response;
      try {
        resp = await fetchOnce(fetchImpl, input, init, timeoutMs);
      } catch (err) {
        const callerAborted = Boolean(init?.signal?.aborted);
        if (attempt < budget && !callerAborted) {
          await sleep(backoffDelayMs(attempt));
          continue;
        }
        throw err;
      }
      if (!resp.ok && isTransientStatus(resp.status) && attempt < budget) {
        const retryAfter = parseRetryAfterMs(resp.headers.get("retry-after"));
        try {
          await resp.arrayBuffer();
        } catch {
          // ignore drain failures
        }
        await sleep(retryAfter !== null ? retryAfter : backoffDelayMs(attempt));
        continue;
      }
      return resp;
    }
  };
  return resilient as typeof fetch;
}
