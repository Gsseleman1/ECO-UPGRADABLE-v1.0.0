-- Upgrade 20: Built-In Privacy-First Edge Web Analytics, Core Web Vitals & Speed Insights
-- Zero cookies, zero PII, no raw IP addresses stored.

CREATE TABLE IF NOT EXISTS analytics_pageviews (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    referrer_host TEXT NOT NULL DEFAULT '',
    country TEXT NOT NULL DEFAULT 'ZZ',
    device_type TEXT NOT NULL DEFAULT 'desktop',
    browser TEXT NOT NULL DEFAULT 'Other',
    session_hash TEXT NOT NULL,
    status_code INT NOT NULL DEFAULT 200,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_analytics_pageviews_project_created
    ON analytics_pageviews (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS analytics_vitals (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    metric_name TEXT NOT NULL CHECK (metric_name IN ('LCP', 'INP', 'CLS', 'FCP', 'TTFB')),
    metric_value DOUBLE PRECISION NOT NULL,
    rating TEXT NOT NULL CHECK (rating IN ('good', 'needs-improvement', 'poor')),
    device_type TEXT NOT NULL DEFAULT 'desktop',
    country TEXT NOT NULL DEFAULT 'ZZ',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_analytics_vitals_project_created
    ON analytics_vitals (project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS analytics_settings (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    vitals_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    auto_inject_beacon BOOLEAN NOT NULL DEFAULT TRUE,
    sample_rate DOUBLE PRECISION NOT NULL DEFAULT 1.0 CHECK (sample_rate >= 0.01 AND sample_rate <= 1.0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
