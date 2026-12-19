package store

import (
	"context"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) GetPaymentCustomerByOrg(_ context.Context, orgID string) (domain.PaymentCustomer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.paymentCustomers[orgID]
	if !ok {
		return domain.PaymentCustomer{}, ErrNotFound
	}
	return c, nil
}

func (s *MemoryStore) UpsertPaymentCustomer(_ context.Context, c domain.PaymentCustomer) (domain.PaymentCustomer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := s.paymentCustomers[c.OrgID]; ok {
		if c.ID == "" {
			c.ID = existing.ID
		}
		if c.ExternalCustomerID == "" {
			c.ExternalCustomerID = existing.ExternalCustomerID
		}
		if c.Provider == "" {
			c.Provider = existing.Provider
		}
		c.CreatedAt = existing.CreatedAt
	} else {
		if c.ID == "" {
			c.ID = NewID("pcus")
		}
		if c.Provider == "" {
			c.Provider = "stripe_stub"
		}
		if c.CreatedAt.IsZero() {
			c.CreatedAt = now
		}
	}
	c.UpdatedAt = now
	s.paymentCustomers[c.OrgID] = c
	return c, nil
}

func (s *MemoryStore) CreateCheckoutSession(_ context.Context, cs domain.CheckoutSession) (domain.CheckoutSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cs.ID == "" {
		cs.ID = NewID("chk")
	}
	if cs.Provider == "" {
		cs.Provider = "stripe_stub"
	}
	if cs.Status == "" {
		cs.Status = "open"
	}
	if cs.Currency == "" {
		cs.Currency = "USD"
	}
	if cs.CreatedAt.IsZero() {
		cs.CreatedAt = time.Now().UTC()
	}
	s.checkoutSessions[cs.ID] = cs
	return cs, nil
}

func (s *MemoryStore) GetCheckoutSession(_ context.Context, orgID, sessionID string) (domain.CheckoutSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cs, ok := s.checkoutSessions[sessionID]
	if !ok || (orgID != "" && cs.OrgID != orgID) {
		// Also allow lookup by external_session_id for convenience
		for _, item := range s.checkoutSessions {
			if item.ExternalSessionID == sessionID && (orgID == "" || item.OrgID == orgID) {
				return item, nil
			}
		}
		return domain.CheckoutSession{}, ErrNotFound
	}
	return cs, nil
}

func (s *MemoryStore) GetCheckoutSessionByExternalID(_ context.Context, externalSessionID string) (domain.CheckoutSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if cs, ok := s.checkoutSessions[externalSessionID]; ok {
		return cs, nil
	}
	for _, item := range s.checkoutSessions {
		if item.ExternalSessionID == externalSessionID {
			return item, nil
		}
	}
	return domain.CheckoutSession{}, ErrNotFound
}

func (s *MemoryStore) UpdateCheckoutSession(_ context.Context, cs domain.CheckoutSession) (domain.CheckoutSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.checkoutSessions[cs.ID]; !ok {
		return domain.CheckoutSession{}, ErrNotFound
	}
	s.checkoutSessions[cs.ID] = cs
	return cs, nil
}

func (s *MemoryStore) GetUserMFA(_ context.Context, userID string) (domain.UserMFA, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	mfa, ok := s.userMFA[userID]
	if !ok {
		return domain.UserMFA{}, ErrNotFound
	}
	mfa.RecoveryHashes = append([]string{}, mfa.RecoveryHashes...)
	return mfa, nil
}

func (s *MemoryStore) UpsertUserMFA(_ context.Context, mfa domain.UserMFA) (domain.UserMFA, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if mfa.EnrolledAt.IsZero() {
		if existing, ok := s.userMFA[mfa.UserID]; ok {
			mfa.EnrolledAt = existing.EnrolledAt
		} else {
			mfa.EnrolledAt = now
		}
	}
	mfa.UpdatedAt = now
	cp := mfa
	cp.RecoveryHashes = append([]string{}, mfa.RecoveryHashes...)
	s.userMFA[mfa.UserID] = cp
	return cp, nil
}

func (s *MemoryStore) DeleteUserMFA(_ context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.userMFA[userID]; !ok {
		return ErrNotFound
	}
	delete(s.userMFA, userID)
	return nil
}

func (s *MemoryStore) GetOrgSSOConfig(_ context.Context, orgID string) (domain.OrgSSOConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg, ok := s.orgSSOConfigs[orgID]
	if !ok {
		return domain.OrgSSOConfig{}, ErrNotFound
	}
	cfg.SSODomains = append([]string{}, cfg.SSODomains...)
	return cfg, nil
}

func (s *MemoryStore) UpsertOrgSSOConfig(_ context.Context, cfg domain.OrgSSOConfig) (domain.OrgSSOConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := s.orgSSOConfigs[cfg.OrgID]; ok {
		if cfg.ID == "" {
			cfg.ID = existing.ID
		}
		cfg.CreatedAt = existing.CreatedAt
	} else {
		if cfg.ID == "" {
			cfg.ID = NewID("sso")
		}
		if cfg.CreatedAt.IsZero() {
			cfg.CreatedAt = now
		}
	}
	cfg.UpdatedAt = now
	cp := cfg
	cp.SSODomains = append([]string{}, cfg.SSODomains...)
	s.orgSSOConfigs[cfg.OrgID] = cp
	return cp, nil
}

func (s *MemoryStore) FindOrgSSOByDomain(_ context.Context, emailDomain string) (domain.OrgSSOConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	target := strings.ToLower(strings.TrimSpace(emailDomain))
	for _, cfg := range s.orgSSOConfigs {
		if !cfg.Enabled {
			continue
		}
		for _, d := range cfg.SSODomains {
			if strings.ToLower(strings.TrimSpace(d)) == target {
				cp := cfg
				cp.SSODomains = append([]string{}, cfg.SSODomains...)
				return cp, nil
			}
		}
	}
	return domain.OrgSSOConfig{}, ErrNotFound
}
