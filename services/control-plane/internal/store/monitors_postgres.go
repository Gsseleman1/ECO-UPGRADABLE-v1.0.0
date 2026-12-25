package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const monitorSelectCols = `id, project_id, name, target_url, check_interval_sec, timeout_ms, expected_status,
	alert_email, alert_webhook_url, consecutive_failures_threshold, consecutive_failures,
	enabled, last_status, last_http_status, last_latency_ms, last_error,
	last_checked_at, last_alerted_at, created_at, updated_at`

func scanUptimeMonitor(row pgx.Row) (domain.UptimeMonitor, error) {
	var m domain.UptimeMonitor
	err := row.Scan(
		&m.ID, &m.ProjectID, &m.Name, &m.TargetURL, &m.CheckIntervalSec, &m.TimeoutMs, &m.ExpectedStatus,
		&m.AlertEmail, &m.AlertWebhookURL, &m.ConsecutiveFailuresThreshold, &m.ConsecutiveFailures,
		&m.Enabled, &m.LastStatus, &m.LastHTTPStatus, &m.LastLatencyMs, &m.LastError,
		&m.LastCheckedAt, &m.LastAlertedAt, &m.CreatedAt, &m.UpdatedAt,
	)
	if err != nil {
		return domain.UptimeMonitor{}, mapPGError(err)
	}
	return m, nil
}

func (s *PostgresStore) ListUptimeMonitors(ctx context.Context, projectID string) ([]domain.UptimeMonitor, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+monitorSelectCols+` FROM uptime_monitors WHERE project_id = $1 ORDER BY created_at DESC, id DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.UptimeMonitor, 0)
	for rows.Next() {
		m, err := scanUptimeMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, mapPGError(rows.Err())
}

func (s *PostgresStore) ListEnabledUptimeMonitors(ctx context.Context) ([]domain.UptimeMonitor, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+monitorSelectCols+` FROM uptime_monitors WHERE enabled = TRUE ORDER BY created_at ASC`)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.UptimeMonitor, 0)
	for rows.Next() {
		m, err := scanUptimeMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, mapPGError(rows.Err())
}

func (s *PostgresStore) GetUptimeMonitor(ctx context.Context, projectID, monitorID string) (domain.UptimeMonitor, error) {
	var row pgx.Row
	if projectID != "" {
		row = s.pool.QueryRow(ctx, `SELECT `+monitorSelectCols+` FROM uptime_monitors WHERE id = $1 AND project_id = $2`, monitorID, projectID)
	} else {
		row = s.pool.QueryRow(ctx, `SELECT `+monitorSelectCols+` FROM uptime_monitors WHERE id = $1`, monitorID)
	}
	return scanUptimeMonitor(row)
}

func (s *PostgresStore) CreateUptimeMonitor(ctx context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, error) {
	if m.ID == "" {
		m.ID = NewID("mon")
	}
	now := time.Now().UTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = now
	}
	if m.LastStatus == "" {
		m.LastStatus = "pending"
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO uptime_monitors (
			`+monitorSelectCols+`
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		RETURNING `+monitorSelectCols,
		m.ID, m.ProjectID, m.Name, m.TargetURL, m.CheckIntervalSec, m.TimeoutMs, m.ExpectedStatus,
		m.AlertEmail, m.AlertWebhookURL, m.ConsecutiveFailuresThreshold, m.ConsecutiveFailures,
		m.Enabled, m.LastStatus, m.LastHTTPStatus, m.LastLatencyMs, m.LastError,
		m.LastCheckedAt, m.LastAlertedAt, m.CreatedAt, m.UpdatedAt,
	)
	return scanUptimeMonitor(row)
}

func (s *PostgresStore) UpdateUptimeMonitor(ctx context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, error) {
	m.UpdatedAt = time.Now().UTC()
	row := s.pool.QueryRow(ctx, `
		UPDATE uptime_monitors SET
			name = $3,
			target_url = $4,
			check_interval_sec = $5,
			timeout_ms = $6,
			expected_status = $7,
			alert_email = $8,
			alert_webhook_url = $9,
			consecutive_failures_threshold = $10,
			consecutive_failures = $11,
			enabled = $12,
			last_status = $13,
			last_http_status = $14,
			last_latency_ms = $15,
			last_error = $16,
			last_checked_at = $17,
			last_alerted_at = $18,
			updated_at = $19
		WHERE id = $1 AND project_id = $2
		RETURNING `+monitorSelectCols,
		m.ID, m.ProjectID, m.Name, m.TargetURL, m.CheckIntervalSec, m.TimeoutMs, m.ExpectedStatus,
		m.AlertEmail, m.AlertWebhookURL, m.ConsecutiveFailuresThreshold, m.ConsecutiveFailures,
		m.Enabled, m.LastStatus, m.LastHTTPStatus, m.LastLatencyMs, m.LastError,
		m.LastCheckedAt, m.LastAlertedAt, m.UpdatedAt,
	)
	return scanUptimeMonitor(row)
}

func (s *PostgresStore) DeleteUptimeMonitor(ctx context.Context, projectID, monitorID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM uptime_monitors WHERE id = $1 AND project_id = $2`, monitorID, projectID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListUptimeIncidents(ctx context.Context, projectID string, limit int) ([]domain.UptimeIncident, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.monitor_id, i.project_id, COALESCE(m.name, ''), COALESCE(m.target_url, ''),
		       i.status, i.reason, i.http_status, i.error_message,
		       i.alert_delivered_email, i.alert_delivered_webhook, i.opened_at, i.resolved_at
		FROM uptime_incidents i
		LEFT JOIN uptime_monitors m ON m.id = i.monitor_id
		WHERE i.project_id = $1
		ORDER BY i.opened_at DESC, i.id DESC
		LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.UptimeIncident, 0)
	for rows.Next() {
		var inc domain.UptimeIncident
		if err := rows.Scan(
			&inc.ID, &inc.MonitorID, &inc.ProjectID, &inc.MonitorName, &inc.TargetURL,
			&inc.Status, &inc.Reason, &inc.HTTPStatus, &inc.ErrorMessage,
			&inc.AlertDeliveredEmail, &inc.AlertDeliveredWebhook, &inc.OpenedAt, &inc.ResolvedAt,
		); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, inc)
	}
	return out, mapPGError(rows.Err())
}

func (s *PostgresStore) GetOpenUptimeIncident(ctx context.Context, monitorID string) (domain.UptimeIncident, bool, error) {
	var inc domain.UptimeIncident
	err := s.pool.QueryRow(ctx, `
		SELECT id, monitor_id, project_id, status, reason, http_status, error_message,
		       alert_delivered_email, alert_delivered_webhook, opened_at, resolved_at
		FROM uptime_incidents
		WHERE monitor_id = $1 AND status = 'open'
		ORDER BY opened_at DESC
		LIMIT 1`, monitorID,
	).Scan(
		&inc.ID, &inc.MonitorID, &inc.ProjectID, &inc.Status, &inc.Reason, &inc.HTTPStatus,
		&inc.ErrorMessage, &inc.AlertDeliveredEmail, &inc.AlertDeliveredWebhook, &inc.OpenedAt, &inc.ResolvedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.UptimeIncident{}, false, nil
		}
		return domain.UptimeIncident{}, false, mapPGError(err)
	}
	return inc, true, nil
}

func (s *PostgresStore) CreateUptimeIncident(ctx context.Context, inc domain.UptimeIncident) (domain.UptimeIncident, error) {
	if inc.ID == "" {
		inc.ID = NewID("inc")
	}
	if inc.OpenedAt.IsZero() {
		inc.OpenedAt = time.Now().UTC()
	}
	if inc.Status == "" {
		inc.Status = "open"
	}
	var out domain.UptimeIncident
	err := s.pool.QueryRow(ctx, `
		INSERT INTO uptime_incidents (
			id, monitor_id, project_id, status, reason, http_status, error_message,
			alert_delivered_email, alert_delivered_webhook, opened_at, resolved_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id, monitor_id, project_id, status, reason, http_status, error_message,
		          alert_delivered_email, alert_delivered_webhook, opened_at, resolved_at`,
		inc.ID, inc.MonitorID, inc.ProjectID, inc.Status, inc.Reason, inc.HTTPStatus,
		inc.ErrorMessage, inc.AlertDeliveredEmail, inc.AlertDeliveredWebhook, inc.OpenedAt, inc.ResolvedAt,
	).Scan(
		&out.ID, &out.MonitorID, &out.ProjectID, &out.Status, &out.Reason, &out.HTTPStatus,
		&out.ErrorMessage, &out.AlertDeliveredEmail, &out.AlertDeliveredWebhook, &out.OpenedAt, &out.ResolvedAt,
	)
	if err != nil {
		return domain.UptimeIncident{}, mapPGError(err)
	}
	return out, nil
}

func (s *PostgresStore) UpdateUptimeIncident(ctx context.Context, inc domain.UptimeIncident) (domain.UptimeIncident, error) {
	var out domain.UptimeIncident
	err := s.pool.QueryRow(ctx, `
		UPDATE uptime_incidents SET
			status = $2,
			reason = $3,
			http_status = $4,
			error_message = $5,
			alert_delivered_email = $6,
			alert_delivered_webhook = $7,
			resolved_at = $8
		WHERE id = $1
		RETURNING id, monitor_id, project_id, status, reason, http_status, error_message,
		          alert_delivered_email, alert_delivered_webhook, opened_at, resolved_at`,
		inc.ID, inc.Status, inc.Reason, inc.HTTPStatus, inc.ErrorMessage,
		inc.AlertDeliveredEmail, inc.AlertDeliveredWebhook, inc.ResolvedAt,
	).Scan(
		&out.ID, &out.MonitorID, &out.ProjectID, &out.Status, &out.Reason, &out.HTTPStatus,
		&out.ErrorMessage, &out.AlertDeliveredEmail, &out.AlertDeliveredWebhook, &out.OpenedAt, &out.ResolvedAt,
	)
	if err != nil {
		return domain.UptimeIncident{}, mapPGError(err)
	}
	return out, nil
}
