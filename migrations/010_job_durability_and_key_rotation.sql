-- 010_job_durability_and_key_rotation.sql: durable job retry / dead-letter state + env var key rotation bookkeeping

-- Job durability: attempts, max_attempts and last_error already exist (006); add retry schedule + DLQ metadata.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS next_retry_at TIMESTAMPTZ;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS dead_lettered_at TIMESTAMPTZ;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS dlq_reason TEXT NOT NULL DEFAULT '';

ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_status_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_status_check
    CHECK (status IN ('queued', 'running', 'completed', 'failed', 'dead_letter'));

CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);
CREATE INDEX IF NOT EXISTS idx_jobs_next_retry_at ON jobs(next_retry_at) WHERE next_retry_at IS NOT NULL;

-- Key rotation: project_env_vars.key_version (009) records which key encrypted each value.
-- Track rotation history per project for operators (append-only).
CREATE TABLE IF NOT EXISTS env_key_rotations (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    primary_key_version TEXT NOT NULL,
    rotated_count INT NOT NULL DEFAULT 0,
    already_current_count INT NOT NULL DEFAULT 0,
    rotated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_env_key_rotations_project ON env_key_rotations(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_project_env_vars_key_version ON project_env_vars(project_id, key_version);
