-- Upgrade 22: AI Edge Gateway, Semantic Cache & pgvector Studio
-- Idempotent migration (safe to run multiple times).

CREATE TABLE IF NOT EXISTS ai_gateway_configs (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    default_provider TEXT NOT NULL DEFAULT 'xai',
    default_model TEXT NOT NULL DEFAULT 'grok-3-mini',
    fallback_providers_json TEXT NOT NULL DEFAULT '["openai","anthropic"]',
    cache_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    cache_ttl_seconds INT NOT NULL DEFAULT 3600,
    monthly_budget_usd DOUBLE PRECISION NOT NULL DEFAULT 25.0,
    rate_limit_rpm INT NOT NULL DEFAULT 60,
    provider_keys_encrypted_json TEXT NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ai_gateway_requests (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    prompt_hash TEXT NOT NULL,
    cache_hit BOOLEAN NOT NULL DEFAULT FALSE,
    prompt_tokens INT NOT NULL DEFAULT 0,
    completion_tokens INT NOT NULL DEFAULT 0,
    total_tokens INT NOT NULL DEFAULT 0,
    cost_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    latency_ms INT NOT NULL DEFAULT 0,
    status_code INT NOT NULL DEFAULT 200,
    fallback_used BOOLEAN NOT NULL DEFAULT FALSE,
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ai_gateway_requests_project_created
    ON ai_gateway_requests(project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_ai_gateway_requests_project_hash
    ON ai_gateway_requests(project_id, prompt_hash);

CREATE TABLE IF NOT EXISTS ai_vector_collections (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    dimensions INT NOT NULL DEFAULT 64,
    distance_metric TEXT NOT NULL DEFAULT 'cosine',
    embedding_model TEXT NOT NULL DEFAULT 'popdeploy-embed-v1',
    pgvector_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name)
);

CREATE INDEX IF NOT EXISTS idx_ai_vector_collections_project
    ON ai_vector_collections(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS ai_vector_documents (
    id TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES ai_vector_collections(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    external_id TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    metadata_json TEXT NOT NULL DEFAULT '{}',
    embedding_json TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ai_vector_documents_collection
    ON ai_vector_documents(collection_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_ai_vector_documents_project
    ON ai_vector_documents(project_id, collection_id);
