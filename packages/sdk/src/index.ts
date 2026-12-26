import { createAIClient, type PopDeployAIClient } from "./ai";
import { createFlagsClient, type FlagsClient } from "./flags";
import { createMessagingClients, type QueuesClient, type EmailsClient } from "./messaging";
import { createStorageClient, type StorageClient } from "./storage";
import { createWafClient, type WafClient } from "./waf";
import { createResilientFetch } from "./transport";
export * from "./ai";
export * from "./flags";
export * from "./messaging";
export * from "./storage";
export * from "./waf";
export * from "./transport";

// @popdeploy/sdk — Zero-dependency client for PopDeploy BaaS (Auth, Auto-REST & Realtime)

export interface PopDeployUser {
  id: string;
  project_id: string;
  email: string;
  name: string;
  role: string;
  metadata?: Record<string, unknown>;
  email_confirmed: boolean;
  banned: boolean;
  last_sign_in_at?: string;
  created_at: string;
}

export interface PopDeploySession {
  access_token: string;
  token_type: string;
  expires_in: number;
  user: PopDeployUser;
}

export interface PopDeployResult<T> {
  data: T | null;
  count?: number;
  error: { code: string; message: string; status: number } | null;
}

export interface RealtimeChangePayload<T = Record<string, unknown>> {
  id: number;
  project_id: string;
  schema_name: string;
  table_name: string;
  event_type: "INSERT" | "UPDATE" | "DELETE";
  record: T;
  old_record: T;
  actor_user_id?: string;
  created_at: string;
}

export interface ClientOptions {
  /** Base PopDeploy API URL (defaults to https://api.popdeploy.dev or derived from projectUrl). */
  apiBaseUrl?: string;
  fetch?: typeof fetch;
  /** Per-attempt request timeout in ms (default 30000; 0 disables). */
  timeoutMs?: number;
  /**
   * Max retries after the first attempt for transient failures (429/502/503/504, network, timeout).
   * Default 3. Retries only apply to GET/HEAD/OPTIONS/PUT/DELETE or requests with an Idempotency-Key.
   */
  maxRetries?: number;
}

interface FilterItem {
  col: string;
  op: "eq" | "neq" | "gt" | "lt" | "ilike";
  val: string;
}

function parseProjectEndpoint(projectUrl: string, apiBaseUrl?: string): { baseUrl: string; projectId: string } {
  const trimmed = projectUrl.replace(/\/+$/, "");
  // Accept full URL like https://api.popdeploy.dev/api/v1/baas/proj_123 OR bare project ID
  const m = trimmed.match(/^(https?:\/\/[^/]+)\/api\/v1\/baas\/([^/]+)$/);
  if (m) {
    return { baseUrl: m[1], projectId: m[2] };
  }
  const base = (apiBaseUrl || "https://api.popdeploy.dev").replace(/\/+$/, "");
  return { baseUrl: base, projectId: trimmed };
}

class QueryBuilder<T = Record<string, unknown>> implements PromiseLike<PopDeployResult<T[]>> {
  private cols = "*";
  private filters: FilterItem[] = [];
  private orderSpec = "";
  private limitNum?: number;
  private offsetNum?: number;

  constructor(
    private readonly client: PopDeployClient,
    private readonly table: string
  ) {}

  select(columns = "*"): this {
    this.cols = columns;
    return this;
  }

  eq(column: string, value: string | number | boolean): this {
    this.filters.push({ col: column, op: "eq", val: String(value) });
    return this;
  }

  neq(column: string, value: string | number | boolean): this {
    this.filters.push({ col: column, op: "neq", val: String(value) });
    return this;
  }

  gt(column: string, value: string | number): this {
    this.filters.push({ col: column, op: "gt", val: String(value) });
    return this;
  }

  lt(column: string, value: string | number): this {
    this.filters.push({ col: column, op: "lt", val: String(value) });
    return this;
  }

  ilike(column: string, pattern: string): this {
    this.filters.push({ col: column, op: "ilike", val: pattern });
    return this;
  }

  order(column: string, opts?: { ascending?: boolean }): this {
    const dir = opts?.ascending === false ? "desc" : "asc";
    this.orderSpec = `${column}.${dir}`;
    return this;
  }

  limit(count: number): this {
    this.limitNum = count;
    return this;
  }

  offset(count: number): this {
    this.offsetNum = count;
    return this;
  }

  private buildQuery(includeSelect: boolean): string {
    const params = new URLSearchParams();
    if (includeSelect && this.cols && this.cols !== "*") params.set("select", this.cols);
    if (this.orderSpec) params.set("order", this.orderSpec);
    if (this.limitNum !== undefined) params.set("limit", String(this.limitNum));
    if (this.offsetNum !== undefined) params.set("offset", String(this.offsetNum));
    for (const f of this.filters) {
      params.append(f.col, `${f.op}.${f.val}`);
    }
    const qs = params.toString();
    return qs ? `?${qs}` : "";
  }

  async execute(): Promise<PopDeployResult<T[]>> {
    return this.client._request<T[]>("GET", `/rest/${encodeURIComponent(this.table)}${this.buildQuery(true)}`);
  }

  then<TResult1 = PopDeployResult<T[]>, TResult2 = never>(
    onfulfilled?: ((value: PopDeployResult<T[]>) => TResult1 | PromiseLike<TResult1>) | null,
    onrejected?: ((reason: unknown) => TResult2 | PromiseLike<TResult2>) | null
  ): Promise<TResult1 | TResult2> {
    return this.execute().then(onfulfilled, onrejected);
  }

  async insert(row: Record<string, unknown>): Promise<PopDeployResult<T[]>> {
    return this.client._request<T[]>("POST", `/rest/${encodeURIComponent(this.table)}`, row);
  }

  async update(patch: Record<string, unknown>): Promise<PopDeployResult<T[]>> {
    return this.client._request<T[]>("PATCH", `/rest/${encodeURIComponent(this.table)}${this.buildQuery(false)}`, patch);
  }

  async delete(): Promise<PopDeployResult<T[]>> {
    return this.client._request<T[]>("DELETE", `/rest/${encodeURIComponent(this.table)}${this.buildQuery(false)}`);
  }
}

class RealtimeChannel {
  private listeners: Array<{
    event: string;
    callback: (payload: RealtimeChangePayload) => void;
  }> = [];
  private es: EventSource | null = null;

  constructor(
    private readonly client: PopDeployClient,
    private readonly table: string
  ) {}

  on(
    event: "postgres_changes",
    callback: (payload: RealtimeChangePayload) => void
  ): this {
    this.listeners.push({ event, callback });
    return this;
  }

  subscribe(opts?: { maxRetries?: number; onStatus?: (status: "connected" | "reconnecting" | "closed") => void }): { unsubscribe: () => void } {
    let closed = false;
    let attempt = 0;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const maxRetries = opts?.maxRetries ?? 5;

    const connect = () => {
      if (closed || typeof EventSource === "undefined") return;
      const url = this.client._realtimeUrl(this.table);
      this.es = new EventSource(url);
      this.es.onopen = () => {
        attempt = 0;
        opts?.onStatus?.("connected");
      };
      this.es.addEventListener("postgres_changes", (ev: MessageEvent) => {
        try {
          const parsed = JSON.parse(ev.data) as RealtimeChangePayload;
          for (const l of this.listeners) {
            if (l.event === "postgres_changes") l.callback(parsed);
          }
        } catch {
          // ignore malformed event frames
        }
      });
      this.es.onerror = () => {
        if (closed) return;
        this.es?.close();
        this.es = null;
        if (attempt < maxRetries) {
          attempt++;
          opts?.onStatus?.("reconnecting");
          const backoffMs = Math.min(30000, 500 * Math.pow(2, attempt - 1));
          timer = setTimeout(connect, backoffMs);
        } else {
          opts?.onStatus?.("closed");
        }
      };
    };

    connect();
    return {
      unsubscribe: () => {
        closed = true;
        if (timer) clearTimeout(timer);
        if (this.es) {
          this.es.close();
          this.es = null;
        }
        opts?.onStatus?.("closed");
      },
    };
  }
}

export class PopDeployClient {
  private readonly baseUrl: string;
  private readonly projectId: string;
  private readonly apiKey: string;
  private readonly fetchImpl: typeof fetch;
  private accessToken: string | null = null;

  public readonly ai: PopDeployAIClient;
  public readonly flags: FlagsClient;
  readonly queues: QueuesClient;
  readonly emails: EmailsClient;
  public readonly storage: StorageClient;
  readonly waf: WafClient;

  public readonly auth: {
    signUp: (params: { email: string; password: string; name?: string; metadata?: Record<string, unknown> }) => Promise<PopDeployResult<PopDeploySession>>;
    signInWithPassword: (params: { email: string; password: string }) => Promise<PopDeployResult<PopDeploySession>>;
    getUser: () => Promise<PopDeployResult<PopDeployUser>>;
    signOut: () => Promise<{ error: PopDeployResult<unknown>["error"] }>;
    logout: () => Promise<{ error: PopDeployResult<unknown>["error"] }>;
  };

  public readonly platform: {
    status: () => Promise<PopDeployResult<Record<string, unknown>>>;
    compatibility: () => Promise<PopDeployResult<Record<string, unknown>>>;
  };

  constructor(projectUrl: string, apiKey: string, options?: ClientOptions) {
    const parsed = parseProjectEndpoint(projectUrl, options?.apiBaseUrl);
    this.baseUrl = parsed.baseUrl;
    this.projectId = parsed.projectId;
    this.apiKey = apiKey;
    this.fetchImpl = createResilientFetch(options?.fetch ?? globalThis.fetch.bind(globalThis), {
      timeoutMs: options?.timeoutMs,
      maxRetries: options?.maxRetries,
    });

    this.auth = {
      signUp: async (params) => {
        const res = await this._rawRequest<PopDeploySession>("POST", "/auth/signup", params);
        if (res.data?.access_token) this.accessToken = res.data.access_token;
        return res;
      },
      signInWithPassword: async (params) => {
        const res = await this._rawRequest<PopDeploySession>("POST", "/auth/login", params);
        if (res.data?.access_token) this.accessToken = res.data.access_token;
        return res;
      },
      getUser: async () => {
        const res = await this._rawRequest<{ user: PopDeployUser }>("GET", "/auth/user");
        return { data: res.data?.user ?? null, error: res.error };
      },
      signOut: async () => {
        let err: PopDeployResult<unknown>["error"] = null;
        if (this.accessToken) {
          const res = await this._rawRequest<{ revoked?: boolean }>("POST", "/auth/logout", {});
          err = res.error;
        }
        this.accessToken = null;
        return { error: err };
      },
      logout: async () => {
        return this.auth.signOut();
      },
    };

    this.platform = {
      status: async () => this._publicGet<Record<string, unknown>>("/api/v1/platform/status"),
      compatibility: async () => this._publicGet<Record<string, unknown>>("/api/v1/platform/compatibility"),
    };

    this.ai = createAIClient(this.baseUrl, this.projectId, this.apiKey, () => this.accessToken, this.fetchImpl);
    this.flags = createFlagsClient(this.baseUrl, this.projectId, this.apiKey, this.fetchImpl);
    const messaging = createMessagingClients(this.baseUrl, this.projectId, this.apiKey, this.fetchImpl);
    this.queues = messaging.queues;
    this.emails = messaging.emails;
    this.storage = createStorageClient(this.baseUrl, this.projectId, this.apiKey, this.fetchImpl);
    this.waf = createWafClient(this.baseUrl, this.projectId, this.apiKey, this.fetchImpl);
  }

  from<T = Record<string, unknown>>(table: string): QueryBuilder<T> {
    return new QueryBuilder<T>(this, table);
  }

  channel(table = "*"): RealtimeChannel {
    return new RealtimeChannel(this, table);
  }

  _realtimeUrl(table: string): string {
    const params = new URLSearchParams({ apikey: this.apiKey });
    if (table && table !== "*") params.set("table", table);
    if (this.accessToken) params.set("token", this.accessToken);
    return `${this.baseUrl}/api/v1/baas/${encodeURIComponent(this.projectId)}/realtime/stream?${params.toString()}`;
  }

  async _publicGet<T>(path: string): Promise<PopDeployResult<T>> {
    const resp = await this.fetchImpl(`${this.baseUrl}${path}`, { method: "GET" });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      return { data: null, error: { code: "request_failed", message: resp.statusText, status: resp.status } };
    }
    return { data: json as T, error: null };
  }

  async _rawRequest<T>(method: string, path: string, body?: unknown): Promise<PopDeployResult<T>> {
    const headers: Record<string, string> = {
      apikey: this.apiKey,
      "Content-Type": "application/json",
    };
    if (this.accessToken) {
      headers["Authorization"] = `Bearer ${this.accessToken}`;
    }
    const resp = await this.fetchImpl(`${this.baseUrl}/api/v1/baas/${encodeURIComponent(this.projectId)}${path}`, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const errObj = (json as { error?: { code?: string; message?: string } }).error;
      return {
        data: null,
        error: {
          code: errObj?.code ?? "request_failed",
          message: errObj?.message ?? resp.statusText,
          status: resp.status,
        },
      };
    }
    return { data: json as T, error: null };
  }

  async _request<T>(method: string, path: string, body?: unknown): Promise<PopDeployResult<T>> {
    const res = await this._rawRequest<{ data?: T; count?: number }>(method, path, body);
    if (res.error) return { data: null, error: res.error };
    return { data: (res.data?.data ?? null) as T | null, count: res.data?.count, error: null };
  }
}

export function createClient(projectUrl: string, apiKey: string, options?: ClientOptions): PopDeployClient {
  return new PopDeployClient(projectUrl, apiKey, options);
}
