package store

import (
	"context"
	"time"
)

// StuckRecord identifies a deployment or build run failed by the stuck-deployment sweeper.
type StuckRecord struct {
	ID        string
	ProjectID string
	OrgID     string
	Kind      string // deployment | build_run
	PrevState string
}

// StuckSweepStore is implemented by stores that can atomically fail abandoned queued/building work.
type StuckSweepStore interface {
	FailStuckDeployments(ctx context.Context, cutoff time.Time, reason string) ([]StuckRecord, error)
	FailStuckBuildRuns(ctx context.Context, cutoff time.Time, reason string) ([]StuckRecord, error)
}

// FailStuckDeployments marks deployments still queued/building whose last activity is older than
// cutoff as failed. The UPDATE is conditional on the status, so a deployment that finished
// concurrently is never overwritten.
func (s *PostgresStore) FailStuckDeployments(ctx context.Context, cutoff time.Time, reason string) ([]StuckRecord, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE deployments d
		SET status = 'failed', finished_at = NOW(),
		    manifest_json = COALESCE(d.manifest_json, '{}'::jsonb) || jsonb_build_object('failure_reason', $2::text)
		FROM projects p
		WHERE p.id = d.project_id
		  AND d.status IN ('queued', 'building')
		  AND d.created_at < $1
		RETURNING d.id, d.project_id, p.org_id`, cutoff, reason)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := []StuckRecord{}
	for rows.Next() {
		rec := StuckRecord{Kind: "deployment"}
		if err := rows.Scan(&rec.ID, &rec.ProjectID, &rec.OrgID); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// FailStuckBuildRuns marks Git build runs still queued/running whose last activity
// (started_at, else created_at) is older than cutoff as failed.
func (s *PostgresStore) FailStuckBuildRuns(ctx context.Context, cutoff time.Time, reason string) ([]StuckRecord, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE build_runs b
		SET status = 'failed', finished_at = NOW(),
		    error_message = CASE WHEN b.error_message = '' THEN $2::text ELSE b.error_message END
		FROM projects p
		WHERE p.id = b.project_id
		  AND b.status IN ('queued', 'running', 'building')
		  AND COALESCE(b.started_at, b.created_at) < $1
		RETURNING b.id, b.project_id, p.org_id`, cutoff, reason)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := []StuckRecord{}
	for rows.Next() {
		rec := StuckRecord{Kind: "build_run"}
		if err := rows.Scan(&rec.ID, &rec.ProjectID, &rec.OrgID); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
