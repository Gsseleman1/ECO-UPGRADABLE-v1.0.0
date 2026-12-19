package server_test

import (
	"bytes"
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

func newBatch7TestServer(t *testing.T, rateLimit int) *httptest.Server {
	t.Helper()
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.APIRateLimit = rateLimit
	cfg.JobStepDelayMs = 1
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	t.Cleanup(ts.Close)
	return ts
}

func b7DoReq(t *testing.T, method, url, token string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		switch v := body.(type) {
		case []byte:
			r = bytes.NewReader(v)
		case string:
			r = strings.NewReader(v)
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

func b7LoginAs(t *testing.T, baseURL, email string) string {
	t.Helper()
	resp, raw := b7DoReq(t, http.MethodPost, baseURL+"/api/v1/auth/login", "", map[string]any{"email": email}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("login %s failed: %d %s", email, resp.StatusCode, string(raw))
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &out)
	return out.Token
}

func TestBatch7PasswordAuthAndPATs(t *testing.T) {
	ts := newBatch7TestServer(t, 0)

	// 1. Register password-protected user
	resp, raw := b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/auth/register", "", map[string]any{
		"email": "alice@secure.dev", "name": "Alice Secure", "password": "super-secret-password-123",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("register expected 201, got %d: %s", resp.StatusCode, string(raw))
	}
	// Verify security headers are set
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security headers: %v", resp.Header)
	}

	// Wrong password fails with 401
	resp, _ = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]any{
		"email": "alice@secure.dev", "password": "wrong-password",
	}, nil)
	if resp.StatusCode != 401 {
		t.Fatalf("wrong password expected 401, got %d", resp.StatusCode)
	}

	// Correct password succeeds
	resp, _ = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]any{
		"email": "alice@secure.dev", "password": "super-secret-password-123",
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("correct password expected 200, got %d", resp.StatusCode)
	}

	// 2. Owner demo login + Personal Access Token lifecycle
	ownerJWT := b7LoginAs(t, ts.URL, "gidion@acmecloud.dev")
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/auth/tokens", ownerJWT, map[string]any{
		"name": "ci-pipeline", "expires_in_days": 30,
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create PAT expected 201, got %d: %s", resp.StatusCode, string(raw))
	}
	var patResp struct {
		PlaintextToken string `json:"plaintext_token"`
		Token          struct {
			ID          string `json:"id"`
			TokenPrefix string `json:"token_prefix"`
		} `json:"token"`
	}
	_ = json.Unmarshal(raw, &patResp)
	if !strings.HasPrefix(patResp.PlaintextToken, "eco_pat_") {
		t.Fatalf("unexpected PAT format: %q", patResp.PlaintextToken)
	}

	// Authenticate /api/v1/auth/me using the PAT
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/auth/me", patResp.PlaintextToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "gidion@acmecloud.dev") {
		t.Fatalf("PAT auth /me failed: %d %s", resp.StatusCode, string(raw))
	}

	// Revoke PAT
	resp, _ = b7DoReq(t, http.MethodDelete, ts.URL+"/api/v1/auth/tokens/"+patResp.Token.ID, ownerJWT, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("revoke PAT expected 200, got %d", resp.StatusCode)
	}

	// Revoked PAT must be rejected with 401
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/auth/me", patResp.PlaintextToken, nil, nil)
	if resp.StatusCode != 401 || !strings.Contains(string(raw), "token_revoked") {
		t.Fatalf("revoked PAT expected 401 token_revoked, got %d %s", resp.StatusCode, string(raw))
	}

	// Audit log should contain api_token.created and api_token.revoked
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/orgs/org_acme_01/audit-logs?limit=20", ownerJWT, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "api_token.created") || !strings.Contains(string(raw), "api_token.revoked") {
		t.Fatalf("expected api_token audit logs, got: %s", string(raw))
	}
}

func TestBatch7RateLimiting(t *testing.T) {
	ts := newBatch7TestServer(t, 3)
	for i := 1; i <= 3; i++ {
		resp, _ := b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/upgrades/releases", "", nil, nil)
		if resp.Header.Get("X-RateLimit-Limit") != "3" {
			t.Fatalf("req %d missing X-RateLimit-Limit=3, got %q", i, resp.Header.Get("X-RateLimit-Limit"))
		}
	}
	resp, raw := b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/upgrades/releases", "", nil, nil)
	if resp.StatusCode != 429 || !strings.Contains(string(raw), "rate_limit_exceeded") || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 429 rate_limit_exceeded with Retry-After, got %d %s", resp.StatusCode, string(raw))
	}
	// /healthz should still succeed
	resp, _ = b7DoReq(t, http.MethodGet, ts.URL+"/healthz", "", nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("/healthz should bypass rate limiter, got %d", resp.StatusCode)
	}
}

func TestBatch7NonAdminRevealAuditedAndDBBackups(t *testing.T) {
	ts := newBatch7TestServer(t, 0)
	ownerJWT := b7LoginAs(t, ts.URL, "gidion@acmecloud.dev")
	devJWT := b7LoginAs(t, ts.URL, "dev@acmecloud.dev")

	// Create a secret env var as owner
	resp, raw := b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/env-vars", ownerJWT, map[string]any{
		"key": "STRIPE_SECRET", "value": "sk_live_test_123", "environment": "production", "is_secret": true,
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create env var failed: %d %s", resp.StatusCode, string(raw))
	}
	var ev struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &ev)

	// Developer tries to reveal -> 403 AND audited!
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/env-vars/"+ev.ID+"/reveal", devJWT, nil, nil)
	if resp.StatusCode != 403 {
		t.Fatalf("developer reveal expected 403, got %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/projects/prj_edge_01/audit-logs?action=env_var.reveal_denied", ownerJWT, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "insufficient_role") {
		t.Fatalf("expected env_var.reveal_denied audit with insufficient_role, got: %s", string(raw))
	}

	// Database backup + list + restore
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/databases/db_primary_01/backups", ownerJWT, map[string]any{
		"label": "pre-release-backup", "backup_type": "pre_upgrade",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create backup expected 201, got %d %s", resp.StatusCode, string(raw))
	}
	var bkpResp struct {
		Backup struct {
			ID     string `json:"id"`
			WALLSN string `json:"wal_lsn"`
		} `json:"backup"`
	}
	_ = json.Unmarshal(raw, &bkpResp)
	if bkpResp.Backup.ID == "" || bkpResp.Backup.WALLSN == "" {
		t.Fatalf("unexpected backup response: %s", string(raw))
	}

	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/databases/db_primary_01/backups/"+bkpResp.Backup.ID+"/restore", ownerJWT, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"restored":true`) {
		t.Fatalf("restore backup expected 200, got %d %s", resp.StatusCode, string(raw))
	}
}

func TestBatch7GitIntegrationAndPRPreviews(t *testing.T) {
	ts := newBatch7TestServer(t, 0)
	ownerJWT := b7LoginAs(t, ts.URL, "gidion@acmecloud.dev")

	// Connect Git repo
	resp, raw := b7DoReq(t, http.MethodPut, ts.URL+"/api/v1/projects/prj_edge_01/git", ownerJWT, map[string]any{
		"provider": "github", "repo_owner": "acme-cloud", "repo_name": "edge-commerce",
		"default_branch": "main", "auto_deploy": true, "pr_previews": true,
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("connect git expected 200, got %d %s", resp.StatusCode, string(raw))
	}
	var connResp struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	_ = json.Unmarshal(raw, &connResp)
	if !strings.HasPrefix(connResp.WebhookSecret, "whsec_git_") {
		t.Fatalf("expected generated webhook secret, got %s", string(raw))
	}

	// Reject bad HMAC signature with 401
	prOpenBody := []byte(`{"action":"opened","pr_number":42,"branch":"feat/checkout","commit_sha":"abc1234","commit_message":"Add M-Pesa checkout"}`)
	resp, _ = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/git/prj_edge_01", "", prOpenBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": "sha256=deadbeef",
	})
	if resp.StatusCode != 401 {
		t.Fatalf("bad HMAC expected 401, got %d", resp.StatusCode)
	}

	// Valid HMAC pull_request opened creates PR #42 preview
	sigOpen := gitint.ComputeSignature(connResp.WebhookSecret, prOpenBody)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/git/prj_edge_01", "", prOpenBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": sigOpen,
	})
	if resp.StatusCode != 201 || !strings.Contains(string(raw), "https://pr-42-edge-commerce-api.pages.dev") {
		t.Fatalf("PR opened expected 201 preview URL, got %d %s", resp.StatusCode, string(raw))
	}

	// List previews shows 1 active
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/projects/prj_edge_01/previews", ownerJWT, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"active_count":1`) {
		t.Fatalf("expected active_count=1, got %d %s", resp.StatusCode, string(raw))
	}

	// Valid HMAC pull_request closed archives PR #42 preview
	prCloseBody := []byte(`{"action":"closed","pr_number":42}`)
	sigClose := gitint.ComputeSignature(connResp.WebhookSecret, prCloseBody)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/git/prj_edge_01", "", prCloseBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": sigClose,
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"archived_count":1`) {
		t.Fatalf("PR closed expected archived_count=1, got %d %s", resp.StatusCode, string(raw))
	}

	// List previews shows 0 active, 1 archived
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/projects/prj_edge_01/previews", ownerJWT, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"archived_count":1`) || !strings.Contains(string(raw), `"active_count":0`) {
		t.Fatalf("expected archived_count=1 active_count=0, got %d %s", resp.StatusCode, string(raw))
	}

	// Valid HMAC push to main triggers production deployment
	pushBody := []byte(`{"ref":"refs/heads/main","after":"99887766","commit_message":"Release v2"}`)
	sigPush := gitint.ComputeSignature(connResp.WebhookSecret, pushBody)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/git/prj_edge_01", "", pushBody, map[string]string{
		"X-GitHub-Event":      "push",
		"X-Hub-Signature-256": sigPush,
	})
	if resp.StatusCode != 201 || !strings.Contains(string(raw), `"action":"deployed"`) {
		t.Fatalf("push expected 201 deployed, got %d %s", resp.StatusCode, string(raw))
	}

	// Disconnect Git repo
	resp, _ = b7DoReq(t, http.MethodDelete, ts.URL+"/api/v1/projects/prj_edge_01/git", ownerJWT, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("disconnect git expected 200, got %d", resp.StatusCode)
	}
}
