-- Upgrade 4: Production hardening — security alerts & org security policies

CREATE TABLE IF NOT EXISTS security_alerts (
    id              TEXT PRIMARY KEY,
    org_id          TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    severity        TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    category        TEXT NOT NULL CHECK (category IN ('rate_limit', 'auth_lockout', 'quota', 'webhook_auth', 'config', 'test')),
    title           TEXT NOT NULL,
    message         TEXT NOT NULL,
    metadata_json   JSONB NOT NULL DEFAULT '{}'::jsonb,
    acknowledged_at TIMESTAMPTZ,
    acknowledged_by TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_security_alerts_org_created
    ON security_alerts (org_id, created_at DESC);

CREATE TABLE IF NOT EXISTS org_security_policies (
    org_id                   TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    alert_email              TEXT NOT NULL DEFAULT '',
    alert_webhook_url        TEXT NOT NULL DEFAULT '',
    notify_on_rate_limit     BOOLEAN NOT NULL DEFAULT TRUE,
    notify_on_auth_failures  BOOLEAN NOT NULL DEFAULT TRUE,
    notify_on_quota_exceeded BOOLEAN NOT NULL DEFAULT TRUE,
    require_verified_email   BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
