export class PopDeployError extends Error {
  constructor(message, status, code) {
    super(message);
    this.name = "PopDeployError";
    this.status = status;
    this.code = code || "api_error";
  }
}

export class PopDeployClient {
  constructor(apiUrl, token) {
    this.apiUrl = (apiUrl || "").replace(/\/+$/, "");
    this.token = token || "";
  }

  async request(method, apiPath, body) {
    const url = this.apiUrl + apiPath;
    const headers = {
      Accept: "application/json",
      "User-Agent": "@popdeploy/cli/1.0.0",
    };
    if (this.token) {
      headers.Authorization = "Bearer " + this.token;
    }
    const init = { method, headers };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    const res = await fetch(url, init);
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
