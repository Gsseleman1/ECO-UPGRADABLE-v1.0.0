package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Batch 7: Password Auth & Personal Access Tokens ----------

func (s *MemoryStore) CreateUserWithPassword(_ context.Context, email, name, passwordHash string) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	norm := strings.ToLower(strings.TrimSpace(email))
	for _, u := range s.users {
		if strings.ToLower(u.Email) == norm {
			return domain.User{}, ErrConflict
		}
	}
	if strings.TrimSpace(name) == "" {
		name = strings.Split(norm, "@")[0]
	}
	u := domain.User{
		ID:           NewID("usr"),
		Email:        norm,
		Name:         strings.TrimSpace(name),
		PasswordHash: passwordHash,
		HasPassword:  passwordHash != "",
		CreatedAt:    time.Now().UTC(),
	}
	s.users[u.ID] = u
	return u, nil
}

func (s *MemoryStore) UpdateUserPassword(_ context.Context, userID, passwordHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return ErrNotFound
	}
	u.PasswordHash = passwordHash
	u.HasPassword = passwordHash != ""
	s.users[userID] = u
	return nil
}

func (s *MemoryStore) CreateAPIToken(_ context.Context, tok domain.APIToken) (domain.APIToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok.ID == "" {
		tok.ID = NewID("pat")
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	if len(tok.Scopes) == 0 {
		tok.Scopes = []string{"*"}
	}
	for _, existing := range s.apiTokens {
		if existing.TokenHash == tok.TokenHash {
			return domain.APIToken{}, ErrConflict
		}
	}
	s.apiTokens[tok.ID] = tok
	return tok, nil
}

func (s *MemoryStore) ListAPITokens(_ context.Context, userID string) ([]domain.APIToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.APIToken, 0)
	for _, t := range s.apiTokens {
		if t.UserID == userID {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b domain.APIToken) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

func (s *MemoryStore) GetAPITokenByHash(_ context.Context, tokenHash string) (domain.APIToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.apiTokens {
		if t.TokenHash == tokenHash {
			return t, nil
		}
	}
	return domain.APIToken{}, ErrNotFound
}

func (s *MemoryStore) TouchAPIToken(_ context.Context, tokenID string, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.apiTokens[tokenID]
	if !ok {
		return ErrNotFound
	}
	ts := usedAt.UTC()
	t.LastUsedAt = &ts
	s.apiTokens[tokenID] = t
	return nil
}

func (s *MemoryStore) RevokeAPIToken(_ context.Context, userID, tokenID string) (domain.APIToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.apiTokens[tokenID]
	if !ok || t.UserID != userID {
		return domain.APIToken{}, ErrNotFound
	}
	if t.RevokedAt == nil {
		now := time.Now().UTC()
		t.RevokedAt = &now
		s.apiTokens[tokenID] = t
	}
	return t, nil
}

// ---------- Batch 7: Database Backups ----------

func (s *MemoryStore) ListDatabaseBackups(_ context.Context, projectID, dbID string) ([]domain.DatabaseBackup, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.DatabaseBackup, 0)
	for _, b := range s.dbBackups {
		if b.ProjectID == projectID && b.DatabaseID == dbID {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b domain.DatabaseBackup) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

func (s *MemoryStore) GetDatabaseBackup(_ context.Context, projectID, dbID, backupID string) (domain.DatabaseBackup, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.dbBackups[backupID]
	if !ok || b.ProjectID != projectID || b.DatabaseID != dbID {
		return domain.DatabaseBackup{}, ErrNotFound
	}
	return b, nil
}

func (s *MemoryStore) CreateDatabaseBackup(_ context.Context, b domain.DatabaseBackup) (domain.DatabaseBackup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.ID == "" {
		b.ID = NewID("bkp")
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if b.Status == "" {
		b.Status = "completed"
	}
	if b.BackupType == "" {
		b.BackupType = "manual"
	}
	if b.StorageMode == "" {
		b.StorageMode = "stub"
	}
	if b.BackupFormat == "" {
		b.BackupFormat = "logical_sql"
	}
	if b.RetentionDays <= 0 {
		b.RetentionDays = 30
	}
	s.dbBackups[b.ID] = b
	return b, nil
}

func (s *MemoryStore) UpdateDatabaseBackup(_ context.Context, b domain.DatabaseBackup) (domain.DatabaseBackup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.dbBackups[b.ID]; !ok {
		return domain.DatabaseBackup{}, ErrNotFound
	}
	s.dbBackups[b.ID] = b
	return b, nil
}

// ---------- Batch 7: Git Integration & Preview Environments ----------

func maskGitSecretPrefix(sec string) string {
	if len(sec) <= 12 {
		return sec
	}
	return sec[:12] + "…"
}

func (s *MemoryStore) GetGitConnection(_ context.Context, projectID string) (domain.GitConnection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	gc, ok := s.gitConnections[projectID]
	if !ok {
		return domain.GitConnection{}, ErrNotFound
	}
	gc.WebhookSecretPrefix = maskGitSecretPrefix(gc.WebhookSecret)
	return gc, nil
}

func (s *MemoryStore) UpsertGitConnection(_ context.Context, gc domain.GitConnection) (domain.GitConnection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := s.gitConnections[gc.ProjectID]; ok {
		gc.ID = existing.ID
		gc.CreatedAt = existing.CreatedAt
		if gc.WebhookSecret == "" {
			gc.WebhookSecret = existing.WebhookSecret
		}
	} else {
		if gc.ID == "" {
			gc.ID = NewID("git")
		}
		gc.CreatedAt = now
	}
	gc.UpdatedAt = now
	gc.WebhookSecretPrefix = maskGitSecretPrefix(gc.WebhookSecret)
	s.gitConnections[gc.ProjectID] = gc
	return gc, nil
}

func (s *MemoryStore) DeleteGitConnection(_ context.Context, projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.gitConnections[projectID]; !ok {
		return ErrNotFound
	}
	delete(s.gitConnections, projectID)
	return nil
}

func (s *MemoryStore) ListPreviewDeployments(_ context.Context, projectID string) ([]domain.Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Deployment, 0)
	for _, d := range s.deployments {
		if d.ProjectID == projectID && d.IsPreview {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b domain.Deployment) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

func (s *MemoryStore) ArchivePRPreviews(_ context.Context, projectID string, prNumber int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	count := 0
	for id, d := range s.deployments {
		if d.ProjectID == projectID && d.IsPreview && d.PRNumber != nil && *d.PRNumber == prNumber && d.Status != "archived" {
			d.Status = "archived"
			d.ArchivedAt = &now
			s.deployments[id] = d
			count++
		}
	}
	return count, nil
}
