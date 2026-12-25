package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) InsertTemplateLaunch(_ context.Context, l domain.TemplateLaunch) (domain.TemplateLaunch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[l.OrgID]; !ok {
		return domain.TemplateLaunch{}, ErrNotFound
	}
	p, ok := s.projects[l.ProjectID]
	if !ok || p.OrgID != l.OrgID {
		return domain.TemplateLaunch{}, ErrNotFound
	}
	if l.ID == "" {
		l.ID = NewID("tpl")
	}
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	if s.templateLaunches == nil {
		s.templateLaunches = make([]domain.TemplateLaunch, 0)
	}
	s.templateLaunches = append(s.templateLaunches, l)
	l.ProjectName, l.ProjectSlug = p.Name, p.Slug
	return l, nil
}

func (s *MemoryStore) ListTemplateLaunches(_ context.Context, orgID string, limit int) ([]domain.TemplateLaunch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.TemplateLaunch, 0)
	for i := len(s.templateLaunches) - 1; i >= 0 && len(out) < limit; i-- {
		l := s.templateLaunches[i]
		if l.OrgID != orgID {
			continue
		}
		if p, ok := s.projects[l.ProjectID]; ok {
			l.ProjectName, l.ProjectSlug = p.Name, p.Slug
		}
		out = append(out, l)
	}
	return out, nil
}
