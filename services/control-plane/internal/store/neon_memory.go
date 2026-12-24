package store

import (
	"context"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// SetDatabaseProviderMeta persists provider/Neon metadata for an existing database.
func (s *MemoryStore) SetDatabaseProviderMeta(_ context.Context, db domain.DatabaseInstance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.databases[db.ID]
	if !ok || existing.ProjectID != db.ProjectID {
		return ErrNotFound
	}
	copyNeonMeta(&existing, db)
	s.databases[db.ID] = existing
	return nil
}

// preserveNeonMeta keeps stored provider metadata when an update payload omits it
// (e.g. lifecycle jobs that rebuild only status fields).
func preserveNeonMeta(next *domain.DatabaseInstance, prev domain.DatabaseInstance) {
	if next.Provider == "" && next.ExternalProjectID == "" && next.ConnectionURIPooledEnc == "" && next.ConnectionURIDirectEnc == "" {
		next.Provider, next.ExternalProjectID, next.ExternalBranchID = prev.Provider, prev.ExternalProjectID, prev.ExternalBranchID
		next.NeonRegion, next.NeonHost, next.NeonDatabase, next.NeonRole = prev.NeonRegion, prev.NeonHost, prev.NeonDatabase, prev.NeonRole
		next.ConnectionURIPooledEnc, next.ConnectionURIDirectEnc = prev.ConnectionURIPooledEnc, prev.ConnectionURIDirectEnc
	}
	NormalizeDatabaseProvider(next)
}
