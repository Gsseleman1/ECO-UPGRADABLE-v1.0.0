-- Upgrade 17: Project End-User Auth (BaaS), Auto-REST, Visual RLS & Realtime
-- Idempotent migration (safe to run multiple times).

CREATE TABLE IF NOT EXISTS project_api_keys (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  role TEXT NOT NULL,
  key_prefix TEXT NOT NULL,
  key_hash TEXT NOT NULL,
  revoked_at TIMESTAMPTZ,
  last_used_at TIMESTAMPTZ,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_project_api_keys_project
  ON project_api_keys (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS project_end_users (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  email TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT 'authenticated',
  metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
  email_confirmed BOOLEAN NOT NULL DEFAULT TRUE,
  banned BOOLEAN NOT NULL DEFAULT FALSE,
  last_sign_in_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(project_id, email)
);
CREATE INDEX IF NOT EXISTS idx_project_end_users_project
  ON project_end_users (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS project_rls_policies (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  schema_name TEXT NOT NULL DEFAULT 'public',
  table_name TEXT NOT NULL,
  policy_name TEXT NOT NULL,
  command TEXT NOT NULL,
  using_expr TEXT NOT NULL DEFAULT 'true',
  check_expr TEXT NOT NULL DEFAULT '',
  roles TEXT[] NOT NULL DEFAULT ARRAY['authenticated'],
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  applied_sql TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(project_id, schema_name, table_name, policy_name)
);

CREATE TABLE IF NOT EXISTS project_realtime_events (
  id BIGSERIAL PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  schema_name TEXT NOT NULL DEFAULT 'public',
  table_name TEXT NOT NULL,
  event_type TEXT NOT NULL,
  record JSONB NOT NULL DEFAULT '{}'::jsonb,
  old_record JSONB NOT NULL DEFAULT '{}'::jsonb,
  actor_user_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_project_realtime_events_project
  ON project_realtime_events (project_id, id DESC);
