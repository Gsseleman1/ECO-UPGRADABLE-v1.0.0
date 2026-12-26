// Upgrade 39: shared timeout + idempotent retry policy for the PopDeploy CLI HTTP client.

export const DEFAULT_TIMEOUT_MS = 30000;
export const DEFAULT_MAX_RETRIES = 3;
const BASE_BACKOFF_MS = 200;
const MAX_BACKOFF_MS = 5000;
const MAX_RETRY_AFTER_MS = 30000;
const TRANSIENT_STATUSES = new Set([429, 502, 503, 504]);
const IDEMPOTENT_METHODS = new Set(["GET", "HEAD", "OPTIONS"]);

function parsePositiveInt(raw, fallback) {
  if (raw === undefined || raw === null || raw === "") return fallback;
  const n = Number(raw);
  if (!Number.isFinite(n) || n < 0) return fallback;
  return Math.floor(n);
}

/** Resolve the per-request timeout: explicit option > POPDEPLOY_TIMEOUT_MS > 30000. */
export function resolveTimeoutMs(explicit, env = process.env) {
  if (explicit !== undefined && explicit !== null) return parsePositiveInt(explicit, DEFAULT_TIMEOUT_MS);
  return parsePositiveInt(env.POPDEPLOY_TIMEOUT_MS, DEFAULT_TIMEOUT_MS);
}

/** Resolve the retry budget: explicit option > POPDEPLOY_MAX_RETRIES > 3. */
export function resolveMaxRetries(explicit, env = process.env) {
  if (explicit !== undefined && explicit !== null) return parsePositiveInt(explicit, DEFAULT_MAX_RETRIES);
  return parsePositiveInt(env.POPDEPLOY_MAX_RETRIES, DEFAULT_MAX_RETRIES);
}

export function hasIdempotencyKey(headers) {
  if (!headers) return false;
  for (const [k, v] of Object.entries(headers)) {
    if (k.toLowerCase() === "idempotency-key" && String(v || "").trim() !== "") return true;
  }
  return false;
}

/**
 * Retries are only safe when replaying the request cannot duplicate a side effect:
 * idempotent methods (GET/HEAD/OPTIONS) or any request carrying an Idempotency-Key.
 * Non-idempotent POST/PATCH/PUT/DELETE without a key are never retried.
 */
export function isRetrySafe(method, headers) {
  const m = String(method || "GET").toUpperCase();
  return IDEMPOTENT_METHODS.has(m) || hasIdempotencyKey(headers);
}

export function isTransientStatus(status) {
  return TRANSIENT_STATUSES.has(status);
}

/** Parse Retry-After (delta seconds or HTTP date) into milliseconds, capped. */
export function parseRetryAfterMs(value, now = Date.now()) {
  if (value === undefined || value === null) return null;
  const raw = String(value).trim();
  if (!raw) return null;
  if (/^\d+(\.\d+)?$/.test(raw)) {
    return Math.min(MAX_RETRY_AFTER_MS, Math.round(Number(raw) * 1000));
  }
  const at = Date.parse(raw);
  if (Number.isNaN(at)) return null;
  return Math.min(MAX_RETRY_AFTER_MS, Math.max(0, at - now));
}

/** Exponential backoff with full jitter: random in [exp/2, exp], exp = min(cap, base * 2^attempt). */
export function backoffDelayMs(attempt, random = Math.random) {
  const exp = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** attempt);
  return Math.round(exp / 2 + random() * (exp / 2));
}

export function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export class PopDeployTimeoutError extends Error {
  constructor(timeoutMs) {
    super("Request timed out after " + timeoutMs + " ms");
    this.name = "PopDeployTimeoutError";
    this.code = "request_timeout";
    this.status = 0;
    this.timeoutMs = timeoutMs;
  }
}

/**
 * fetch with a per-attempt timeout via AbortController. Rejects with
 * PopDeployTimeoutError when the timeout elapses.
 */
export async function fetchWithTimeout(fetchImpl, url, init, timeoutMs) {
  if (!timeoutMs || timeoutMs <= 0) {
    return fetchImpl(url, init);
  }
  const ctrl = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    ctrl.abort();
  }, timeoutMs);
  try {
    return await fetchImpl(url, { ...init, signal: ctrl.signal });
  } catch (err) {
    if (timedOut) throw new PopDeployTimeoutError(timeoutMs);
    throw err;
  } finally {
    clearTimeout(timer);
  }
}
