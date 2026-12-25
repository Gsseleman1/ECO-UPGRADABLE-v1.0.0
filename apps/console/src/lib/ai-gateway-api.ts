import { apiClient } from "./api";

export type AIProviderName = "xai" | "openai" | "anthropic" | "gemini";
export type AIRange = "24h" | "7d" | "30d";
export type VectorMetric = "cosine" | "l2" | "inner_product";

export interface AIGatewayConfig {
  project_id: string;
  enabled: boolean;
  default_provider: AIProviderName | string;
  default_model: string;
  fallback_providers: string[];
  cache_enabled: boolean;
  cache_ttl_seconds: number;
  monthly_budget_usd: number;
  rate_limit_rpm: number;
  provider_keys_masked?: Record<string, string>;
  updated_at: string;
}

export interface UpdateAIGatewayConfigInput {
  enabled?: boolean;
  default_provider?: string;
  default_model?: string;
  fallback_providers?: string[];
  cache_enabled?: boolean;
  cache_ttl_seconds?: number;
  monthly_budget_usd?: number;
  rate_limit_rpm?: number;
  provider_keys?: Record<string, string>;
}

export interface AIGatewayRequestLog {
  id: string;
  project_id: string;
  provider: string;
  model: string;
  prompt_hash: string;
  cache_hit: boolean;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  cost_usd: number;
  latency_ms: number;
  status_code: number;
  fallback_used: boolean;
  error_message?: string;
  created_at: string;
}

export interface AIProviderBreakdown {
  provider: string;
  requests: number;
  cache_hits: number;
  total_tokens: number;
  total_spend_usd: number;
  avg_latency_ms: number;
}

export interface AIGatewayStats {
  project_id: string;
  range: string;
  total_requests: number;
  cache_hits: number;
  cache_hit_rate_pct: number;
  total_tokens: number;
  total_spend_usd: number;
  monthly_spend_usd: number;
  monthly_budget_usd: number;
  budget_utilization_pct: number;
  avg_latency_ms: number;
  estimated_savings_usd: number;
  fallback_count: number;
  providers: AIProviderBreakdown[];
  recent_requests: AIGatewayRequestLog[];
}

export interface AIChatCompletionResult {
  id: string;
  model: string;
  choices: { index: number; message: { role: string; content: string }; finish_reason: string }[];
  usage: { prompt_tokens: number; completion_tokens: number; total_tokens: number };
  popdeploy: {
    provider: string;
    cache_hit: boolean;
    fallback_used: boolean;
    cost_usd: number;
    latency_ms: number;
  };
}

export interface AIVectorCollection {
  id: string;
  project_id: string;
  name: string;
  dimensions: number;
  distance_metric: VectorMetric | string;
  embedding_model: string;
  pgvector_enabled: boolean;
  document_count: number;
  created_at: string;
}

export interface AIVectorSearchMatch {
  document_id: string;
  external_id?: string;
  content: string;
  metadata: Record<string, unknown>;
  score: number;
  distance: number;
}

const API_BASE = (
  process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080"
).replace(/\/+$/, "");

async function liveRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: "Bearer " + token } : {}),
  };
  const res = await fetch(API_BASE + path, {
    ...init,
    headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) },
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = (json as { error?: { message?: string } })?.error?.message || ("HTTP " + res.status);
    throw new Error(msg);
  }
  return json as T;
}

export function getAIGatewayEndpoint(projectId: string): string {
  return `${API_BASE}/api/v1/ai/${projectId}/v1/chat/completions`;
}

// --- Isolated Demo Mode state (never used in Live Mode) ---
const demoConfigs: Record<string, AIGatewayConfig> = {};
const demoCache: Record<string, { content: string; provider: string; model: string; tokens: number }> = {};
const demoLogs: Record<string, AIGatewayRequestLog[]> = {};
const demoCols: Record<string, AIVectorCollection[]> = {};
const demoDocs: Record<string, { id: string; external_id?: string; content: string; metadata: Record<string, unknown> }[]> = {};

function ensureDemoState(projectId: string) {
  if (!demoConfigs[projectId]) {
    demoConfigs[projectId] = {
      project_id: projectId,
      enabled: true,
      default_provider: "xai",
      default_model: "grok-3-mini",
      fallback_providers: ["openai", "anthropic"],
      cache_enabled: true,
      cache_ttl_seconds: 3600,
      monthly_budget_usd: 25,
      rate_limit_rpm: 60,
      provider_keys_masked: { xai: "xai••••demo" },
      updated_at: new Date().toISOString(),
    };
  }
  if (!demoLogs[projectId]) {
    const now = Date.now();
    demoLogs[projectId] = [
      {
        id: "aireq_demo_2", project_id: projectId, provider: "xai", model: "grok-3-mini",
        prompt_hash: "a91f4c20", cache_hit: true, prompt_tokens: 28, completion_tokens: 64,
        total_tokens: 92, cost_usd: 0, latency_ms: 1, status_code: 200, fallback_used: false,
        created_at: new Date(now - 90_000).toISOString(),
      },
      {
        id: "aireq_demo_1", project_id: projectId, provider: "xai", model: "grok-3-mini",
        prompt_hash: "a91f4c20", cache_hit: false, prompt_tokens: 28, completion_tokens: 64,
        total_tokens: 92, cost_usd: 0.00004, latency_ms: 42, status_code: 200, fallback_used: false,
        created_at: new Date(now - 180_000).toISOString(),
      },
    ];
  }
  if (!demoCols[projectId]) {
    const colId = "veccol_demo_kb";
    demoCols[projectId] = [
      {
        id: colId, project_id: projectId, name: "popdeploy-docs", dimensions: 64,
        distance_metric: "cosine", embedding_model: "popdeploy-embed-v1",
        pgvector_enabled: true, document_count: 2, created_at: new Date().toISOString(),
      },
    ];
    demoDocs[colId] = [
      { id: "vecdoc_1", external_id: "edge-cdn", content: "PopDeploy Edge CDN serves static and SPA apps globally from Cloudflare R2 with atomic rollbacks.", metadata: { topic: "edge" } },
      { id: "vecdoc_2", external_id: "ai-cache", content: "Semantic prompt caching cuts LLM token spend to $0.00 on repeated queries with ~1ms latency.", metadata: { topic: "ai" } },
    ];
  }
}

function demoPgVectorSQL(col: AIVectorCollection, topK = 5): string {
  const safe = col.name.toLowerCase().replace(/[^a-z0-9_]+/g, "_") || "embeddings";
  const op = col.distance_metric === "l2" ? "<->" : col.distance_metric === "inner_product" ? "<#>" : "<=>";
  return `CREATE EXTENSION IF NOT EXISTS vector;\nCREATE TABLE IF NOT EXISTS vec_${safe} (id TEXT PRIMARY KEY, content TEXT NOT NULL, metadata JSONB DEFAULT '{}'::jsonb, embedding vector(${col.dimensions}) NOT NULL);\nCREATE INDEX IF NOT EXISTS idx_vec_${safe}_hnsw ON vec_${safe} USING hnsw (embedding vector_cosine_ops);\nSELECT id, content, metadata, 1 - (embedding ${op} $1::vector) AS score FROM vec_${safe} ORDER BY embedding ${op} $1::vector LIMIT ${topK};`;
}

export async function getAIGatewayConfig(projectId: string, demoMode: boolean): Promise<AIGatewayConfig> {
  if (demoMode) {
    ensureDemoState(projectId);
    return { ...demoConfigs[projectId] };
  }
  const res = await liveRequest<{ config: AIGatewayConfig }>(`/api/v1/projects/${projectId}/ai/config`);
  return res.config;
}

export async function updateAIGatewayConfig(
  projectId: string,
  input: UpdateAIGatewayConfigInput,
  demoMode: boolean
): Promise<AIGatewayConfig> {
  if (demoMode) {
    ensureDemoState(projectId);
    demoConfigs[projectId] = {
      ...demoConfigs[projectId],
      ...input,
      updated_at: new Date().toISOString(),
    };
    return { ...demoConfigs[projectId] };
  }
  const res = await liveRequest<{ config: AIGatewayConfig }>(`/api/v1/projects/${projectId}/ai/config`, {
    method: "PUT",
    body: JSON.stringify(input),
  });
  return res.config;
}

export async function getAIGatewayStats(projectId: string, range: AIRange, demoMode: boolean): Promise<AIGatewayStats> {
  if (demoMode) {
    ensureDemoState(projectId);
    const logs = demoLogs[projectId];
    const cfg = demoConfigs[projectId];
    const hits = logs.filter((l) => l.cache_hit).length;
    const spend = logs.reduce((s, l) => s + l.cost_usd, 0);
    const tokens = logs.reduce((s, l) => s + l.total_tokens, 0);
    const avgLat = logs.length ? Math.round(logs.reduce((s, l) => s + l.latency_ms, 0) / logs.length) : 0;
    return {
      project_id: projectId,
      range,
      total_requests: logs.length,
      cache_hits: hits,
      cache_hit_rate_pct: logs.length ? Math.round((hits / logs.length) * 1000) / 10 : 0,
      total_tokens: tokens,
      total_spend_usd: Number(spend.toFixed(6)),
      monthly_spend_usd: Number(spend.toFixed(6)),
      monthly_budget_usd: cfg.monthly_budget_usd,
      budget_utilization_pct: cfg.monthly_budget_usd > 0 ? Number(((spend / cfg.monthly_budget_usd) * 100).toFixed(2)) : 0,
      avg_latency_ms: avgLat,
      estimated_savings_usd: Number((hits * 0.000045).toFixed(6)),
      fallback_count: logs.filter((l) => l.fallback_used).length,
      providers: [
        { provider: cfg.default_provider, requests: logs.length, cache_hits: hits, total_tokens: tokens, total_spend_usd: Number(spend.toFixed(6)), avg_latency_ms: avgLat },
      ],
      recent_requests: logs.slice(0, 20),
    };
  }
  const res = await liveRequest<{ stats: AIGatewayStats }>(`/api/v1/projects/${projectId}/ai/stats?range=${range}`);
  return res.stats;
}

export async function runAIChatPlayground(
  projectId: string,
  payload: { provider?: string; model?: string; prompt: string; temperature?: number; bypass_cache?: boolean },
  demoMode: boolean
): Promise<AIChatCompletionResult> {
  if (demoMode) {
    ensureDemoState(projectId);
    const cfg = demoConfigs[projectId];
    const provider = payload.provider || cfg.default_provider;
    const model = payload.model || cfg.default_model;
    const cacheKey = `${projectId}:${provider}:${model}:${payload.prompt.trim()}`;
    const cached = cfg.cache_enabled && !payload.bypass_cache ? demoCache[cacheKey] : undefined;
    const hit = Boolean(cached);
    const content = cached?.content || `[PopDeploy AI Gateway · ${provider}/${model}] Processed prompt: "${payload.prompt.slice(0, 120)}". Run the same prompt again to verify Semantic Cache HIT ($0.00, ~1ms).`;
    const tokens = cached?.tokens || Math.max(42, payload.prompt.split(/\s+/).length * 3 + 36);
    if (!hit && cfg.cache_enabled) {
      demoCache[cacheKey] = { content, provider, model, tokens };
    }
    const cost = hit ? 0 : 0.000045;
    const latency = hit ? 1 : 34;
    demoLogs[projectId].unshift({
      id: "aireq_" + Math.random().toString(36).slice(2, 9),
      project_id: projectId, provider, model, prompt_hash: cacheKey.slice(-8),
      cache_hit: hit, prompt_tokens: Math.floor(tokens * 0.35), completion_tokens: Math.ceil(tokens * 0.65),
      total_tokens: tokens, cost_usd: cost, latency_ms: latency, status_code: 200,
      fallback_used: false, created_at: new Date().toISOString(),
    });
    return {
      id: "chatcmpl_demo",
      model,
      choices: [{ index: 0, message: { role: "assistant", content }, finish_reason: "stop" }],
      usage: { prompt_tokens: Math.floor(tokens * 0.35), completion_tokens: Math.ceil(tokens * 0.65), total_tokens: tokens },
      popdeploy: { provider, cache_hit: hit, fallback_used: false, cost_usd: cost, latency_ms: latency },
    };
  }
  return liveRequest<AIChatCompletionResult>(`/api/v1/ai/${projectId}/v1/chat/completions`, {
    method: "POST",
    body: JSON.stringify({
      provider: payload.provider,
      model: payload.model,
      temperature: payload.temperature ?? 0.2,
      bypass_cache: payload.bypass_cache ?? false,
      messages: [{ role: "user", content: payload.prompt }],
    }),
  });
}

export async function listVectorCollections(projectId: string, demoMode: boolean): Promise<AIVectorCollection[]> {
  if (demoMode) {
    ensureDemoState(projectId);
    return demoCols[projectId].map((c) => ({ ...c, document_count: (demoDocs[c.id] || []).length }));
  }
  const res = await liveRequest<{ collections: AIVectorCollection[] }>(`/api/v1/projects/${projectId}/ai/vectors/collections`);
  return res.collections || [];
}

export async function createVectorCollection(
  projectId: string,
  input: { name: string; dimensions: number; distance_metric: VectorMetric },
  demoMode: boolean
): Promise<{ collection: AIVectorCollection; pgvector_sql: string }> {
  if (demoMode) {
    ensureDemoState(projectId);
    const col: AIVectorCollection = {
      id: "veccol_" + Math.random().toString(36).slice(2, 9),
      project_id: projectId, name: input.name, dimensions: input.dimensions,
      distance_metric: input.distance_metric, embedding_model: "popdeploy-embed-v1",
      pgvector_enabled: true, document_count: 0, created_at: new Date().toISOString(),
    };
    demoCols[projectId].unshift(col);
    demoDocs[col.id] = [];
    return { collection: col, pgvector_sql: demoPgVectorSQL(col) };
  }
  return liveRequest<{ collection: AIVectorCollection; pgvector_sql: string }>(
    `/api/v1/projects/${projectId}/ai/vectors/collections`,
    { method: "POST", body: JSON.stringify(input) }
  );
}

export async function deleteVectorCollection(projectId: string, collectionId: string, demoMode: boolean): Promise<void> {
  if (demoMode) {
    ensureDemoState(projectId);
    demoCols[projectId] = demoCols[projectId].filter((c) => c.id !== collectionId);
    delete demoDocs[collectionId];
    return;
  }
  await liveRequest(`/api/v1/projects/${projectId}/ai/vectors/collections/${collectionId}`, { method: "DELETE" });
}

export async function upsertVectorDocument(
  projectId: string,
  collectionId: string,
  input: { external_id?: string; content: string; metadata?: Record<string, unknown> },
  demoMode: boolean
): Promise<void> {
  if (demoMode) {
    ensureDemoState(projectId);
    if (!demoDocs[collectionId]) demoDocs[collectionId] = [];
    demoDocs[collectionId].unshift({
      id: "vecdoc_" + Math.random().toString(36).slice(2, 9),
      external_id: input.external_id,
      content: input.content,
      metadata: input.metadata || {},
    });
    return;
  }
  await liveRequest(`/api/v1/projects/${projectId}/ai/vectors/collections/${collectionId}/upsert`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function searchVectorDocuments(
  projectId: string,
  collectionId: string,
  query: string,
  topK: number,
  demoMode: boolean
): Promise<{ matches: AIVectorSearchMatch[]; pgvector_sql: string }> {
  if (demoMode) {
    ensureDemoState(projectId);
    const col = demoCols[projectId].find((c) => c.id === collectionId) || demoCols[projectId][0];
    const terms = query.toLowerCase().split(/\W+/).filter((t) => t.length > 2);
    const docs = demoDocs[collectionId] || [];
    const ranked = docs.map((d) => {
      const lower = d.content.toLowerCase();
      const hits = terms.filter((t) => lower.includes(t)).length;
      const score = terms.length ? Math.min(0.99, 0.25 + (hits / terms.length) * 0.72) : 0.5;
      return {
        document_id: d.id,
        external_id: d.external_id,
        content: d.content,
        metadata: d.metadata,
        score: Number(score.toFixed(4)),
        distance: Number((1 - score).toFixed(4)),
      };
    }).sort((a, b) => b.score - a.score).slice(0, topK);
    return { matches: ranked, pgvector_sql: demoPgVectorSQL(col, topK) };
  }
  return liveRequest<{ matches: AIVectorSearchMatch[]; pgvector_sql: string }>(
    `/api/v1/projects/${projectId}/ai/vectors/collections/${collectionId}/search`,
    { method: "POST", body: JSON.stringify({ query, top_k: topK }) }
  );
}
