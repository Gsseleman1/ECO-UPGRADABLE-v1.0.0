package store

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	maps.Copy(out, in)
	return out
}

func (s *MemoryStore) ListReleaseManifests(_ context.Context, projectID, environment string, limit int) ([]domain.ReleaseManifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.ReleaseManifest, 0)
	for _, m := range s.releaseManifests {
		if m.ProjectID != projectID {
			continue
		}
		if environment != "" && m.Environment != environment {
			continue
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b domain.ReleaseManifest) int {
		if a.VersionNumber != b.VersionNumber {
			if b.VersionNumber > a.VersionNumber {
				return 1
			}
			return -1
		}
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) GetReleaseManifest(_ context.Context, projectID, releaseID string) (domain.ReleaseManifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.releaseManifests[releaseID]
	if !ok || (projectID != "" && m.ProjectID != projectID) {
		return domain.ReleaseManifest{}, ErrNotFound
	}
	return m, nil
}

func (s *MemoryStore) GetLiveReleaseManifest(_ context.Context, projectID, environment string) (domain.ReleaseManifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if environment == "" {
		environment = "production"
	}
	var best domain.ReleaseManifest
	found := false
	for _, m := range s.releaseManifests {
		if m.ProjectID == projectID && m.Environment == environment && m.Status == domain.ReleaseStatusLive {
			if !found || m.VersionNumber > best.VersionNumber {
				best = m
				found = true
			}
		}
	}
	if !found {
		return domain.ReleaseManifest{}, ErrNotFound
	}
	return best, nil
}

func (s *MemoryStore) NextReleaseVersion(_ context.Context, projectID, environment string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if environment == "" {
		environment = "production"
	}
	maxV := 0
	for _, m := range s.releaseManifests {
		if m.ProjectID == projectID && m.Environment == environment && m.VersionNumber > maxV {
			maxV = m.VersionNumber
		}
	}
	return maxV + 1, nil
}

func (s *MemoryStore) CreateReleaseManifest(_ context.Context, m domain.ReleaseManifest) (domain.ReleaseManifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.releaseManifests == nil {
		s.releaseManifests = make(map[string]domain.ReleaseManifest)
	}
	if m.ID == "" {
		m.ID = NewID("rel")
	}
	if m.Environment == "" {
		m.Environment = "production"
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if m.VersionNumber <= 0 {
		maxV := 0
		for _, ex := range s.releaseManifests {
			if ex.ProjectID == m.ProjectID && ex.Environment == m.Environment && ex.VersionNumber > maxV {
				maxV = ex.VersionNumber
			}
		}
		m.VersionNumber = maxV + 1
	}
	for _, ex := range s.releaseManifests {
		if ex.ProjectID == m.ProjectID && ex.Environment == m.Environment && ex.VersionNumber == m.VersionNumber {
			return domain.ReleaseManifest{}, ErrConflict
		}
	}
	s.releaseManifests[m.ID] = m
	return m, nil
}

func (s *MemoryStore) UpdateReleaseManifest(_ context.Context, m domain.ReleaseManifest) (domain.ReleaseManifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.releaseManifests[m.ID]; !ok {
		return domain.ReleaseManifest{}, ErrNotFound
	}
	s.releaseManifests[m.ID] = m
	return m, nil
}

func (s *MemoryStore) ListIdempotentOperations(_ context.Context, projectID string, limit int) ([]domain.IdempotentOperation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.IdempotentOperation, 0)
	for _, op := range s.idempotentOps {
		if op.ProjectID != projectID {
			continue
		}
		cp := op
		cp.Checkpoint = cloneAnyMap(op.Checkpoint)
		out = append(out, cp)
	}
	slices.SortFunc(out, func(a, b domain.IdempotentOperation) int {
		if b.UpdatedAt.After(a.UpdatedAt) {
			return 1
		}
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) GetIdempotentOperation(_ context.Context, projectID, opID string) (domain.IdempotentOperation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	op, ok := s.idempotentOps[opID]
	if !ok || (projectID != "" && op.ProjectID != projectID) {
		return domain.IdempotentOperation{}, ErrNotFound
	}
	op.Checkpoint = cloneAnyMap(op.Checkpoint)
	return op, nil
}

func (s *MemoryStore) GetIdempotentOperationByKey(_ context.Context, orgID, idempotencyKey string) (domain.IdempotentOperation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, op := range s.idempotentOps {
		if op.OrgID == orgID && op.IdempotencyKey == idempotencyKey {
			op.Checkpoint = cloneAnyMap(op.Checkpoint)
			return op, nil
		}
	}
	return domain.IdempotentOperation{}, ErrNotFound
}

func (s *MemoryStore) AcquireIdempotentOperation(_ context.Context, op domain.IdempotentOperation, leaseTTL time.Duration) (domain.OperationAcquireResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idempotentOps == nil {
		s.idempotentOps = make(map[string]domain.IdempotentOperation)
	}
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Second
	}
	now := time.Now().UTC()
	exp := now.Add(leaseTTL)

	// 1. Check existing by (org_id, idempotency_key)
	var existing *domain.IdempotentOperation
	for id, cur := range s.idempotentOps {
		if cur.OrgID == op.OrgID && cur.IdempotencyKey == op.IdempotencyKey {
			c := cur
			c.ID = id
			existing = &c
			break
		}
	}

	if existing != nil {
		if existing.State == domain.OperationStateSucceeded {
			res := *existing
			res.Checkpoint = cloneAnyMap(existing.Checkpoint)
			return domain.OperationAcquireResult{Operation: res, Acquired: false, Existing: true}, nil
		}
		if existing.State == domain.OperationStateRunning && existing.LeaseExpiresAt != nil && existing.LeaseExpiresAt.After(now) {
			res := *existing
			res.Checkpoint = cloneAnyMap(existing.Checkpoint)
			return domain.OperationAcquireResult{Operation: res, Acquired: false, Existing: true}, nil
		}
		// Check if another active operation holds resource_key
		for _, cur := range s.idempotentOps {
			if cur.ID != existing.ID && cur.ResourceKey == existing.ResourceKey && cur.State == domain.OperationStateRunning && cur.LeaseExpiresAt != nil && cur.LeaseExpiresAt.After(now) {
				holder := cur
				holder.Checkpoint = cloneAnyMap(cur.Checkpoint)
				return domain.OperationAcquireResult{Operation: holder, Acquired: false, Existing: false, LockedByOther: true}, nil
			}
		}
		// Resume from checkpoint!
		existing.State = domain.OperationStateRunning
		existing.Attempts++
		existing.LeaseOwner = op.LeaseOwner
		existing.LeaseExpiresAt = &exp
		existing.UpdatedAt = now
		s.idempotentOps[existing.ID] = *existing
		res := *existing
		res.Checkpoint = cloneAnyMap(existing.Checkpoint)
		return domain.OperationAcquireResult{Operation: res, Acquired: true, Existing: true}, nil
	}

	// 2. Check resource lock across all operations
	for _, cur := range s.idempotentOps {
		if cur.ResourceKey == op.ResourceKey && cur.State == domain.OperationStateRunning && cur.LeaseExpiresAt != nil && cur.LeaseExpiresAt.After(now) {
			holder := cur
			holder.Checkpoint = cloneAnyMap(cur.Checkpoint)
			return domain.OperationAcquireResult{Operation: holder, Acquired: false, Existing: false, LockedByOther: true}, nil
		}
	}

	// 3. Create new operation with active lease
	if op.ID == "" {
		op.ID = NewID("op")
	}
	op.State = domain.OperationStateRunning
	op.Attempts = 1
	op.Checkpoint = cloneAnyMap(op.Checkpoint)
	op.LeaseExpiresAt = &exp
	op.CreatedAt = now
	op.UpdatedAt = now
	s.idempotentOps[op.ID] = op
	res := op
	res.Checkpoint = cloneAnyMap(op.Checkpoint)
	return domain.OperationAcquireResult{Operation: res, Acquired: true, Existing: false}, nil
}

func (s *MemoryStore) SaveOperationCheckpoint(_ context.Context, opID, leaseOwner, providerRef string, checkpoint map[string]any, leaseTTL time.Duration) (domain.IdempotentOperation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.idempotentOps[opID]
	if !ok {
		return domain.IdempotentOperation{}, ErrNotFound
	}
	if leaseOwner != "" && op.LeaseOwner != "" && op.LeaseOwner != leaseOwner {
		return domain.IdempotentOperation{}, ErrConflict
	}
	now := time.Now().UTC()
	if providerRef != "" {
		op.ProviderRef = providerRef
	}
	if checkpoint != nil {
		op.Checkpoint = cloneAnyMap(checkpoint)
	}
	if leaseTTL > 0 {
		exp := now.Add(leaseTTL)
		op.LeaseExpiresAt = &exp
	}
	op.UpdatedAt = now
	s.idempotentOps[opID] = op
	res := op
	res.Checkpoint = cloneAnyMap(op.Checkpoint)
	return res, nil
}

func (s *MemoryStore) CompleteIdempotentOperation(_ context.Context, opID, leaseOwner, providerRef string, checkpoint map[string]any) (domain.IdempotentOperation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.idempotentOps[opID]
	if !ok {
		return domain.IdempotentOperation{}, ErrNotFound
	}
	if leaseOwner != "" && op.LeaseOwner != "" && op.LeaseOwner != leaseOwner {
		return domain.IdempotentOperation{}, ErrConflict
	}
	now := time.Now().UTC()
	op.State = domain.OperationStateSucceeded
	if providerRef != "" {
		op.ProviderRef = providerRef
	}
	if checkpoint != nil {
		op.Checkpoint = cloneAnyMap(checkpoint)
	}
	op.LeaseExpiresAt = nil
	op.LastError = ""
	op.UpdatedAt = now
	s.idempotentOps[opID] = op
	res := op
	res.Checkpoint = cloneAnyMap(op.Checkpoint)
	return res, nil
}

func (s *MemoryStore) FailIdempotentOperation(_ context.Context, opID, leaseOwner, lastErr string, requiresAttention bool) (domain.IdempotentOperation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.idempotentOps[opID]
	if !ok {
		return domain.IdempotentOperation{}, ErrNotFound
	}
	if leaseOwner != "" && op.LeaseOwner != "" && op.LeaseOwner != leaseOwner {
		return domain.IdempotentOperation{}, ErrConflict
	}
	now := time.Now().UTC()
	if requiresAttention {
		op.State = domain.OperationStateRequiresAttention
	} else {
		op.State = domain.OperationStateFailed
	}
	op.LastError = lastErr
	op.LeaseExpiresAt = nil
	op.UpdatedAt = now
	s.idempotentOps[opID] = op
	res := op
	res.Checkpoint = cloneAnyMap(op.Checkpoint)
	return res, nil
}

func (s *MemoryStore) RevokeProjectToken(_ context.Context, tok domain.ProjectRevokedToken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.projectRevokedTokens == nil {
		s.projectRevokedTokens = make(map[string]domain.ProjectRevokedToken)
	}
	if tok.RevokedAt.IsZero() {
		tok.RevokedAt = time.Now().UTC()
	}
	s.projectRevokedTokens[tok.JTI] = tok
	return nil
}

func (s *MemoryStore) IsProjectTokenRevoked(_ context.Context, projectID, jti string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if jti == "" {
		return false, nil
	}
	tok, ok := s.projectRevokedTokens[jti]
	if !ok {
		return false, nil
	}
	if projectID != "" && tok.ProjectID != projectID {
		return false, nil
	}
	return true, nil
}
