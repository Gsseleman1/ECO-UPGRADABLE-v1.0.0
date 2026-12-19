-- Migration 013: Phase 2 Batch 1 — Deployment bundles (eco.json) & Cloudflare verification metadata
CREATE TABLE IF NOT EXISTS deployment_bundles (
    id              TEXT PRIMARY KEY,
    deployment_id   TEXT NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    filename        TEXT NOT NULL,
    content_type    TEXT NOT NULL DEFAULT 'application/gzip',
    size_bytes      BIGINT NOT NULL DEFAULT 0,
    sha256_checksum TEXT NOT NULL,
    storage_path    TEXT NOT NULL DEFAULT '',
    manifest_json   JSONB NOT NULL DEFAULT '{}'::jsonb,
    warnings_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_deployment_bundles_deployment ON deployment_bundles(deployment_id);
CREATE INDEX IF NOT EXISTS idx_deployment_bundles_project ON deployment_bundles(project_id, created_at DESC);

ALTER TABLE deployments
    ADD COLUMN IF NOT EXISTS bundle_id TEXT,
    ADD COLUMN IF NOT EXISTS manifest_json JSONB,
    ADD COLUMN IF NOT EXISTS bundle_sha256 TEXT;

CREATE INDEX IF NOT EXISTS idx_deployments_bundle_id ON deployments(bundle_id) WHERE bundle_id IS NOT NULL;
