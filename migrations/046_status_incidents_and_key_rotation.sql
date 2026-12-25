-- Upgrade 32: Public Platform Status, Incident Management & Zero-Downtime Project API Key Rotation
-- Idempotent migration verified against PostgreSQL 17.12

ALTER TABLE project_api_keys
  ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS rotated_from_key_id TEXT;

CREATE INDEX IF NOT EXISTS idx_project_api_keys_project_expires
  ON project_api_keys (project_id, expires_at);

CREATE TABLE IF NOT EXISTS platform_incidents (
  id                  TEXT PRIMARY KEY,
  title               TEXT NOT NULL,
  severity            TEXT NOT NULL DEFAULT 'minor',
  status              TEXT NOT NULL DEFAULT 'investigating',
  affected_components JSONB NOT NULL DEFAULT '[]'::jsonb,
  summary             TEXT NOT NULL DEFAULT '',
  postmortem_url      TEXT NOT NULL DEFAULT '',
  started_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  resolved_at         TIMESTAMPTZ,
  created_by          TEXT NOT NULL DEFAULT '',
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_platform_incidents_status_started
  ON platform_incidents (status, started_at DESC);
