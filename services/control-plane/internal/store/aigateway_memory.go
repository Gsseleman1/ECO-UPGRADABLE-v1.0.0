package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func defaultAIGatewayConfig(projectID string) domain.AIGatewayConfig {
	return domain.AIGatewayConfig{
		ProjectID:                 projectID,
		Enabled:                   true,
		DefaultProvider:           "xai",
		DefaultModel:              "grok-3-mini",
		FallbackProviders:         []string{"openai", "anthropic"},
		CacheEnabled:              true,
		CacheTTLSeconds:           3600,
		MonthlyBudgetUSD:          25.0,
		RateLimitRPM:              60,
		ProviderKeysEncryptedJSON: "{}",
		UpdatedAt:                 time.Now().UTC(),
	}
}

func (m *MemoryStore) GetAIGatewayConfig(_ context.Context, projectID string) (domain.AIGatewayConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.aiGatewayConfigs != nil {
		if cfg, ok := m.aiGatewayConfigs[projectID]; ok {
			cp := cfg
			cp.FallbackProviders = append([]string(nil), cfg.FallbackProviders...)
			return cp, nil
		}
	}
	return defaultAIGatewayConfig(projectID), nil
}

func (m *MemoryStore) UpsertAIGatewayConfig(_ context.Context, cfg domain.AIGatewayConfig) (domain.AIGatewayConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aiGatewayConfigs == nil {
		m.aiGatewayConfigs = make(map[string]domain.AIGatewayConfig)
	}
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}
	if cfg.ProviderKeysEncryptedJSON == "" {
		cfg.ProviderKeysEncryptedJSON = "{}"
	}
	cp := cfg
	cp.FallbackProviders = append([]string(nil), cfg.FallbackProviders...)
	m.aiGatewayConfigs[cfg.ProjectID] = cp
	return cp, nil
}

func (m *MemoryStore) InsertAIGatewayRequest(_ context.Context, req domain.AIGatewayRequest) (domain.AIGatewayRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aiGatewayRequests == nil {
		m.aiGatewayRequests = make(map[string][]domain.AIGatewayRequest)
	}
	if req.ID == "" {
		req.ID = NewID("aireq")
	}
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now().UTC()
	}
	m.aiGatewayRequests[req.ProjectID] = append(m.aiGatewayRequests[req.ProjectID], req)
	return req, nil
}

func (m *MemoryStore) ListAIGatewayRequests(_ context.Context, projectID string, since time.Time, limit int) ([]domain.AIGatewayRequest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 500
	}
	all := m.aiGatewayRequests[projectID]
	out := make([]domain.AIGatewayRequest, 0, len(all))
	for _, r := range all {
		if !since.IsZero() && r.CreatedAt.Before(since) {
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b domain.AIGatewayRequest) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) SumAIGatewayMonthlySpend(_ context.Context, projectID string, monthStart time.Time) (float64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var total float64
	for _, r := range m.aiGatewayRequests[projectID] {
		if !r.CreatedAt.Before(monthStart) {
			total += r.CostUSD
		}
	}
	return total, nil
}

func (m *MemoryStore) ListAIVectorCollections(_ context.Context, projectID string) ([]domain.AIVectorCollection, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.AIVectorCollection, 0)
	for _, c := range m.aiVectorCollections {
		if c.ProjectID != projectID {
			continue
		}
		cp := c
		cp.DocumentCount = len(m.aiVectorDocuments[c.ID])
		out = append(out, cp)
	}
	slices.SortFunc(out, func(a, b domain.AIVectorCollection) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (m *MemoryStore) GetAIVectorCollection(_ context.Context, projectID, collectionID string) (domain.AIVectorCollection, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.aiVectorCollections[collectionID]
	if !ok || c.ProjectID != projectID {
		return domain.AIVectorCollection{}, ErrNotFound
	}
	c.DocumentCount = len(m.aiVectorDocuments[c.ID])
	return c, nil
}

func (m *MemoryStore) CreateAIVectorCollection(_ context.Context, col domain.AIVectorCollection) (domain.AIVectorCollection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aiVectorCollections == nil {
		m.aiVectorCollections = make(map[string]domain.AIVectorCollection)
	}
	for _, existing := range m.aiVectorCollections {
		if existing.ProjectID == col.ProjectID && strings.EqualFold(existing.Name, col.Name) {
			return domain.AIVectorCollection{}, ErrConflict
		}
	}
	if col.ID == "" {
		col.ID = NewID("veccol")
	}
	if col.CreatedAt.IsZero() {
		col.CreatedAt = time.Now().UTC()
	}
	m.aiVectorCollections[col.ID] = col
	return col, nil
}

func (m *MemoryStore) DeleteAIVectorCollection(_ context.Context, projectID, collectionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.aiVectorCollections[collectionID]
	if !ok || c.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.aiVectorCollections, collectionID)
	delete(m.aiVectorDocuments, collectionID)
	return nil
}

func (m *MemoryStore) UpsertAIVectorDocument(_ context.Context, doc domain.AIVectorDocument) (domain.AIVectorDocument, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aiVectorDocuments == nil {
		m.aiVectorDocuments = make(map[string][]domain.AIVectorDocument)
	}
	c, ok := m.aiVectorCollections[doc.CollectionID]
	if !ok || c.ProjectID != doc.ProjectID {
		return domain.AIVectorDocument{}, ErrNotFound
	}
	if doc.ID == "" {
		doc.ID = NewID("vecdoc")
	}
	if doc.CreatedAt.IsZero() {
		doc.CreatedAt = time.Now().UTC()
	}
	docs := m.aiVectorDocuments[doc.CollectionID]
	if doc.ExternalID != "" {
		for i := range docs {
			if docs[i].ExternalID == doc.ExternalID {
				doc.ID = docs[i].ID
				docs[i] = doc
				m.aiVectorDocuments[doc.CollectionID] = docs
				return doc, nil
			}
		}
	}
	m.aiVectorDocuments[doc.CollectionID] = append(docs, doc)
	return doc, nil
}

func (m *MemoryStore) ListAIVectorDocuments(_ context.Context, projectID, collectionID string, limit int) ([]domain.AIVectorDocument, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.aiVectorCollections[collectionID]
	if !ok || c.ProjectID != projectID {
		return nil, ErrNotFound
	}
	if limit <= 0 {
		limit = 2000
	}
	docs := m.aiVectorDocuments[collectionID]
	out := make([]domain.AIVectorDocument, 0, len(docs))
	for _, d := range docs {
		cp := d
		cp.Embedding = append([]float64(nil), d.Embedding...)
		out = append(out, cp)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
