package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestIntegrationOAuthIdentitiesPostgres verifies migration 026_oauth_identities.sql
// (idempotent re-apply), user_oauth_identities CRUD/upsert, and auth_tokens oauth_exchange purpose.
func TestIntegrationOAuthIdentitiesPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	mig, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", "026_oauth_identities.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// Apply twice to guarantee idempotency
	for i := 0; i < 2; i++ {
		if _, err := conn.Exec(ctx, string(mig)); err != nil {
			t.Fatalf("apply 026_oauth_identities.sql (pass %d): %v", i+1, err)
		}
	}

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()

	// 1. Upsert & fetch OAuth identity
	ident, err := pg.UpsertOAuthIdentity(ctx, domain.OAuthIdentity{
		UserID:         "usr_owner_01",
		Provider:       "github",
		ProviderUserID: "gh_int_99001",
		Email:          "gidion@acmecloud.dev",
		AvatarURL:      "https://avatars.example/gidion.png",
	})
	if err != nil {
		t.Fatalf("upsert oauth identity: %v", err)
	}
	got, err := pg.GetOAuthIdentity(ctx, "github", "gh_int_99001")
	if err != nil || got.ID != ident.ID || got.UserID != "usr_owner_01" {
		t.Fatalf("get oauth identity: got=%+v err=%v", got, err)
	}

	// Upsert updates avatar without duplicating
	updated, err := pg.UpsertOAuthIdentity(ctx, domain.OAuthIdentity{
		UserID:         "usr_owner_01",
		Provider:       "github",
		ProviderUserID: "gh_int_99001",
		Email:          "gidion@acmecloud.dev",
		AvatarURL:      "https://avatars.example/gidion-v2.png",
	})
	if err != nil || updated.ID != ident.ID || updated.AvatarURL != "https://avatars.example/gidion-v2.png" {
		t.Fatalf("upsert update failed: updated=%+v err=%v", updated, err)
	}

	list, err := pg.ListUserOAuthIdentities(ctx, "usr_owner_01")
	if err != nil || len(list) == 0 {
		t.Fatalf("list user oauth identities: %+v err=%v", list, err)
	}

	// 2. Verify auth_tokens accepts purpose = 'oauth_exchange'
	tok, err := pg.CreateAuthToken(ctx, domain.AuthToken{
		UserID:    "usr_owner_01",
		TokenHash: "sha256_oauth_exchange_int_test_hash_" + store.NewID("t"),
		Purpose:   domain.AuthTokenOAuthExchange,
		ExpiresAt: time.Now().UTC().Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("create oauth_exchange auth token: %v", err)
	}
	fetched, err := pg.GetAuthTokenByHash(ctx, tok.TokenHash, domain.AuthTokenOAuthExchange)
	if err != nil || fetched.ID != tok.ID {
		t.Fatalf("get oauth_exchange auth token: %+v err=%v", fetched, err)
	}
	if err := pg.MarkAuthTokenUsed(ctx, tok.ID, time.Now().UTC()); err != nil {
		t.Fatalf("mark oauth_exchange token used: %v", err)
	}
}
