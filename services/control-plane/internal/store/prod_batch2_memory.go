package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) GetObservabilityRetentionPolicy(_ context.Context, orgID string) (domain.ObservabilityRetentionPolicy, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.obsRetentionPolicies[orgID]
	if !ok {
		return domain.ObservabilityRetentionPolicy{}, false, nil
	}
	if p.LastPrunedAt != nil {
		t := *p.LastPrunedAt
		p.LastPrunedAt = &t
	}
	return p, true, nil
}

func (s *MemoryStore) UpsertObservabilityRetentionPolicy(_ context.Context, p domain.ObservabilityRetentionPolicy) (domain.ObservabilityRetentionPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = time.Now().UTC()
	}
	if p.LastPrunedAt != nil {
		t := p.LastPrunedAt.UTC()
		p.LastPrunedAt = &t
	}
	s.obsRetentionPolicies[p.OrgID] = p
	return p, nil
}

func (s *MemoryStore) ListObservabilityRetentionPolicies(_ context.Context) ([]domain.ObservabilityRetentionPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.ObservabilityRetentionPolicy, 0, len(s.obsRetentionPolicies))
	for _, p := range s.obsRetentionPolicies {
		if p.LastPrunedAt != nil {
			t := *p.LastPrunedAt
			p.LastPrunedAt = &t
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].OrgID < out[j].OrgID })
	return out, nil
}

func (s *MemoryStore) PruneObservabilityLogsForOrg(_ context.Context, orgID string, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	orgProjects := make(map[string]bool)
	for _, p := range s.projects {
		if p.OrgID == orgID {
			orgProjects[p.ID] = true
		}
	}
	kept := make([]domain.ObservabilityLog, 0, len(s.obsLogs))
	var deleted int64
	for _, e := range s.obsLogs {
		belongsToOrg := e.OrgID == orgID || (e.ProjectID != "" && orgProjects[e.ProjectID])
		if belongsToOrg && e.CreatedAt.Before(cutoff) {
			deleted++
			continue
		}
		kept = append(kept, e)
	}
	s.obsLogs = kept
	return deleted, nil
}

func (s *MemoryStore) PruneObservabilityMetricRollups(_ context.Context, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var deleted int64
	for k, r := range s.obsRollups {
		if r.BucketStart.Before(cutoff) {
			delete(s.obsRollups, k)
			deleted++
		}
	}
	return deleted, nil
}
