-- Migration 014: Phase 2 Batch 2 — Real tenant Postgres provisioning, WAL-style physical backups & regional workload placement

ALTER TABLE database_instances
    ADD COLUMN IF NOT EXISTS provision_mode TEXT NOT NULL DEFAULT 'stub' CHECK (provision_mode IN ('stub', 'local_postgres')),
    ADD COLUMN IF NOT EXISTS tenant_schema TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS failover_region TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS placement_score INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS placement_reason TEXT NOT NULL DEFAULT '';

ALTER TABLE database_backups
    ADD COLUMN IF NOT EXISTS wal_start_lsn TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS wal_end_lsn TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS archive_uri TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS checksum_sha256 TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS storage_mode TEXT NOT NULL DEFAULT 'stub' CHECK (storage_mode IN ('stub', 'local_fs')),
    ADD COLUMN IF NOT EXISTS verified_at TIMESTAMPTZ;

ALTER TABLE deployments
    ADD COLUMN IF NOT EXISTS placed_region TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS placement_reason TEXT NOT NULL DEFAULT '';

ALTER TABLE r2_buckets
    ADD COLUMN IF NOT EXISTS placed_region TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS placement_reason TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_database_instances_provision_mode ON database_instances(project_id, provision_mode);
CREATE INDEX IF NOT EXISTS idx_database_backups_storage_mode ON database_backups(database_id, storage_mode);
