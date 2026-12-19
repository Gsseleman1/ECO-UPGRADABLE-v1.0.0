-- 007_usage_metering.sql: usage events for billing/metering stub, persisted R2 bucket config columns
CREATE TABLE IF NOT EXISTS usage_events (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    meter TEXT NOT NULL,
    quantity DOUBLE PRECISION NOT NULL DEFAULT 1,
    unit TEXT NOT NULL DEFAULT 'count',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_usage_events_org_recorded ON usage_events(org_id, recorded_at);
CREATE INDEX IF NOT EXISTS idx_usage_events_project_recorded ON usage_events(project_id, recorded_at);

-- R2 bucket configuration persisted across restarts (extends 006 r2_bucket_configs)
ALTER TABLE r2_bucket_configs ADD COLUMN IF NOT EXISTS public_access BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE r2_bucket_configs ADD COLUMN IF NOT EXISTS custom_domain TEXT NOT NULL DEFAULT '';
ALTER TABLE r2_bucket_configs ADD COLUMN IF NOT EXISTS jurisdiction TEXT NOT NULL DEFAULT 'auto';
