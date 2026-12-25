-- Upgrade 18: Full Multi-File Static / SPA / SSR Asset Hosting on R2 + Edge CDN Manifest Router & Routing Rules
-- Idempotent migration for Postgres 17

CREATE TABLE IF NOT EXISTS site_asset_manifests (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    deployment_id TEXT NOT NULL DEFAULT '',
    build_id TEXT NOT NULL DEFAULT '',
    framework TEXT NOT NULL DEFAULT 'static',
    spa_fallback BOOLEAN NOT NULL DEFAULT TRUE,
    file_count INTEGER NOT NULL DEFAULT 0,
    total_bytes BIGINT NOT NULL DEFAULT 0,
    r2_prefix TEXT NOT NULL DEFAULT '',
    preview_url TEXT NOT NULL DEFAULT '',
    files_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_site_asset_manifests_project
    ON site_asset_manifests (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS site_routing_rules (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    rule_type TEXT NOT NULL,
    source_pattern TEXT NOT NULL,
    destination TEXT NOT NULL DEFAULT '',
    status_code INTEGER NOT NULL DEFAULT 301,
    header_name TEXT NOT NULL DEFAULT '',
    header_value TEXT NOT NULL DEFAULT '',
    priority INTEGER NOT NULL DEFAULT 100,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_site_routing_rules_project
    ON site_routing_rules (project_id, priority ASC, created_at ASC);
