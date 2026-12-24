package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Milestone 1: Real Auth Tokens ----------

func (s *MemoryStore) CreateAuthToken(_ context.Context, tok domain.AuthToken) (domain.AuthToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[tok.UserID]; !ok {
		return domain.AuthToken{}, ErrNotFound
	}
	for _, existing := range s.authTokens {
		if existing.TokenHash == tok.TokenHash {
			return domain.AuthToken{}, ErrConflict
		}
	}
	if tok.ID == "" {
		tok.ID = NewID("atk")
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	s.authTokens[tok.ID] = tok
	return tok, nil
}

func (s *MemoryStore) GetAuthTokenByHash(_ context.Context, tokenHash, purpose string) (domain.AuthToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.authTokens {
		if t.TokenHash == tokenHash && (purpose == "" || t.Purpose == purpose) {
			return t, nil
		}
	}
	return domain.AuthToken{}, ErrNotFound
}

func (s *MemoryStore) MarkAuthTokenUsed(_ context.Context, tokenID string, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.authTokens[tokenID]
	if !ok {
		return ErrNotFound
	}
	if t.UsedAt == nil {
		u := usedAt.UTC()
		t.UsedAt = &u
		s.authTokens[tokenID] = t
	}
	return nil
}

func (s *MemoryStore) InvalidateAuthTokens(_ context.Context, userID, purpose string, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, t := range s.authTokens {
		if t.UserID == userID && t.Purpose == purpose && t.UsedAt == nil {
			u := usedAt.UTC()
			t.UsedAt = &u
			s.authTokens[id] = t
		}
	}
	return nil
}

func (s *MemoryStore) MarkUserEmailVerified(_ context.Context, userID string, verifiedAt time.Time) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return domain.User{}, ErrNotFound
	}
	if !u.EmailVerified {
		v := verifiedAt.UTC()
		u.EmailVerified = true
		u.EmailVerifiedAt = &v
		s.users[userID] = u
	}
	u.HasPassword = u.PasswordHash != ""
	return u, nil
}

func (s *MemoryStore) RevokeUserSessions(_ context.Context, userID string, validAfter time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return ErrNotFound
	}
	v := validAfter.UTC()
	u.SessionsValidAfter = &v
	s.users[userID] = u
	return nil
}
