-- Upgrade 21: Full-Stack PR Preview Branches (Frontend + Edge Worker + Isolated Postgres DB Branch)
-- Idempotent migration: safe to run multiple times.

CREATE TABLE IF NOT EXISTS preview_db_branches (
    id                      TEXT PRIMARY KEY,
    project_id              TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    database_id             TEXT NOT NULL DEFAULT '',
    pr_number               INTEGER NOT NULL,
    git_branch              TEXT NOT NULL,
    branch_name             TEXT NOT NULL,
    provider                TEXT NOT NULL DEFAULT 'postgres_schema', -- neon_live | postgres_schema
    provider_branch_id      TEXT NOT NULL DEFAULT '',
    parent_branch           TEXT NOT NULL DEFAULT 'main',
    status                  TEXT NOT NULL DEFAULT 'provisioning',    -- provisioning | ready | merged | destroyed | failed
    preview_url             TEXT NOT NULL DEFAULT '',
    connection_uri_masked   TEXT NOT NULL DEFAULT '',
    schema_name             TEXT NOT NULL DEFAULT '',
    auto_delete_on_close    BOOLEAN NOT NULL DEFAULT TRUE,
    last_diff_summary_json  TEXT NOT NULL DEFAULT '{}',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    destroyed_at            TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_preview_db_branches_project_created
    ON preview_db_branches (project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_preview_db_branches_project_pr
    ON preview_db_branches (project_id, pr_number, status);

CREATE TABLE IF NOT EXISTS preview_branch_events (
    id          TEXT PRIMARY KEY,
    branch_id   TEXT NOT NULL REFERENCES preview_db_branches(id) ON DELETE CASCADE,
    project_id  TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    event_type  TEXT NOT NULL, -- created | env_injected | schema_diffed | reseeded | destroyed
    message     TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_preview_branch_events_branch_created
    ON preview_branch_events (branch_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_preview_branch_events_project_created
    ON preview_branch_events (project_id, created_at DESC);
