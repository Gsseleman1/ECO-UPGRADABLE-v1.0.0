package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanFeatureFlagRow(row pgx.Row) (domain.FeatureFlag, error) {
	var f domain.FeatureFlag
	var variantsRaw, rulesRaw []byte
	err := row.Scan(
		&f.ID, &f.ProjectID, &f.Key, &f.Name, &f.Description,
		&f.FlagType, &f.Enabled, &f.KillSwitched, &f.RolloutPercent,
		&f.DefaultVariant, &variantsRaw, &rulesRaw, &f.Version,
		&f.UpdatedAt, &f.CreatedAt,
	)
	if err != nil {
		return f, err
	}
	if len(variantsRaw) > 0 {
		_ = json.Unmarshal(variantsRaw, &f.Variants)
	}
	if len(rulesRaw) > 0 {
		_ = json.Unmarshal(rulesRaw, &f.TargetingRules)
	}
	if f.Variants == nil {
		f.Variants = []domain.FeatureFlagVariant{}
	}
	if f.TargetingRules == nil {
		f.TargetingRules = []domain.FeatureFlagTargetingRule{}
	}
	return f, nil
}

func (p *PostgresStore) ListFeatureFlags(ctx context.Context, projectID string) ([]domain.FeatureFlag, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, key, name, description, flag_type, enabled, kill_switched,
		       rollout_percent, default_variant, variants_json, targeting_rules_json,
		       version, updated_at, created_at
		FROM feature_flags
		WHERE project_id = $1
		ORDER BY created_at DESC, key ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.FeatureFlag, 0)
	for rows.Next() {
		f, err := scanFeatureFlagRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetFeatureFlag(ctx context.Context, projectID, flagID string) (domain.FeatureFlag, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, key, name, description, flag_type, enabled, kill_switched,
		       rollout_percent, default_variant, variants_json, targeting_rules_json,
		       version, updated_at, created_at
		FROM feature_flags
		WHERE id = $1 AND ($2 = '' OR project_id = $2)
	`, flagID, projectID)
	f, err := scanFeatureFlagRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

func (p *PostgresStore) GetFeatureFlagByKey(ctx context.Context, projectID, key string) (domain.FeatureFlag, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, key, name, description, flag_type, enabled, kill_switched,
		       rollout_percent, default_variant, variants_json, targeting_rules_json,
		       version, updated_at, created_at
		FROM feature_flags
		WHERE project_id = $1 AND key = $2
	`, projectID, key)
	f, err := scanFeatureFlagRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

func (p *PostgresStore) CreateFeatureFlag(ctx context.Context, flag domain.FeatureFlag) (domain.FeatureFlag, error) {
	now := time.Now().UTC()
	if flag.ID == "" {
		flag.ID = NewID("flg")
	}
	if flag.Version <= 0 {
		flag.Version = 1
	}
	if flag.CreatedAt.IsZero() {
		flag.CreatedAt = now
	}
	flag.UpdatedAt = now
	if flag.Variants == nil {
		flag.Variants = []domain.FeatureFlagVariant{}
	}
	if flag.TargetingRules == nil {
		flag.TargetingRules = []domain.FeatureFlagTargetingRule{}
	}
	variantsJSON, _ := json.Marshal(flag.Variants)
	rulesJSON, _ := json.Marshal(flag.TargetingRules)
	_, err := p.pool.Exec(ctx, `
		INSERT INTO feature_flags (
			id, project_id, key, name, description, flag_type, enabled, kill_switched,
			rollout_percent, default_variant, variants_json, targeting_rules_json,
			version, updated_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
	`, flag.ID, flag.ProjectID, flag.Key, flag.Name, flag.Description,
		flag.FlagType, flag.Enabled, flag.KillSwitched, flag.RolloutPercent,
		flag.DefaultVariant, variantsJSON, rulesJSON, flag.Version, flag.UpdatedAt, flag.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
			return flag, ErrConflict
		}
		return flag, err
	}
	return flag, nil
}

func (p *PostgresStore) UpdateFeatureFlag(ctx context.Context, flag domain.FeatureFlag) (domain.FeatureFlag, error) {
	flag.UpdatedAt = time.Now().UTC()
	if flag.Variants == nil {
		flag.Variants = []domain.FeatureFlagVariant{}
	}
	if flag.TargetingRules == nil {
		flag.TargetingRules = []domain.FeatureFlagTargetingRule{}
	}
	variantsJSON, _ := json.Marshal(flag.Variants)
	rulesJSON, _ := json.Marshal(flag.TargetingRules)
	row := p.pool.QueryRow(ctx, `
		UPDATE feature_flags
		SET name = $1, description = $2, flag_type = $3, enabled = $4,
		    kill_switched = $5, rollout_percent = $6, default_variant = $7,
		    variants_json = $8, targeting_rules_json = $9,
		    version = GREATEST(version + 1, $10), updated_at = $11
		WHERE id = $12 AND project_id = $13
		RETURNING id, project_id, key, name, description, flag_type, enabled, kill_switched,
		          rollout_percent, default_variant, variants_json, targeting_rules_json,
		          version, updated_at, created_at
	`, flag.Name, flag.Description, flag.FlagType, flag.Enabled,
		flag.KillSwitched, flag.RolloutPercent, flag.DefaultVariant,
		variantsJSON, rulesJSON, flag.Version, flag.UpdatedAt, flag.ID, flag.ProjectID)
	updated, err := scanFeatureFlagRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return updated, ErrNotFound
	}
	return updated, err
}

func (p *PostgresStore) DeleteFeatureFlag(ctx context.Context, projectID, flagID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM feature_flags WHERE id = $1 AND project_id = $2`, flagID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) InsertFeatureFlagEvent(ctx context.Context, ev domain.FeatureFlagEvent) error {
	if ev.ID == "" {
		ev.ID = NewID("flgev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO feature_flag_events (
			id, project_id, flag_key, variant, event_type, subject_hash,
			country, device_type, lcp_ms, conversion_value, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
	`, ev.ID, ev.ProjectID, ev.FlagKey, ev.Variant, ev.EventType, ev.SubjectHash,
		ev.Country, ev.DeviceType, ev.LCPMs, ev.ConversionValue, ev.CreatedAt)
	return err
}

func (p *PostgresStore) ListFeatureFlagEvents(ctx context.Context, projectID, flagKey string, since time.Time, limit int) ([]domain.FeatureFlagEvent, error) {
	if limit <= 0 {
		limit = 5000
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, flag_key, variant, event_type, subject_hash,
		       country, device_type, lcp_ms, conversion_value, created_at
		FROM feature_flag_events
		WHERE project_id = $1 AND ($2 = '' OR flag_key = $2) AND created_at >= $3
		ORDER BY created_at DESC
		LIMIT $4
	`, projectID, flagKey, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.FeatureFlagEvent, 0)
	for rows.Next() {
		var ev domain.FeatureFlagEvent
		if err := rows.Scan(
			&ev.ID, &ev.ProjectID, &ev.FlagKey, &ev.Variant, &ev.EventType,
			&ev.SubjectHash, &ev.Country, &ev.DeviceType, &ev.LCPMs,
			&ev.ConversionValue, &ev.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
