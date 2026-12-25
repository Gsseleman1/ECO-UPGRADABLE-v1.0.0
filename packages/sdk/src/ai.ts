export interface AIChatMessage {
  role: "system" | "user" | "assistant";
  content: string;
}

export interface AIChatOptions {
  provider?: "xai" | "openai" | "anthropic" | "gemini";
  model?: string;
  temperature?: number;
  bypassCache?: boolean;
}

export interface AIChatResponse {
  id: string;
  object: string;
  created: number;
  model: string;
  choices: {
    index: number;
    message: AIChatMessage;
    finish_reason: string;
  }[];
  usage: {
    prompt_tokens: number;
    completion_tokens: number;
    total_tokens: number;
  };
  popdeploy?: {
    provider: string;
    cache_hit: boolean;
    fallback_used: boolean;
    cost_usd: number;
    latency_ms: number;
  };
}

export interface AIVectorUpsertInput {
  external_id?: string;
  content: string;
  metadata?: Record<string, unknown>;
  embedding?: number[];
}

export interface AIVectorSearchMatch {
  document_id: string;
  external_id?: string;
  content: string;
  metadata: Record<string, unknown>;
  score: number;
  distance: number;
}

export interface AIVectorSearchResponse {
  matches: AIVectorSearchMatch[];
  pgvector_sql: string;
}

export interface PopDeployAIError {
  code: string;
  message: string;
  status: number;
}

export interface PopDeployAIResult<T> {
  data: T | null;
  error: PopDeployAIError | null;
}

export interface PopDeployAIClient {
  chat(messages: AIChatMessage[], opts?: AIChatOptions): Promise<PopDeployAIResult<AIChatResponse>>;
  vectors(collectionId: string): {
    upsert(doc: AIVectorUpsertInput): Promise<PopDeployAIResult<{ document: Record<string, unknown> }>>;
    search(query: string, topK?: number): Promise<PopDeployAIResult<AIVectorSearchResponse>>;
  };
}

export function createAIClient(
  baseUrl: string,
  projectId: string,
  apiKey: string,
  getToken: () => string | null,
  fetchImpl: typeof fetch
): PopDeployAIClient {
  const call = async <T>(url: string, body: unknown): Promise<PopDeployAIResult<T>> => {
    const headers: Record<string, string> = {
      apikey: apiKey,
      "Content-Type": "application/json",
    };
    const tok = getToken();
    headers["Authorization"] = `Bearer ${tok || apiKey}`;
    const resp = await fetchImpl(url, {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const errObj = (json as { error?: { code?: string; message?: string } }).error;
      return {
        data: null,
        error: {
          code: errObj?.code ?? "ai_request_failed",
          message: errObj?.message ?? resp.statusText,
          status: resp.status,
        },
      };
    }
    return { data: json as T, error: null };
  };

  const pid = encodeURIComponent(projectId);

  return {
    chat: (messages, opts) =>
      call<AIChatResponse>(`${baseUrl}/api/v1/ai/${pid}/v1/chat/completions`, {
        messages,
        provider: opts?.provider,
        model: opts?.model,
        temperature: opts?.temperature,
        bypass_cache: opts?.bypassCache,
      }),
    vectors: (collectionId: string) => {
      const cid = encodeURIComponent(collectionId);
      return {
        upsert: (doc) =>
          call<{ document: Record<string, unknown> }>(
            `${baseUrl}/api/v1/projects/${pid}/ai/vectors/collections/${cid}/upsert`,
            doc
          ),
        search: (query, topK = 5) =>
          call<AIVectorSearchResponse>(
            `${baseUrl}/api/v1/projects/${pid}/ai/vectors/collections/${cid}/search`,
            { query, top_k: topK }
          ),
      };
    },
  };
}
