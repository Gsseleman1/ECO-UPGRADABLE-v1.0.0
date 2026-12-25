package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (m *MemoryStore) ListFeatureFlags(_ context.Context, projectID string) ([]domain.FeatureFlag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.FeatureFlag, 0)
	for _, f := range m.featureFlags {
		if f.ProjectID == projectID {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Key < out[j].Key
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (m *MemoryStore) GetFeatureFlag(_ context.Context, projectID, flagID string) (domain.FeatureFlag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.featureFlags[flagID]
	if !ok || (projectID != "" && f.ProjectID != projectID) {
		return domain.FeatureFlag{}, ErrNotFound
	}
	return f, nil
}

func (m *MemoryStore) GetFeatureFlagByKey(_ context.Context, projectID, key string) (domain.FeatureFlag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.featureFlags {
		if f.ProjectID == projectID && f.Key == key {
			return f, nil
		}
	}
	return domain.FeatureFlag{}, ErrNotFound
}

func (m *MemoryStore) CreateFeatureFlag(_ context.Context, flag domain.FeatureFlag) (domain.FeatureFlag, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.featureFlags {
		if existing.ProjectID == flag.ProjectID && existing.Key == flag.Key {
			return domain.FeatureFlag{}, ErrConflict
		}
	}
	now := time.Now().UTC()
	if flag.ID == "" {
		flag.ID = NewID("flg")
	}
	if flag.Version <= 0 {
		flag.Version = 1
	}
	if flag.CreatedAt.IsZero() {
		flag.CreatedAt = now
	}
	flag.UpdatedAt = now
	if flag.Variants == nil {
		flag.Variants = []domain.FeatureFlagVariant{}
	}
	if flag.TargetingRules == nil {
		flag.TargetingRules = []domain.FeatureFlagTargetingRule{}
	}
	m.featureFlags[flag.ID] = flag
	return flag, nil
}

func (m *MemoryStore) UpdateFeatureFlag(_ context.Context, flag domain.FeatureFlag) (domain.FeatureFlag, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.featureFlags[flag.ID]
	if !ok || existing.ProjectID != flag.ProjectID {
		return domain.FeatureFlag{}, ErrNotFound
	}
	flag.CreatedAt = existing.CreatedAt
	flag.UpdatedAt = time.Now().UTC()
	if flag.Version <= existing.Version {
		flag.Version = existing.Version + 1
	}
	if flag.Variants == nil {
		flag.Variants = []domain.FeatureFlagVariant{}
	}
	if flag.TargetingRules == nil {
		flag.TargetingRules = []domain.FeatureFlagTargetingRule{}
	}
	m.featureFlags[flag.ID] = flag
	return flag, nil
}

func (m *MemoryStore) DeleteFeatureFlag(_ context.Context, projectID, flagID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.featureFlags[flagID]
	if !ok || f.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.featureFlags, flagID)
	return nil
}

func (m *MemoryStore) InsertFeatureFlagEvent(_ context.Context, ev domain.FeatureFlagEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev.ID == "" {
		ev.ID = NewID("flgev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	m.featureFlagEvents = append(m.featureFlagEvents, ev)
	if len(m.featureFlagEvents) > 25000 {
		m.featureFlagEvents = m.featureFlagEvents[len(m.featureFlagEvents)-25000:]
	}
	return nil
}

func (m *MemoryStore) ListFeatureFlagEvents(_ context.Context, projectID, flagKey string, since time.Time, limit int) ([]domain.FeatureFlagEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 5000
	}
	out := make([]domain.FeatureFlagEvent, 0)
	for i := len(m.featureFlagEvents) - 1; i >= 0; i-- {
		ev := m.featureFlagEvents[i]
		if ev.ProjectID != projectID {
			continue
		}
		if flagKey != "" && ev.FlagKey != flagKey {
			continue
		}
		if !since.IsZero() && ev.CreatedAt.Before(since) {
			continue
		}
		out = append(out, ev)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
