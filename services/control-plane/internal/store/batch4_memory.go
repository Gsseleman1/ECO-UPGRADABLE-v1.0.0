package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneWebhook(w domain.Webhook) domain.Webhook {
	w.Events = append([]string{}, w.Events...)
	w.SecretHint = secretHint(w.Secret)
	return w
}

func secretHint(secret string) string {
	if secret == "" {
		return ""
	}
	if len(secret) <= 4 {
		return "****"
	}
	return "whsec_…" + secret[len(secret)-4:]
}

func (s *MemoryStore) ListWebhooks(_ context.Context, projectID string) ([]domain.Webhook, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Webhook, 0)
	for _, w := range s.webhooks {
		if w.ProjectID == projectID {
			out = append(out, cloneWebhook(w))
		}
	}
	slices.SortFunc(out, func(a, b domain.Webhook) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (s *MemoryStore) GetWebhook(_ context.Context, projectID, webhookID string) (domain.Webhook, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w, ok := s.webhooks[webhookID]
	if !ok || w.ProjectID != projectID {
		return domain.Webhook{}, ErrNotFound
	}
	return cloneWebhook(w), nil
}

func (s *MemoryStore) CreateWebhook(_ context.Context, wh domain.Webhook) (domain.Webhook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[wh.ProjectID]; !ok {
		return domain.Webhook{}, ErrNotFound
	}
	for _, w := range s.webhooks {
		if w.ProjectID == wh.ProjectID && strings.EqualFold(w.URL, wh.URL) {
			return domain.Webhook{}, ErrConflict
		}
	}
	if wh.ID == "" {
		wh.ID = NewID("wh")
	}
	if wh.Events == nil {
		wh.Events = []string{}
	}
	now := time.Now().UTC()
	wh.CreatedAt, wh.UpdatedAt = now, now
	s.webhooks[wh.ID] = wh
	return cloneWebhook(wh), nil
}

func (s *MemoryStore) UpdateWebhook(_ context.Context, wh domain.Webhook) (domain.Webhook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.webhooks[wh.ID]
	if !ok || existing.ProjectID != wh.ProjectID {
		return domain.Webhook{}, ErrNotFound
	}
	wh.CreatedAt = existing.CreatedAt
	wh.UpdatedAt = time.Now().UTC()
	if wh.Secret == "" {
		wh.Secret = existing.Secret
	}
	if wh.Events == nil {
		wh.Events = []string{}
	}
	s.webhooks[wh.ID] = wh
	return cloneWebhook(wh), nil
}

func (s *MemoryStore) DeleteWebhook(_ context.Context, projectID, webhookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.webhooks[webhookID]
	if !ok || w.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.webhooks, webhookID)
	kept := s.webhookDeliveries[:0]
	for _, d := range s.webhookDeliveries {
		if d.WebhookID != webhookID {
			kept = append(kept, d)
		}
	}
	s.webhookDeliveries = kept
	return nil
}

func (s *MemoryStore) CreateWebhookDelivery(_ context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.ID == "" {
		d.ID = NewID("whd")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	if d.Payload == nil {
		d.Payload = map[string]any{}
	}
	s.webhookDeliveries = append(s.webhookDeliveries, d)
	if len(s.webhookDeliveries) > 5000 {
		s.webhookDeliveries = s.webhookDeliveries[len(s.webhookDeliveries)-5000:]
	}
	return d, nil
}

func (s *MemoryStore) UpdateWebhookDelivery(_ context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.webhookDeliveries {
		if s.webhookDeliveries[i].ID == d.ID {
			s.webhookDeliveries[i] = d
			return d, nil
		}
	}
	return domain.WebhookDelivery{}, ErrNotFound
}

func (s *MemoryStore) listDeliveries(projectID, webhookID string, limit int) []domain.WebhookDelivery {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	out := make([]domain.WebhookDelivery, 0)
	for i := len(s.webhookDeliveries) - 1; i >= 0 && len(out) < limit; i-- {
		d := s.webhookDeliveries[i]
		if d.ProjectID == projectID && (webhookID == "" || d.WebhookID == webhookID) {
			out = append(out, d)
		}
	}
	return out
}

func (s *MemoryStore) ListWebhookDeliveries(_ context.Context, projectID, webhookID string, limit int) ([]domain.WebhookDelivery, error) {
	return s.listDeliveries(projectID, webhookID, limit), nil
}

func (s *MemoryStore) ListProjectWebhookDeliveries(_ context.Context, projectID string, limit int) ([]domain.WebhookDelivery, error) {
	return s.listDeliveries(projectID, "", limit), nil
}
