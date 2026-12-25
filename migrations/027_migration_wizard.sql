-- Upgrade 7: Deeply Wired "Migrate from Vercel & Supabase" Engine & Wizard
-- Idempotent migration persisting per-project migration progress & verification snapshots.

CREATE TABLE IF NOT EXISTS migration_runs (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_platform TEXT NOT NULL DEFAULT 'vercel_supabase'
        CHECK (source_platform IN ('vercel_supabase', 'vercel', 'supabase')),
    status TEXT NOT NULL DEFAULT 'in_progress'
        CHECK (status IN ('in_progress', 'completed')),
    steps_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    target_database_id TEXT NOT NULL DEFAULT '',
    target_bucket_id TEXT NOT NULL DEFAULT '',
    target_domain_id TEXT NOT NULL DEFAULT '',
    imported_env_count INTEGER NOT NULL DEFAULT 0,
    verified_table_count INTEGER NOT NULL DEFAULT 0,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_migration_runs_org_proj_updated
    ON migration_runs (org_id, project_id, updated_at DESC);
