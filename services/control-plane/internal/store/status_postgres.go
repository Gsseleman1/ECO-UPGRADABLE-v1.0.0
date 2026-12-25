package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) ListPlatformIncidents(ctx context.Context, limit int) ([]domain.PlatformIncident, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, severity, status, affected_components, summary, postmortem_url, started_at, resolved_at, created_by, created_at, updated_at
		FROM platform_incidents
		ORDER BY started_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.PlatformIncident, 0)
	for rows.Next() {
		var inc domain.PlatformIncident
		var compRaw []byte
		if err := rows.Scan(
			&inc.ID, &inc.Title, &inc.Severity, &inc.Status, &compRaw,
			&inc.Summary, &inc.PostmortemURL, &inc.StartedAt, &inc.ResolvedAt,
			&inc.CreatedBy, &inc.CreatedAt, &inc.UpdatedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		_ = json.Unmarshal(compRaw, &inc.AffectedComponents)
		if inc.AffectedComponents == nil {
			inc.AffectedComponents = []string{}
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetPlatformIncident(ctx context.Context, incidentID string) (domain.PlatformIncident, error) {
	var inc domain.PlatformIncident
	var compRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, title, severity, status, affected_components, summary, postmortem_url, started_at, resolved_at, created_by, created_at, updated_at
		FROM platform_incidents
		WHERE id = $1`, incidentID).Scan(
		&inc.ID, &inc.Title, &inc.Severity, &inc.Status, &compRaw,
		&inc.Summary, &inc.PostmortemURL, &inc.StartedAt, &inc.ResolvedAt,
		&inc.CreatedBy, &inc.CreatedAt, &inc.UpdatedAt,
	)
	if err != nil {
		return domain.PlatformIncident{}, mapPGError(err)
	}
	_ = json.Unmarshal(compRaw, &inc.AffectedComponents)
	if inc.AffectedComponents == nil {
		inc.AffectedComponents = []string{}
	}
	return inc, nil
}

func (s *PostgresStore) CreatePlatformIncident(ctx context.Context, inc domain.PlatformIncident) (domain.PlatformIncident, error) {
	now := time.Now().UTC()
	if inc.ID == "" {
		inc.ID = NewID("inc")
	}
	if inc.StartedAt.IsZero() {
		inc.StartedAt = now
	}
	if inc.CreatedAt.IsZero() {
		inc.CreatedAt = now
	}
	inc.UpdatedAt = now
	if inc.AffectedComponents == nil {
		inc.AffectedComponents = []string{}
	}
	compJSON, _ := json.Marshal(inc.AffectedComponents)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO platform_incidents (id, title, severity, status, affected_components, summary, postmortem_url, started_at, resolved_at, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		inc.ID, inc.Title, inc.Severity, inc.Status, compJSON, inc.Summary, inc.PostmortemURL,
		inc.StartedAt, inc.ResolvedAt, inc.CreatedBy, inc.CreatedAt, inc.UpdatedAt,
	)
	if err != nil {
		return domain.PlatformIncident{}, mapPGError(err)
	}
	return inc, nil
}

func (s *PostgresStore) UpdatePlatformIncident(ctx context.Context, inc domain.PlatformIncident) (domain.PlatformIncident, error) {
	inc.UpdatedAt = time.Now().UTC()
	if inc.AffectedComponents == nil {
		inc.AffectedComponents = []string{}
	}
	compJSON, _ := json.Marshal(inc.AffectedComponents)
	tag, err := s.pool.Exec(ctx, `
		UPDATE platform_incidents
		SET title = $2, severity = $3, status = $4, affected_components = $5,
		    summary = $6, postmortem_url = $7, resolved_at = $8, updated_at = $9
		WHERE id = $1`,
		inc.ID, inc.Title, inc.Severity, inc.Status, compJSON,
		inc.Summary, inc.PostmortemURL, inc.ResolvedAt, inc.UpdatedAt,
	)
	if err != nil {
		return domain.PlatformIncident{}, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.PlatformIncident{}, ErrNotFound
	}
	return inc, nil
}
