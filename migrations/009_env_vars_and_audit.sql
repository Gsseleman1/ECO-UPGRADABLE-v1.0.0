-- 009_env_vars_and_audit.sql: project environment variables (encrypted at rest) + enriched audit log

CREATE TABLE IF NOT EXISTS project_env_vars (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    encrypted_value TEXT NOT NULL,
    key_version TEXT NOT NULL DEFAULT 'local-dev-v1',
    environment TEXT NOT NULL DEFAULT 'production' CHECK (environment IN ('production', 'preview', 'development')),
    is_secret BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, environment, key)
);
CREATE INDEX IF NOT EXISTS idx_project_env_vars_project ON project_env_vars(project_id, environment);

-- Audit log enrichment (003 created: id, org_id, actor_id, action, resource_type, resource_id, metadata, created_at)
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor_user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor_email TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS request_id TEXT NOT NULL DEFAULT '';

-- Backfill actor_user_id from the legacy actor_id column and actor_email from users
UPDATE audit_logs SET actor_user_id = actor_id WHERE actor_user_id = '' AND actor_id <> '';
UPDATE audit_logs a SET actor_email = u.email FROM users u WHERE a.actor_email = '' AND u.id = a.actor_user_id;
UPDATE audit_logs SET summary = action || ' on ' || resource_type || ' ' || resource_id WHERE summary = '';

-- Infer project_id for historical project-scoped entries
UPDATE audit_logs SET project_id = resource_id WHERE project_id = '' AND resource_type = 'project';
UPDATE audit_logs a SET project_id = d.project_id FROM deployments d WHERE a.project_id = '' AND a.resource_type = 'deployment' AND d.id = a.resource_id;
UPDATE audit_logs a SET project_id = b.project_id FROM r2_buckets b WHERE a.project_id = '' AND a.resource_type = 'r2_bucket' AND b.id = a.resource_id;
UPDATE audit_logs a SET project_id = i.project_id FROM database_instances i WHERE a.project_id = '' AND a.resource_type = 'database' AND i.id = a.resource_id;
UPDATE audit_logs a SET project_id = w.project_id FROM webhooks w WHERE a.project_id = '' AND a.resource_type = 'webhook' AND w.id = a.resource_id;
UPDATE audit_logs a SET project_id = u.project_id FROM upgrade_runs u WHERE a.project_id = '' AND a.resource_type = 'upgrade_run' AND u.id = a.resource_id;
UPDATE audit_logs a SET project_id = p.id FROM projects p WHERE a.project_id = '' AND a.metadata ? 'project_id' AND p.id = a.metadata->>'project_id';

CREATE INDEX IF NOT EXISTS idx_audit_logs_org_created ON audit_logs(org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_project_created ON audit_logs(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs(action);
