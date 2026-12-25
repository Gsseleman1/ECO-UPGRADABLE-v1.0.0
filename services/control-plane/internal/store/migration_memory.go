package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneMigrationRun(r domain.MigrationRun) domain.MigrationRun {
	if r.Steps == nil {
		r.Steps = map[string]any{}
	} else {
		// Deep copy steps_json map safely via JSON roundtrip
		if b, err := json.Marshal(r.Steps); err == nil {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err == nil && m != nil {
				r.Steps = m
			}
		}
	}
	return r
}

func (s *MemoryStore) GetLatestMigrationRun(_ context.Context, orgID, projectID string) (domain.MigrationRun, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return domain.MigrationRun{}, false, ErrNotFound
	}
	if p, ok := s.projects[projectID]; !ok || p.OrgID != orgID {
		return domain.MigrationRun{}, false, ErrNotFound
	}
	var latest domain.MigrationRun
	found := false
	for _, r := range s.migrationRuns {
		if r.OrgID != orgID || r.ProjectID != projectID {
			continue
		}
		if !found || r.UpdatedAt.After(latest.UpdatedAt) {
			latest = r
			found = true
		}
	}
	if !found {
		return domain.MigrationRun{}, false, nil
	}
	return cloneMigrationRun(latest), true, nil
}

func (s *MemoryStore) UpsertMigrationRun(_ context.Context, run domain.MigrationRun) (domain.MigrationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[run.OrgID]; !ok {
		return domain.MigrationRun{}, ErrNotFound
	}
	if p, ok := s.projects[run.ProjectID]; !ok || p.OrgID != run.OrgID {
		return domain.MigrationRun{}, ErrNotFound
	}
	if s.migrationRuns == nil {
		s.migrationRuns = make(map[string]domain.MigrationRun)
	}
	now := time.Now().UTC()
	if run.ID == "" {
		run.ID = NewID("mig")
	}
	if run.SourcePlatform == "" {
		run.SourcePlatform = "vercel_supabase"
	}
	if run.Status == "" {
		run.Status = "in_progress"
	}
	if run.Steps == nil {
		run.Steps = map[string]any{}
	}
	if existing, ok := s.migrationRuns[run.ID]; ok {
		if run.CreatedAt.IsZero() {
			run.CreatedAt = existing.CreatedAt
		}
		if run.CreatedBy == "" {
			run.CreatedBy = existing.CreatedBy
		}
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	saved := cloneMigrationRun(run)
	s.migrationRuns[saved.ID] = saved
	return cloneMigrationRun(saved), nil
}
