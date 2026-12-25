package store

import (
	"context"
	"slices"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (m *MemoryStore) CreateSiteAssetManifest(_ context.Context, man domain.SiteAssetManifest) (domain.SiteAssetManifest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if man.ID == "" {
		man.ID = NewID("man")
	}
	if man.CreatedAt.IsZero() {
		man.CreatedAt = time.Now().UTC()
	}
	if man.Files == nil {
		man.Files = []domain.SiteAssetFile{}
	}
	if man.IsActive {
		for id, existing := range m.siteManifests {
			if existing.ProjectID == man.ProjectID && existing.IsActive {
				existing.IsActive = false
				m.siteManifests[id] = existing
			}
		}
	}
	m.siteManifests[man.ID] = man
	return man, nil
}

func (m *MemoryStore) ListSiteAssetManifests(_ context.Context, projectID string, limit int) ([]domain.SiteAssetManifest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	out := make([]domain.SiteAssetManifest, 0)
	for _, man := range m.siteManifests {
		if man.ProjectID == projectID {
			out = append(out, man)
		}
	}
	slices.SortFunc(out, func(a, b domain.SiteAssetManifest) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		if a.ID > b.ID {
			return -1
		}
		return 1
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) GetSiteAssetManifest(_ context.Context, projectID, manifestID string) (domain.SiteAssetManifest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	man, ok := m.siteManifests[manifestID]
	if !ok || man.ProjectID != projectID {
		return domain.SiteAssetManifest{}, ErrNotFound
	}
	return man, nil
}

func (m *MemoryStore) PromoteSiteAssetManifest(_ context.Context, projectID, manifestID, deploymentID, previewURL string) (domain.SiteAssetManifest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	target, ok := m.siteManifests[manifestID]
	if !ok || target.ProjectID != projectID {
		return domain.SiteAssetManifest{}, ErrNotFound
	}
	for id, existing := range m.siteManifests {
		if existing.ProjectID == projectID && existing.IsActive {
			existing.IsActive = false
			m.siteManifests[id] = existing
		}
	}
	target.IsActive = true
	if deploymentID != "" {
		target.DeploymentID = deploymentID
	}
	if previewURL != "" {
		target.PreviewURL = previewURL
	}
	m.siteManifests[manifestID] = target
	return target, nil
}

func (m *MemoryStore) ListSiteRoutingRules(_ context.Context, projectID string) ([]domain.SiteRoutingRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.SiteRoutingRule, 0)
	for _, r := range m.siteRules {
		if r.ProjectID == projectID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.SiteRoutingRule) int {
		if a.Priority != b.Priority {
			if a.Priority < b.Priority {
				return -1
			}
			return 1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return 1
		}
		return 0
	})
	return out, nil
}

func (m *MemoryStore) CreateSiteRoutingRule(_ context.Context, rule domain.SiteRoutingRule) (domain.SiteRoutingRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rule.ID == "" {
		rule.ID = NewID("srl")
	}
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = time.Now().UTC()
	}
	if rule.Priority == 0 {
		rule.Priority = 100
	}
	m.siteRules[rule.ID] = rule
	return rule, nil
}

func (m *MemoryStore) DeleteSiteRoutingRule(_ context.Context, projectID, ruleID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rule, ok := m.siteRules[ruleID]
	if !ok || rule.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.siteRules, ruleID)
	return nil
}
