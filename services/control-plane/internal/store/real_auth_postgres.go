package store

import (
	"context"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Milestone 1: Real Auth Tokens ----------

const authTokenCols = `id, user_id, token_hash, purpose, expires_at, used_at, created_at`

func (s *PostgresStore) CreateAuthToken(ctx context.Context, tok domain.AuthToken) (domain.AuthToken, error) {
	if tok.ID == "" {
		tok.ID = NewID("atk")
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO auth_tokens (id, user_id, token_hash, purpose, expires_at, used_at, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		tok.ID, tok.UserID, tok.TokenHash, tok.Purpose, tok.ExpiresAt.UTC(), tok.UsedAt, tok.CreatedAt.UTC(),
	)
	return tok, mapPGError(err)
}

func (s *PostgresStore) GetAuthTokenByHash(ctx context.Context, tokenHash, purpose string) (domain.AuthToken, error) {
	var t domain.AuthToken
	err := s.pool.QueryRow(ctx,
		`SELECT `+authTokenCols+` FROM auth_tokens WHERE token_hash=$1 AND ($2='' OR purpose=$2)`,
		tokenHash, purpose,
	).Scan(&t.ID, &t.UserID, &t.TokenHash, &t.Purpose, &t.ExpiresAt, &t.UsedAt, &t.CreatedAt)
	return t, mapPGError(err)
}

func (s *PostgresStore) MarkAuthTokenUsed(ctx context.Context, tokenID string, usedAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `UPDATE auth_tokens SET used_at=COALESCE(used_at, $2) WHERE id=$1`, tokenID, usedAt.UTC())
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) InvalidateAuthTokens(ctx context.Context, userID, purpose string, usedAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE auth_tokens SET used_at=$3 WHERE user_id=$1 AND purpose=$2 AND used_at IS NULL`,
		userID, purpose, usedAt.UTC())
	return mapPGError(err)
}

const userCols = `id, email, name, avatar_url, COALESCE(password_hash, ''), created_at, email_verified, email_verified_at, sessions_valid_after`

func (s *PostgresStore) MarkUserEmailVerified(ctx context.Context, userID string, verifiedAt time.Time) (domain.User, error) {
	var u domain.User
	err := s.pool.QueryRow(ctx,
		`UPDATE users SET email_verified=TRUE,
		   email_verified_at=CASE WHEN email_verified THEN email_verified_at ELSE $2 END,
		   updated_at=NOW()
		 WHERE id=$1
		 RETURNING `+userCols,
		userID, verifiedAt.UTC(),
	).Scan(&u.ID, &u.Email, &u.Name, &u.AvatarURL, &u.PasswordHash, &u.CreatedAt, &u.EmailVerified, &u.EmailVerifiedAt, &u.SessionsValidAfter)
	u.HasPassword = u.PasswordHash != ""
	return u, mapPGError(err)
}

func (s *PostgresStore) RevokeUserSessions(ctx context.Context, userID string, validAfter time.Time) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET sessions_valid_after=$2, updated_at=NOW() WHERE id=$1`, userID, validAfter.UTC())
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
