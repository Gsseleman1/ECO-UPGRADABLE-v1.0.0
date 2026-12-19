package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) CreateDeploymentBundle(_ context.Context, b domain.DeploymentBundle) (domain.DeploymentBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.ID == "" {
		b.ID = NewID("bnd")
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if b.ManifestJSON == nil {
		b.ManifestJSON = map[string]any{}
	}
	s.bundles[b.ID] = b
	return b, nil
}

func (s *MemoryStore) GetDeploymentBundleByDeployment(_ context.Context, projectID, deploymentID string) (domain.DeploymentBundle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, b := range s.bundles {
		if b.ProjectID == projectID && b.DeploymentID == deploymentID {
			return b, nil
		}
	}
	return domain.DeploymentBundle{}, ErrNotFound
}

func (s *MemoryStore) GetDeploymentBundle(_ context.Context, projectID, bundleID string) (domain.DeploymentBundle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.bundles[bundleID]
	if !ok || b.ProjectID != projectID {
		return domain.DeploymentBundle{}, ErrNotFound
	}
	return b, nil
}
