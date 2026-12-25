-- Upgrade 30: 6-Step Migration Safety System & Per-Project Budget Guardrails
-- Idempotent migration (safe to apply repeatedly).
-- Note: Uses migration_safety_runs alongside Upgrade 7's migration_runs so existing wizard runs remain 100% compatible.

CREATE TABLE IF NOT EXISTS migration_safety_runs (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_mode TEXT NOT NULL DEFAULT 'supabase_plus_vercel'
        CHECK (source_mode IN ('supabase', 'vercel', 'supabase_plus_vercel', 'popdeploy_hosting_existing_supabase')),
    stage TEXT NOT NULL DEFAULT 'discover'
        CHECK (stage IN ('discover', 'plan', 'rehearse', 'cutover_approved', 'cutover_live', 'rolled_back', 'exported')),
    source_summary_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    plan_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    rehearsal_report_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    parity_passed BOOLEAN NOT NULL DEFAULT FALSE,
    cutover_approved_by TEXT NOT NULL DEFAULT '',
    cutover_approved_at TIMESTAMPTZ,
    cutover_at TIMESTAMPTZ,
    rollback_reason TEXT NOT NULL DEFAULT '',
    export_manifest_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_migration_safety_runs_proj_updated
    ON migration_safety_runs (project_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS project_budgets (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL UNIQUE REFERENCES projects(id) ON DELETE CASCADE,
    monthly_limit_cents BIGINT NOT NULL DEFAULT 0 CHECK (monthly_limit_cents >= 0),
    current_spend_cents BIGINT NOT NULL DEFAULT 0 CHECK (current_spend_cents >= 0),
    alert_thresholds_json JSONB NOT NULL DEFAULT '[50,80,100]'::jsonb,
    enforcement_mode TEXT NOT NULL DEFAULT 'warn_only'
        CHECK (enforcement_mode IN ('warn_only', 'throttle_non_critical', 'block_paid_overages')),
    hard_cap_triggered BOOLEAN NOT NULL DEFAULT FALSE,
    last_alert_threshold INTEGER NOT NULL DEFAULT 0,
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_project_budgets_org_proj
    ON project_budgets (org_id, project_id);

CREATE TABLE IF NOT EXISTS project_budget_events (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL
        CHECK (event_type IN ('threshold_alert', 'hard_cap_triggered', 'hard_cap_cleared', 'spend_recorded')),
    threshold_pct INTEGER NOT NULL DEFAULT 0,
    spend_cents BIGINT NOT NULL DEFAULT 0,
    limit_cents BIGINT NOT NULL DEFAULT 0,
    message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_project_budget_events_proj_created
    ON project_budget_events (project_id, created_at DESC);
