package store

import (
	"context"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *PostgresStore) InsertAnalyticsPageview(ctx context.Context, pv domain.AnalyticsPageview) error {
	if pv.ID == "" {
		pv.ID = NewID("apv")
	}
	if pv.CreatedAt.IsZero() {
		pv.CreatedAt = time.Now().UTC()
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO analytics_pageviews
			(id, project_id, path, referrer_host, country, device_type, browser, session_hash, status_code, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, pv.ID, pv.ProjectID, pv.Path, pv.ReferrerHost, pv.Country, pv.DeviceType, pv.Browser, pv.SessionHash, pv.StatusCode, pv.CreatedAt)
	return err
}

func (p *PostgresStore) InsertAnalyticsVitals(ctx context.Context, vitals []domain.AnalyticsVital) error {
	if len(vitals) == 0 {
		return nil
	}
	now := time.Now().UTC()
	batch := &pgx.Batch{}
	for _, v := range vitals {
		if v.ID == "" {
			v.ID = NewID("avit")
		}
		if v.CreatedAt.IsZero() {
			v.CreatedAt = now
		}
		batch.Queue(`
			INSERT INTO analytics_vitals
				(id, project_id, path, metric_name, metric_value, rating, device_type, country, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, v.ID, v.ProjectID, v.Path, v.MetricName, v.MetricValue, v.Rating, v.DeviceType, v.Country, v.CreatedAt)
	}
	br := p.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range vitals {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func (p *PostgresStore) ListAnalyticsPageviews(ctx context.Context, projectID string, since time.Time, limit int) ([]domain.AnalyticsPageview, error) {
	if limit <= 0 || limit > 25000 {
		limit = 10000
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, path, referrer_host, country, device_type, browser, session_hash, status_code, created_at
		FROM analytics_pageviews
		WHERE project_id = $1 AND created_at >= $2
		ORDER BY created_at DESC
		LIMIT $3
	`, projectID, since.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AnalyticsPageview, 0)
	for rows.Next() {
		var pv domain.AnalyticsPageview
		if err := rows.Scan(&pv.ID, &pv.ProjectID, &pv.Path, &pv.ReferrerHost, &pv.Country, &pv.DeviceType, &pv.Browser, &pv.SessionHash, &pv.StatusCode, &pv.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, pv)
	}
	return out, rows.Err()
}

func (p *PostgresStore) ListAnalyticsVitals(ctx context.Context, projectID string, since time.Time, limit int) ([]domain.AnalyticsVital, error) {
	if limit <= 0 || limit > 50000 {
		limit = 20000
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, path, metric_name, metric_value, rating, device_type, country, created_at
		FROM analytics_vitals
		WHERE project_id = $1 AND created_at >= $2
		ORDER BY created_at DESC
		LIMIT $3
	`, projectID, since.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AnalyticsVital, 0)
	for rows.Next() {
		var v domain.AnalyticsVital
		if err := rows.Scan(&v.ID, &v.ProjectID, &v.Path, &v.MetricName, &v.MetricValue, &v.Rating, &v.DeviceType, &v.Country, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetAnalyticsSettings(ctx context.Context, projectID string) (domain.AnalyticsSettings, error) {
	var s domain.AnalyticsSettings
	err := p.pool.QueryRow(ctx, `
		SELECT project_id, enabled, vitals_enabled, auto_inject_beacon, sample_rate, updated_at
		FROM analytics_settings
		WHERE project_id = $1
	`, projectID).Scan(&s.ProjectID, &s.Enabled, &s.VitalsEnabled, &s.AutoInjectBeacon, &s.SampleRate, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AnalyticsSettings{
			ProjectID:        projectID,
			Enabled:          true,
			VitalsEnabled:    true,
			AutoInjectBeacon: true,
			SampleRate:       1.0,
			UpdatedAt:        time.Now().UTC(),
		}, nil
	}
	return s, err
}

func (p *PostgresStore) UpsertAnalyticsSettings(ctx context.Context, s domain.AnalyticsSettings) (domain.AnalyticsSettings, error) {
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = time.Now().UTC()
	}
	err := p.pool.QueryRow(ctx, `
		INSERT INTO analytics_settings (project_id, enabled, vitals_enabled, auto_inject_beacon, sample_rate, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (project_id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			vitals_enabled = EXCLUDED.vitals_enabled,
			auto_inject_beacon = EXCLUDED.auto_inject_beacon,
			sample_rate = EXCLUDED.sample_rate,
			updated_at = EXCLUDED.updated_at
		RETURNING project_id, enabled, vitals_enabled, auto_inject_beacon, sample_rate, updated_at
	`, s.ProjectID, s.Enabled, s.VitalsEnabled, s.AutoInjectBeacon, s.SampleRate, s.UpdatedAt).Scan(
		&s.ProjectID, &s.Enabled, &s.VitalsEnabled, &s.AutoInjectBeacon, &s.SampleRate, &s.UpdatedAt,
	)
	return s, err
}
