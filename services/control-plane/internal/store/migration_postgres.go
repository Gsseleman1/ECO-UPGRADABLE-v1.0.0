package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) GetLatestMigrationRun(ctx context.Context, orgID, projectID string) (domain.MigrationRun, bool, error) {
	var r domain.MigrationRun
	var stepsRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, org_id, project_id, source_platform, status, steps_json,
		       target_database_id, target_bucket_id, target_domain_id,
		       imported_env_count, verified_table_count, created_by, created_at, updated_at
		FROM migration_runs
		WHERE org_id = $1 AND project_id = $2
		ORDER BY updated_at DESC
		LIMIT 1`, orgID, projectID,
	).Scan(
		&r.ID, &r.OrgID, &r.ProjectID, &r.SourcePlatform, &r.Status, &stepsRaw,
		&r.TargetDatabaseID, &r.TargetBucketID, &r.TargetDomainID,
		&r.ImportedEnvCount, &r.VerifiedTableCount, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.MigrationRun{}, false, nil
		}
		return domain.MigrationRun{}, false, mapPGError(err)
	}
	r.Steps = map[string]any{}
	if len(stepsRaw) > 0 {
		_ = json.Unmarshal(stepsRaw, &r.Steps)
	}
	return r, true, nil
}

func (s *PostgresStore) UpsertMigrationRun(ctx context.Context, run domain.MigrationRun) (domain.MigrationRun, error) {
	now := time.Now().UTC()
	if run.ID == "" {
		run.ID = NewID("mig")
	}
	if run.SourcePlatform == "" {
		run.SourcePlatform = "vercel_supabase"
	}
	if run.Status == "" {
		run.Status = "in_progress"
	}
	if run.Steps == nil {
		run.Steps = map[string]any{}
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	stepsJSON, err := json.Marshal(run.Steps)
	if err != nil {
		stepsJSON = []byte("{}")
	}

	var out domain.MigrationRun
	var stepsRaw []byte
	err = s.pool.QueryRow(ctx, `
		INSERT INTO migration_runs (
			id, org_id, project_id, source_platform, status, steps_json,
			target_database_id, target_bucket_id, target_domain_id,
			imported_env_count, verified_table_count, created_by, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (id) DO UPDATE SET
			source_platform = EXCLUDED.source_platform,
			status = EXCLUDED.status,
			steps_json = EXCLUDED.steps_json,
			target_database_id = EXCLUDED.target_database_id,
			target_bucket_id = EXCLUDED.target_bucket_id,
			target_domain_id = EXCLUDED.target_domain_id,
			imported_env_count = EXCLUDED.imported_env_count,
			verified_table_count = EXCLUDED.verified_table_count,
			updated_at = EXCLUDED.updated_at
		RETURNING id, org_id, project_id, source_platform, status, steps_json,
		          target_database_id, target_bucket_id, target_domain_id,
		          imported_env_count, verified_table_count, created_by, created_at, updated_at`,
		run.ID, run.OrgID, run.ProjectID, run.SourcePlatform, run.Status, string(stepsJSON),
		run.TargetDatabaseID, run.TargetBucketID, run.TargetDomainID,
		run.ImportedEnvCount, run.VerifiedTableCount, run.CreatedBy, run.CreatedAt, run.UpdatedAt,
	).Scan(
		&out.ID, &out.OrgID, &out.ProjectID, &out.SourcePlatform, &out.Status, &stepsRaw,
		&out.TargetDatabaseID, &out.TargetBucketID, &out.TargetDomainID,
		&out.ImportedEnvCount, &out.VerifiedTableCount, &out.CreatedBy, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return domain.MigrationRun{}, mapPGError(err)
	}
	out.Steps = map[string]any{}
	if len(stepsRaw) > 0 {
		_ = json.Unmarshal(stepsRaw, &out.Steps)
	}
	return out, nil
}
