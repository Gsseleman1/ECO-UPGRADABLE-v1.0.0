package store

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) GetOrgSecurityPolicy(_ context.Context, orgID string) (domain.OrgSecurityPolicy, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return domain.OrgSecurityPolicy{}, false, ErrNotFound
	}
	if s.securityPolicies == nil {
		return domain.OrgSecurityPolicy{}, false, nil
	}
	p, ok := s.securityPolicies[orgID]
	return p, ok, nil
}

func (s *MemoryStore) UpsertOrgSecurityPolicy(_ context.Context, policy domain.OrgSecurityPolicy) (domain.OrgSecurityPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[policy.OrgID]; !ok {
		return domain.OrgSecurityPolicy{}, ErrNotFound
	}
	if s.securityPolicies == nil {
		s.securityPolicies = make(map[string]domain.OrgSecurityPolicy)
	}
	if policy.UpdatedAt.IsZero() {
		policy.UpdatedAt = time.Now().UTC()
	}
	s.securityPolicies[policy.OrgID] = policy
	return policy, nil
}

func (s *MemoryStore) CreateSecurityAlert(_ context.Context, alert domain.SecurityAlert) (domain.SecurityAlert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[alert.OrgID]; !ok {
		return domain.SecurityAlert{}, ErrNotFound
	}
	if s.securityAlerts == nil {
		s.securityAlerts = make(map[string][]domain.SecurityAlert)
	}
	if alert.ID == "" {
		alert.ID = NewID("salert")
	}
	if alert.CreatedAt.IsZero() {
		alert.CreatedAt = time.Now().UTC()
	}
	if alert.Metadata == nil {
		alert.Metadata = map[string]any{}
	} else {
		alert.Metadata = maps.Clone(alert.Metadata)
	}
	s.securityAlerts[alert.OrgID] = append(s.securityAlerts[alert.OrgID], alert)
	return alert, nil
}

func (s *MemoryStore) ListSecurityAlerts(_ context.Context, orgID string, limit int) ([]domain.SecurityAlert, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return nil, ErrNotFound
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	raw := s.securityAlerts[orgID]
	out := make([]domain.SecurityAlert, len(raw))
	copy(out, raw)
	slices.SortFunc(out, func(a, b domain.SecurityAlert) int {
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) AcknowledgeSecurityAlert(_ context.Context, orgID, alertID, actorID string, ackAt time.Time) (domain.SecurityAlert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[orgID]; !ok {
		return domain.SecurityAlert{}, ErrNotFound
	}
	list := s.securityAlerts[orgID]
	if ackAt.IsZero() {
		ackAt = time.Now().UTC()
	}
	for i := range list {
		if list[i].ID == alertID {
			t := ackAt
			list[i].AcknowledgedAt = &t
			list[i].AcknowledgedBy = actorID
			s.securityAlerts[orgID] = list
			return list[i], nil
		}
	}
	return domain.SecurityAlert{}, ErrNotFound
}
