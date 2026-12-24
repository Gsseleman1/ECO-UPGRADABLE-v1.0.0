-- 024_worker_routing_observability.sql: Upgrade 3 - Live Worker Logs, Metrics & Custom Domain Routing

ALTER TABLE custom_domains
    ADD COLUMN IF NOT EXISTS worker_script_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS worker_route_status TEXT NOT NULL DEFAULT 'pending',
    ADD COLUMN IF NOT EXISTS worker_domain_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS worker_routed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS worker_route_error TEXT NOT NULL DEFAULT '';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_custom_domains_worker_route_status'
    ) THEN
        ALTER TABLE custom_domains
            ADD CONSTRAINT chk_custom_domains_worker_route_status
            CHECK (worker_route_status IN ('pending', 'active', 'failed'));
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS worker_runtime_logs (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    org_id      TEXT NOT NULL DEFAULT '',
    worker_name TEXT NOT NULL DEFAULT '',
    level       TEXT NOT NULL DEFAULT 'info' CHECK (level IN ('info', 'warn', 'error')),
    source      TEXT NOT NULL DEFAULT 'runtime' CHECK (source IN ('cloudflare_edge', 'deployment', 'webhook', 'routing', 'runtime')),
    message     TEXT NOT NULL,
    method      TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL DEFAULT '',
    status_code INT NOT NULL DEFAULT 0,
    duration_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    ray_id      TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_worker_runtime_logs_project_created
    ON worker_runtime_logs (project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_worker_runtime_logs_project_level_created
    ON worker_runtime_logs (project_id, level, created_at DESC);
