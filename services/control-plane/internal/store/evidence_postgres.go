package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanPilotEvidenceRun(row pgx.Row) (domain.PilotEvidenceRun, error) {
	var r domain.PilotEvidenceRun
	var summaryRaw []byte
	err := row.Scan(
		&r.ID, &r.OrgID, &r.ProjectID, &r.SuiteName, &r.Status,
		&r.VersionTag, &summaryRaw, &r.ExecutedBy, &r.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PilotEvidenceRun{}, ErrNotFound
		}
		return domain.PilotEvidenceRun{}, mapPGError(err)
	}
	if len(summaryRaw) > 0 {
		_ = json.Unmarshal(summaryRaw, &r.Summary)
	}
	return r, nil
}

func (p *PostgresStore) CreatePilotEvidenceRun(ctx context.Context, run domain.PilotEvidenceRun) (domain.PilotEvidenceRun, error) {
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	if run.VersionTag == "" {
		run.VersionTag = "v1.0.0"
	}
	if run.Status == "" {
		run.Status = "passed"
	}
	summaryBytes := marshalJSONOrEmpty(run.Summary, "{}")
	row := p.pool.QueryRow(ctx, `
		INSERT INTO pilot_evidence_runs (
			id, org_id, project_id, suite_name, status, version_tag, summary_json, executed_by, created_at
		) VALUES (
			$1, NULLIF($2, ''), NULLIF($3, ''), $4, $5, $6, $7::jsonb, $8, $9
		)
		RETURNING id, COALESCE(org_id, ''), COALESCE(project_id, ''), suite_name, status, version_tag, summary_json, executed_by, created_at
	`, run.ID, run.OrgID, run.ProjectID, run.SuiteName, run.Status, run.VersionTag, summaryBytes, run.ExecutedBy, run.CreatedAt)
	return scanPilotEvidenceRun(row)
}

func (p *PostgresStore) ListPilotEvidenceRuns(ctx context.Context, projectID, suiteName string, limit int) ([]domain.PilotEvidenceRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, COALESCE(org_id, ''), COALESCE(project_id, ''), suite_name, status, version_tag, summary_json, executed_by, created_at
		FROM pilot_evidence_runs
		WHERE ($1 = '' OR project_id = $1)
		  AND ($2 = '' OR suite_name = $2)
		ORDER BY created_at DESC
		LIMIT $3
	`, projectID, suiteName, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.PilotEvidenceRun, 0)
	for rows.Next() {
		r, err := scanPilotEvidenceRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *PostgresStore) LatestPilotEvidenceBySuite(ctx context.Context) (map[string]domain.PilotEvidenceRun, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT DISTINCT ON (suite_name)
			id, COALESCE(org_id, ''), COALESCE(project_id, ''), suite_name, status, version_tag, summary_json, executed_by, created_at
		FROM pilot_evidence_runs
		ORDER BY suite_name, created_at DESC
	`)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	latest := make(map[string]domain.PilotEvidenceRun)
	for rows.Next() {
		r, err := scanPilotEvidenceRun(rows)
		if err != nil {
			return nil, err
		}
		latest[r.SuiteName] = r
	}
	return latest, rows.Err()
}
