package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Production Batch 1: Payment Webhook Idempotency ----------

func (s *PostgresStore) GetPaymentWebhookEvent(ctx context.Context, eventID string) (domain.PaymentWebhookEvent, error) {
	var ev domain.PaymentWebhookEvent
	err := s.pool.QueryRow(ctx, `
		SELECT event_id, provider, event_type, COALESCE(checkout_session_id,''), COALESCE(invoice_id,''), processed_at
		FROM payment_webhook_events WHERE event_id=$1`, eventID).
		Scan(&ev.EventID, &ev.Provider, &ev.EventType, &ev.CheckoutSessionID, &ev.InvoiceID, &ev.ProcessedAt)
	return ev, mapPGError(err)
}

func (s *PostgresStore) RecordPaymentWebhookEvent(ctx context.Context, ev domain.PaymentWebhookEvent) (bool, error) {
	if ev.Provider == "" {
		ev.Provider = "stripe_stub"
	}
	if ev.ProcessedAt.IsZero() {
		ev.ProcessedAt = time.Now().UTC()
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO payment_webhook_events (event_id, provider, event_type, checkout_session_id, invoice_id, processed_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (event_id) DO NOTHING`,
		ev.EventID, ev.Provider, ev.EventType, ev.CheckoutSessionID, ev.InvoiceID, ev.ProcessedAt,
	)
	if err != nil {
		return false, mapPGError(err)
	}
	return tag.RowsAffected() > 0, nil
}
