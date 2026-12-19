package store

import (
	"context"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) GetObservabilityRetentionPolicy(ctx context.Context, orgID string) (domain.ObservabilityRetentionPolicy, bool, error) {
	var p domain.ObservabilityRetentionPolicy
	err := s.pool.QueryRow(ctx, `
		SELECT org_id, log_retention_days, metric_retention_days,
		       auto_prune_enabled, prune_interval_minutes, last_pruned_at, updated_at
		FROM observability_retention_policies
		WHERE org_id = $1`, orgID,
	).Scan(
		&p.OrgID, &p.LogRetentionDays, &p.MetricRetentionDays,
		&p.AutoPruneEnabled, &p.PruneIntervalMinutes, &p.LastPrunedAt, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ObservabilityRetentionPolicy{}, false, nil
	}
	if err != nil {
		return domain.ObservabilityRetentionPolicy{}, false, err
	}
	return p, true, nil
}

func (s *PostgresStore) UpsertObservabilityRetentionPolicy(ctx context.Context, p domain.ObservabilityRetentionPolicy) (domain.ObservabilityRetentionPolicy, error) {
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = time.Now().UTC()
	}
	var out domain.ObservabilityRetentionPolicy
	err := s.pool.QueryRow(ctx, `
		INSERT INTO observability_retention_policies
			(org_id, log_retention_days, metric_retention_days, auto_prune_enabled, prune_interval_minutes, last_pruned_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (org_id) DO UPDATE SET
			log_retention_days     = EXCLUDED.log_retention_days,
			metric_retention_days  = EXCLUDED.metric_retention_days,
			auto_prune_enabled     = EXCLUDED.auto_prune_enabled,
			prune_interval_minutes = EXCLUDED.prune_interval_minutes,
			last_pruned_at         = COALESCE(EXCLUDED.last_pruned_at, observability_retention_policies.last_pruned_at),
			updated_at             = EXCLUDED.updated_at
		RETURNING org_id, log_retention_days, metric_retention_days,
		          auto_prune_enabled, prune_interval_minutes, last_pruned_at, updated_at`,
		p.OrgID, p.LogRetentionDays, p.MetricRetentionDays,
		p.AutoPruneEnabled, p.PruneIntervalMinutes, p.LastPrunedAt, p.UpdatedAt.UTC(),
	).Scan(
		&out.OrgID, &out.LogRetentionDays, &out.MetricRetentionDays,
		&out.AutoPruneEnabled, &out.PruneIntervalMinutes, &out.LastPrunedAt, &out.UpdatedAt,
	)
	return out, err
}

func (s *PostgresStore) ListObservabilityRetentionPolicies(ctx context.Context) ([]domain.ObservabilityRetentionPolicy, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT org_id, log_retention_days, metric_retention_days,
		       auto_prune_enabled, prune_interval_minutes, last_pruned_at, updated_at
		FROM observability_retention_policies
		ORDER BY org_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ObservabilityRetentionPolicy, 0)
	for rows.Next() {
		var p domain.ObservabilityRetentionPolicy
		if err := rows.Scan(
			&p.OrgID, &p.LogRetentionDays, &p.MetricRetentionDays,
			&p.AutoPruneEnabled, &p.PruneIntervalMinutes, &p.LastPrunedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PostgresStore) PruneObservabilityLogsForOrg(ctx context.Context, orgID string, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM observability_logs
		WHERE created_at < $2
		  AND (org_id = $1 OR project_id IN (SELECT id FROM projects WHERE org_id = $1))`,
		orgID, cutoff.UTC(),
	)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *PostgresStore) PruneObservabilityMetricRollups(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM observability_metric_rollups
		WHERE bucket_start < $1`,
		cutoff.UTC(),
	)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
