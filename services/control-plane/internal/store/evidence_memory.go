package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (m *MemoryStore) CreatePilotEvidenceRun(_ context.Context, run domain.PilotEvidenceRun) (domain.PilotEvidenceRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	if run.VersionTag == "" {
		run.VersionTag = "v1.0.0"
	}
	if run.Status == "" {
		run.Status = "passed"
	}
	m.pilotEvidenceRuns = append(m.pilotEvidenceRuns, run)
	return run, nil
}

func (m *MemoryStore) ListPilotEvidenceRuns(_ context.Context, projectID, suiteName string, limit int) ([]domain.PilotEvidenceRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.PilotEvidenceRun, 0, len(m.pilotEvidenceRuns))
	for _, r := range m.pilotEvidenceRuns {
		if projectID != "" && r.ProjectID != projectID {
			continue
		}
		if suiteName != "" && r.SuiteName != suiteName {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) LatestPilotEvidenceBySuite(_ context.Context) (map[string]domain.PilotEvidenceRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	latest := make(map[string]domain.PilotEvidenceRun)
	for _, r := range m.pilotEvidenceRuns {
		cur, exists := latest[r.SuiteName]
		if !exists || r.CreatedAt.After(cur.CreatedAt) {
			latest[r.SuiteName] = r
		}
	}
	return latest, nil
}
