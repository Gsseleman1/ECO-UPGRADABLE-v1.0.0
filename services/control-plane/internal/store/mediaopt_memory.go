package store

import (
	"context"
	"slices"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) GetImageOptSettings(_ context.Context, projectID string) (domain.ImageOptSettings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if cfg, ok := s.imageOptSettings[projectID]; ok {
		cp := cfg
		cp.AllowedWidths = slices.Clone(cfg.AllowedWidths)
		return cp, nil
	}
	orgID := ""
	if p, ok := s.projects[projectID]; ok {
		orgID = p.OrgID
	}
	return domain.DefaultImageOptSettings(orgID, projectID), nil
}

func (s *MemoryStore) UpsertImageOptSettings(_ context.Context, cfg domain.ImageOptSettings) (domain.ImageOptSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}
	cp := cfg
	cp.AllowedWidths = slices.Clone(cfg.AllowedWidths)
	s.imageOptSettings[cfg.ProjectID] = cp
	return cp, nil
}

func (s *MemoryStore) CreateStorageSignedToken(_ context.Context, tok domain.StorageSignedToken) (domain.StorageSignedToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok.ID == "" {
		tok.ID = NewID("stok")
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	s.storageSignedTokens[tok.TokenHash] = tok
	return tok, nil
}

func (s *MemoryStore) GetStorageSignedTokenByHash(_ context.Context, tokenHash string) (domain.StorageSignedToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tok, ok := s.storageSignedTokens[tokenHash]
	if !ok {
		return domain.StorageSignedToken{}, ErrNotFound
	}
	return tok, nil
}

func (s *MemoryStore) MarkStorageSignedTokenUsed(_ context.Context, tokenID string, usedAt time.Time) (domain.StorageSignedToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, tok := range s.storageSignedTokens {
		if tok.ID == tokenID {
			t := usedAt.UTC()
			tok.UsedAt = &t
			s.storageSignedTokens[h] = tok
			return tok, nil
		}
	}
	return domain.StorageSignedToken{}, ErrNotFound
}

func (s *MemoryStore) ListStorageSignedTokens(_ context.Context, projectID string, limit int) ([]domain.StorageSignedToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.StorageSignedToken, 0)
	for _, tok := range s.storageSignedTokens {
		if tok.ProjectID == projectID {
			out = append(out, tok)
		}
	}
	slices.SortFunc(out, func(a, b domain.StorageSignedToken) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) RecordImageTransformEvent(_ context.Context, ev domain.ImageTransformEvent) (domain.ImageTransformEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.ID == "" {
		ev.ID = NewID("imgev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	s.imageTransformEvents = append(s.imageTransformEvents, ev)
	if len(s.imageTransformEvents) > 5000 {
		s.imageTransformEvents = s.imageTransformEvents[len(s.imageTransformEvents)-5000:]
	}
	return ev, nil
}

func (s *MemoryStore) ListImageTransformEvents(_ context.Context, projectID string, limit int) ([]domain.ImageTransformEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.ImageTransformEvent, 0)
	for i := len(s.imageTransformEvents) - 1; i >= 0; i-- {
		ev := s.imageTransformEvents[i]
		if ev.ProjectID == projectID {
			out = append(out, ev)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *MemoryStore) GetImageTransformSummary(_ context.Context, projectID string) (domain.ImageTransformSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sum := domain.ImageTransformSummary{ProjectID: projectID}
	var totalLatency int64
	for _, ev := range s.imageTransformEvents {
		if ev.ProjectID != projectID {
			continue
		}
		sum.TotalTransforms++
		if ev.CacheStatus == "HIT" {
			sum.CacheHits++
		} else {
			sum.CacheMisses++
		}
		sum.OriginalBytesTotal += ev.OriginalBytes
		sum.TransformedBytesTotal += ev.TransformedBytes
		totalLatency += int64(ev.LatencyMs)
	}
	if sum.TotalTransforms > 0 {
		sum.CacheHitRatePct = float64(sum.CacheHits) * 100.0 / float64(sum.TotalTransforms)
		sum.AvgLatencyMs = float64(totalLatency) / float64(sum.TotalTransforms)
	}
	if sum.OriginalBytesTotal > sum.TransformedBytesTotal {
		sum.BandwidthSavedBytes = sum.OriginalBytesTotal - sum.TransformedBytesTotal
	}
	if sum.OriginalBytesTotal > 0 {
		sum.BandwidthSavedPct = float64(sum.BandwidthSavedBytes) * 100.0 / float64(sum.OriginalBytesTotal)
	}
	return sum, nil
}
