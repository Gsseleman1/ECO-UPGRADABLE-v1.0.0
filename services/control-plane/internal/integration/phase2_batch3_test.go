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
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/payments"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestPhase2Batch3PaymentsSSOMFAAndPATScopesPersistAcrossRestart verifies migration 015:
//  1. Checkout session creation + HMAC-SHA256 payment webhook invoice settlement persists across restart.
//  2. TOTP MFA enrollment & verification (encrypted secret + recovery hashes) persists across restart.
//  3. Per-Org OIDC SSO configuration + public authorize stub persists across restart.
//  4. Scoped PAT enforcement (read:projects allowed on GET, rejected 403 insufficient_token_scope on POST) persists across restart.
func TestPhase2Batch3PaymentsSSOMFAAndPATScopesPersistAcrossRestart(t *testing.T) {
	requireIntegration(t)
	st1, dsn := setupPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	cfg := config.Load()
	cfg.APIRateLimit = 0
	cfg.PaymentMode = "stub"
	cfg.PaymentWebhookSecret = "whsec_int_p2b3_secret"
	cfg.EncryptionKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	srv1 := httptest.NewServer(server.New(cfg, st1, logger, server.Deps{}))

	doJSON := func(baseURL, method, path, tok string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, baseURL+path, r)
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}

	// Login as owner
	code, raw := doJSON(srv1.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	if code != http.StatusOK {
		t.Fatalf("login failed (%d): %s", code, string(raw))
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &loginOut)
	tok := loginOut.Token

	// 1. Generate invoice -> create checkout -> settle via HMAC webhook
	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/orgs/org_acme_01/billing/invoices/generate", tok, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("generate invoice failed (%d): %s", code, string(raw))
	}
	var inv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &inv)

	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/orgs/org_acme_01/billing/checkout", tok, map[string]any{"invoice_id": inv.ID})
	if code != http.StatusCreated {
		t.Fatalf("create checkout failed (%d): %s", code, string(raw))
	}
	var chkOut struct {
		Session struct {
			ID                string `json:"id"`
			ExternalSessionID string `json:"external_session_id"`
		} `json:"session"`
	}
	_ = json.Unmarshal(raw, &chkOut)

	// Invalid webhook signature -> 401
	whPayload, _ := json.Marshal(map[string]any{
		"id":   "evt_int_01",
		"type": "checkout.session.completed",
		"data": map[string]any{"external_session_id": chkOut.Session.ExternalSessionID},
	})
	badReq, _ := http.NewRequest(http.MethodPost, srv1.URL+"/api/v1/webhooks/payments", bytes.NewReader(whPayload))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("X-Eco-Payment-Signature", "sha256=invalid")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid signature, got %d", badResp.StatusCode)
	}

	// Valid HMAC webhook -> 200 and settles invoice to paid
	goodReq, _ := http.NewRequest(http.MethodPost, srv1.URL+"/api/v1/webhooks/payments", bytes.NewReader(whPayload))
	goodReq.Header.Set("Content-Type", "application/json")
	goodReq.Header.Set("X-Eco-Payment-Signature", payments.SignPayload(cfg.PaymentWebhookSecret, whPayload))
	goodResp, err := http.DefaultClient.Do(goodReq)
	if err != nil {
		t.Fatal(err)
	}
	goodResp.Body.Close()
	if goodResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid payment webhook, got %d", goodResp.StatusCode)
	}

	// 2. Enroll & verify TOTP MFA
	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/auth/mfa/enroll", tok, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("mfa enroll failed (%d): %s", code, string(raw))
	}
	var mfaEnroll struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(raw, &mfaEnroll)
	totpCode, err := identity.GenerateTOTP(mfaEnroll.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/auth/mfa/verify", tok, map[string]any{"code": totpCode})
	if code != http.StatusOK {
		t.Fatalf("mfa verify failed (%d): %s", code, string(raw))
	}

	// 3. Configure Org SSO
	code, raw = doJSON(srv1.URL, http.MethodPut, "/api/v1/orgs/org_acme_01/sso", tok, map[string]any{
		"provider":      "oidc",
		"issuer_url":    "https://sso.acmecloud.dev",
		"client_id":     "eco-int-oidc",
		"client_secret": "int-secret-xyz",
		"sso_domains":   []string{"acmecloud.dev"},
		"enforced":      false,
		"enabled":       true,
	})
	if code != http.StatusOK {
		t.Fatalf("put org sso failed (%d): %s", code, string(raw))
	}

	// 4. Create scoped PAT (read:projects)
	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/auth/tokens", tok, map[string]any{
		"name":   "int-readonly-pat",
		"scopes": []string{"read:projects"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create scoped PAT failed (%d): %s", code, string(raw))
	}
	var patOut struct {
		PlaintextToken string `json:"plaintext_token"`
	}
	_ = json.Unmarshal(raw, &patOut)

	// --- Restart control plane against the same Postgres DB ---
	srv1.Close()
	st1.Close()

	st2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres after restart: %v", err)
	}
	defer st2.Close()
	srv2 := httptest.NewServer(server.New(cfg, st2, logger, server.Deps{}))
	defer srv2.Close()

	// Verify checkout session & invoice settled status persisted
	code, raw = doJSON(srv2.URL, http.MethodGet, "/api/v1/orgs/org_acme_01/billing/checkout/"+chkOut.Session.ID, tok, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"status":"completed"`) {
		t.Fatalf("checkout session did not persist completed across restart (%d): %s", code, string(raw))
	}
	code, raw = doJSON(srv2.URL, http.MethodGet, "/api/v1/orgs/org_acme_01/billing/invoices", tok, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"status":"paid"`) {
		t.Fatalf("paid invoice did not persist across restart (%d): %s", code, string(raw))
	}

	// Verify MFA enabled persisted
	code, raw = doJSON(srv2.URL, http.MethodGet, "/api/v1/auth/mfa/status", tok, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"enabled":true`) {
		t.Fatalf("MFA enabled did not persist across restart (%d): %s", code, string(raw))
	}

	// Verify Org SSO persisted and authorize stub works
	code, raw = doJSON(srv2.URL, http.MethodPost, "/api/v1/auth/sso/authorize", "", map[string]any{"email": "gidion@acmecloud.dev"})
	if code != http.StatusOK || !strings.Contains(string(raw), "https://sso.acmecloud.dev/authorize?") {
		t.Fatalf("SSO authorize did not persist across restart (%d): %s", code, string(raw))
	}

	// Verify scoped PAT still allows GET projects and rejects POST deployments with 403 insufficient_token_scope
	code, raw = doJSON(srv2.URL, http.MethodGet, "/api/v1/orgs/org_acme_01/projects", patOut.PlaintextToken, nil)
	if code != http.StatusOK {
		t.Fatalf("scoped PAT GET projects failed after restart (%d): %s", code, string(raw))
	}
	code, raw = doJSON(srv2.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", patOut.PlaintextToken, map[string]any{
		"target": "cloudflare-workers",
		"branch": "main",
	})
	if code != http.StatusForbidden || !strings.Contains(string(raw), "insufficient_token_scope") {
		t.Fatalf("scoped PAT POST deployments should be 403 insufficient_token_scope after restart (%d): %s", code, string(raw))
	}
}
