-- Upgrade 15: Real Git-to-Build Pipeline with Live Build Logs (SSE) & PR Previews
-- Idempotent migration safe to re-run.

CREATE TABLE IF NOT EXISTS project_build_configs (
    project_id          TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    framework           TEXT NOT NULL DEFAULT 'auto',
    root_directory      TEXT NOT NULL DEFAULT '',
    install_command     TEXT NOT NULL DEFAULT 'npm ci',
    build_command       TEXT NOT NULL DEFAULT 'npm run build',
    output_directory    TEXT NOT NULL DEFAULT 'dist',
    entry_file          TEXT NOT NULL DEFAULT '',
    node_version        TEXT NOT NULL DEFAULT '20',
    auto_detect         BOOLEAN NOT NULL DEFAULT TRUE,
    pr_comments_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS build_runs (
    id               TEXT PRIMARY KEY,
    project_id       TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    deployment_id    TEXT NOT NULL DEFAULT '',
    repo_url         TEXT NOT NULL DEFAULT '',
    branch           TEXT NOT NULL DEFAULT 'main',
    commit_sha       TEXT NOT NULL DEFAULT '',
    pr_number        INTEGER NOT NULL DEFAULT 0,
    trigger_source   TEXT NOT NULL DEFAULT 'manual',
    framework        TEXT NOT NULL DEFAULT 'auto',
    status           TEXT NOT NULL DEFAULT 'queued',
    install_command  TEXT NOT NULL DEFAULT '',
    build_command    TEXT NOT NULL DEFAULT '',
    output_directory TEXT NOT NULL DEFAULT '',
    duration_ms      INTEGER NOT NULL DEFAULT 0,
    preview_url      TEXT NOT NULL DEFAULT '',
    pr_comment_url   TEXT NOT NULL DEFAULT '',
    error_message    TEXT NOT NULL DEFAULT '',
    started_at       TIMESTAMPTZ,
    finished_at      TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_build_runs_project
    ON build_runs (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS build_run_logs (
    id         BIGSERIAL PRIMARY KEY,
    build_id   TEXT NOT NULL REFERENCES build_runs(id) ON DELETE CASCADE,
    seq        INTEGER NOT NULL,
    step       TEXT NOT NULL,
    stream     TEXT NOT NULL DEFAULT 'stdout',
    line       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_build_run_logs_build
    ON build_run_logs (build_id, seq ASC);
