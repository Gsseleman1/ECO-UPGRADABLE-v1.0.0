-- Migration 017: Final Production Foundation Batch 1 (v1.0.0-rc1)
-- Stronger tenant Postgres isolation, physical backup format/retention metadata,
-- and durable payment webhook idempotency tracking.

ALTER TABLE database_instances
  ADD COLUMN IF NOT EXISTS isolation_level TEXT NOT NULL DEFAULT 'schema';

ALTER TABLE database_instances
  ADD COLUMN IF NOT EXISTS tenant_db TEXT;

ALTER TABLE database_instances
  ADD COLUMN IF NOT EXISTS tenant_role TEXT;

ALTER TABLE database_backups
  ADD COLUMN IF NOT EXISTS backup_format TEXT NOT NULL DEFAULT 'logical_sql';

ALTER TABLE database_backups
  ADD COLUMN IF NOT EXISTS retention_days INTEGER NOT NULL DEFAULT 30;

CREATE TABLE IF NOT EXISTS payment_webhook_events (
  event_id TEXT PRIMARY KEY,
  provider TEXT NOT NULL DEFAULT 'stripe_stub',
  event_type TEXT NOT NULL,
  checkout_session_id TEXT,
  invoice_id TEXT,
  processed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_webhook_events_processed_at
  ON payment_webhook_events (processed_at DESC);
