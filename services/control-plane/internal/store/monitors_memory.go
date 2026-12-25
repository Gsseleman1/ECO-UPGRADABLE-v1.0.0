package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) ListUptimeMonitors(_ context.Context, projectID string) ([]domain.UptimeMonitor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UptimeMonitor, 0)
	for _, m := range s.uptimeMonitors {
		if m.ProjectID == projectID {
			out = append(out, m)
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

func (s *MemoryStore) ListEnabledUptimeMonitors(_ context.Context) ([]domain.UptimeMonitor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UptimeMonitor, 0)
	for _, m := range s.uptimeMonitors {
		if m.Enabled {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *MemoryStore) GetUptimeMonitor(_ context.Context, projectID, monitorID string) (domain.UptimeMonitor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.uptimeMonitors[monitorID]
	if !ok || (projectID != "" && m.ProjectID != projectID) {
		return domain.UptimeMonitor{}, ErrNotFound
	}
	return m, nil
}

func (s *MemoryStore) CreateUptimeMonitor(_ context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.ID == "" {
		m.ID = NewID("mon")
	}
	now := time.Now().UTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = now
	}
	if m.LastStatus == "" {
		m.LastStatus = "pending"
	}
	s.uptimeMonitors[m.ID] = m
	return m, nil
}

func (s *MemoryStore) UpdateUptimeMonitor(_ context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.uptimeMonitors[m.ID]
	if !ok || existing.ProjectID != m.ProjectID {
		return domain.UptimeMonitor{}, ErrNotFound
	}
	m.CreatedAt = existing.CreatedAt
	m.UpdatedAt = time.Now().UTC()
	s.uptimeMonitors[m.ID] = m
	return m, nil
}

func (s *MemoryStore) DeleteUptimeMonitor(_ context.Context, projectID, monitorID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.uptimeMonitors[monitorID]
	if !ok || m.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.uptimeMonitors, monitorID)
	for id, inc := range s.uptimeIncidents {
		if inc.MonitorID == monitorID {
			delete(s.uptimeIncidents, id)
		}
	}
	return nil
}

func (s *MemoryStore) ListUptimeIncidents(_ context.Context, projectID string, limit int) ([]domain.UptimeIncident, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.UptimeIncident, 0)
	for _, inc := range s.uptimeIncidents {
		if inc.ProjectID == projectID {
			if m, ok := s.uptimeMonitors[inc.MonitorID]; ok {
				inc.MonitorName = m.Name
				inc.TargetURL = m.TargetURL
			}
			out = append(out, inc)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OpenedAt.Equal(out[j].OpenedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].OpenedAt.After(out[j].OpenedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) GetOpenUptimeIncident(_ context.Context, monitorID string) (domain.UptimeIncident, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, inc := range s.uptimeIncidents {
		if inc.MonitorID == monitorID && inc.Status == "open" {
			return inc, true, nil
		}
	}
	return domain.UptimeIncident{}, false, nil
}

func (s *MemoryStore) CreateUptimeIncident(_ context.Context, inc domain.UptimeIncident) (domain.UptimeIncident, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inc.ID == "" {
		inc.ID = NewID("inc")
	}
	if inc.OpenedAt.IsZero() {
		inc.OpenedAt = time.Now().UTC()
	}
	if inc.Status == "" {
		inc.Status = "open"
	}
	s.uptimeIncidents[inc.ID] = inc
	return inc, nil
}

func (s *MemoryStore) UpdateUptimeIncident(_ context.Context, inc domain.UptimeIncident) (domain.UptimeIncident, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.uptimeIncidents[inc.ID]; !ok {
		return domain.UptimeIncident{}, ErrNotFound
	}
	s.uptimeIncidents[inc.ID] = inc
	return inc, nil
}
