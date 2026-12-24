-- 023_github_autodeploy.sql: Upgrade 2 - GitHub Auto-Deploy on git push & Branch Previews

CREATE TABLE IF NOT EXISTS project_git_connections (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    provider TEXT NOT NULL DEFAULT 'github' CHECK (provider IN ('github', 'gitlab', 'origin')),
    repo_owner TEXT NOT NULL,
    repo_name TEXT NOT NULL,
    production_branch TEXT NOT NULL DEFAULT 'main',
    auto_deploy_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    preview_deploys_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    webhook_secret_ciphertext TEXT NOT NULL DEFAULT '',
    webhook_secret_prefix TEXT NOT NULL DEFAULT '',
    last_delivery_id TEXT NOT NULL DEFAULT '',
    last_delivery_status TEXT NOT NULL DEFAULT '',
    last_commit_sha TEXT NOT NULL DEFAULT '',
    last_commit_message TEXT NOT NULL DEFAULT '',
    last_branch TEXT NOT NULL DEFAULT '',
    last_pushed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_project_git_connections_org ON project_git_connections(org_id);

-- Migrate any legacy rows from git_connections (011_hardening_git_backups.sql) idempotently.
INSERT INTO project_git_connections (
    project_id, id, org_id, provider, repo_owner, repo_name,
    production_branch, auto_deploy_enabled, preview_deploys_enabled,
    webhook_secret_ciphertext, webhook_secret_prefix,
    last_pushed_at, created_at, updated_at
)
SELECT
    gc.project_id,
    gc.id,
    p.org_id,
    gc.provider,
    gc.repo_owner,
    gc.repo_name,
    gc.default_branch,
    gc.auto_deploy,
    gc.pr_previews,
    gc.webhook_secret,
    LEFT(gc.webhook_secret, 12),
    gc.last_sync_at,
    gc.created_at,
    gc.updated_at
FROM git_connections gc
JOIN projects p ON p.id = gc.project_id
ON CONFLICT (project_id) DO NOTHING;

CREATE TABLE IF NOT EXISTS github_webhook_deliveries (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    delivery_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    branch TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL DEFAULT '',
    commit_message TEXT NOT NULL DEFAULT '',
    pusher TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('processed', 'ignored', 'quota_exceeded', 'failed', 'ping')),
    deployment_id TEXT NOT NULL DEFAULT '',
    preview_url TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, delivery_id)
);

CREATE INDEX IF NOT EXISTS idx_github_webhook_deliveries_project_created
    ON github_webhook_deliveries(project_id, created_at DESC);

ALTER TABLE deployments
    ADD COLUMN IF NOT EXISTS git_branch TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS git_commit_sha TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS git_commit_message TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS trigger_source TEXT NOT NULL DEFAULT 'manual';

CREATE INDEX IF NOT EXISTS idx_deployments_trigger_source
    ON deployments(project_id, trigger_source, created_at DESC);
