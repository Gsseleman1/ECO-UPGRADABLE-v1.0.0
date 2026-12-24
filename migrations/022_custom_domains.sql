-- Milestone 4: custom domains & branded URLs (idempotent).
CREATE TABLE IF NOT EXISTS custom_domains (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    hostname TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT 'worker' CHECK (target_type IN ('worker', 'console', 'r2')),
    verification_token TEXT NOT NULL,
    cname_target TEXT NOT NULL,
    dns_verified BOOLEAN NOT NULL DEFAULT FALSE,
    ssl_status TEXT NOT NULL DEFAULT 'pending' CHECK (ssl_status IN ('pending', 'active', 'failed')),
    cloudflare_hostname_id TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Hostnames are unique (case-insensitively) across all projects.
CREATE UNIQUE INDEX IF NOT EXISTS uq_custom_domains_hostname_lower ON custom_domains (LOWER(hostname));
CREATE INDEX IF NOT EXISTS idx_custom_domains_project_id ON custom_domains (project_id);
