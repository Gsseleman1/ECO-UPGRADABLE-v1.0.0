package store

import (
	"context"
	"slices"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) GetBuildConfig(_ context.Context, projectID string) (domain.ProjectBuildConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg, ok := s.buildConfigs[projectID]
	if !ok {
		return domain.ProjectBuildConfig{}, ErrNotFound
	}
	return cfg, nil
}

func (s *MemoryStore) UpsertBuildConfig(_ context.Context, cfg domain.ProjectBuildConfig) (domain.ProjectBuildConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.Framework == "" {
		cfg.Framework = "auto"
	}
	if cfg.NodeVersion == "" {
		cfg.NodeVersion = "20"
	}
	cfg.UpdatedAt = time.Now().UTC()
	s.buildConfigs[cfg.ProjectID] = cfg
	return cfg, nil
}

func (s *MemoryStore) CreateBuildRun(_ context.Context, run domain.BuildRun) (domain.BuildRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.ID == "" {
		run.ID = NewID("bld")
	}
	if run.Status == "" {
		run.Status = "queued"
	}
	if run.Branch == "" {
		run.Branch = "main"
	}
	if run.TriggerSource == "" {
		run.TriggerSource = "manual"
	}
	if run.Framework == "" {
		run.Framework = "auto"
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	s.buildRuns[run.ID] = run
	return run, nil
}

func (s *MemoryStore) UpdateBuildRun(_ context.Context, run domain.BuildRun) (domain.BuildRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.buildRuns[run.ID]; !ok {
		return domain.BuildRun{}, ErrNotFound
	}
	s.buildRuns[run.ID] = run
	return run, nil
}

func (s *MemoryStore) GetBuildRun(_ context.Context, buildID string) (domain.BuildRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.buildRuns[buildID]
	if !ok {
		return domain.BuildRun{}, ErrNotFound
	}
	return run, nil
}

func (s *MemoryStore) ListBuildRuns(_ context.Context, projectID string, limit int) ([]domain.BuildRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.BuildRun, 0)
	for _, r := range s.buildRuns {
		if r.ProjectID == projectID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.BuildRun) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		if a.ID > b.ID {
			return -1
		}
		if a.ID < b.ID {
			return 1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) AppendBuildLog(_ context.Context, entry domain.BuildRunLog) (domain.BuildRunLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buildLogSeq++
	entry.ID = s.buildLogSeq
	if entry.Stream == "" {
		entry.Stream = "stdout"
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	s.buildLogs[entry.BuildID] = append(s.buildLogs[entry.BuildID], entry)
	return entry, nil
}

func (s *MemoryStore) ListBuildLogs(_ context.Context, buildID string, limit int) ([]domain.BuildRunLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	logs := s.buildLogs[buildID]
	out := make([]domain.BuildRunLog, len(logs))
	copy(out, logs)
	slices.SortFunc(out, func(a, b domain.BuildRunLog) int {
		if a.Seq < b.Seq {
			return -1
		}
		if a.Seq > b.Seq {
			return 1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
