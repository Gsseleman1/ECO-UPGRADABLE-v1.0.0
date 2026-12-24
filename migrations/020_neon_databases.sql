-- 020_neon_databases.sql: Real tenant Postgres databases via the Neon API (Milestone 2)
-- Idempotent: safe to run repeatedly.
--
-- provider                    'stub' (default, existing behaviour) | 'local_postgres' | 'neon'
-- external_project_id         Neon project id (one Neon project per PopDeploy root database)
-- external_branch_id          Neon branch id (primary branch for roots, child branch for branches)
-- connection_uri_pooled_enc   pooled (-pooler) connection URI, AES-256-GCM encrypted with the env-var key ring
-- connection_uri_direct_enc   direct connection URI, AES-256-GCM encrypted with the env-var key ring
-- neon_region                 Neon region_id (e.g. aws-us-east-1)
-- neon_host / neon_database / neon_role   non-secret connection metadata
--
-- For Neon databases, database_instances.connection_uri only ever stores the MASKED URI.

ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS provider TEXT NOT NULL DEFAULT 'stub';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS external_project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS external_branch_id TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS connection_uri_pooled_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS connection_uri_direct_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS neon_region TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS neon_host TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS neon_database TEXT NOT NULL DEFAULT '';
ALTER TABLE database_instances ADD COLUMN IF NOT EXISTS neon_role TEXT NOT NULL DEFAULT '';

-- Existing local_postgres tenant databases keep their provision mode visible as provider.
UPDATE database_instances SET provider = 'local_postgres'
 WHERE provision_mode = 'local_postgres' AND provider = 'stub';

CREATE INDEX IF NOT EXISTS idx_database_instances_external_project_id
    ON database_instances(external_project_id) WHERE external_project_id <> '';

-- provision_mode (014) was constrained to stub | local_postgres; allow 'neon' for live Neon databases.
ALTER TABLE database_instances DROP CONSTRAINT IF EXISTS database_instances_provision_mode_check;
ALTER TABLE database_instances ADD CONSTRAINT database_instances_provision_mode_check
    CHECK (provision_mode IN ('stub', 'local_postgres', 'neon'));
