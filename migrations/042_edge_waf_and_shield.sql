-- Upgrade 26: Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield
-- Idempotent migration (safe to apply multiple times).

CREATE TABLE IF NOT EXISTS waf_policies (
    project_id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    mode TEXT NOT NULL DEFAULT 'enforce',
    rate_limit_requests INTEGER NOT NULL DEFAULT 120,
    rate_limit_window_seconds INTEGER NOT NULL DEFAULT 60,
    turnstile_challenge_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    block_known_bots BOOLEAN NOT NULL DEFAULT TRUE,
    blocked_countries TEXT NOT NULL DEFAULT '[]',
    blocked_ips TEXT NOT NULL DEFAULT '[]',
    allowed_ips TEXT NOT NULL DEFAULT '[]',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS waf_rules (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    name TEXT NOT NULL,
    priority INTEGER NOT NULL DEFAULT 100,
    match_field TEXT NOT NULL,
    match_op TEXT NOT NULL,
    match_value TEXT NOT NULL,
    action TEXT NOT NULL,
    rate_limit_rpm INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_waf_rules_project_priority
    ON waf_rules (project_id, priority ASC, created_at ASC);

CREATE TABLE IF NOT EXISTS waf_events (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    client_ip TEXT NOT NULL DEFAULT '',
    country TEXT NOT NULL DEFAULT 'ZZ',
    method TEXT NOT NULL DEFAULT 'GET',
    path TEXT NOT NULL DEFAULT '/',
    user_agent TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    rule_id TEXT NOT NULL DEFAULT '',
    rule_name TEXT NOT NULL DEFAULT '',
    status_code INTEGER NOT NULL DEFAULT 200,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_waf_events_project_created
    ON waf_events (project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_waf_events_project_action
    ON waf_events (project_id, action);
