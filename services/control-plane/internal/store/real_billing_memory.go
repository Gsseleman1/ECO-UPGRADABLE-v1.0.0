package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Milestone 3: real billing (Stripe + East Africa mobile money) ----------

func normalizeBillingState(s *domain.BillingProviderState) {
	if s.BillingProvider == "" {
		s.BillingProvider = "stub"
	}
	if s.PaymentChannel == "" {
		s.PaymentChannel = "card"
	}
	if s.Currency == "" {
		s.Currency = "USD"
	}
}

func (s *MemoryStore) GetBillingProviderState(_ context.Context, orgID string) (domain.BillingProviderState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.billingStates != nil {
		if st, ok := s.billingStates[orgID]; ok {
			return st, nil
		}
	}
	return domain.BillingProviderState{}, ErrNotFound
}

func (s *MemoryStore) UpsertBillingProviderState(_ context.Context, st domain.BillingProviderState) (domain.BillingProviderState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[st.OrgID]; !ok {
		return domain.BillingProviderState{}, ErrNotFound
	}
	if s.billingStates == nil {
		s.billingStates = map[string]domain.BillingProviderState{}
	}
	normalizeBillingState(&st)
	if prev, ok := s.billingStates[st.OrgID]; ok {
		if st.ExternalCustomerID == "" {
			st.ExternalCustomerID = prev.ExternalCustomerID
		}
		if st.ExternalSubscriptionID == "" {
			st.ExternalSubscriptionID = prev.ExternalSubscriptionID
		}
	}
	st.UpdatedAt = time.Now().UTC()
	s.billingStates[st.OrgID] = st
	return st, nil
}

func (s *MemoryStore) FindOrgByBillingExternalID(_ context.Context, provider, customerID, subscriptionID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for orgID, st := range s.billingStates {
		if st.BillingProvider != provider {
			continue
		}
		if subscriptionID != "" && st.ExternalSubscriptionID == subscriptionID {
			return orgID, nil
		}
		if customerID != "" && st.ExternalCustomerID == customerID {
			return orgID, nil
		}
	}
	return "", ErrNotFound
}

func (s *MemoryStore) CreateBillingPayment(_ context.Context, p domain.BillingPayment) (domain.BillingPayment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[p.OrgID]; !ok {
		return domain.BillingPayment{}, ErrNotFound
	}
	if s.billingPayments == nil {
		s.billingPayments = map[string]domain.BillingPayment{}
	}
	if p.ID == "" {
		p.ID = NewID("bpay")
	}
	if p.Provider == "" {
		p.Provider = "stub"
	}
	if p.PaymentChannel == "" {
		p.PaymentChannel = "card"
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if p.Status == "" {
		p.Status = "pending"
	}
	now := time.Now().UTC()
	p.CreatedAt, p.UpdatedAt = now, now
	s.billingPayments[p.ID] = p
	return p, nil
}

func (s *MemoryStore) GetBillingPayment(_ context.Context, id string) (domain.BillingPayment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p, ok := s.billingPayments[id]; ok {
		return p, nil
	}
	return domain.BillingPayment{}, ErrNotFound
}

func (s *MemoryStore) GetBillingPaymentByExternalRef(_ context.Context, provider, externalRef string) (domain.BillingPayment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if externalRef == "" {
		return domain.BillingPayment{}, ErrNotFound
	}
	for _, p := range s.billingPayments {
		if p.ExternalRef == externalRef && (provider == "" || p.Provider == provider) {
			return p, nil
		}
	}
	return domain.BillingPayment{}, ErrNotFound
}

func (s *MemoryStore) UpdateBillingPayment(_ context.Context, p domain.BillingPayment) (domain.BillingPayment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.billingPayments[p.ID]
	if !ok {
		return domain.BillingPayment{}, ErrNotFound
	}
	p.OrgID, p.CreatedAt = prev.OrgID, prev.CreatedAt
	p.UpdatedAt = time.Now().UTC()
	s.billingPayments[p.ID] = p
	return p, nil
}

func (s *MemoryStore) ListBillingPayments(_ context.Context, orgID string) ([]domain.BillingPayment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return nil, ErrNotFound
	}
	out := make([]domain.BillingPayment, 0)
	for _, p := range s.billingPayments {
		if p.OrgID == orgID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// RecordBillingWebhookEvent stores (provider, event_id); returns false when already recorded.
func (s *MemoryStore) RecordBillingWebhookEvent(_ context.Context, provider, eventID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.billingWebhookEvents == nil {
		s.billingWebhookEvents = map[string]time.Time{}
	}
	key := provider + "|" + eventID
	if _, ok := s.billingWebhookEvents[key]; ok {
		return false, nil
	}
	s.billingWebhookEvents[key] = time.Now().UTC()
	return true, nil
}

// DeleteBillingWebhookEvent releases a recorded event so a provider retry can be processed
// after a transient processing failure.
func (s *MemoryStore) DeleteBillingWebhookEvent(_ context.Context, provider, eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.billingWebhookEvents, provider+"|"+eventID)
	return nil
}
