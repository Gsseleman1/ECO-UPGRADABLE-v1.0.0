package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Milestone 4: custom domains & branded URLs ----------

func normalizeCustomDomain(d *domain.CustomDomain) {
	d.Hostname = strings.ToLower(strings.TrimSpace(d.Hostname))
	if d.TargetType == "" {
		d.TargetType = "worker"
	}
	if d.SSLStatus == "" {
		d.SSLStatus = "pending"
	}
	if d.WorkerRouteStatus == "" {
		d.WorkerRouteStatus = "pending"
	}
}

func (s *MemoryStore) ListCustomDomains(_ context.Context, projectID string) ([]domain.CustomDomain, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, ErrNotFound
	}
	out := make([]domain.CustomDomain, 0)
	for _, d := range s.customDomains {
		if d.ProjectID == projectID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *MemoryStore) GetCustomDomain(_ context.Context, projectID, domainID string) (domain.CustomDomain, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d, ok := s.customDomains[domainID]; ok && d.ProjectID == projectID {
		return d, nil
	}
	return domain.CustomDomain{}, ErrNotFound
}

func (s *MemoryStore) FindCustomDomainByHostname(_ context.Context, hostname string) (domain.CustomDomain, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h := strings.ToLower(strings.TrimSpace(hostname))
	for _, d := range s.customDomains {
		if strings.ToLower(d.Hostname) == h {
			return d, nil
		}
	}
	return domain.CustomDomain{}, ErrNotFound
}

func (s *MemoryStore) CreateCustomDomain(_ context.Context, d domain.CustomDomain) (domain.CustomDomain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[d.ProjectID]; !ok {
		return domain.CustomDomain{}, ErrNotFound
	}
	if s.customDomains == nil {
		s.customDomains = map[string]domain.CustomDomain{}
	}
	normalizeCustomDomain(&d)
	for _, existing := range s.customDomains {
		if strings.EqualFold(existing.Hostname, d.Hostname) {
			return domain.CustomDomain{}, ErrConflict
		}
	}
	if d.ID == "" {
		d.ID = NewID("dom")
	}
	now := time.Now().UTC()
	d.CreatedAt, d.UpdatedAt = now, now
	s.customDomains[d.ID] = d
	return d, nil
}

func (s *MemoryStore) UpdateCustomDomain(_ context.Context, d domain.CustomDomain) (domain.CustomDomain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.customDomains[d.ID]
	if !ok || prev.ProjectID != d.ProjectID {
		return domain.CustomDomain{}, ErrNotFound
	}
	normalizeCustomDomain(&d)
	for id, existing := range s.customDomains {
		if id != d.ID && strings.EqualFold(existing.Hostname, d.Hostname) {
			return domain.CustomDomain{}, ErrConflict
		}
	}
	d.ProjectID, d.CreatedAt = prev.ProjectID, prev.CreatedAt
	d.UpdatedAt = time.Now().UTC()
	s.customDomains[d.ID] = d
	return d, nil
}

func (s *MemoryStore) DeleteCustomDomain(_ context.Context, projectID, domainID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.customDomains[domainID]; !ok || d.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.customDomains, domainID)
	return nil
}

// ListAllCustomDomains returns every custom domain across projects (Upgrade 38 background re-verification).
func (s *MemoryStore) ListAllCustomDomains(_ context.Context) ([]domain.CustomDomain, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.CustomDomain, 0, len(s.customDomains))
	for _, d := range s.customDomains {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
