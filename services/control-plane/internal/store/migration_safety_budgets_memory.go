package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneMigrationSafetyRun(r domain.MigrationSafetyRun) domain.MigrationSafetyRun {
	r.SourceSummary = cloneAnyMap(r.SourceSummary)
	r.Plan = cloneAnyMap(r.Plan)
	r.RehearsalReport = cloneAnyMap(r.RehearsalReport)
	r.ExportManifest = cloneAnyMap(r.ExportManifest)
	return r
}

func (s *MemoryStore) ListMigrationSafetyRuns(_ context.Context, projectID string, limit int) ([]domain.MigrationSafetyRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.MigrationSafetyRun, 0)
	for _, r := range s.migrationSafetyRuns {
		if r.ProjectID == projectID {
			out = append(out, cloneMigrationSafetyRun(r))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) GetMigrationSafetyRun(_ context.Context, projectID, runID string) (domain.MigrationSafetyRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.migrationSafetyRuns[runID]
	if !ok || r.ProjectID != projectID {
		return domain.MigrationSafetyRun{}, ErrNotFound
	}
	return cloneMigrationSafetyRun(r), nil
}

func (s *MemoryStore) CreateMigrationSafetyRun(_ context.Context, run domain.MigrationSafetyRun) (domain.MigrationSafetyRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if run.ID == "" {
		run.ID = NewID("mrun")
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	saved := cloneMigrationSafetyRun(run)
	s.migrationSafetyRuns[saved.ID] = saved
	return cloneMigrationSafetyRun(saved), nil
}

func (s *MemoryStore) UpdateMigrationSafetyRun(_ context.Context, run domain.MigrationSafetyRun) (domain.MigrationSafetyRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.migrationSafetyRuns[run.ID]
	if !ok || existing.ProjectID != run.ProjectID {
		return domain.MigrationSafetyRun{}, ErrNotFound
	}
	run.CreatedAt = existing.CreatedAt
	run.UpdatedAt = time.Now().UTC()
	saved := cloneMigrationSafetyRun(run)
	s.migrationSafetyRuns[saved.ID] = saved
	return cloneMigrationSafetyRun(saved), nil
}

func cloneProjectBudget(b domain.ProjectBudget) domain.ProjectBudget {
	if b.AlertThresholds != nil {
		cp := make([]int, len(b.AlertThresholds))
		copy(cp, b.AlertThresholds)
		b.AlertThresholds = cp
	} else {
		b.AlertThresholds = []int{50, 80, 100}
	}
	return b
}

func (s *MemoryStore) GetProjectBudget(_ context.Context, projectID string) (domain.ProjectBudget, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.projectBudgets[projectID]
	if !ok {
		return domain.ProjectBudget{}, false, nil
	}
	return cloneProjectBudget(b), true, nil
}

func (s *MemoryStore) UpsertProjectBudget(_ context.Context, b domain.ProjectBudget) (domain.ProjectBudget, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := s.projectBudgets[b.ProjectID]; ok {
		if b.ID == "" {
			b.ID = existing.ID
		}
		if b.CreatedAt.IsZero() {
			b.CreatedAt = existing.CreatedAt
		}
	} else {
		if b.ID == "" {
			b.ID = NewID("bdg")
		}
		if b.CreatedAt.IsZero() {
			b.CreatedAt = now
		}
	}
	b.UpdatedAt = now
	saved := cloneProjectBudget(b)
	s.projectBudgets[saved.ProjectID] = saved
	return cloneProjectBudget(saved), nil
}

func (s *MemoryStore) RecordProjectBudgetEvent(_ context.Context, ev domain.ProjectBudgetEvent) (domain.ProjectBudgetEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.ID == "" {
		ev.ID = NewID("bev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	s.projectBudgetEvents = append(s.projectBudgetEvents, ev)
	return ev, nil
}

func (s *MemoryStore) ListProjectBudgetEvents(_ context.Context, projectID string, limit int) ([]domain.ProjectBudgetEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.ProjectBudgetEvent, 0)
	for i := len(s.projectBudgetEvents) - 1; i >= 0; i-- {
		if s.projectBudgetEvents[i].ProjectID == projectID {
			out = append(out, s.projectBudgetEvents[i])
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
