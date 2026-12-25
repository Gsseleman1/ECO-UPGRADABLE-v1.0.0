package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneWafPolicy(p domain.WafPolicy) domain.WafPolicy {
	p.BlockedCountries = cloneStringSlice(p.BlockedCountries)
	p.BlockedIPs = cloneStringSlice(p.BlockedIPs)
	p.AllowedIPs = cloneStringSlice(p.AllowedIPs)
	return p
}

func (s *MemoryStore) GetWafPolicy(_ context.Context, projectID string) (domain.WafPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p, ok := s.wafPolicies[projectID]; ok {
		return cloneWafPolicy(p), nil
	}
	orgID := ""
	if proj, ok := s.projects[projectID]; ok {
		orgID = proj.OrgID
	}
	return domain.DefaultWafPolicy(orgID, projectID), nil
}

func (s *MemoryStore) UpsertWafPolicy(_ context.Context, policy domain.WafPolicy) (domain.WafPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if policy.OrgID == "" {
		if proj, ok := s.projects[policy.ProjectID]; ok {
			policy.OrgID = proj.OrgID
		}
	}
	if policy.Mode == "" {
		policy.Mode = "enforce"
	}
	if policy.RateLimitRequests <= 0 {
		policy.RateLimitRequests = 120
	}
	if policy.RateLimitWindowSeconds <= 0 {
		policy.RateLimitWindowSeconds = 60
	}
	policy.UpdatedAt = time.Now().UTC()
	stored := cloneWafPolicy(policy)
	s.wafPolicies[policy.ProjectID] = stored
	return cloneWafPolicy(stored), nil
}

func (s *MemoryStore) ListWafRules(_ context.Context, projectID string) ([]domain.WafRule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.WafRule, 0)
	for _, r := range s.wafRules {
		if r.ProjectID == projectID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (s *MemoryStore) GetWafRule(_ context.Context, projectID, ruleID string) (domain.WafRule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.wafRules[ruleID]
	if !ok || r.ProjectID != projectID {
		return domain.WafRule{}, ErrNotFound
	}
	return r, nil
}

func (s *MemoryStore) CreateWafRule(_ context.Context, rule domain.WafRule) (domain.WafRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if rule.ID == "" {
		rule.ID = NewID("wafr")
	}
	if rule.OrgID == "" {
		if proj, ok := s.projects[rule.ProjectID]; ok {
			rule.OrgID = proj.OrgID
		}
	}
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = now
	}
	rule.UpdatedAt = now
	s.wafRules[rule.ID] = rule
	return rule, nil
}

func (s *MemoryStore) UpdateWafRule(_ context.Context, rule domain.WafRule) (domain.WafRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.wafRules[rule.ID]
	if !ok || existing.ProjectID != rule.ProjectID {
		return domain.WafRule{}, ErrNotFound
	}
	rule.OrgID = existing.OrgID
	rule.CreatedAt = existing.CreatedAt
	rule.UpdatedAt = time.Now().UTC()
	s.wafRules[rule.ID] = rule
	return rule, nil
}

func (s *MemoryStore) DeleteWafRule(_ context.Context, projectID, ruleID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.wafRules[ruleID]
	if !ok || existing.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.wafRules, ruleID)
	return nil
}

func (s *MemoryStore) RecordWafEvent(_ context.Context, ev domain.WafEvent) (domain.WafEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.ID == "" {
		ev.ID = NewID("wafe")
	}
	if ev.OrgID == "" {
		if proj, ok := s.projects[ev.ProjectID]; ok {
			ev.OrgID = proj.OrgID
		}
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	s.wafEvents = append(s.wafEvents, ev)
	if len(s.wafEvents) > 5000 {
		s.wafEvents = s.wafEvents[len(s.wafEvents)-5000:]
	}
	return ev, nil
}

func (s *MemoryStore) ListWafEvents(_ context.Context, projectID, action string, limit int) ([]domain.WafEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	action = strings.TrimSpace(strings.ToLower(action))
	out := make([]domain.WafEvent, 0, limit)
	for i := len(s.wafEvents) - 1; i >= 0 && len(out) < limit; i-- {
		ev := s.wafEvents[i]
		if ev.ProjectID != projectID {
			continue
		}
		if action != "" && strings.ToLower(ev.Action) != action {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}
