package store

import (
	"context"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ApplyReleaseTransition is the in-memory equivalent of the Postgres transactional
// release transition: the store mutex serializes concurrent promotions/rollbacks.
func (s *MemoryStore) ApplyReleaseTransition(ctx context.Context, projectID, releaseID string, fn ReleaseTransition) error {
	s.mu.Lock()
	target, ok := s.releaseManifests[releaseID]
	if !ok || (projectID != "" && target.ProjectID != projectID) {
		s.mu.Unlock()
		return ErrNotFound
	}
	locked := make([]domain.ReleaseManifest, 0)
	for _, m := range s.releaseManifests {
		if m.ProjectID == target.ProjectID && m.Environment == target.Environment {
			locked = append(locked, m)
		}
	}
	updates, audit, err := fn(locked)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	for _, m := range updates {
		if _, ok := s.releaseManifests[m.ID]; !ok {
			s.mu.Unlock()
			return ErrNotFound
		}
	}
	for _, m := range updates {
		s.releaseManifests[m.ID] = m
	}
	s.mu.Unlock()
	if audit != nil {
		return s.AppendAuditLog(ctx, *audit)
	}
	return nil
}
