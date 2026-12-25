package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *PostgresStore) CreateSiteAssetManifest(ctx context.Context, man domain.SiteAssetManifest) (domain.SiteAssetManifest, error) {
	if man.ID == "" {
		man.ID = NewID("man")
	}
	if man.CreatedAt.IsZero() {
		man.CreatedAt = time.Now().UTC()
	}
	if man.Files == nil {
		man.Files = []domain.SiteAssetFile{}
	}
	filesRaw, err := json.Marshal(man.Files)
	if err != nil {
		return domain.SiteAssetManifest{}, err
	}

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.SiteAssetManifest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if man.IsActive {
		if _, err := tx.Exec(ctx, `UPDATE site_asset_manifests SET is_active = FALSE WHERE project_id = $1 AND is_active = TRUE`, man.ProjectID); err != nil {
			return domain.SiteAssetManifest{}, err
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO site_asset_manifests
			(id, project_id, deployment_id, build_id, framework, spa_fallback, file_count, total_bytes, r2_prefix, preview_url, files_json, is_active, created_at)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13)
	`, man.ID, man.ProjectID, man.DeploymentID, man.BuildID, man.Framework, man.SPAFallback, man.FileCount, man.TotalBytes, man.R2Prefix, man.PreviewURL, string(filesRaw), man.IsActive, man.CreatedAt)
	if err != nil {
		return domain.SiteAssetManifest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.SiteAssetManifest{}, err
	}
	return man, nil
}

func (p *PostgresStore) ListSiteAssetManifests(ctx context.Context, projectID string, limit int) ([]domain.SiteAssetManifest, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, deployment_id, build_id, framework, spa_fallback, file_count, total_bytes, r2_prefix, preview_url, files_json, is_active, created_at
		FROM site_asset_manifests
		WHERE project_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.SiteAssetManifest, 0)
	for rows.Next() {
		var m domain.SiteAssetManifest
		var filesRaw []byte
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.DeploymentID, &m.BuildID, &m.Framework, &m.SPAFallback, &m.FileCount, &m.TotalBytes, &m.R2Prefix, &m.PreviewURL, &filesRaw, &m.IsActive, &m.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(filesRaw, &m.Files)
		if m.Files == nil {
			m.Files = []domain.SiteAssetFile{}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetSiteAssetManifest(ctx context.Context, projectID, manifestID string) (domain.SiteAssetManifest, error) {
	var m domain.SiteAssetManifest
	var filesRaw []byte
	err := p.pool.QueryRow(ctx, `
		SELECT id, project_id, deployment_id, build_id, framework, spa_fallback, file_count, total_bytes, r2_prefix, preview_url, files_json, is_active, created_at
		FROM site_asset_manifests
		WHERE project_id = $1 AND id = $2
	`, projectID, manifestID).Scan(&m.ID, &m.ProjectID, &m.DeploymentID, &m.BuildID, &m.Framework, &m.SPAFallback, &m.FileCount, &m.TotalBytes, &m.R2Prefix, &m.PreviewURL, &filesRaw, &m.IsActive, &m.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.SiteAssetManifest{}, ErrNotFound
		}
		return domain.SiteAssetManifest{}, err
	}
	_ = json.Unmarshal(filesRaw, &m.Files)
	if m.Files == nil {
		m.Files = []domain.SiteAssetFile{}
	}
	return m, nil
}

func (p *PostgresStore) PromoteSiteAssetManifest(ctx context.Context, projectID, manifestID, deploymentID, previewURL string) (domain.SiteAssetManifest, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.SiteAssetManifest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists string
	if err := tx.QueryRow(ctx, `SELECT id FROM site_asset_manifests WHERE project_id = $1 AND id = $2 FOR UPDATE`, projectID, manifestID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.SiteAssetManifest{}, ErrNotFound
		}
		return domain.SiteAssetManifest{}, err
	}

	if _, err := tx.Exec(ctx, `UPDATE site_asset_manifests SET is_active = FALSE WHERE project_id = $1 AND is_active = TRUE`, projectID); err != nil {
		return domain.SiteAssetManifest{}, err
	}

	var m domain.SiteAssetManifest
	var filesRaw []byte
	err = tx.QueryRow(ctx, `
		UPDATE site_asset_manifests
		SET is_active = TRUE,
		    deployment_id = CASE WHEN $3 <> '' THEN $3 ELSE deployment_id END,
		    preview_url = CASE WHEN $4 <> '' THEN $4 ELSE preview_url END
		WHERE project_id = $1 AND id = $2
		RETURNING id, project_id, deployment_id, build_id, framework, spa_fallback, file_count, total_bytes, r2_prefix, preview_url, files_json, is_active, created_at
	`, projectID, manifestID, deploymentID, previewURL).Scan(&m.ID, &m.ProjectID, &m.DeploymentID, &m.BuildID, &m.Framework, &m.SPAFallback, &m.FileCount, &m.TotalBytes, &m.R2Prefix, &m.PreviewURL, &filesRaw, &m.IsActive, &m.CreatedAt)
	if err != nil {
		return domain.SiteAssetManifest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.SiteAssetManifest{}, err
	}
	_ = json.Unmarshal(filesRaw, &m.Files)
	if m.Files == nil {
		m.Files = []domain.SiteAssetFile{}
	}
	return m, nil
}

func (p *PostgresStore) ListSiteRoutingRules(ctx context.Context, projectID string) ([]domain.SiteRoutingRule, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, rule_type, source_pattern, destination, status_code, header_name, header_value, priority, enabled, created_at
		FROM site_routing_rules
		WHERE project_id = $1
		ORDER BY priority ASC, created_at ASC, id ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.SiteRoutingRule, 0)
	for rows.Next() {
		var r domain.SiteRoutingRule
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.RuleType, &r.SourcePattern, &r.Destination, &r.StatusCode, &r.HeaderName, &r.HeaderValue, &r.Priority, &r.Enabled, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *PostgresStore) CreateSiteRoutingRule(ctx context.Context, rule domain.SiteRoutingRule) (domain.SiteRoutingRule, error) {
	if rule.ID == "" {
		rule.ID = NewID("srl")
	}
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = time.Now().UTC()
	}
	if rule.Priority == 0 {
		rule.Priority = 100
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO site_routing_rules
			(id, project_id, rule_type, source_pattern, destination, status_code, header_name, header_value, priority, enabled, created_at)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, rule.ID, rule.ProjectID, rule.RuleType, rule.SourcePattern, rule.Destination, rule.StatusCode, rule.HeaderName, rule.HeaderValue, rule.Priority, rule.Enabled, rule.CreatedAt)
	if err != nil {
		return domain.SiteRoutingRule{}, err
	}
	return rule, nil
}

func (p *PostgresStore) DeleteSiteRoutingRule(ctx context.Context, projectID, ruleID string) error {
	ct, err := p.pool.Exec(ctx, `DELETE FROM site_routing_rules WHERE project_id = $1 AND id = $2`, projectID, ruleID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
