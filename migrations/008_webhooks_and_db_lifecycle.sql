-- 008_webhooks_and_db_lifecycle.sql: webhook/event notification stub, database branching & pause/resume lifecycle, project metadata

CREATE TABLE IF NOT EXISTS webhooks (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    secret TEXT NOT NULL DEFAULT '',
    events JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_webhooks_project_id ON webhooks(project_id);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id TEXT PRIMARY KEY,
    webhook_id TEXT NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'delivered', 'failed', 'stubbed')),
    response_code INT NOT NULL DEFAULT 0,
    attempts INT NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    signature TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL DEFAULT 'stub',
    duration_ms BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    delivered_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_webhook ON webhook_deliveries(webhook_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_project ON webhook_deliveries(project_id, created_at DESC);

-- Database lifecycle: branching lineage + pause/resume timestamps
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS parent_id TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS branch_name TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS branch_point_lsn TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS branch_point_in_time TIMESTAMPTZ;
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS paused_at TIMESTAMPTZ;
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS resumed_at TIMESTAMPTZ;
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS storage_mb INT NOT NULL DEFAULT 0;
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS last_backup_at TIMESTAMPTZ;
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS wal_lsn TEXT NOT NULL DEFAULT '';

-- Backfill parent_id from the legacy parent_db_id column
UPDATE database_instances SET parent_id = parent_db_id WHERE COALESCE(parent_db_id, '') <> '' AND parent_id = '';
UPDATE database_instances SET storage_mb = storage_gb * 1024 WHERE storage_mb = 0;
UPDATE database_instances SET paused_at = NOW() WHERE status = 'paused' AND paused_at IS NULL;

ALTER TABLE database_instances DROP CONSTRAINT IF EXISTS database_instances_status_check;
ALTER TABLE database_instances ADD CONSTRAINT database_instances_status_check
    CHECK (status IN ('provisioning', 'running', 'ready', 'pausing', 'paused', 'resuming', 'branching', 'deleting', 'failed'));

CREATE INDEX IF NOT EXISTS idx_database_instances_parent_id ON database_instances(parent_id);

-- Project settings metadata (Settings page)
ALTER TABLE projects ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}'::jsonb;
