package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/gitint"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestBatch7HardeningGitBackupsPersistAcrossRestart verifies migration 011 tables and columns:
// password auth, Personal Access Tokens, DB backups, Git connections, and PR preview deployments
// survive a full control-plane server restart against Postgres 17.
func TestBatch7HardeningGitBackupsPersistAcrossRestart(t *testing.T) {
	requireIntegration(t)
	st1, dsn := setupPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Load()
	cfg.APIRateLimit = 0

	startSrv := func(st store.Store) *httptest.Server {
		return httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	}

	reqJSON := func(method, url, token string, body any, headers map[string]string) (*http.Response, []byte) {
		var r io.Reader
		if body != nil {
			switch v := body.(type) {
			case []byte:
				r = bytes.NewReader(v)
			default:
				b, _ := json.Marshal(v)
				r = bytes.NewReader(b)
			}
		}
		req, err := http.NewRequest(method, url, r)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	// ---- Boot #1 ----
	ts1 := startSrv(st1)

	// Login as owner
	resp, raw := reqJSON(http.MethodPost, ts1.URL+"/api/v1/auth/login", "", map[string]any{"email": "gidion@acmecloud.dev"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("owner login failed: %d %s", resp.StatusCode, string(raw))
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &loginOut)
	ownerJWT := loginOut.Token

	// 1. Register password user & create PAT for owner
	resp, raw = reqJSON(http.MethodPost, ts1.URL+"/api/v1/auth/register", "", map[string]any{
		"email": "pg_batch7@acmecloud.dev", "name": "PG User", "password": "strong-password-999",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("register failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = reqJSON(http.MethodPost, ts1.URL+"/api/v1/auth/tokens", ownerJWT, map[string]any{
		"name": "pg-restart-pat", "expires_in_days": 30,
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create PAT failed: %d %s", resp.StatusCode, string(raw))
	}
	var patOut struct {
		PlaintextToken string `json:"plaintext_token"`
		Token          struct {
			ID string `json:"id"`
		} `json:"token"`
	}
	_ = json.Unmarshal(raw, &patOut)

	// 2. Create DB backup
	resp, raw = reqJSON(http.MethodPost, ts1.URL+"/api/v1/projects/prj_edge_01/databases/db_primary_01/backups", ownerJWT, map[string]any{
		"label": "pg-persist-snap", "backup_type": "manual",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create backup failed: %d %s", resp.StatusCode, string(raw))
	}

	// 3. Connect Git repo & trigger PR #77 preview
	resp, raw = reqJSON(http.MethodPut, ts1.URL+"/api/v1/projects/prj_edge_01/git", ownerJWT, map[string]any{
		"provider": "github", "repo_owner": "acme", "repo_name": "edge-pg",
		"default_branch": "main", "auto_deploy": true, "pr_previews": true,
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("connect git failed: %d %s", resp.StatusCode, string(raw))
	}
	var gitOut struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	_ = json.Unmarshal(raw, &gitOut)

	prBody := []byte(`{"action":"opened","pr_number":77,"branch":"feat/pg-preview","commit_sha":"77aa88bb","commit_message":"PG preview test"}`)
	resp, raw = reqJSON(http.MethodPost, ts1.URL+"/api/v1/webhooks/git/prj_edge_01", "", prBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": gitint.ComputeSignature(gitOut.WebhookSecret, prBody),
	})
	if resp.StatusCode != 201 {
		t.Fatalf("PR #77 webhook failed: %d %s", resp.StatusCode, string(raw))
	}

	// Tear down Boot #1
	ts1.Close()

	// ---- Boot #2 (fresh PostgresStore + Server) ----
	st2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres: %v", err)
	}
	defer st2.Close()
	ts2 := startSrv(st2)
	defer ts2.Close()

	// Verify password user still requires correct password after restart
	resp, _ = reqJSON(http.MethodPost, ts2.URL+"/api/v1/auth/login", "", map[string]any{
		"email": "pg_batch7@acmecloud.dev", "password": "wrong",
	}, nil)
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401 for wrong password after restart, got %d", resp.StatusCode)
	}
	resp, _ = reqJSON(http.MethodPost, ts2.URL+"/api/v1/auth/login", "", map[string]any{
		"email": "pg_batch7@acmecloud.dev", "password": "strong-password-999",
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 for valid password after restart, got %d", resp.StatusCode)
	}

	// Verify PAT still authenticates after restart
	resp, raw = reqJSON(http.MethodGet, ts2.URL+"/api/v1/auth/me", patOut.PlaintextToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "gidion@acmecloud.dev") {
		t.Fatalf("PAT failed after restart: %d %s", resp.StatusCode, string(raw))
	}

	// Verify DB backup persisted across restart
	resp, raw = reqJSON(http.MethodGet, ts2.URL+"/api/v1/projects/prj_edge_01/databases/db_primary_01/backups", patOut.PlaintextToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "pg-persist-snap") {
		t.Fatalf("backup did not persist across restart: %d %s", resp.StatusCode, string(raw))
	}

	// Verify Git connection and PR #77 preview persisted across restart
	resp, raw = reqJSON(http.MethodGet, ts2.URL+"/api/v1/projects/prj_edge_01/git", patOut.PlaintextToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "edge-pg") {
		t.Fatalf("git connection did not persist across restart: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = reqJSON(http.MethodGet, ts2.URL+"/api/v1/projects/prj_edge_01/previews", patOut.PlaintextToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "pr-77-edge-commerce-api.pages.dev") {
		t.Fatalf("PR #77 preview did not persist across restart: %d %s", resp.StatusCode, string(raw))
	}
}
