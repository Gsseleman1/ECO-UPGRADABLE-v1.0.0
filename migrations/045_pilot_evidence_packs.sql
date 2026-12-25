-- Upgrade 31: PopApp Full-Stack Pilot, Timed Backup/Restore & Canary Rollback Evidence Packs
CREATE TABLE IF NOT EXISTS pilot_evidence_runs (
    id TEXT PRIMARY KEY,
    org_id TEXT REFERENCES organizations(id) ON DELETE CASCADE,
    project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
    suite_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'passed',
    version_tag TEXT NOT NULL DEFAULT 'v1.0.0',
    summary_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    executed_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_pilot_evidence_runs_suite_created
    ON pilot_evidence_runs (suite_name, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_pilot_evidence_runs_project_created
    ON pilot_evidence_runs (project_id, created_at DESC);
