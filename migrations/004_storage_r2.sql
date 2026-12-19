-- 004_storage_r2.sql: Cloudflare R2 Buckets and Objects
CREATE TABLE IF NOT EXISTS r2_buckets (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    jurisdiction TEXT NOT NULL DEFAULT 'auto' CHECK (jurisdiction IN ('auto', 'eu', 'fedramp')),
    public_access BOOLEAN NOT NULL DEFAULT FALSE,
    custom_domain TEXT NOT NULL DEFAULT '',
    object_count BIGINT NOT NULL DEFAULT 0,
    total_size_bytes BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS r2_objects (
    id TEXT PRIMARY KEY,
    bucket_id TEXT NOT NULL REFERENCES r2_buckets(id) ON DELETE CASCADE,
    object_key TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    etag TEXT NOT NULL,
    uploaded_by TEXT NOT NULL,
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bucket_id, object_key)
);

CREATE INDEX IF NOT EXISTS idx_r2_buckets_project_id ON r2_buckets(project_id);
CREATE INDEX IF NOT EXISTS idx_r2_objects_bucket_id ON r2_objects(bucket_id);
