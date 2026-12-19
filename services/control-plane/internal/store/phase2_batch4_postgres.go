package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) InsertObservabilityLog(ctx context.Context, entry domain.ObservabilityLog) error {
	if entry.ID == "" {
		entry.ID = NewID("olog")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	level := strings.ToLower(strings.TrimSpace(entry.Level))
	switch level {
	case "debug", "info", "warn", "error":
	default:
		level = "info"
	}
	fieldsJSON := []byte("{}")
	if len(entry.Fields) > 0 {
		if b, err := json.Marshal(entry.Fields); err == nil {
			fieldsJSON = b
		}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO observability_logs (id, org_id, project_id, level, component, message, request_id, fields_json, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO NOTHING
	`, entry.ID, entry.OrgID, entry.ProjectID, level, entry.Component, entry.Message, entry.RequestID, fieldsJSON, entry.CreatedAt.UTC())
	return err
}

func (s *PostgresStore) QueryObservabilityLogs(ctx context.Context, f domain.ObservabilityLogFilter) ([]domain.ObservabilityLog, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	where := make([]string, 0, 8)
	args := make([]any, 0, 8)
	argN := 1

	if f.ProjectID != "" {
		where = append(where, fmt.Sprintf("project_id = $%d", argN))
		args = append(args, f.ProjectID)
		argN++
	} else if len(f.ProjectIDs) > 0 {
		where = append(where, fmt.Sprintf("(project_id = '' OR project_id = ANY($%d))", argN))
		args = append(args, f.ProjectIDs)
		argN++
	}

	if f.OrgID != "" {
		where = append(where, fmt.Sprintf("(org_id = '' OR org_id = $%d)", argN))
		args = append(args, f.OrgID)
		argN++
	}

	if lvl := strings.ToLower(strings.TrimSpace(f.Level)); lvl != "" {
		if f.ExactLevel {
			where = append(where, fmt.Sprintf("level = $%d", argN))
			args = append(args, lvl)
			argN++
		} else {
			var levels []string
			switch lvl {
			case "error":
				levels = []string{"error"}
			case "warn":
				levels = []string{"warn", "error"}
			case "info":
				levels = []string{"info", "warn", "error"}
			default:
				levels = []string{"debug", "info", "warn", "error"}
			}
			where = append(where, fmt.Sprintf("level = ANY($%d)", argN))
			args = append(args, levels)
			argN++
		}
	}

	if comp := strings.TrimSpace(f.Component); comp != "" {
		where = append(where, fmt.Sprintf("LOWER(component) = LOWER($%d)", argN))
		args = append(args, comp)
		argN++
	}

	if !f.Since.IsZero() {
		where = append(where, fmt.Sprintf("created_at >= $%d", argN))
		args = append(args, f.Since.UTC())
		argN++
	}

	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, fmt.Sprintf("(message ILIKE $%d OR component ILIKE $%d)", argN, argN))
		args = append(args, like)
		argN++
	}

	query := "SELECT id, org_id, project_id, level, component, message, request_id, fields_json, created_at FROM observability_logs"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d", argN)
	args = append(args, limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ObservabilityLog, 0, limit)
	for rows.Next() {
		var e domain.ObservabilityLog
		var rawFields []byte
		if err := rows.Scan(&e.ID, &e.OrgID, &e.ProjectID, &e.Level, &e.Component, &e.Message, &e.RequestID, &rawFields, &e.CreatedAt); err != nil {
			return nil, err
		}
		if len(rawFields) > 0 {
			var fields map[string]any
			if err := json.Unmarshal(rawFields, &fields); err == nil && len(fields) > 0 {
				e.Fields = fields
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) PruneObservabilityLogs(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM observability_logs WHERE created_at < $1`, cutoff.UTC())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *PostgresStore) UpsertObservabilityMetricRollup(ctx context.Context, rollup domain.ObservabilityMetricRollup) (domain.ObservabilityMetricRollup, error) {
	if rollup.ID == "" {
		rollup.ID = NewID("mrup")
	}
	if rollup.WindowMinutes <= 0 {
		rollup.WindowMinutes = 60
	}
	if rollup.CreatedAt.IsZero() {
		rollup.CreatedAt = time.Now().UTC()
	}
	var out domain.ObservabilityMetricRollup
	err := s.pool.QueryRow(ctx, `
		INSERT INTO observability_metric_rollups (
			id, bucket_start, window_minutes, total_requests, status_2xx, status_4xx, status_5xx,
			p95_latency_ms, jobs_completed, jobs_failed, jobs_dead_lettered, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (bucket_start, window_minutes) DO UPDATE SET
			total_requests     = EXCLUDED.total_requests,
			status_2xx         = EXCLUDED.status_2xx,
			status_4xx         = EXCLUDED.status_4xx,
			status_5xx         = EXCLUDED.status_5xx,
			p95_latency_ms     = EXCLUDED.p95_latency_ms,
			jobs_completed     = EXCLUDED.jobs_completed,
			jobs_failed        = EXCLUDED.jobs_failed,
			jobs_dead_lettered = EXCLUDED.jobs_dead_lettered
		RETURNING id, bucket_start, window_minutes, total_requests, status_2xx, status_4xx, status_5xx,
			p95_latency_ms, jobs_completed, jobs_failed, jobs_dead_lettered, created_at
	`, rollup.ID, rollup.BucketStart.UTC(), rollup.WindowMinutes, rollup.TotalRequests,
		rollup.Status2xx, rollup.Status4xx, rollup.Status5xx, rollup.P95LatencyMs,
		rollup.JobsCompleted, rollup.JobsFailed, rollup.JobsDeadLettered, rollup.CreatedAt.UTC(),
	).Scan(
		&out.ID, &out.BucketStart, &out.WindowMinutes, &out.TotalRequests,
		&out.Status2xx, &out.Status4xx, &out.Status5xx, &out.P95LatencyMs,
		&out.JobsCompleted, &out.JobsFailed, &out.JobsDeadLettered, &out.CreatedAt,
	)
	return out, err
}

func (s *PostgresStore) ListObservabilityMetricRollups(ctx context.Context, limit int) ([]domain.ObservabilityMetricRollup, error) {
	if limit <= 0 {
		limit = 24
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, bucket_start, window_minutes, total_requests, status_2xx, status_4xx, status_5xx,
			p95_latency_ms, jobs_completed, jobs_failed, jobs_dead_lettered, created_at
		FROM observability_metric_rollups
		ORDER BY bucket_start DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ObservabilityMetricRollup, 0, limit)
	for rows.Next() {
		var r domain.ObservabilityMetricRollup
		if err := rows.Scan(
			&r.ID, &r.BucketStart, &r.WindowMinutes, &r.TotalRequests,
			&r.Status2xx, &r.Status4xx, &r.Status5xx, &r.P95LatencyMs,
			&r.JobsCompleted, &r.JobsFailed, &r.JobsDeadLettered, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
