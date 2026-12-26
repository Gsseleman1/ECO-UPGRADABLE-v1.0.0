import {
  PopDeployTimeoutError,
  backoffDelayMs,
  fetchWithTimeout,
  isRetrySafe,
  isTransientStatus,
  parseRetryAfterMs,
  resolveMaxRetries,
  resolveTimeoutMs,
  sleep,
} from "./retry.mjs";

export { PopDeployTimeoutError } from "./retry.mjs";

export class PopDeployError extends Error {
  constructor(message, status, code) {
    super(message);
    this.name = "PopDeployError";
    this.status = status;
    this.code = code || "api_error";
  }
}

export class PopDeployClient {
  /**
   * @param {string} apiUrl
   * @param {string} token
   * @param {{ timeoutMs?: number, maxRetries?: number, fetch?: typeof fetch }} [options]
   */
  constructor(apiUrl, token, options = {}) {
    this.apiUrl = (apiUrl || "").replace(/\/+$/, "");
    this.token = token || "";
    this.timeoutMs = resolveTimeoutMs(options.timeoutMs);
    this.maxRetries = resolveMaxRetries(options.maxRetries);
    this.fetchImpl = options.fetch || ((...args) => fetch(...args));
  }

  /**
   * Perform an HTTP request with a timeout and bounded exponential-backoff retries.
   * Retries only happen for transient failures (429/502/503/504, network errors, timeouts)
   * and only when the method is idempotent (GET/HEAD/OPTIONS) or an Idempotency-Key header is set.
   *
   * @param {string} method
   * @param {string} apiPath
   * @param {unknown} [body]
   * @param {{ headers?: Record<string,string>, timeoutMs?: number, maxRetries?: number }} [opts]
   */
  async request(method, apiPath, body, opts = {}) {
    const url = this.apiUrl + apiPath;
    const headers = {
      Accept: "application/json",
      "User-Agent": "@popdeploy/cli/1.0.0",
      ...(opts.headers || {}),
    };
    if (this.token) {
      headers.Authorization = "Bearer " + this.token;
    }
    const init = { method, headers };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    const timeoutMs = opts.timeoutMs !== undefined ? resolveTimeoutMs(opts.timeoutMs) : this.timeoutMs;
    const budget = opts.maxRetries !== undefined ? resolveMaxRetries(opts.maxRetries) : this.maxRetries;
    const retrySafe = isRetrySafe(method, headers);
    const maxRetries = retrySafe ? budget : 0;

    for (let attempt = 0; ; attempt++) {
      let res;
      try {
        res = await fetchWithTimeout(this.fetchImpl, url, init, timeoutMs);
      } catch (err) {
        if (attempt < maxRetries) {
          await sleep(backoffDelayMs(attempt));
          continue;
        }
        if (err instanceof PopDeployTimeoutError) {
          throw new PopDeployError(err.message + " (" + method + " " + apiPath + ")", 0, "request_timeout");
        }
        throw err;
      }
      if (!res.ok && isTransientStatus(res.status) && attempt < maxRetries) {
        const retryAfter = parseRetryAfterMs(res.headers.get("retry-after"));
        try {
          await res.arrayBuffer();
        } catch {
          // ignore body drain errors
        }
        await sleep(retryAfter !== null ? retryAfter : backoffDelayMs(attempt));
        continue;
      }
      return this.parseResponse(res);
    }
  }

  async parseResponse(res) {
    const text = await res.text();
    let parsed = {};
    if (text) {
      try {
        parsed = JSON.parse(text);
      } catch {
        parsed = { raw: text };
      }
    }
    if (!res.ok) {
      const errObj = parsed && parsed.error ? parsed.error : {};
      const msg = errObj.message || parsed.message || "Request failed with HTTP " + res.status;
      throw new PopDeployError(msg, res.status, errObj.code || "http_" + res.status);
    }
    return parsed;
  }

  me() {
    return this.request("GET", "/api/v1/auth/me");
  }

  listOrgs() {
    return this.request("GET", "/api/v1/orgs");
  }

  listProjects(orgId) {
    return this.request("GET", "/api/v1/orgs/" + encodeURIComponent(orgId) + "/projects");
  }

  listEnvVars(projectId) {
    return this.request("GET", "/api/v1/projects/" + encodeURIComponent(projectId) + "/env-vars");
  }

  createDeployment(projectId, payload) {
    return this.request("POST", "/api/v1/projects/" + encodeURIComponent(projectId) + "/deployments", payload);
  }

  platformStatus() {
    return this.request("GET", "/api/v1/platform/status");
  }

  listReleases(projectId) {
    return this.request("GET", "/api/v1/projects/" + encodeURIComponent(projectId) + "/releases");
  }

  promoteRelease(projectId, releaseId, trafficPercent = 100) {
    return this.request("POST", "/api/v1/projects/" + encodeURIComponent(projectId) + "/releases/" + encodeURIComponent(releaseId) + "/promote", {
      rollout_percent: trafficPercent,
    });
  }

  rollbackRelease(projectId, releaseId) {
    return this.request("POST", "/api/v1/projects/" + encodeURIComponent(projectId) + "/releases/" + encodeURIComponent(releaseId) + "/rollback", {});
  }

  listMigrationRuns(projectId) {
    return this.request("GET", "/api/v1/projects/" + encodeURIComponent(projectId) + "/migrations");
  }

  exportMigrationBundle(projectId, runId) {
    return this.request("GET", "/api/v1/projects/" + encodeURIComponent(projectId) + "/migrations/" + encodeURIComponent(runId) + "/export");
  }

  getBudget(projectId) {
    return this.request("GET", "/api/v1/projects/" + encodeURIComponent(projectId) + "/budget");
  }
}
