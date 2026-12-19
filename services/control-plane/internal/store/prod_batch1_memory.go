package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Production Batch 1: Payment Webhook Idempotency ----------

func (s *MemoryStore) GetPaymentWebhookEvent(_ context.Context, eventID string) (domain.PaymentWebhookEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ev, ok := s.paymentWebhookEvents[eventID]
	if !ok {
		return domain.PaymentWebhookEvent{}, ErrNotFound
	}
	return ev, nil
}

func (s *MemoryStore) RecordPaymentWebhookEvent(_ context.Context, ev domain.PaymentWebhookEvent) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.paymentWebhookEvents[ev.EventID]; exists {
		return false, nil
	}
	if ev.Provider == "" {
		ev.Provider = "stripe_stub"
	}
	if ev.ProcessedAt.IsZero() {
		ev.ProcessedAt = time.Now().UTC()
	}
	s.paymentWebhookEvents[ev.EventID] = ev
	return true, nil
}
