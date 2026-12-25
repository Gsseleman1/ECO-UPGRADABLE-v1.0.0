package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) ListPlatformIncidents(_ context.Context, limit int) ([]domain.PlatformIncident, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.PlatformIncident, 0, len(s.platformIncidents))
	for _, inc := range s.platformIncidents {
		out = append(out, inc)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.After(out[j].StartedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) GetPlatformIncident(_ context.Context, incidentID string) (domain.PlatformIncident, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	inc, ok := s.platformIncidents[incidentID]
	if !ok {
		return domain.PlatformIncident{}, ErrNotFound
	}
	return inc, nil
}

func (s *MemoryStore) CreatePlatformIncident(_ context.Context, inc domain.PlatformIncident) (domain.PlatformIncident, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if inc.ID == "" {
		inc.ID = NewID("inc")
	}
	if inc.StartedAt.IsZero() {
		inc.StartedAt = now
	}
	if inc.CreatedAt.IsZero() {
		inc.CreatedAt = now
	}
	inc.UpdatedAt = now
	if inc.AffectedComponents == nil {
		inc.AffectedComponents = []string{}
	}
	s.platformIncidents[inc.ID] = inc
	return inc, nil
}

func (s *MemoryStore) UpdatePlatformIncident(_ context.Context, inc domain.PlatformIncident) (domain.PlatformIncident, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.platformIncidents[inc.ID]; !ok {
		return domain.PlatformIncident{}, ErrNotFound
	}
	inc.UpdatedAt = time.Now().UTC()
	if inc.AffectedComponents == nil {
		inc.AffectedComponents = []string{}
	}
	s.platformIncidents[inc.ID] = inc
	return inc, nil
}
