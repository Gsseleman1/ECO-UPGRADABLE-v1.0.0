package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func obsLevelRank(l string) int {
	switch strings.ToLower(strings.TrimSpace(l)) {
	case "error":
		return 4
	case "warn":
		return 3
	case "info":
		return 2
	case "debug":
		return 1
	default:
		return 2
	}
}

func (s *MemoryStore) InsertObservabilityLog(ctx context.Context, entry domain.ObservabilityLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ID == "" {
		entry.ID = NewID("olog")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if entry.Level == "" {
		entry.Level = "info"
	}
	// Bound in-memory durable store to 20,000 entries to avoid unbounded growth in long-running dev mode.
	if len(s.obsLogs) >= 20000 {
		s.obsLogs = append([]domain.ObservabilityLog(nil), s.obsLogs[len(s.obsLogs)-19000:]...)
	}
	s.obsLogs = append(s.obsLogs, entry)
	return nil
}

func (s *MemoryStore) QueryObservabilityLogs(ctx context.Context, f domain.ObservabilityLogFilter) ([]domain.ObservabilityLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	var allowedProjects map[string]bool
	if len(f.ProjectIDs) > 0 {
		allowedProjects = make(map[string]bool, len(f.ProjectIDs))
		for _, p := range f.ProjectIDs {
			allowedProjects[p] = true
		}
	}

	level := strings.ToLower(strings.TrimSpace(f.Level))
	component := strings.ToLower(strings.TrimSpace(f.Component))
	q := strings.ToLower(strings.TrimSpace(f.Query))

	out := make([]domain.ObservabilityLog, 0, limit)
	for i := len(s.obsLogs) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.obsLogs[i]
		if f.ProjectID != "" && e.ProjectID != f.ProjectID {
			continue
		}
		if allowedProjects != nil && e.ProjectID != "" && !allowedProjects[e.ProjectID] {
			continue
		}
		if f.OrgID != "" && e.OrgID != "" && e.OrgID != f.OrgID {
			continue
		}
		if level != "" {
			if f.ExactLevel && !strings.EqualFold(e.Level, level) {
				continue
			}
			if !f.ExactLevel && obsLevelRank(e.Level) < obsLevelRank(level) {
				continue
			}
		}
		if component != "" && !strings.EqualFold(e.Component, component) {
			continue
		}
		if !f.Since.IsZero() && e.CreatedAt.Before(f.Since) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Message), q) && !strings.Contains(strings.ToLower(e.Component), q) {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *MemoryStore) PruneObservabilityLogs(ctx context.Context, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]domain.ObservabilityLog, 0, len(s.obsLogs))
	var deleted int64
	for _, e := range s.obsLogs {
		if e.CreatedAt.Before(cutoff) {
			deleted++
			continue
		}
		kept = append(kept, e)
	}
	s.obsLogs = kept
	return deleted, nil
}

func (s *MemoryStore) UpsertObservabilityMetricRollup(ctx context.Context, rollup domain.ObservabilityMetricRollup) (domain.ObservabilityMetricRollup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rollup.WindowMinutes <= 0 {
		rollup.WindowMinutes = 60
	}
	rollup.BucketStart = rollup.BucketStart.UTC()
	key := fmt.Sprintf("%d|%d", rollup.BucketStart.Unix(), rollup.WindowMinutes)
	if existing, ok := s.obsRollups[key]; ok {
		rollup.ID = existing.ID
		rollup.CreatedAt = existing.CreatedAt
	} else {
		if rollup.ID == "" {
			rollup.ID = NewID("mrup")
		}
		if rollup.CreatedAt.IsZero() {
			rollup.CreatedAt = time.Now().UTC()
		}
	}
	s.obsRollups[key] = rollup
	return rollup, nil
}

func (s *MemoryStore) ListObservabilityMetricRollups(ctx context.Context, limit int) ([]domain.ObservabilityMetricRollup, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 24
	}
	if limit > 500 {
		limit = 500
	}
	all := make([]domain.ObservabilityMetricRollup, 0, len(s.obsRollups))
	for _, r := range s.obsRollups {
		all = append(all, r)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].BucketStart.After(all[j].BucketStart)
	})
	if len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}
