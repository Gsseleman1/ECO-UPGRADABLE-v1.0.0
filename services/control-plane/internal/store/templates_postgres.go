package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) InsertTemplateLaunch(ctx context.Context, l domain.TemplateLaunch) (domain.TemplateLaunch, error) {
	if l.ID == "" {
		l.ID = NewID("tpl")
	}
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	var out domain.TemplateLaunch
	err := s.pool.QueryRow(ctx, `
		INSERT INTO template_launches (
			id, org_id, project_id, template_id, template_name, deployment_id, database_id, bucket_id, live_url, created_by, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id, org_id, project_id, template_id, template_name, deployment_id, database_id, bucket_id, live_url, created_by, created_at`,
		l.ID, l.OrgID, l.ProjectID, l.TemplateID, l.TemplateName, l.DeploymentID, l.DatabaseID, l.BucketID, l.LiveURL, l.CreatedBy, l.CreatedAt,
	).Scan(&out.ID, &out.OrgID, &out.ProjectID, &out.TemplateID, &out.TemplateName, &out.DeploymentID, &out.DatabaseID, &out.BucketID, &out.LiveURL, &out.CreatedBy, &out.CreatedAt)
	if err != nil {
		return domain.TemplateLaunch{}, mapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) ListTemplateLaunches(ctx context.Context, orgID string, limit int) ([]domain.TemplateLaunch, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.org_id, t.project_id, t.template_id, t.template_name, t.deployment_id, t.database_id, t.bucket_id,
		       t.live_url, t.created_by, t.created_at, COALESCE(p.name, ''), COALESCE(p.slug, '')
		FROM template_launches t
		LEFT JOIN projects p ON p.id = t.project_id
		WHERE t.org_id = $1
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $2`, orgID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.TemplateLaunch, 0)
	for rows.Next() {
		var l domain.TemplateLaunch
		if err := rows.Scan(&l.ID, &l.OrgID, &l.ProjectID, &l.TemplateID, &l.TemplateName, &l.DeploymentID, &l.DatabaseID, &l.BucketID,
			&l.LiveURL, &l.CreatedBy, &l.CreatedAt, &l.ProjectName, &l.ProjectSlug); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, l)
	}
	return out, mapPGError(rows.Err())
}
