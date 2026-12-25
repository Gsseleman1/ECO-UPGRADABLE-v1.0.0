package store

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func oauthIdentityKey(provider, providerUserID string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + ":" + strings.TrimSpace(providerUserID)
}

func (s *MemoryStore) UpsertOAuthIdentity(_ context.Context, ident domain.OAuthIdentity) (domain.OAuthIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[ident.UserID]; !ok {
		return domain.OAuthIdentity{}, ErrNotFound
	}
	provider := strings.ToLower(strings.TrimSpace(ident.Provider))
	puid := strings.TrimSpace(ident.ProviderUserID)
	if (provider != "github" && provider != "google") || puid == "" {
		return domain.OAuthIdentity{}, errors.New("invalid oauth identity")
	}
	now := time.Now().UTC()
	key := oauthIdentityKey(provider, puid)
	if existing, ok := s.oauthIdentities[key]; ok {
		existing.Email = strings.ToLower(strings.TrimSpace(ident.Email))
		existing.AvatarURL = strings.TrimSpace(ident.AvatarURL)
		existing.UpdatedAt = now
		s.oauthIdentities[key] = existing
		return existing, nil
	}
	if ident.ID == "" {
		ident.ID = NewID("oai")
	}
	ident.Provider = provider
	ident.ProviderUserID = puid
	ident.Email = strings.ToLower(strings.TrimSpace(ident.Email))
	ident.AvatarURL = strings.TrimSpace(ident.AvatarURL)
	if ident.CreatedAt.IsZero() {
		ident.CreatedAt = now
	}
	ident.UpdatedAt = now
	s.oauthIdentities[key] = ident
	return ident, nil
}

func (s *MemoryStore) GetOAuthIdentity(_ context.Context, provider, providerUserID string) (domain.OAuthIdentity, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := oauthIdentityKey(provider, providerUserID)
	ident, ok := s.oauthIdentities[key]
	if !ok {
		return domain.OAuthIdentity{}, ErrNotFound
	}
	return ident, nil
}

func (s *MemoryStore) ListUserOAuthIdentities(_ context.Context, userID string) ([]domain.OAuthIdentity, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.OAuthIdentity{}
	for _, ident := range s.oauthIdentities {
		if ident.UserID == userID {
			out = append(out, ident)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}
