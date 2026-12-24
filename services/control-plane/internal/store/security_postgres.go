package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) GetOrgSecurityPolicy(ctx context.Context, orgID string) (domain.OrgSecurityPolicy, bool, error) {
	var p domain.OrgSecurityPolicy
	err := s.pool.QueryRow(ctx, `
		SELECT org_id, alert_email, alert_webhook_url, notify_on_rate_limit,
		       notify_on_auth_failures, notify_on_quota_exceeded, require_verified_email, updated_at
		FROM org_security_policies
		WHERE org_id = $1`, orgID,
	).Scan(
		&p.OrgID, &p.AlertEmail, &p.AlertWebhookURL, &p.NotifyOnRateLimit,
		&p.NotifyOnAuthFailures, &p.NotifyOnQuotaExceeded, &p.RequireVerifiedEmail, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrgSecurityPolicy{}, false, nil
		}
		return domain.OrgSecurityPolicy{}, false, mapPGError(err)
	}
	return p, true, nil
}

func (s *PostgresStore) UpsertOrgSecurityPolicy(ctx context.Context, policy domain.OrgSecurityPolicy) (domain.OrgSecurityPolicy, error) {
	if policy.UpdatedAt.IsZero() {
		policy.UpdatedAt = time.Now().UTC()
	}
	var out domain.OrgSecurityPolicy
	err := s.pool.QueryRow(ctx, `
		INSERT INTO org_security_policies (
			org_id, alert_email, alert_webhook_url, notify_on_rate_limit,
			notify_on_auth_failures, notify_on_quota_exceeded, require_verified_email, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (org_id) DO UPDATE SET
			alert_email = EXCLUDED.alert_email,
			alert_webhook_url = EXCLUDED.alert_webhook_url,
			notify_on_rate_limit = EXCLUDED.notify_on_rate_limit,
			notify_on_auth_failures = EXCLUDED.notify_on_auth_failures,
			notify_on_quota_exceeded = EXCLUDED.notify_on_quota_exceeded,
			require_verified_email = EXCLUDED.require_verified_email,
			updated_at = EXCLUDED.updated_at
		RETURNING org_id, alert_email, alert_webhook_url, notify_on_rate_limit,
		          notify_on_auth_failures, notify_on_quota_exceeded, require_verified_email, updated_at`,
		policy.OrgID, policy.AlertEmail, policy.AlertWebhookURL, policy.NotifyOnRateLimit,
		policy.NotifyOnAuthFailures, policy.NotifyOnQuotaExceeded, policy.RequireVerifiedEmail, policy.UpdatedAt,
	).Scan(
		&out.OrgID, &out.AlertEmail, &out.AlertWebhookURL, &out.NotifyOnRateLimit,
		&out.NotifyOnAuthFailures, &out.NotifyOnQuotaExceeded, &out.RequireVerifiedEmail, &out.UpdatedAt,
	)
	if err != nil {
		if isFKViolation(err) {
			return domain.OrgSecurityPolicy{}, ErrNotFound
		}
		return domain.OrgSecurityPolicy{}, mapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) CreateSecurityAlert(ctx context.Context, alert domain.SecurityAlert) (domain.SecurityAlert, error) {
	if alert.ID == "" {
		alert.ID = NewID("salert")
	}
	if alert.CreatedAt.IsZero() {
		alert.CreatedAt = time.Now().UTC()
	}
	if alert.Metadata == nil {
		alert.Metadata = map[string]any{}
	}
	metaBytes, err := json.Marshal(alert.Metadata)
	if err != nil {
		metaBytes = []byte("{}")
	}

	var out domain.SecurityAlert
	var rawMeta []byte
	var ackAt sql.NullTime
	var ackBy sql.NullString
	err = s.pool.QueryRow(ctx, `
		INSERT INTO security_alerts (
			id, org_id, severity, category, title, message, metadata_json, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, org_id, severity, category, title, message, metadata_json,
		          acknowledged_at, acknowledged_by, created_at`,
		alert.ID, alert.OrgID, alert.Severity, alert.Category, alert.Title, alert.Message, metaBytes, alert.CreatedAt,
	).Scan(
		&out.ID, &out.OrgID, &out.Severity, &out.Category, &out.Title, &out.Message, &rawMeta,
		&ackAt, &ackBy, &out.CreatedAt,
	)
	if err != nil {
		if isFKViolation(err) {
			return domain.SecurityAlert{}, ErrNotFound
		}
		return domain.SecurityAlert{}, mapPGError(err)
	}
	out.Metadata = map[string]any{}
	_ = json.Unmarshal(rawMeta, &out.Metadata)
	if ackAt.Valid {
		t := ackAt.Time
		out.AcknowledgedAt = &t
	}
	if ackBy.Valid {
		out.AcknowledgedBy = ackBy.String
	}
	return out, nil
}

func (s *PostgresStore) ListSecurityAlerts(ctx context.Context, orgID string, limit int) ([]domain.SecurityAlert, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, severity, category, title, message, metadata_json,
		       acknowledged_at, acknowledged_by, created_at
		FROM security_alerts
		WHERE org_id = $1
		ORDER BY created_at DESC
		LIMIT $2`, orgID, limit,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()

	out := []domain.SecurityAlert{}
	for rows.Next() {
		var a domain.SecurityAlert
		var rawMeta []byte
		var ackAt sql.NullTime
		var ackBy sql.NullString
		if err := rows.Scan(
			&a.ID, &a.OrgID, &a.Severity, &a.Category, &a.Title, &a.Message, &rawMeta,
			&ackAt, &ackBy, &a.CreatedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		a.Metadata = map[string]any{}
		_ = json.Unmarshal(rawMeta, &a.Metadata)
		if ackAt.Valid {
			t := ackAt.Time
			a.AcknowledgedAt = &t
		}
		if ackBy.Valid {
			a.AcknowledgedBy = ackBy.String
		}
		out = append(out, a)
	}
	return out, mapPGError(rows.Err())
}

func (s *PostgresStore) AcknowledgeSecurityAlert(ctx context.Context, orgID, alertID, actorID string, ackAt time.Time) (domain.SecurityAlert, error) {
	if ackAt.IsZero() {
		ackAt = time.Now().UTC()
	}
	var out domain.SecurityAlert
	var rawMeta []byte
	var resAckAt sql.NullTime
	var resAckBy sql.NullString
	err := s.pool.QueryRow(ctx, `
		UPDATE security_alerts
		SET acknowledged_at = $3, acknowledged_by = $4
		WHERE org_id = $1 AND id = $2
		RETURNING id, org_id, severity, category, title, message, metadata_json,
		          acknowledged_at, acknowledged_by, created_at`,
		orgID, alertID, ackAt, actorID,
	).Scan(
		&out.ID, &out.OrgID, &out.Severity, &out.Category, &out.Title, &out.Message, &rawMeta,
		&resAckAt, &resAckBy, &out.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.SecurityAlert{}, ErrNotFound
		}
		return domain.SecurityAlert{}, mapPGError(err)
	}
	out.Metadata = map[string]any{}
	_ = json.Unmarshal(rawMeta, &out.Metadata)
	if resAckAt.Valid {
		t := resAckAt.Time
		out.AcknowledgedAt = &t
	}
	if resAckBy.Valid {
		out.AcknowledgedBy = resAckBy.String
	}
	return out, nil
}
