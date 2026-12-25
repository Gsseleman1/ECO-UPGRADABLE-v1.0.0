-- Upgrade 29: Immutable Full-Stack Release Manifests, Idempotent Provisioning Operations & Project End-User Token Revocation
-- Idempotent migration (safe to re-run).

CREATE TABLE IF NOT EXISTS release_manifests (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    environment TEXT NOT NULL DEFAULT 'production',
    version_number INTEGER NOT NULL,
    artifact_digest TEXT NOT NULL,
    commit_sha TEXT NOT NULL DEFAULT '',
    framework_adapter TEXT NOT NULL DEFAULT 'cloudflare-workers',
    runtime_compat_date TEXT NOT NULL DEFAULT '2026-12-01',
    schema_version TEXT NOT NULL DEFAULT '',
    env_config_digest TEXT NOT NULL DEFAULT '',
    flag_snapshot_digest TEXT NOT NULL DEFAULT '',
    preflight_status TEXT NOT NULL DEFAULT 'pending',
    preflight_report JSONB NOT NULL DEFAULT '{}'::jsonb,
    rollout_percent INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'candidate',
    previous_release_id TEXT NOT NULL DEFAULT '',
    promoted_at TIMESTAMPTZ,
    rolled_back_at TIMESTAMPTZ,
    rollback_duration_ms BIGINT NOT NULL DEFAULT 0,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_release_manifests_project_env_created
    ON release_manifests (project_id, environment, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS uq_release_manifests_project_env_version
    ON release_manifests (project_id, environment, version_number);

CREATE TABLE IF NOT EXISTS idempotent_operations (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    operation_type TEXT NOT NULL,
    resource_key TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending',
    provider_ref TEXT NOT NULL DEFAULT '',
    checkpoint JSONB NOT NULL DEFAULT '{}'::jsonb,
    attempts INTEGER NOT NULL DEFAULT 0,
    lease_owner TEXT NOT NULL DEFAULT '',
    lease_expires_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_idempotent_operations_org_key
    ON idempotent_operations (org_id, idempotency_key);

CREATE INDEX IF NOT EXISTS idx_idempotent_operations_resource_state
    ON idempotent_operations (resource_key, state);

CREATE TABLE IF NOT EXISTS project_revoked_tokens (
    jti TEXT PRIMARY KEY,
    project_id TEXT NOT NULL,
    user_id TEXT NOT NULL DEFAULT '',
    revoked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_project_revoked_tokens_project_exp
    ON project_revoked_tokens (project_id, expires_at);
