package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) ListSQLSavedQueries(ctx context.Context, projectID, databaseID string) ([]domain.SQLSavedQuery, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, database_id, name, query_sql, created_by, created_at, updated_at
		FROM sql_saved_queries
		WHERE project_id = $1 AND database_id = $2
		ORDER BY updated_at DESC, id ASC`,
		projectID, databaseID,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.SQLSavedQuery, 0)
	for rows.Next() {
		var q domain.SQLSavedQuery
		if err := rows.Scan(&q.ID, &q.ProjectID, &q.DatabaseID, &q.Name, &q.QuerySQL, &q.CreatedBy, &q.CreatedAt, &q.UpdatedAt); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, q)
	}
	return out, mapPGError(rows.Err())
}

func (s *PostgresStore) UpsertSQLSavedQuery(ctx context.Context, q domain.SQLSavedQuery) (domain.SQLSavedQuery, error) {
	now := time.Now().UTC()
	if q.ID == "" {
		q.ID = NewID("sqlq")
	}
	if q.CreatedAt.IsZero() {
		q.CreatedAt = now
	}
	q.UpdatedAt = now

	var out domain.SQLSavedQuery
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sql_saved_queries (id, project_id, database_id, name, query_sql, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			query_sql = EXCLUDED.query_sql,
			updated_at = EXCLUDED.updated_at
		WHERE sql_saved_queries.project_id = EXCLUDED.project_id
		  AND sql_saved_queries.database_id = EXCLUDED.database_id
		RETURNING id, project_id, database_id, name, query_sql, created_by, created_at, updated_at`,
		q.ID, q.ProjectID, q.DatabaseID, q.Name, q.QuerySQL, q.CreatedBy, q.CreatedAt, q.UpdatedAt,
	).Scan(&out.ID, &out.ProjectID, &out.DatabaseID, &out.Name, &out.QuerySQL, &out.CreatedBy, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return domain.SQLSavedQuery{}, mapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) DeleteSQLSavedQuery(ctx context.Context, projectID, databaseID, queryID string) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM sql_saved_queries
		WHERE id = $1 AND project_id = $2 AND database_id = $3`,
		queryID, projectID, databaseID,
	)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) InsertSQLQueryHistory(ctx context.Context, entry domain.SQLQueryHistoryEntry) (domain.SQLQueryHistoryEntry, error) {
	if entry.ID == "" {
		entry.ID = NewID("sqlh")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if entry.Status == "" {
		entry.Status = "ok"
	}

	var out domain.SQLQueryHistoryEntry
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sql_query_history (
			id, project_id, database_id, user_id, user_email, query_sql,
			read_only, row_count, duration_ms, status, error_message, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id, project_id, database_id, user_id, user_email, query_sql,
		          read_only, row_count, duration_ms, status, error_message, created_at`,
		entry.ID, entry.ProjectID, entry.DatabaseID, entry.UserID, entry.UserEmail, entry.QuerySQL,
		entry.ReadOnly, entry.RowCount, entry.DurationMs, entry.Status, entry.ErrorMessage, entry.CreatedAt,
	).Scan(
		&out.ID, &out.ProjectID, &out.DatabaseID, &out.UserID, &out.UserEmail, &out.QuerySQL,
		&out.ReadOnly, &out.RowCount, &out.DurationMs, &out.Status, &out.ErrorMessage, &out.CreatedAt,
	)
	if err != nil {
		return domain.SQLQueryHistoryEntry{}, mapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) ListSQLQueryHistory(ctx context.Context, projectID, databaseID string, limit int) ([]domain.SQLQueryHistoryEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, database_id, user_id, user_email, query_sql,
		       read_only, row_count, duration_ms, status, error_message, created_at
		FROM sql_query_history
		WHERE project_id = $1 AND database_id = $2
		ORDER BY created_at DESC, id DESC
		LIMIT $3`,
		projectID, databaseID, limit,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.SQLQueryHistoryEntry, 0)
	for rows.Next() {
		var e domain.SQLQueryHistoryEntry
		if err := rows.Scan(
			&e.ID, &e.ProjectID, &e.DatabaseID, &e.UserID, &e.UserEmail, &e.QuerySQL,
			&e.ReadOnly, &e.RowCount, &e.DurationMs, &e.Status, &e.ErrorMessage, &e.CreatedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, e)
	}
	return out, mapPGError(rows.Err())
}
