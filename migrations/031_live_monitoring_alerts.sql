-- Upgrade 14: Live Log Streaming (SSE) & Automatic Downtime / 5xx Alerts
CREATE TABLE IF NOT EXISTS uptime_monitors (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    target_url TEXT NOT NULL,
    check_interval_sec INTEGER NOT NULL DEFAULT 60,
    timeout_ms INTEGER NOT NULL DEFAULT 5000,
    expected_status INTEGER NOT NULL DEFAULT 200,
    alert_email TEXT NOT NULL DEFAULT '',
    alert_webhook_url TEXT NOT NULL DEFAULT '',
    consecutive_failures_threshold INTEGER NOT NULL DEFAULT 2,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_status TEXT NOT NULL DEFAULT 'pending',
    last_http_status INTEGER NOT NULL DEFAULT 0,
    last_latency_ms INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_checked_at TIMESTAMPTZ,
    last_alerted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_uptime_monitors_project
    ON uptime_monitors (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS uptime_incidents (
    id TEXT PRIMARY KEY,
    monitor_id TEXT NOT NULL REFERENCES uptime_monitors(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'open',
    reason TEXT NOT NULL,
    http_status INTEGER NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    alert_delivered_email BOOLEAN NOT NULL DEFAULT FALSE,
    alert_delivered_webhook BOOLEAN NOT NULL DEFAULT FALSE,
    opened_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_uptime_incidents_project
    ON uptime_incidents (project_id, opened_at DESC);
