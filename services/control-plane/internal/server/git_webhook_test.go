package server_test

import (
	"context"
	"encoding/json"
	"fmt"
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

func newGitHubWebhookTestServer(t *testing.T, quotaEnabled bool) (*httptest.Server, *store.MemoryStore) {
	t.Helper()
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.EncryptionKey = "upgrade2-test-encryption-key-32bytes!"
	cfg.APIPublicURL = "https://api.popdeploy.dev"
	cfg.CloudflareWorkersSubdomain = "popdeployhq"
	cfg.QuotaEnforcementEnabled = quotaEnabled
	cfg.QuotaEnforcementEnabledSet = true
	cfg.APIRateLimit = 0
	cfg.JobStepDelayMs = 1
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	t.Cleanup(ts.Close)
	return ts, st
}

func TestUpgrade2GitConnectionEncryptionAndRotation(t *testing.T) {
	ts, st := newGitHubWebhookTestServer(t, true)
	devJWT := b7LoginAs(t, ts.URL, "dev@acmecloud.dev")
	viewerJWT := b7LoginAs(t, ts.URL, "auditor@acmecloud.dev")

	// Viewer cannot connect git repo
	resp, _ := b7DoReq(t, http.MethodPut, ts.URL+"/api/v1/projects/prj_edge_01/git", viewerJWT, map[string]any{
		"repo_owner": "popdeploy", "repo_name": "edge-app",
	}, nil)
	if resp.StatusCode != 403 {
		t.Fatalf("viewer PUT /git expected 403, got %d", resp.StatusCode)
	}

	// Developer connects GitHub repo
	resp, raw := b7DoReq(t, http.MethodPut, ts.URL+"/api/v1/projects/prj_edge_01/git", devJWT, map[string]any{
		"provider":                "github",
		"repo_owner":              "popdeployhq",
		"repo_name":               "shop-worker",
		"production_branch":       "main",
		"auto_deploy_enabled":     true,
		"preview_deploys_enabled": true,
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("connect git expected 200, got %d: %s", resp.StatusCode, string(raw))
	}
	var connResp struct {
		Connected     bool   `json:"connected"`
		WebhookURL    string `json:"webhook_url"`
		WebhookSecret string `json:"webhook_secret"`
		Connection    struct {
			ProductionBranch    string `json:"production_branch"`
			WebhookSecretMasked string `json:"webhook_secret_masked"`
		} `json:"connection"`
	}
	_ = json.Unmarshal(raw, &connResp)
	if !connResp.Connected || connResp.WebhookURL != "https://api.popdeploy.dev/api/v1/webhooks/github/prj_edge_01" {
		t.Fatalf("unexpected connect response: %s", string(raw))
	}
	if !strings.HasPrefix(connResp.WebhookSecret, "whsec_") || len(connResp.WebhookSecret) < 40 {
		t.Fatalf("expected 32-byte hex webhook secret, got %q", connResp.WebhookSecret)
	}

	// Verify stored secret is encrypted at rest (does not equal plaintext)
	stored, err := st.GetGitConnection(context.Background(), "prj_edge_01")
	if err != nil {
		t.Fatalf("store GetGitConnection failed: %v", err)
	}
	if stored.WebhookSecret == connResp.WebhookSecret || strings.Contains(stored.WebhookSecret, connResp.WebhookSecret) {
		t.Fatalf("webhook secret must be encrypted at rest, got plaintext")
	}

	// GET never returns plaintext secret, only masked prefix
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/projects/prj_edge_01/git", viewerJWT, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /git expected 200, got %d", resp.StatusCode)
	}
	if strings.Contains(string(raw), connResp.WebhookSecret) {
		t.Fatalf("GET /git leaked plaintext webhook_secret: %s", string(raw))
	}
	if !strings.Contains(string(raw), "webhook_secret_masked") {
		t.Fatalf("GET /git missing webhook_secret_masked: %s", string(raw))
	}

	// Rotate secret returns new plaintext secret once and invalidates old secret
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/git/rotate-secret", devJWT, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("rotate-secret expected 200, got %d: %s", resp.StatusCode, string(raw))
	}
	var rotResp struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	_ = json.Unmarshal(raw, &rotResp)
	if rotResp.WebhookSecret == "" || rotResp.WebhookSecret == connResp.WebhookSecret {
		t.Fatalf("expected new rotated secret, got %q", rotResp.WebhookSecret)
	}

	// Old secret must now be rejected with 401 invalid_webhook_signature
	pingBody := []byte(`{"zen":"Keep it logically awesome."}`)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pingBody, map[string]string{
		"X-GitHub-Event":      "ping",
		"X-Hub-Signature-256": gitint.ComputeSignature(connResp.WebhookSecret, pingBody),
	})
	if resp.StatusCode != 401 || !strings.Contains(string(raw), "invalid_webhook_signature") {
		t.Fatalf("old secret expected 401 invalid_webhook_signature, got %d %s", resp.StatusCode, string(raw))
	}

	// New secret succeeds
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pingBody, map[string]string{
		"X-GitHub-Event":      "ping",
		"X-GitHub-Delivery":   "del-ping-1",
		"X-Hub-Signature-256": gitint.ComputeSignature(rotResp.WebhookSecret, pingBody),
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"event":"ping"`) {
		t.Fatalf("ping with rotated secret expected 200, got %d %s", resp.StatusCode, string(raw))
	}

	// Disconnect repo
	resp, _ = b7DoReq(t, http.MethodDelete, ts.URL+"/api/v1/projects/prj_edge_01/git", devJWT, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("DELETE /git expected 200, got %d", resp.StatusCode)
	}
}

func TestUpgrade2GitHubWebhookPushPreviewsIdempotencyAndTestEndpoint(t *testing.T) {
	ts, _ := newGitHubWebhookTestServer(t, false)
	devJWT := b7LoginAs(t, ts.URL, "dev@acmecloud.dev")

	resp, raw := b7DoReq(t, http.MethodPut, ts.URL+"/api/v1/projects/prj_edge_01/git", devJWT, map[string]any{
		"provider": "github", "repo_owner": "popdeployhq", "repo_name": "edge-commerce",
		"production_branch": "main", "auto_deploy_enabled": true, "preview_deploys_enabled": true,
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("connect git failed: %d %s", resp.StatusCode, string(raw))
	}
	var conn struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	_ = json.Unmarshal(raw, &conn)

	// 1. Missing signature -> 401 invalid_webhook_signature
	pushMain := []byte(`{"ref":"refs/heads/main","after":"1111222233334444555566667777888899990000","head_commit":{"id":"1111222233334444555566667777888899990000","message":"feat: launch v2"},"pusher":{"name":"gidion"}}`)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pushMain, map[string]string{
		"X-GitHub-Event":    "push",
		"X-GitHub-Delivery": "del-main-1",
	})
	if resp.StatusCode != 401 || !strings.Contains(string(raw), "invalid_webhook_signature") {
		t.Fatalf("missing signature expected 401 invalid_webhook_signature, got %d %s", resp.StatusCode, string(raw))
	}

	// 2. Valid push to main -> production deployment
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pushMain, map[string]string{
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "del-main-1",
		"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, pushMain),
	})
	if resp.StatusCode != 201 {
		t.Fatalf("push main expected 201, got %d %s", resp.StatusCode, string(raw))
	}
	var mainOut struct {
		Deployment struct {
			ID            string `json:"id"`
			IsPreview     bool   `json:"is_preview"`
			TriggerSource string `json:"trigger_source"`
			GitBranch     string `json:"git_branch"`
			PreviewURL    string `json:"preview_url"`
		} `json:"deployment"`
	}
	_ = json.Unmarshal(raw, &mainOut)
	if mainOut.Deployment.IsPreview || mainOut.Deployment.TriggerSource != "github_push" || mainOut.Deployment.GitBranch != "main" {
		t.Fatalf("unexpected main deployment: %s", string(raw))
	}

	// 3. Duplicate X-GitHub-Delivery -> 200 duplicate:true (idempotent)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pushMain, map[string]string{
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "del-main-1",
		"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, pushMain),
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"duplicate":true`) {
		t.Fatalf("duplicate delivery expected 200 duplicate:true, got %d %s", resp.StatusCode, string(raw))
	}

	// 4. Push to feature branch -> preview deployment with sanitized branch URL
	pushFeat := []byte(`{"ref":"refs/heads/feat/New_UI","after":"abcdef1234567890abcdef1234567890abcdef12","head_commit":{"id":"abcdef1234567890abcdef1234567890abcdef12","message":"Redesign header"},"pusher":{"name":"gidion"}}`)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pushFeat, map[string]string{
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "del-feat-1",
		"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, pushFeat),
	})
	if resp.StatusCode != 201 {
		t.Fatalf("push feature branch expected 201, got %d %s", resp.StatusCode, string(raw))
	}
	var featOut struct {
		Deployment struct {
			IsPreview     bool   `json:"is_preview"`
			TriggerSource string `json:"trigger_source"`
			PreviewURL    string `json:"preview_url"`
		} `json:"deployment"`
	}
	_ = json.Unmarshal(raw, &featOut)
	if !featOut.Deployment.IsPreview || featOut.Deployment.TriggerSource != "github_preview" || !strings.Contains(featOut.Deployment.PreviewURL, "edge-commerce-api-pr-feat-new-ui.popdeployhq.workers.dev") {
		t.Fatalf("unexpected feature preview deployment: %s", string(raw))
	}

	// 5. Branch deletion ignored
	pushDel := []byte(`{"ref":"refs/heads/feat/old","deleted":true,"after":"0000000000000000000000000000000000000000"}`)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pushDel, map[string]string{
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "del-deleted-1",
		"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, pushDel),
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"status":"ignored"`) {
		t.Fatalf("branch deletion expected 200 ignored, got %d %s", resp.StatusCode, string(raw))
	}

	// 6. Tag push ignored
	pushTag := []byte(`{"ref":"refs/tags/v1.0.0","after":"abcdef1234567890"}`)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/prj_edge_01", "", pushTag, map[string]string{
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "del-tag-1",
		"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, pushTag),
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"status":"ignored"`) {
		t.Fatalf("tag push expected 200 ignored, got %d %s", resp.StatusCode, string(raw))
	}

	// 7. POST /git/test-webhook simulated push
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/git/test-webhook", devJWT, map[string]any{
		"branch": "feat/sim-preview", "commit_message": "Simulated console push",
	}, nil)
	if resp.StatusCode != 201 || !strings.Contains(string(raw), "edge-commerce-api-pr-feat-sim-preview.popdeployhq.workers.dev") {
		t.Fatalf("test-webhook expected 201 preview, got %d %s", resp.StatusCode, string(raw))
	}

	// 8. List deliveries returns all recorded deliveries newest-first
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/projects/prj_edge_01/git/deliveries", devJWT, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list deliveries expected 200, got %d %s", resp.StatusCode, string(raw))
	}
	var delList struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal(raw, &delList)
	if delList.Count < 5 {
		t.Fatalf("expected >= 5 deliveries, got %d: %s", delList.Count, string(raw))
	}
}

func TestUpgrade2GitHubWebhookQuotaEnforcement(t *testing.T) {
	ts, _ := newGitHubWebhookTestServer(t, true)
	// Register a fresh free-plan user + org + project
	resp, raw := b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/auth/register", "", map[string]any{
		"email": "quota-git@popdeploy.dev", "name": "Quota Git", "password": "strong-password-123",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("register failed: %d %s", resp.StatusCode, string(raw))
	}
	var reg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &reg)

	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/orgs", reg.Token, map[string]any{
		"name": "Quota Git Org", "slug": "quota-git-org", "plan": "free",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create org failed: %d %s", resp.StatusCode, string(raw))
	}
	var orgOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &orgOut)
	orgID := orgOut.ID

	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/"+orgID+"/projects", reg.Token, map[string]any{
		"name": "Quota App", "slug": "quota-app", "region": "global-edge",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("create project failed: %d %s", resp.StatusCode, string(raw))
	}
	var proj struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &proj)

	resp, raw = b7DoReq(t, http.MethodPut, ts.URL+"/api/v1/projects/"+proj.ID+"/git", reg.Token, map[string]any{
		"repo_owner": "quota-org", "repo_name": "quota-app", "production_branch": "main",
	}, nil)
	var conn struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	_ = json.Unmarshal(raw, &conn)

	// Free plan allows 20 deployments/day -> first 20 succeed, 21st returns 429 quota_exceeded
	for i := 1; i <= 20; i++ {
		body := []byte(fmt.Sprintf(`{"ref":"refs/heads/main","after":"sha%02d","head_commit":{"id":"sha%02d","message":"push %d"}}`, i, i, i))
		resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/"+proj.ID, "", body, map[string]string{
			"X-GitHub-Event":      "push",
			"X-GitHub-Delivery":   fmt.Sprintf("del-q-%d", i),
			"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, body),
		})
		if resp.StatusCode != 201 {
			t.Fatalf("push %d expected 201, got %d %s", i, resp.StatusCode, string(raw))
		}
	}

	body21 := []byte(`{"ref":"refs/heads/main","after":"sha21","head_commit":{"id":"sha21","message":"push 21"}}`)
	resp, raw = b7DoReq(t, http.MethodPost, ts.URL+"/api/v1/webhooks/github/"+proj.ID, "", body21, map[string]string{
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "del-q-21",
		"X-Hub-Signature-256": gitint.ComputeSignature(conn.WebhookSecret, body21),
	})
	if resp.StatusCode != 429 || !strings.Contains(string(raw), "quota_exceeded") {
		t.Fatalf("21st push expected 429 quota_exceeded, got %d %s", resp.StatusCode, string(raw))
	}

	// Verify delivery log recorded status=quota_exceeded
	resp, raw = b7DoReq(t, http.MethodGet, ts.URL+"/api/v1/projects/"+proj.ID+"/git/deliveries?limit=5", reg.Token, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"status":"quota_exceeded"`) {
		t.Fatalf("expected quota_exceeded delivery in log, got %d %s", resp.StatusCode, string(raw))
	}
}
