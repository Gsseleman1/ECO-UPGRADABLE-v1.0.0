package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const webhookCols = "id, project_id, url, secret, events, enabled, description, created_at, updated_at"

func scanWebhook(row pgx.Row) (domain.Webhook, error) {
	var w domain.Webhook
	var events []byte
	err := row.Scan(&w.ID, &w.ProjectID, &w.URL, &w.Secret, &events, &w.Enabled, &w.Description, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return w, ErrNotFound
		}
		return w, mapPGError(err)
	}
	w.Events = []string{}
	_ = json.Unmarshal(events, &w.Events)
	if w.Events == nil {
		w.Events = []string{}
	}
	w.SecretHint = secretHint(w.Secret)
	return w, nil
}

func (s *PostgresStore) ListWebhooks(ctx context.Context, projectID string) ([]domain.Webhook, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+webhookCols+" FROM webhooks WHERE project_id=$1 ORDER BY created_at", projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.Webhook, 0)
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetWebhook(ctx context.Context, projectID, webhookID string) (domain.Webhook, error) {
	return scanWebhook(s.pool.QueryRow(ctx, "SELECT "+webhookCols+" FROM webhooks WHERE project_id=$1 AND id=$2", projectID, webhookID))
}

func (s *PostgresStore) CreateWebhook(ctx context.Context, wh domain.Webhook) (domain.Webhook, error) {
	if wh.ID == "" {
		wh.ID = NewID("wh")
	}
	if wh.Events == nil {
		wh.Events = []string{}
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)", wh.ProjectID).Scan(&exists); err != nil {
		return wh, mapPGError(err)
	}
	if !exists {
		return wh, ErrNotFound
	}
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM webhooks WHERE project_id=$1 AND lower(url)=lower($2))", wh.ProjectID, wh.URL).Scan(&exists); err != nil {
		return wh, mapPGError(err)
	}
	if exists {
		return wh, ErrConflict
	}
	now := time.Now().UTC()
	wh.CreatedAt, wh.UpdatedAt = now, now
	events, _ := json.Marshal(wh.Events)
	_, err := s.pool.Exec(ctx, "INSERT INTO webhooks (id, project_id, url, secret, events, enabled, description, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)",
		wh.ID, wh.ProjectID, wh.URL, wh.Secret, events, wh.Enabled, wh.Description, now, now)
	wh.SecretHint = secretHint(wh.Secret)
	return wh, mapPGError(err)
}

func (s *PostgresStore) UpdateWebhook(ctx context.Context, wh domain.Webhook) (domain.Webhook, error) {
	if wh.Events == nil {
		wh.Events = []string{}
	}
	events, _ := json.Marshal(wh.Events)
	tag, err := s.pool.Exec(ctx, "UPDATE webhooks SET url=$3, secret=COALESCE(NULLIF($4,''),secret), events=$5, enabled=$6, description=$7, updated_at=NOW() WHERE project_id=$1 AND id=$2",
		wh.ProjectID, wh.ID, wh.URL, wh.Secret, events, wh.Enabled, wh.Description)
	if err != nil {
		return wh, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return wh, ErrNotFound
	}
	return s.GetWebhook(ctx, wh.ProjectID, wh.ID)
}

func (s *PostgresStore) DeleteWebhook(ctx context.Context, projectID, webhookID string) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM webhooks WHERE project_id=$1 AND id=$2", projectID, webhookID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const deliveryCols = "id, webhook_id, project_id, event_type, payload, status, response_code, attempts, error, signature, mode, duration_ms, created_at, delivered_at"

func scanDelivery(row pgx.Row) (domain.WebhookDelivery, error) {
	var d domain.WebhookDelivery
	var payload []byte
	err := row.Scan(&d.ID, &d.WebhookID, &d.ProjectID, &d.EventType, &payload, &d.Status, &d.ResponseCode, &d.Attempts, &d.Error, &d.Signature, &d.Mode, &d.DurationMs, &d.CreatedAt, &d.DeliveredAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return d, ErrNotFound
		}
		return d, mapPGError(err)
	}
	d.Payload = map[string]any{}
	_ = json.Unmarshal(payload, &d.Payload)
	return d, nil
}

func (s *PostgresStore) CreateWebhookDelivery(ctx context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	if d.ID == "" {
		d.ID = NewID("whd")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	if d.Status == "" {
		d.Status = "pending"
	}
	if d.Payload == nil {
		d.Payload = map[string]any{}
	}
	payload, _ := json.Marshal(d.Payload)
	_, err := s.pool.Exec(ctx, "INSERT INTO webhook_deliveries (id, webhook_id, project_id, event_type, payload, status, response_code, attempts, error, signature, mode, duration_ms, created_at, delivered_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)",
		d.ID, d.WebhookID, d.ProjectID, d.EventType, payload, d.Status, d.ResponseCode, d.Attempts, d.Error, d.Signature, d.Mode, d.DurationMs, d.CreatedAt, d.DeliveredAt)
	return d, mapPGError(err)
}

func (s *PostgresStore) UpdateWebhookDelivery(ctx context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	payload, _ := json.Marshal(d.Payload)
	tag, err := s.pool.Exec(ctx, "UPDATE webhook_deliveries SET payload=$2, status=$3, response_code=$4, attempts=$5, error=$6, signature=$7, mode=$8, duration_ms=$9, delivered_at=$10 WHERE id=$1",
		d.ID, payload, d.Status, d.ResponseCode, d.Attempts, d.Error, d.Signature, d.Mode, d.DurationMs, d.DeliveredAt)
	if err != nil {
		return d, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return d, ErrNotFound
	}
	return d, nil
}

func (s *PostgresStore) listDeliveries(ctx context.Context, projectID, webhookID string, limit int) ([]domain.WebhookDelivery, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, "SELECT "+deliveryCols+" FROM webhook_deliveries WHERE project_id=$1 AND ($2='' OR webhook_id=$2) ORDER BY created_at DESC, id DESC LIMIT $3", projectID, webhookID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.WebhookDelivery, 0)
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListWebhookDeliveries(ctx context.Context, projectID, webhookID string, limit int) ([]domain.WebhookDelivery, error) {
	return s.listDeliveries(ctx, projectID, webhookID, limit)
}

func (s *PostgresStore) ListProjectWebhookDeliveries(ctx context.Context, projectID string, limit int) ([]domain.WebhookDelivery, error) {
	return s.listDeliveries(ctx, projectID, "", limit)
}
