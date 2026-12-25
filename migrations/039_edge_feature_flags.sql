-- Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches
-- Deterministic sticky bucketing, targeting rules, kill switches & Upgrade 20 LCP attribution.

CREATE TABLE IF NOT EXISTS feature_flags (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    flag_type TEXT NOT NULL DEFAULT 'boolean' CHECK (flag_type IN ('boolean', 'multivariate', 'experiment')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    kill_switched BOOLEAN NOT NULL DEFAULT FALSE,
    rollout_percent INT NOT NULL DEFAULT 100 CHECK (rollout_percent >= 0 AND rollout_percent <= 100),
    default_variant TEXT NOT NULL DEFAULT 'off',
    variants_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    targeting_rules_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    version INT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, key)
);

CREATE INDEX IF NOT EXISTS idx_feature_flags_project_key
    ON feature_flags (project_id, key);

CREATE TABLE IF NOT EXISTS feature_flag_events (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    flag_key TEXT NOT NULL,
    variant TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('exposure', 'conversion')),
    subject_hash TEXT NOT NULL,
    country TEXT NOT NULL DEFAULT 'ZZ',
    device_type TEXT NOT NULL DEFAULT 'desktop',
    lcp_ms DOUBLE PRECISION,
    conversion_value DOUBLE PRECISION,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_feature_flag_events_project_flag_created
    ON feature_flag_events (project_id, flag_key, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_feature_flag_events_project_type_created
    ON feature_flag_events (project_id, event_type, created_at DESC);
