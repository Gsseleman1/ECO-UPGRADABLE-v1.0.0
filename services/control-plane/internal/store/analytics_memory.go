package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (m *MemoryStore) InsertAnalyticsPageview(_ context.Context, pv domain.AnalyticsPageview) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pv.ID == "" {
		pv.ID = NewID("apv")
	}
	if pv.CreatedAt.IsZero() {
		pv.CreatedAt = time.Now().UTC()
	}
	m.analyticsPageviews = append(m.analyticsPageviews, pv)
	if len(m.analyticsPageviews) > 50000 {
		m.analyticsPageviews = m.analyticsPageviews[len(m.analyticsPageviews)-50000:]
	}
	return nil
}

func (m *MemoryStore) InsertAnalyticsVitals(_ context.Context, vitals []domain.AnalyticsVital) error {
	if len(vitals) == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for _, v := range vitals {
		if v.ID == "" {
			v.ID = NewID("avit")
		}
		if v.CreatedAt.IsZero() {
			v.CreatedAt = now
		}
		m.analyticsVitals = append(m.analyticsVitals, v)
	}
	if len(m.analyticsVitals) > 100000 {
		m.analyticsVitals = m.analyticsVitals[len(m.analyticsVitals)-100000:]
	}
	return nil
}

func (m *MemoryStore) ListAnalyticsPageviews(_ context.Context, projectID string, since time.Time, limit int) ([]domain.AnalyticsPageview, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 25000 {
		limit = 10000
	}
	out := make([]domain.AnalyticsPageview, 0)
	for i := len(m.analyticsPageviews) - 1; i >= 0; i-- {
		pv := m.analyticsPageviews[i]
		if pv.ProjectID != projectID {
			continue
		}
		if !since.IsZero() && pv.CreatedAt.Before(since) {
			continue
		}
		out = append(out, pv)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) ListAnalyticsVitals(_ context.Context, projectID string, since time.Time, limit int) ([]domain.AnalyticsVital, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 50000 {
		limit = 20000
	}
	out := make([]domain.AnalyticsVital, 0)
	for i := len(m.analyticsVitals) - 1; i >= 0; i-- {
		v := m.analyticsVitals[i]
		if v.ProjectID != projectID {
			continue
		}
		if !since.IsZero() && v.CreatedAt.Before(since) {
			continue
		}
		out = append(out, v)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) GetAnalyticsSettings(_ context.Context, projectID string) (domain.AnalyticsSettings, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if s, ok := m.analyticsSettings[projectID]; ok {
		return s, nil
	}
	return domain.AnalyticsSettings{
		ProjectID:        projectID,
		Enabled:          true,
		VitalsEnabled:    true,
		AutoInjectBeacon: true,
		SampleRate:       1.0,
		UpdatedAt:        time.Now().UTC(),
	}, nil
}

func (m *MemoryStore) UpsertAnalyticsSettings(_ context.Context, settings domain.AnalyticsSettings) (domain.AnalyticsSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if settings.UpdatedAt.IsZero() {
		settings.UpdatedAt = time.Now().UTC()
	}
	if m.analyticsSettings == nil {
		m.analyticsSettings = make(map[string]domain.AnalyticsSettings)
	}
	m.analyticsSettings[settings.ProjectID] = settings
	return settings, nil
}
