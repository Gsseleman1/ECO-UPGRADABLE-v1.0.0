-- 005_databases_and_upgrades.sql: Postgres 17 Provisioning and Upgrade Engine
CREATE TABLE IF NOT EXISTS database_instances (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    engine TEXT NOT NULL DEFAULT 'postgres',
    version TEXT NOT NULL DEFAULT '17.2',
    tier TEXT NOT NULL DEFAULT 'micro' CHECK (tier IN ('nano', 'micro', 'small', 'medium')),
    region TEXT NOT NULL DEFAULT 'iad-us-east',
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('provisioning', 'running', 'paused', 'branching', 'deleting')),
    pooling_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    storage_gb INT NOT NULL DEFAULT 10,
    parent_db_id TEXT DEFAULT '',
    connection_uri TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS upgrade_releases (
    version TEXT PRIMARY KEY,
    channel TEXT NOT NULL DEFAULT 'stable' CHECK (channel IN ('stable', 'canary', 'lts')),
    min_compatible_version TEXT NOT NULL,
    breaking BOOLEAN NOT NULL DEFAULT FALSE,
    summary TEXT NOT NULL,
    release_notes TEXT NOT NULL,
    released_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS upgrade_runs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    from_version TEXT NOT NULL,
    to_version TEXT NOT NULL,
    strategy TEXT NOT NULL DEFAULT 'blue-green' CHECK (strategy IN ('blue-green', 'canary')),
    status TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('pending', 'running', 'completed', 'failed', 'rolled_back')),
    steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    initiated_by TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_database_instances_project_id ON database_instances(project_id);
CREATE INDEX IF NOT EXISTS idx_upgrade_runs_project_id ON upgrade_runs(project_id);
