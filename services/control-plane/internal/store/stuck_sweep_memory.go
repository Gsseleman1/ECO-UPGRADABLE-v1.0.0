package store

import (
	"context"
	"time"
)

func (s *MemoryStore) FailStuckDeployments(_ context.Context, cutoff time.Time, reason string) ([]StuckRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []StuckRecord{}
	for id, d := range s.deployments {
		if d.Status != "queued" && d.Status != "building" {
			continue
		}
		if !d.CreatedAt.Before(cutoff) {
			continue
		}
		prev := d.Status
		now := time.Now().UTC()
		d.Status = "failed"
		d.FinishedAt = &now
		if d.ManifestJSON == nil {
			d.ManifestJSON = map[string]any{}
		}
		d.ManifestJSON["failure_reason"] = reason
		s.deployments[id] = d
		org := ""
		if p, ok := s.projects[d.ProjectID]; ok {
			org = p.OrgID
		}
		out = append(out, StuckRecord{ID: d.ID, ProjectID: d.ProjectID, OrgID: org, Kind: "deployment", PrevState: prev})
	}
	return out, nil
}

func (s *MemoryStore) FailStuckBuildRuns(_ context.Context, cutoff time.Time, reason string) ([]StuckRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []StuckRecord{}
	for id, b := range s.buildRuns {
		if b.Status != "queued" && b.Status != "running" && b.Status != "building" {
			continue
		}
		last := b.CreatedAt
		if b.StartedAt != nil {
			last = *b.StartedAt
		}
		if !last.Before(cutoff) {
			continue
		}
		prev := b.Status
		now := time.Now().UTC()
		b.Status = "failed"
		b.FinishedAt = &now
		if b.ErrorMessage == "" {
			b.ErrorMessage = reason
		}
		s.buildRuns[id] = b
		org := ""
		if p, ok := s.projects[b.ProjectID]; ok {
			org = p.OrgID
		}
		out = append(out, StuckRecord{ID: b.ID, ProjectID: b.ProjectID, OrgID: org, Kind: "build_run", PrevState: prev})
	}
	return out, nil
}
