-- Upgrade 25: On-the-Fly Edge Image Optimization & Signed R2 Storage SDK
-- Idempotent migration: safe to run multiple times.

CREATE TABLE IF NOT EXISTS image_opt_settings (
  project_id         TEXT PRIMARY KEY,
  org_id             TEXT NOT NULL,
  enabled            BOOLEAN NOT NULL DEFAULT TRUE,
  allowed_widths     JSONB NOT NULL DEFAULT '[320,640,768,1024,1280,1920]'::jsonb,
  default_quality    INTEGER NOT NULL DEFAULT 80,
  auto_webp          BOOLEAN NOT NULL DEFAULT TRUE,
  auto_avif          BOOLEAN NOT NULL DEFAULT TRUE,
  max_file_size_mb   INTEGER NOT NULL DEFAULT 25,
  cache_ttl_seconds  INTEGER NOT NULL DEFAULT 86400,
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_image_opt_settings_org
  ON image_opt_settings (org_id);

CREATE TABLE IF NOT EXISTS storage_signed_tokens (
  id            TEXT PRIMARY KEY,
  org_id        TEXT NOT NULL,
  project_id    TEXT NOT NULL,
  bucket_name   TEXT NOT NULL,
  object_key    TEXT NOT NULL,
  action        TEXT NOT NULL CHECK (action IN ('upload', 'download')),
  token_hash    TEXT NOT NULL UNIQUE,
  content_type  TEXT NOT NULL DEFAULT '',
  max_bytes     BIGINT NOT NULL DEFAULT 26214400,
  expires_at    TIMESTAMPTZ NOT NULL,
  used_at       TIMESTAMPTZ,
  created_by    TEXT NOT NULL DEFAULT '',
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_storage_signed_tokens_project_created
  ON storage_signed_tokens (project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_storage_signed_tokens_expires
  ON storage_signed_tokens (expires_at);

CREATE TABLE IF NOT EXISTS image_transform_events (
  id                 TEXT PRIMARY KEY,
  org_id             TEXT NOT NULL,
  project_id         TEXT NOT NULL,
  bucket_name        TEXT NOT NULL,
  object_key         TEXT NOT NULL,
  requested_width    INTEGER NOT NULL DEFAULT 0,
  requested_height   INTEGER NOT NULL DEFAULT 0,
  quality            INTEGER NOT NULL DEFAULT 80,
  output_format      TEXT NOT NULL DEFAULT 'jpeg',
  original_bytes     BIGINT NOT NULL DEFAULT 0,
  transformed_bytes  BIGINT NOT NULL DEFAULT 0,
  cache_status       TEXT NOT NULL CHECK (cache_status IN ('HIT', 'MISS')),
  latency_ms         INTEGER NOT NULL DEFAULT 0,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_image_transform_events_project_created
  ON image_transform_events (project_id, created_at DESC);
