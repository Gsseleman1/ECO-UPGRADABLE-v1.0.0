-- 030_starter_templates.sql: Upgrade 13 — One-Click Starter Templates
-- Idempotent migration recording every one-click starter template launch per organization.

CREATE TABLE IF NOT EXISTS template_launches (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    template_id TEXT NOT NULL,
    template_name TEXT NOT NULL,
    deployment_id TEXT NOT NULL DEFAULT '',
    database_id TEXT NOT NULL DEFAULT '',
    bucket_id TEXT NOT NULL DEFAULT '',
    live_url TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_template_launches_org
    ON template_launches(org_id, created_at DESC);
