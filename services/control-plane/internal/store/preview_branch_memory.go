package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) CreatePreviewDBBranch(_ context.Context, b domain.PreviewDBBranch) (domain.PreviewDBBranch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.previewDBBranches == nil {
		s.previewDBBranches = make(map[string]domain.PreviewDBBranch)
	}
	now := time.Now().UTC()
	if b.ID == "" {
		b.ID = NewID("prdb")
	}
	if b.ParentBranch == "" {
		b.ParentBranch = "main"
	}
	if b.Provider == "" {
		b.Provider = "postgres_schema"
	}
	if b.Status == "" {
		b.Status = "ready"
	}
	if b.LastDiffSummaryJSON == "" {
		b.LastDiffSummaryJSON = "{}"
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = now
	}
	b.UpdatedAt = now
	s.previewDBBranches[b.ID] = b
	return b, nil
}

func (s *MemoryStore) GetPreviewDBBranch(_ context.Context, projectID, branchID string) (domain.PreviewDBBranch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.previewDBBranches[branchID]
	if !ok || (projectID != "" && b.ProjectID != projectID) {
		return domain.PreviewDBBranch{}, ErrNotFound
	}
	return b, nil
}

func (s *MemoryStore) ListPreviewDBBranches(_ context.Context, projectID string) ([]domain.PreviewDBBranch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.PreviewDBBranch, 0)
	for _, b := range s.previewDBBranches {
		if b.ProjectID == projectID {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (s *MemoryStore) UpdatePreviewDBBranch(_ context.Context, b domain.PreviewDBBranch) (domain.PreviewDBBranch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.previewDBBranches[b.ID]
	if !ok || (b.ProjectID != "" && existing.ProjectID != b.ProjectID) {
		return domain.PreviewDBBranch{}, ErrNotFound
	}
	b.CreatedAt = existing.CreatedAt
	b.UpdatedAt = time.Now().UTC()
	if b.LastDiffSummaryJSON == "" {
		b.LastDiffSummaryJSON = "{}"
	}
	s.previewDBBranches[b.ID] = b
	return b, nil
}

func (s *MemoryStore) AppendPreviewBranchEvent(_ context.Context, ev domain.PreviewBranchEvent) (domain.PreviewBranchEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.previewBranchEvents == nil {
		s.previewBranchEvents = make(map[string][]domain.PreviewBranchEvent)
	}
	if ev.ID == "" {
		ev.ID = NewID("prbe")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	s.previewBranchEvents[ev.BranchID] = append(s.previewBranchEvents[ev.BranchID], ev)
	return ev, nil
}

func (s *MemoryStore) ListPreviewBranchEvents(_ context.Context, projectID, branchID string, limit int) ([]domain.PreviewBranchEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	events := s.previewBranchEvents[branchID]
	out := make([]domain.PreviewBranchEvent, 0, len(events))
	for _, ev := range events {
		if projectID != "" && ev.ProjectID != projectID {
			continue
		}
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
