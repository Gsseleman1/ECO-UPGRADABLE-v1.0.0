package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) ListProjectAPIKeys(_ context.Context, projectID string) ([]domain.ProjectAPIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.ProjectAPIKey, 0)
	for _, k := range s.projectAPIKeys {
		if k.ProjectID == projectID {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) GetProjectAPIKeyByHash(_ context.Context, projectID, keyHash string) (domain.ProjectAPIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, k := range s.projectAPIKeys {
		if k.ProjectID == projectID && k.KeyHash == keyHash {
			return k, nil
		}
	}
	return domain.ProjectAPIKey{}, ErrNotFound
}

func (s *MemoryStore) CreateProjectAPIKey(_ context.Context, key domain.ProjectAPIKey) (domain.ProjectAPIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key.ID == "" {
		key.ID = NewID("pak")
	}
	if key.CreatedAt.IsZero() {
		key.CreatedAt = time.Now().UTC()
	}
	s.projectAPIKeys[key.ID] = key
	return key, nil
}

func (s *MemoryStore) GetProjectAPIKey(_ context.Context, projectID, keyID string) (domain.ProjectAPIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	k, ok := s.projectAPIKeys[keyID]
	if !ok || k.ProjectID != projectID {
		return domain.ProjectAPIKey{}, ErrNotFound
	}
	return k, nil
}

func (s *MemoryStore) SetProjectAPIKeyExpiry(_ context.Context, projectID, keyID string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.projectAPIKeys[keyID]
	if !ok || k.ProjectID != projectID {
		return ErrNotFound
	}
	t := expiresAt.UTC()
	k.ExpiresAt = &t
	s.projectAPIKeys[keyID] = k
	return nil
}

func (s *MemoryStore) RevokeProjectAPIKey(_ context.Context, projectID, keyID string, revokedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.projectAPIKeys[keyID]
	if !ok || k.ProjectID != projectID {
		return ErrNotFound
	}
	t := revokedAt.UTC()
	k.RevokedAt = &t
	s.projectAPIKeys[keyID] = k
	return nil
}

func (s *MemoryStore) TouchProjectAPIKey(_ context.Context, keyID string, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.projectAPIKeys[keyID]
	if !ok {
		return nil
	}
	t := usedAt.UTC()
	k.LastUsedAt = &t
	s.projectAPIKeys[keyID] = k
	return nil
}

func (s *MemoryStore) ListProjectEndUsers(_ context.Context, projectID string, limit int) ([]domain.ProjectEndUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	out := make([]domain.ProjectEndUser, 0)
	for _, u := range s.projectEndUsers {
		if u.ProjectID == projectID {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) GetProjectEndUserByEmail(_ context.Context, projectID, email string) (domain.ProjectEndUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	norm := strings.ToLower(strings.TrimSpace(email))
	for _, u := range s.projectEndUsers {
		if u.ProjectID == projectID && strings.ToLower(u.Email) == norm {
			return u, nil
		}
	}
	return domain.ProjectEndUser{}, ErrNotFound
}

func (s *MemoryStore) GetProjectEndUser(_ context.Context, projectID, userID string) (domain.ProjectEndUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.projectEndUsers[userID]
	if !ok || u.ProjectID != projectID {
		return domain.ProjectEndUser{}, ErrNotFound
	}
	return u, nil
}

func (s *MemoryStore) CreateProjectEndUser(_ context.Context, user domain.ProjectEndUser) (domain.ProjectEndUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	norm := strings.ToLower(strings.TrimSpace(user.Email))
	for _, existing := range s.projectEndUsers {
		if existing.ProjectID == user.ProjectID && strings.ToLower(existing.Email) == norm {
			return domain.ProjectEndUser{}, ErrConflict
		}
	}
	if user.ID == "" {
		user.ID = NewID("peu")
	}
	user.Email = norm
	if user.Role == "" {
		user.Role = "authenticated"
	}
	if user.Metadata == nil {
		user.Metadata = map[string]any{}
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	s.projectEndUsers[user.ID] = user
	return user, nil
}

func (s *MemoryStore) UpdateProjectEndUser(_ context.Context, user domain.ProjectEndUser) (domain.ProjectEndUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.projectEndUsers[user.ID]
	if !ok || existing.ProjectID != user.ProjectID {
		return domain.ProjectEndUser{}, ErrNotFound
	}
	if user.Metadata == nil {
		user.Metadata = map[string]any{}
	}
	s.projectEndUsers[user.ID] = user
	return user, nil
}

func (s *MemoryStore) DeleteProjectEndUser(_ context.Context, projectID, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.projectEndUsers[userID]
	if !ok || u.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.projectEndUsers, userID)
	return nil
}

func (s *MemoryStore) ListProjectRLSPolicies(_ context.Context, projectID string) ([]domain.ProjectRLSPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.ProjectRLSPolicy, 0)
	for _, p := range s.projectRLSPolicies {
		if p.ProjectID == projectID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) CreateProjectRLSPolicy(_ context.Context, pol domain.ProjectRLSPolicy) (domain.ProjectRLSPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.projectRLSPolicies {
		if existing.ProjectID == pol.ProjectID &&
			existing.SchemaName == pol.SchemaName &&
			existing.TableName == pol.TableName &&
			existing.PolicyName == pol.PolicyName {
			return domain.ProjectRLSPolicy{}, ErrConflict
		}
	}
	if pol.ID == "" {
		pol.ID = NewID("rls")
	}
	if pol.SchemaName == "" {
		pol.SchemaName = "public"
	}
	if len(pol.Roles) == 0 {
		pol.Roles = []string{"authenticated"}
	}
	if pol.CreatedAt.IsZero() {
		pol.CreatedAt = time.Now().UTC()
	}
	s.projectRLSPolicies[pol.ID] = pol
	return pol, nil
}

func (s *MemoryStore) DeleteProjectRLSPolicy(_ context.Context, projectID, policyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projectRLSPolicies[policyID]
	if !ok || p.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.projectRLSPolicies, policyID)
	return nil
}

func (s *MemoryStore) InsertProjectRealtimeEvent(_ context.Context, ev domain.ProjectRealtimeEvent) (domain.ProjectRealtimeEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.realtimeSeq++
	ev.ID = s.realtimeSeq
	if ev.SchemaName == "" {
		ev.SchemaName = "public"
	}
	if ev.Record == nil {
		ev.Record = map[string]any{}
	}
	if ev.OldRecord == nil {
		ev.OldRecord = map[string]any{}
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	list := append(s.projectRealtimeEvents[ev.ProjectID], ev)
	if len(list) > 500 {
		list = list[len(list)-500:]
	}
	s.projectRealtimeEvents[ev.ProjectID] = list
	return ev, nil
}

func (s *MemoryStore) ListProjectRealtimeEvents(_ context.Context, projectID, tableName string, limit int) ([]domain.ProjectRealtimeEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	src := s.projectRealtimeEvents[projectID]
	out := make([]domain.ProjectRealtimeEvent, 0, len(src))
	for i := len(src) - 1; i >= 0; i-- {
		if tableName != "" && src[i].TableName != tableName {
			continue
		}
		out = append(out, src[i])
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
