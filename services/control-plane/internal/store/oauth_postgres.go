package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const oauthIdentityCols = `id, user_id, provider, provider_user_id, email, avatar_url, created_at, updated_at`

func (s *PostgresStore) UpsertOAuthIdentity(ctx context.Context, ident domain.OAuthIdentity) (domain.OAuthIdentity, error) {
	provider := strings.ToLower(strings.TrimSpace(ident.Provider))
	puid := strings.TrimSpace(ident.ProviderUserID)
	if (provider != "github" && provider != "google") || puid == "" {
		return domain.OAuthIdentity{}, errors.New("invalid oauth identity")
	}
	now := time.Now().UTC()
	if ident.ID == "" {
		ident.ID = NewID("oai")
	}
	if ident.CreatedAt.IsZero() {
		ident.CreatedAt = now
	}
	var out domain.OAuthIdentity
	err := s.pool.QueryRow(ctx,
		`INSERT INTO user_oauth_identities (id, user_id, provider, provider_user_id, email, avatar_url, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 ON CONFLICT (provider, provider_user_id) DO UPDATE
		   SET email = EXCLUDED.email,
		       avatar_url = EXCLUDED.avatar_url,
		       updated_at = EXCLUDED.updated_at
		 RETURNING `+oauthIdentityCols,
		ident.ID,
		ident.UserID,
		provider,
		puid,
		strings.ToLower(strings.TrimSpace(ident.Email)),
		strings.TrimSpace(ident.AvatarURL),
		ident.CreatedAt.UTC(),
		now,
	).Scan(&out.ID, &out.UserID, &out.Provider, &out.ProviderUserID, &out.Email, &out.AvatarURL, &out.CreatedAt, &out.UpdatedAt)
	return out, mapPGError(err)
}

func (s *PostgresStore) GetOAuthIdentity(ctx context.Context, provider, providerUserID string) (domain.OAuthIdentity, error) {
	var out domain.OAuthIdentity
	err := s.pool.QueryRow(ctx,
		`SELECT `+oauthIdentityCols+` FROM user_oauth_identities WHERE provider=$1 AND provider_user_id=$2`,
		strings.ToLower(strings.TrimSpace(provider)),
		strings.TrimSpace(providerUserID),
	).Scan(&out.ID, &out.UserID, &out.Provider, &out.ProviderUserID, &out.Email, &out.AvatarURL, &out.CreatedAt, &out.UpdatedAt)
	return out, mapPGError(err)
}

func (s *PostgresStore) ListUserOAuthIdentities(ctx context.Context, userID string) ([]domain.OAuthIdentity, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+oauthIdentityCols+` FROM user_oauth_identities WHERE user_id=$1 ORDER BY created_at ASC`,
		userID,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := []domain.OAuthIdentity{}
	for rows.Next() {
		var ident domain.OAuthIdentity
		if err := rows.Scan(&ident.ID, &ident.UserID, &ident.Provider, &ident.ProviderUserID, &ident.Email, &ident.AvatarURL, &ident.CreatedAt, &ident.UpdatedAt); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, ident)
	}
	return out, mapPGError(rows.Err())
}
