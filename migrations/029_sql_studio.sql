-- 029_sql_studio.sql: Upgrade 12 — In-Browser SQL Editor & Table Explorer (SQL Studio)
-- Idempotent migration adding saved SQL queries and SQL query execution history per managed database.

CREATE TABLE IF NOT EXISTS sql_saved_queries (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    database_id TEXT NOT NULL REFERENCES database_instances(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    query_sql TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sql_saved_queries_db
    ON sql_saved_queries(database_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS sql_query_history (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    database_id TEXT NOT NULL REFERENCES database_instances(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    user_email TEXT NOT NULL DEFAULT '',
    query_sql TEXT NOT NULL,
    read_only BOOLEAN NOT NULL DEFAULT TRUE,
    row_count INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'ok',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sql_query_history_db
    ON sql_query_history(database_id, created_at DESC);
