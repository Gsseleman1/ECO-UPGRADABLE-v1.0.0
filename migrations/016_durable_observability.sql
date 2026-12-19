-- 016_durable_observability.sql
-- Phase 2 Batch 4: Durable observability logs and hourly metric rollups.

CREATE TABLE IF NOT EXISTS observability_logs (
    id          TEXT PRIMARY KEY,
    org_id      TEXT NOT NULL DEFAULT '',
    project_id  TEXT NOT NULL DEFAULT '',
    level       TEXT NOT NULL CHECK (level IN ('debug', 'info', 'warn', 'error')),
    component   TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL,
    request_id  TEXT NOT NULL DEFAULT '',
    fields_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_observability_logs_project_created
    ON observability_logs (project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_observability_logs_level_created
    ON observability_logs (level, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_observability_logs_component_created
    ON observability_logs (component, created_at DESC);

CREATE TABLE IF NOT EXISTS observability_metric_rollups (
    id                 TEXT PRIMARY KEY,
    bucket_start       TIMESTAMPTZ NOT NULL,
    window_minutes     INT NOT NULL DEFAULT 60,
    total_requests     BIGINT NOT NULL DEFAULT 0,
    status_2xx         BIGINT NOT NULL DEFAULT 0,
    status_4xx         BIGINT NOT NULL DEFAULT 0,
    status_5xx         BIGINT NOT NULL DEFAULT 0,
    p95_latency_ms     DOUBLE PRECISION NOT NULL DEFAULT 0,
    jobs_completed     BIGINT NOT NULL DEFAULT 0,
    jobs_failed        BIGINT NOT NULL DEFAULT 0,
    jobs_dead_lettered BIGINT NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bucket_start, window_minutes)
);
