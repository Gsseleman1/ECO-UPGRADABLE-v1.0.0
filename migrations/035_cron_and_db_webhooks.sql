-- Upgrade 19: Scheduled Cron Workers & Database Event Webhooks
-- Idempotent migration (safe to run multiple times).

CREATE TABLE IF NOT EXISTS cron_jobs (
    id             TEXT PRIMARY KEY,
    project_id     TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    schedule_cron  TEXT NOT NULL,
    timezone       TEXT NOT NULL DEFAULT 'UTC',
    target_url     TEXT NOT NULL,
    http_method    TEXT NOT NULL DEFAULT 'POST',
    headers_json   JSONB NOT NULL DEFAULT '{}'::jsonb,
    payload_json   TEXT NOT NULL DEFAULT '{}',
    signing_secret TEXT NOT NULL DEFAULT '',
    enabled        BOOLEAN NOT NULL DEFAULT TRUE,
    last_run_at    TIMESTAMPTZ,
    last_status    TEXT NOT NULL DEFAULT 'idle',
    next_run_at    TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cron_jobs_project
    ON cron_jobs (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS cron_job_runs (
    id               TEXT PRIMARY KEY,
    cron_job_id      TEXT NOT NULL REFERENCES cron_jobs(id) ON DELETE CASCADE,
    project_id       TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    trigger_source   TEXT NOT NULL DEFAULT 'schedule',
    status           TEXT NOT NULL,
    http_status      INTEGER NOT NULL DEFAULT 0,
    duration_ms      INTEGER NOT NULL DEFAULT 0,
    response_snippet TEXT NOT NULL DEFAULT '',
    error_message    TEXT NOT NULL DEFAULT '',
    started_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at      TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_cron_job_runs_job
    ON cron_job_runs (cron_job_id, started_at DESC);

CREATE TABLE IF NOT EXISTS db_event_webhooks (
    id                TEXT PRIMARY KEY,
    project_id        TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name              TEXT NOT NULL,
    table_name        TEXT NOT NULL,
    events            TEXT[] NOT NULL DEFAULT ARRAY['INSERT','UPDATE','DELETE'],
    target_url        TEXT NOT NULL,
    signing_secret    TEXT NOT NULL DEFAULT '',
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    last_triggered_at TIMESTAMPTZ,
    last_status       TEXT NOT NULL DEFAULT 'idle',
    total_deliveries  INTEGER NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_db_event_webhooks_project
    ON db_event_webhooks (project_id, created_at DESC);
