-- 018_observability_retention.sql
-- Production Batch 2 (v1.0.0): Durable per-org observability retention and auto-pruning policies.

CREATE TABLE IF NOT EXISTS observability_retention_policies (
    org_id                 TEXT PRIMARY KEY,
    log_retention_days     INTEGER NOT NULL DEFAULT 30 CHECK (log_retention_days BETWEEN 1 AND 3650),
    metric_retention_days  INTEGER NOT NULL DEFAULT 90 CHECK (metric_retention_days BETWEEN 1 AND 3650),
    auto_prune_enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    prune_interval_minutes INTEGER NOT NULL DEFAULT 60 CHECK (prune_interval_minutes BETWEEN 5 AND 1440),
    last_pruned_at         TIMESTAMPTZ,
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_observability_logs_org_created
    ON observability_logs (org_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_observability_metric_rollups_bucket
    ON observability_metric_rollups (bucket_start DESC);

INSERT INTO observability_retention_policies (
    org_id,
    log_retention_days,
    metric_retention_days,
    auto_prune_enabled,
    prune_interval_minutes,
    updated_at
)
VALUES ('org_acme_01', 30, 90, TRUE, 60, NOW())
ON CONFLICT (org_id) DO NOTHING;
