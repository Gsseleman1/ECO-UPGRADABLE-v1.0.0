package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) GetImageOptSettings(ctx context.Context, projectID string) (domain.ImageOptSettings, error) {
	var cfg domain.ImageOptSettings
	var widthsRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT project_id, org_id, enabled, allowed_widths, default_quality,
		       auto_webp, auto_avif, max_file_size_mb, cache_ttl_seconds, updated_at
		FROM image_opt_settings WHERE project_id = $1
	`, projectID).Scan(
		&cfg.ProjectID, &cfg.OrgID, &cfg.Enabled, &widthsRaw, &cfg.DefaultQuality,
		&cfg.AutoWebP, &cfg.AutoAVIF, &cfg.MaxFileSizeMB, &cfg.CacheTTLSeconds, &cfg.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		orgID := ""
		if p, pErr := s.GetProject(ctx, projectID); pErr == nil {
			orgID = p.OrgID
		}
		return domain.DefaultImageOptSettings(orgID, projectID), nil
	}
	if err != nil {
		return domain.ImageOptSettings{}, mapPGError(err)
	}
	_ = json.Unmarshal(widthsRaw, &cfg.AllowedWidths)
	if len(cfg.AllowedWidths) == 0 {
		cfg.AllowedWidths = []int{320, 640, 768, 1024, 1280, 1920}
	}
	return cfg, nil
}

func (s *PostgresStore) UpsertImageOptSettings(ctx context.Context, cfg domain.ImageOptSettings) (domain.ImageOptSettings, error) {
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}
	widthsJSON, err := json.Marshal(cfg.AllowedWidths)
	if err != nil {
		widthsJSON = []byte("[320,640,768,1024,1280,1920]")
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO image_opt_settings (
			project_id, org_id, enabled, allowed_widths, default_quality,
			auto_webp, auto_avif, max_file_size_mb, cache_ttl_seconds, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (project_id) DO UPDATE SET
			org_id = EXCLUDED.org_id,
			enabled = EXCLUDED.enabled,
			allowed_widths = EXCLUDED.allowed_widths,
			default_quality = EXCLUDED.default_quality,
			auto_webp = EXCLUDED.auto_webp,
			auto_avif = EXCLUDED.auto_avif,
			max_file_size_mb = EXCLUDED.max_file_size_mb,
			cache_ttl_seconds = EXCLUDED.cache_ttl_seconds,
			updated_at = EXCLUDED.updated_at
	`,
		cfg.ProjectID, cfg.OrgID, cfg.Enabled, widthsJSON, cfg.DefaultQuality,
		cfg.AutoWebP, cfg.AutoAVIF, cfg.MaxFileSizeMB, cfg.CacheTTLSeconds, cfg.UpdatedAt,
	)
	if err != nil {
		return domain.ImageOptSettings{}, mapPGError(err)
	}
	return cfg, nil
}

func (s *PostgresStore) CreateStorageSignedToken(ctx context.Context, tok domain.StorageSignedToken) (domain.StorageSignedToken, error) {
	if tok.ID == "" {
		tok.ID = NewID("stok")
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO storage_signed_tokens (
			id, org_id, project_id, bucket_name, object_key, action, token_hash,
			content_type, max_bytes, expires_at, used_at, created_by, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	`,
		tok.ID, tok.OrgID, tok.ProjectID, tok.BucketName, tok.ObjectKey, tok.Action, tok.TokenHash,
		tok.ContentType, tok.MaxBytes, tok.ExpiresAt, tok.UsedAt, tok.CreatedBy, tok.CreatedAt,
	)
	if err != nil {
		return domain.StorageSignedToken{}, mapPGError(err)
	}
	return tok, nil
}

func (s *PostgresStore) GetStorageSignedTokenByHash(ctx context.Context, tokenHash string) (domain.StorageSignedToken, error) {
	var tok domain.StorageSignedToken
	err := s.pool.QueryRow(ctx, `
		SELECT id, org_id, project_id, bucket_name, object_key, action, token_hash,
		       content_type, max_bytes, expires_at, used_at, created_by, created_at
		FROM storage_signed_tokens WHERE token_hash = $1
	`, tokenHash).Scan(
		&tok.ID, &tok.OrgID, &tok.ProjectID, &tok.BucketName, &tok.ObjectKey, &tok.Action, &tok.TokenHash,
		&tok.ContentType, &tok.MaxBytes, &tok.ExpiresAt, &tok.UsedAt, &tok.CreatedBy, &tok.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StorageSignedToken{}, ErrNotFound
	}
	if err != nil {
		return domain.StorageSignedToken{}, mapPGError(err)
	}
	return tok, nil
}

func (s *PostgresStore) MarkStorageSignedTokenUsed(ctx context.Context, tokenID string, usedAt time.Time) (domain.StorageSignedToken, error) {
	var tok domain.StorageSignedToken
	err := s.pool.QueryRow(ctx, `
		UPDATE storage_signed_tokens SET used_at = $2
		WHERE id = $1
		RETURNING id, org_id, project_id, bucket_name, object_key, action, token_hash,
		          content_type, max_bytes, expires_at, used_at, created_by, created_at
	`, tokenID, usedAt.UTC()).Scan(
		&tok.ID, &tok.OrgID, &tok.ProjectID, &tok.BucketName, &tok.ObjectKey, &tok.Action, &tok.TokenHash,
		&tok.ContentType, &tok.MaxBytes, &tok.ExpiresAt, &tok.UsedAt, &tok.CreatedBy, &tok.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StorageSignedToken{}, ErrNotFound
	}
	if err != nil {
		return domain.StorageSignedToken{}, mapPGError(err)
	}
	return tok, nil
}

func (s *PostgresStore) ListStorageSignedTokens(ctx context.Context, projectID string, limit int) ([]domain.StorageSignedToken, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, project_id, bucket_name, object_key, action, token_hash,
		       content_type, max_bytes, expires_at, used_at, created_by, created_at
		FROM storage_signed_tokens
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.StorageSignedToken, 0)
	for rows.Next() {
		var tok domain.StorageSignedToken
		if err := rows.Scan(
			&tok.ID, &tok.OrgID, &tok.ProjectID, &tok.BucketName, &tok.ObjectKey, &tok.Action, &tok.TokenHash,
			&tok.ContentType, &tok.MaxBytes, &tok.ExpiresAt, &tok.UsedAt, &tok.CreatedBy, &tok.CreatedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, tok)
	}
	return out, rows.Err()
}

func (s *PostgresStore) RecordImageTransformEvent(ctx context.Context, ev domain.ImageTransformEvent) (domain.ImageTransformEvent, error) {
	if ev.ID == "" {
		ev.ID = NewID("imgev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO image_transform_events (
			id, org_id, project_id, bucket_name, object_key, requested_width, requested_height,
			quality, output_format, original_bytes, transformed_bytes, cache_status, latency_ms, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
	`,
		ev.ID, ev.OrgID, ev.ProjectID, ev.BucketName, ev.ObjectKey, ev.RequestedWidth, ev.RequestedHeight,
		ev.Quality, ev.OutputFormat, ev.OriginalBytes, ev.TransformedBytes, ev.CacheStatus, ev.LatencyMs, ev.CreatedAt,
	)
	if err != nil {
		return domain.ImageTransformEvent{}, mapPGError(err)
	}
	return ev, nil
}

func (s *PostgresStore) ListImageTransformEvents(ctx context.Context, projectID string, limit int) ([]domain.ImageTransformEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, project_id, bucket_name, object_key, requested_width, requested_height,
		       quality, output_format, original_bytes, transformed_bytes, cache_status, latency_ms, created_at
		FROM image_transform_events
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.ImageTransformEvent, 0)
	for rows.Next() {
		var ev domain.ImageTransformEvent
		if err := rows.Scan(
			&ev.ID, &ev.OrgID, &ev.ProjectID, &ev.BucketName, &ev.ObjectKey, &ev.RequestedWidth, &ev.RequestedHeight,
			&ev.Quality, &ev.OutputFormat, &ev.OriginalBytes, &ev.TransformedBytes, &ev.CacheStatus, &ev.LatencyMs, &ev.CreatedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetImageTransformSummary(ctx context.Context, projectID string) (domain.ImageTransformSummary, error) {
	sum := domain.ImageTransformSummary{ProjectID: projectID}
	var avgLat float64
	err := s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COALESCE(SUM(CASE WHEN cache_status = 'HIT' THEN 1 ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN cache_status = 'MISS' THEN 1 ELSE 0 END), 0)::bigint,
			COALESCE(SUM(original_bytes), 0)::bigint,
			COALESCE(SUM(transformed_bytes), 0)::bigint,
			COALESCE(AVG(latency_ms), 0)::double precision
		FROM image_transform_events
		WHERE project_id = $1
	`, projectID).Scan(
		&sum.TotalTransforms, &sum.CacheHits, &sum.CacheMisses,
		&sum.OriginalBytesTotal, &sum.TransformedBytesTotal, &avgLat,
	)
	if err != nil {
		return domain.ImageTransformSummary{}, mapPGError(err)
	}
	sum.AvgLatencyMs = avgLat
	if sum.TotalTransforms > 0 {
		sum.CacheHitRatePct = float64(sum.CacheHits) * 100.0 / float64(sum.TotalTransforms)
	}
	if sum.OriginalBytesTotal > sum.TransformedBytesTotal {
		sum.BandwidthSavedBytes = sum.OriginalBytesTotal - sum.TransformedBytesTotal
	}
	if sum.OriginalBytesTotal > 0 {
		sum.BandwidthSavedPct = float64(sum.BandwidthSavedBytes) * 100.0 / float64(sum.OriginalBytesTotal)
	}
	return sum, nil
}
