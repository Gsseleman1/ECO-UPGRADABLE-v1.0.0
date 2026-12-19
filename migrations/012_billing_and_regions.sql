-- 012_billing_and_regions.sql: Billing plans, org subscriptions, invoices, multi-region catalog & project residency policies

CREATE TABLE IF NOT EXISTS billing_plans (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    monthly_base_cents INTEGER NOT NULL DEFAULT 0,
    included_quotas JSONB NOT NULL DEFAULT '{}'::jsonb,
    overage_rates JSONB NOT NULL DEFAULT '{}'::jsonb,
    features JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_public BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO billing_plans (id, name, monthly_base_cents, included_quotas, overage_rates, features, is_public)
VALUES
    (
        'free',
        'Free',
        0,
        '{"deployment.triggered": 50, "deployment.preview_created": 10, "db.provisioned": 2, "db.backup_created": 5, "r2.bucket_created": 3, "r2.presign_put": 1000, "webhook.delivered": 500}'::jsonb,
        '{"deployment.triggered": 5, "deployment.preview_created": 3, "db.provisioned": 250, "db.backup_created": 15, "r2.bucket_created": 50, "r2.presign_put": 1, "webhook.delivered": 1}'::jsonb,
        '["Up to 2 Postgres databases", "50 deployments & 10 PR previews / month", "Global Cloudflare Edge", "Community support"]'::jsonb,
        TRUE
    ),
    (
        'pro',
        'Pro',
        2900,
        '{"deployment.triggered": 500, "deployment.preview_created": 150, "db.provisioned": 10, "db.backup_created": 50, "r2.bucket_created": 25, "r2.presign_put": 50000, "webhook.delivered": 25000}'::jsonb,
        '{"deployment.triggered": 3, "deployment.preview_created": 2, "db.provisioned": 150, "db.backup_created": 10, "r2.bucket_created": 25, "r2.presign_put": 0.5, "webhook.delivered": 0.5}'::jsonb,
        '["10 Postgres databases + PITR backups", "500 deployments & 150 PR previews / month", "Regional data residency policies", "Audit logs & priority support"]'::jsonb,
        TRUE
    ),
    (
        'enterprise',
        'Enterprise',
        29900,
        '{"deployment.triggered": 5000, "deployment.preview_created": 1500, "db.provisioned": 100, "db.backup_created": 500, "r2.bucket_created": 250, "r2.presign_put": 1000000, "webhook.delivered": 500000}'::jsonb,
        '{"deployment.triggered": 1, "deployment.preview_created": 1, "db.provisioned": 75, "db.backup_created": 5, "r2.bucket_created": 10, "r2.presign_put": 0.2, "webhook.delivered": 0.2}'::jsonb,
        '["100 Postgres databases + dedicated hybrid cells", "5,000 deployments & 1,500 PR previews / month", "Strict EU/US/AF/APAC residency enforcement", "Dedicated SLA, BYOC control plane & key rotation"]'::jsonb,
        TRUE
    )
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS org_subscriptions (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL UNIQUE REFERENCES organizations(id) ON DELETE CASCADE,
    plan_id TEXT NOT NULL REFERENCES billing_plans(id),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'past_due', 'canceled')),
    billing_email TEXT NOT NULL DEFAULT '',
    current_period_start TIMESTAMPTZ NOT NULL DEFAULT date_trunc('month', NOW()),
    current_period_end TIMESTAMPTZ NOT NULL DEFAULT (date_trunc('month', NOW()) + INTERVAL '1 month'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS invoices (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    subscription_id TEXT REFERENCES org_subscriptions(id) ON DELETE SET NULL,
    invoice_number TEXT NOT NULL UNIQUE,
    period_start TIMESTAMPTZ NOT NULL,
    period_end TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'issued' CHECK (status IN ('draft', 'issued', 'paid', 'void')),
    subtotal_cents INTEGER NOT NULL DEFAULT 0,
    overage_cents INTEGER NOT NULL DEFAULT 0,
    total_cents INTEGER NOT NULL DEFAULT 0,
    currency TEXT NOT NULL DEFAULT 'USD',
    line_items JSONB NOT NULL DEFAULT '[]'::jsonb,
    issued_at TIMESTAMPTZ,
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_invoices_org_created ON invoices(org_id, created_at DESC);

CREATE TABLE IF NOT EXISTS regions (
    code TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    provider TEXT NOT NULL CHECK (provider IN ('cloudflare', 'hybrid', 'self-hosted')),
    jurisdiction TEXT NOT NULL CHECK (jurisdiction IN ('GLOBAL', 'US', 'EU', 'AF', 'APAC')),
    capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'degraded', 'planned')),
    latency_tier TEXT NOT NULL DEFAULT 'standard',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO regions (code, display_name, provider, jurisdiction, capabilities, status, latency_tier)
VALUES
    ('global-edge', 'Global Edge (Cloudflare)', 'cloudflare', 'GLOBAL', '["workers","pages","r2"]'::jsonb, 'active', 'ultra-low'),
    ('us-east', 'US East (Ashburn / IAD)', 'cloudflare', 'US', '["workers","r2","postgres"]'::jsonb, 'active', 'low'),
    ('eu-west', 'EU West (Frankfurt / FRA)', 'cloudflare', 'EU', '["workers","r2","postgres"]'::jsonb, 'active', 'low'),
    ('af-south', 'Africa South (Johannesburg / JNB)', 'hybrid', 'AF', '["workers","r2","postgres"]'::jsonb, 'active', 'standard'),
    ('ap-south', 'Asia Pacific South (Singapore / SIN)', 'hybrid', 'APAC', '["workers","r2","postgres"]'::jsonb, 'active', 'standard')
ON CONFLICT (code) DO NOTHING;

ALTER TABLE projects ADD COLUMN IF NOT EXISTS primary_region TEXT NOT NULL DEFAULT 'global-edge';
ALTER TABLE projects ADD COLUMN IF NOT EXISTS data_residency TEXT NOT NULL DEFAULT 'any';
CREATE INDEX IF NOT EXISTS idx_projects_primary_region ON projects(primary_region);
