package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) InsertWorkerRuntimeLog(ctx context.Context, entry domain.WorkerRuntimeLog) (domain.WorkerRuntimeLog, error) {
	if entry.ID == "" {
		entry.ID = NewID("wlog")
	}
	normalizeWorkerLog(&entry)
	var out domain.WorkerRuntimeLog
	err := s.pool.QueryRow(ctx, `
		INSERT INTO worker_runtime_logs (
			id, project_id, org_id, worker_name, level, source, message,
			method, path, status_code, duration_ms, ray_id, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING id, project_id, org_id, worker_name, level, source, message,
		          method, path, status_code, duration_ms, ray_id, created_at`,
		entry.ID, entry.ProjectID, entry.OrgID, entry.WorkerName, entry.Level, entry.Source,
		entry.Message, entry.Method, entry.Path, entry.StatusCode, entry.DurationMs, entry.RayID, entry.CreatedAt,
	).Scan(
		&out.ID, &out.ProjectID, &out.OrgID, &out.WorkerName, &out.Level, &out.Source,
		&out.Message, &out.Method, &out.Path, &out.StatusCode, &out.DurationMs, &out.RayID, &out.CreatedAt,
	)
	if err != nil {
		if isFKViolation(err) {
			return domain.WorkerRuntimeLog{}, ErrNotFound
		}
		return domain.WorkerRuntimeLog{}, mapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) ListWorkerRuntimeLogs(ctx context.Context, filter domain.WorkerRuntimeLogFilter) ([]domain.WorkerRuntimeLog, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	conds := []string{"1=1"}
	args := []any{}
	idx := 1

	if filter.ProjectID != "" {
		conds = append(conds, fmt.Sprintf("project_id = $%d", idx))
		args = append(args, filter.ProjectID)
		idx++
	}
	lvl := strings.ToLower(strings.TrimSpace(filter.Level))
	if lvl != "" && lvl != "all" {
		conds = append(conds, fmt.Sprintf("level = $%d", idx))
		args = append(args, lvl)
		idx++
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		conds = append(conds, fmt.Sprintf("(message ILIKE $%d OR worker_name ILIKE $%d OR path ILIKE $%d OR ray_id ILIKE $%d OR source ILIKE $%d)", idx, idx, idx, idx, idx))
		args = append(args, "%"+q+"%")
		idx++
	}
	args = append(args, limit)
	sqlQuery := fmt.Sprintf(`
		SELECT id, project_id, org_id, worker_name, level, source, message,
		       method, path, status_code, duration_ms, ray_id, created_at
		FROM worker_runtime_logs
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d`, strings.Join(conds, " AND "), idx)

	rows, err := s.pool.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()

	out := []domain.WorkerRuntimeLog{}
	for rows.Next() {
		var e domain.WorkerRuntimeLog
		if err := rows.Scan(
			&e.ID, &e.ProjectID, &e.OrgID, &e.WorkerName, &e.Level, &e.Source,
			&e.Message, &e.Method, &e.Path, &e.StatusCode, &e.DurationMs, &e.RayID, &e.CreatedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
