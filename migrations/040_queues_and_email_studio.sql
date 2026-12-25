-- Upgrade 24: Durable Background Queues (with Dead-Letter Replay) & Transactional Email Studio
-- Idempotent migration safe to re-run on Postgres 17+.

CREATE TABLE IF NOT EXISTS job_queues (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  target_url TEXT NOT NULL,
  signing_secret TEXT NOT NULL,
  max_retries INTEGER NOT NULL DEFAULT 5 CHECK (max_retries BETWEEN 1 AND 10),
  backoff_base_seconds INTEGER NOT NULL DEFAULT 5 CHECK (backoff_base_seconds BETWEEN 1 AND 300),
  rate_limit_per_min INTEGER NOT NULL DEFAULT 60 CHECK (rate_limit_per_min >= 1),
  concurrency_limit INTEGER NOT NULL DEFAULT 5 CHECK (concurrency_limit >= 1),
  paused BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (project_id, name)
);

CREATE INDEX IF NOT EXISTS idx_job_queues_project
  ON job_queues (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS queue_messages (
  id TEXT PRIMARY KEY,
  queue_id TEXT NOT NULL REFERENCES job_queues(id) ON DELETE CASCADE,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  payload_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'processing', 'succeeded', 'retrying', 'dead_letter')),
  attempts INTEGER NOT NULL DEFAULT 0,
  max_retries INTEGER NOT NULL DEFAULT 5,
  next_run_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  last_http_status INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  last_duration_ms INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_queue_messages_queue_status
  ON queue_messages (queue_id, status, next_run_at ASC);

CREATE INDEX IF NOT EXISTS idx_queue_messages_project_created
  ON queue_messages (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS email_templates (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  slug TEXT NOT NULL,
  name TEXT NOT NULL,
  subject_template TEXT NOT NULL,
  html_template TEXT NOT NULL,
  text_template TEXT NOT NULL DEFAULT '',
  from_name TEXT NOT NULL DEFAULT 'PopDeploy',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (project_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_email_templates_project
  ON email_templates (project_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS email_deliveries (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  template_slug TEXT NOT NULL DEFAULT '',
  to_email TEXT NOT NULL,
  subject_rendered TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT 'sandbox' CHECK (provider IN ('resend_live', 'sandbox')),
  status TEXT NOT NULL DEFAULT 'sandbox_logged' CHECK (status IN ('sent', 'failed', 'sandbox_logged')),
  provider_message_id TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_email_deliveries_project_created
  ON email_deliveries (project_id, created_at DESC);
