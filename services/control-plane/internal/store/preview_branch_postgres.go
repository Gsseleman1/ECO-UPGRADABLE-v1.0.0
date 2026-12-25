package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool exposes the underlying pgxpool.Pool for safe internal adapters (e.g., isolated preview schemas).
func (s *PostgresStore) Pool() *pgxpool.Pool { return s.pool }

func (s *PostgresStore) CreatePreviewDBBranch(ctx context.Context, b domain.PreviewDBBranch) (domain.PreviewDBBranch, error) {
	now := time.Now().UTC()
	if b.ID == "" {
		b.ID = NewID("prdb")
	}
	if b.ParentBranch == "" {
		b.ParentBranch = "main"
	}
	if b.Provider == "" {
		b.Provider = "postgres_schema"
	}
	if b.Status == "" {
		b.Status = "ready"
	}
	if b.LastDiffSummaryJSON == "" {
		b.LastDiffSummaryJSON = "{}"
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = now
	}
	b.UpdatedAt = now

	_, err := s.pool.Exec(ctx, `
		INSERT INTO preview_db_branches (
			id, project_id, database_id, pr_number, git_branch, branch_name,
			provider, provider_branch_id, parent_branch, status, preview_url,
			connection_uri_masked, schema_name, auto_delete_on_close,
			last_diff_summary_json, created_at, updated_at, destroyed_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			$12, $13, $14,
			$15, $16, $17, $18
		)
	`,
		b.ID, b.ProjectID, b.DatabaseID, b.PRNumber, b.GitBranch, b.BranchName,
		b.Provider, b.ProviderBranchID, b.ParentBranch, b.Status, b.PreviewURL,
		b.ConnectionURIMasked, b.SchemaName, b.AutoDeleteOnClose,
		b.LastDiffSummaryJSON, b.CreatedAt, b.UpdatedAt, b.DestroyedAt,
	)
	if err != nil {
		return domain.PreviewDBBranch{}, mapPGError(err)
	}
	return b, nil
}

func (s *PostgresStore) GetPreviewDBBranch(ctx context.Context, projectID, branchID string) (domain.PreviewDBBranch, error) {
	var b domain.PreviewDBBranch
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, database_id, pr_number, git_branch, branch_name,
		       provider, provider_branch_id, parent_branch, status, preview_url,
		       connection_uri_masked, schema_name, auto_delete_on_close,
		       last_diff_summary_json, created_at, updated_at, destroyed_at
		FROM preview_db_branches
		WHERE id = $1 AND ($2 = '' OR project_id = $2)
	`, branchID, projectID).Scan(
		&b.ID, &b.ProjectID, &b.DatabaseID, &b.PRNumber, &b.GitBranch, &b.BranchName,
		&b.Provider, &b.ProviderBranchID, &b.ParentBranch, &b.Status, &b.PreviewURL,
		&b.ConnectionURIMasked, &b.SchemaName, &b.AutoDeleteOnClose,
		&b.LastDiffSummaryJSON, &b.CreatedAt, &b.UpdatedAt, &b.DestroyedAt,
	)
	if err != nil {
		return domain.PreviewDBBranch{}, mapPGError(err)
	}
	return b, nil
}

func (s *PostgresStore) ListPreviewDBBranches(ctx context.Context, projectID string) ([]domain.PreviewDBBranch, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, database_id, pr_number, git_branch, branch_name,
		       provider, provider_branch_id, parent_branch, status, preview_url,
		       connection_uri_masked, schema_name, auto_delete_on_close,
		       last_diff_summary_json, created_at, updated_at, destroyed_at
		FROM preview_db_branches
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()

	out := make([]domain.PreviewDBBranch, 0)
	for rows.Next() {
		var b domain.PreviewDBBranch
		if err := rows.Scan(
			&b.ID, &b.ProjectID, &b.DatabaseID, &b.PRNumber, &b.GitBranch, &b.BranchName,
			&b.Provider, &b.ProviderBranchID, &b.ParentBranch, &b.Status, &b.PreviewURL,
			&b.ConnectionURIMasked, &b.SchemaName, &b.AutoDeleteOnClose,
			&b.LastDiffSummaryJSON, &b.CreatedAt, &b.UpdatedAt, &b.DestroyedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpdatePreviewDBBranch(ctx context.Context, b domain.PreviewDBBranch) (domain.PreviewDBBranch, error) {
	b.UpdatedAt = time.Now().UTC()
	if b.LastDiffSummaryJSON == "" {
		b.LastDiffSummaryJSON = "{}"
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE preview_db_branches
		SET status = $3,
		    preview_url = $4,
		    connection_uri_masked = $5,
		    provider_branch_id = $6,
		    auto_delete_on_close = $7,
		    last_diff_summary_json = $8,
		    updated_at = $9,
		    destroyed_at = $10
		WHERE id = $1 AND ($2 = '' OR project_id = $2)
	`,
		b.ID, b.ProjectID, b.Status, b.PreviewURL, b.ConnectionURIMasked,
		b.ProviderBranchID, b.AutoDeleteOnClose, b.LastDiffSummaryJSON,
		b.UpdatedAt, b.DestroyedAt,
	)
	if err != nil {
		return domain.PreviewDBBranch{}, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.PreviewDBBranch{}, ErrNotFound
	}
	return s.GetPreviewDBBranch(ctx, b.ProjectID, b.ID)
}

func (s *PostgresStore) AppendPreviewBranchEvent(ctx context.Context, ev domain.PreviewBranchEvent) (domain.PreviewBranchEvent, error) {
	if ev.ID == "" {
		ev.ID = NewID("prbe")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO preview_branch_events (id, branch_id, project_id, event_type, message, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, ev.ID, ev.BranchID, ev.ProjectID, ev.EventType, ev.Message, ev.CreatedAt)
	if err != nil {
		return domain.PreviewBranchEvent{}, mapPGError(err)
	}
	return ev, nil
}

func (s *PostgresStore) ListPreviewBranchEvents(ctx context.Context, projectID, branchID string, limit int) ([]domain.PreviewBranchEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, branch_id, project_id, event_type, message, created_at
		FROM preview_branch_events
		WHERE branch_id = $1 AND ($2 = '' OR project_id = $2)
		ORDER BY created_at DESC
		LIMIT $3
	`, branchID, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()

	out := make([]domain.PreviewBranchEvent, 0)
	for rows.Next() {
		var ev domain.PreviewBranchEvent
		if err := rows.Scan(&ev.ID, &ev.BranchID, &ev.ProjectID, &ev.EventType, &ev.Message, &ev.CreatedAt); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
