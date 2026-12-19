-- 006_jobs_and_staged_rollouts.sql: async job records, staged upgrade rollout metadata, R2 bucket configuration
CREATE TABLE IF NOT EXISTS jobs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    subject TEXT NOT NULL CHECK (subject IN ('eco.jobs.deployments', 'eco.jobs.upgrades', 'eco.jobs.databases')),
    type TEXT NOT NULL,
    resource_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'completed', 'failed')),
    attempts INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 3,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    logs JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_jobs_project_id ON jobs(project_id);

ALTER TABLE upgrade_runs DROP CONSTRAINT IF EXISTS upgrade_runs_status_check;
ALTER TABLE upgrade_runs ADD CONSTRAINT upgrade_runs_status_check
    CHECK (status IN ('pending', 'running', 'paused', 'completed', 'failed', 'rolled_back'));
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS auto_advance BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS current_stage TEXT NOT NULL DEFAULT '';
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS traffic_percent INT NOT NULL DEFAULT 0;
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS awaiting_advance BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS job_id TEXT NOT NULL DEFAULT '';
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS health JSONB;
ALTER TABLE upgrade_runs ADD COLUMN IF NOT EXISTS logs JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE TABLE IF NOT EXISTS r2_bucket_configs (
    bucket_id TEXT PRIMARY KEY REFERENCES r2_buckets(id) ON DELETE CASCADE,
    location_hint TEXT NOT NULL DEFAULT '',
    storage_class TEXT NOT NULL DEFAULT 'Standard',
    cors_rules JSONB NOT NULL DEFAULT '[]'::jsonb,
    r2_dev_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
