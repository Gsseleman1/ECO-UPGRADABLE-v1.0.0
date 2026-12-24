package store

import (
	"context"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func normalizeWorkerLog(e *domain.WorkerRuntimeLog) {
	switch strings.ToLower(strings.TrimSpace(e.Level)) {
	case "warn", "warning":
		e.Level = "warn"
	case "error", "err":
		e.Level = "error"
	default:
		e.Level = "info"
	}
	switch strings.ToLower(strings.TrimSpace(e.Source)) {
	case "cloudflare_edge", "deployment", "webhook", "routing", "runtime":
		e.Source = strings.ToLower(strings.TrimSpace(e.Source))
	default:
		e.Source = "runtime"
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
}

func (s *MemoryStore) InsertWorkerRuntimeLog(_ context.Context, entry domain.WorkerRuntimeLog) (domain.WorkerRuntimeLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ID == "" {
		entry.ID = NewID("wlog")
	}
	normalizeWorkerLog(&entry)
	s.workerLogs = append(s.workerLogs, entry)
	// Keep memory bounded at 5000 entries
	if len(s.workerLogs) > 5000 {
		s.workerLogs = s.workerLogs[len(s.workerLogs)-5000:]
	}
	return entry, nil
}

func (s *MemoryStore) ListWorkerRuntimeLogs(_ context.Context, filter domain.WorkerRuntimeLogFilter) ([]domain.WorkerRuntimeLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	lvl := strings.ToLower(strings.TrimSpace(filter.Level))
	if lvl == "all" {
		lvl = ""
	}
	q := strings.ToLower(strings.TrimSpace(filter.Query))

	out := make([]domain.WorkerRuntimeLog, 0, limit)
	for i := len(s.workerLogs) - 1; i >= 0; i-- {
		e := s.workerLogs[i]
		if filter.ProjectID != "" && e.ProjectID != filter.ProjectID {
			continue
		}
		if lvl != "" && e.Level != lvl {
			continue
		}
		if q != "" {
			hay := strings.ToLower(e.Message + " " + e.WorkerName + " " + e.Path + " " + e.Method + " " + e.RayID + " " + e.Source)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
