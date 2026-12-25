package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade4AuthConfigAndSecurityHeaders(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Case 1: demo login enabled (default) + log mailer
	cfg1 := config.Load()
	cfg1.AuthAllowDemoLogin = true
	cfg1.AuthAllowDemoLoginSet = true
	cfg1.ResendAPIKey = ""
	h1 := server.NewHandler(cfg1, store.NewMemoryStore(), logger)

	rec1 := httptest.NewRecorder()
	h1.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/config: status %d", rec1.Code)
	}
	if rec1.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec1.Header().Get("X-Frame-Options") != "DENY" ||
		rec1.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" ||
		rec1.Header().Get("Permissions-Policy") != "camera=(), microphone=(), geolocation=()" {
		t.Fatalf("missing expected security headers: %v", rec1.Header())
	}
	var ac1 struct {
		DemoLoginEnabled  bool   `json:"demo_login_enabled"`
		SignupEnabled     bool   `json:"signup_enabled"`
		EmailDeliveryMode string `json:"email_delivery_mode"`
	}
	_ = json.Unmarshal(rec1.Body.Bytes(), &ac1)
	if !ac1.DemoLoginEnabled || !ac1.SignupEnabled || ac1.EmailDeliveryMode != "log" {
		t.Fatalf("unexpected auth config (default): %+v", ac1)
	}

	// Case 2: demo login disabled + resend live
	cfg2 := config.Load()
	cfg2.AuthAllowDemoLogin = false
	cfg2.AuthAllowDemoLoginSet = true
	cfg2.ResendAPIKey = "re_test_key_123"
	h2 := server.NewHandler(cfg2, store.NewMemoryStore(), logger)

	rec2 := httptest.NewRecorder()
	h2.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/config (locked): status %d", rec2.Code)
	}
	var ac2 struct {
		DemoLoginEnabled  bool   `json:"demo_login_enabled"`
		EmailDeliveryMode string `json:"email_delivery_mode"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &ac2)
	if ac2.DemoLoginEnabled || ac2.EmailDeliveryMode != "resend_live" {
		t.Fatalf("unexpected auth config (locked): %+v", ac2)
	}
}

func TestUpgrade4SecurityOverviewPolicyAndAlerts(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// 1. Default dev config score vs hardened production config score
	stDev := store.NewMemoryStore()
	cfgDev := config.Load()
	cfgDev.AuthAllowDemoLogin = true
	cfgDev.AuthAllowDemoLoginSet = true
	cfgDev.AllowPrivateNetworkProbes = true
	hDev := server.NewHandler(cfgDev, stDev, logger)
	tokDev := loginAs(t, hDev, "gidion@acmecloud.dev")

	recDev := doHandlerReq(t, hDev, http.MethodGet, "/api/v1/orgs/org_acme_01/security/overview", tokDev, nil)
	if recDev.Code != http.StatusOK {
		t.Fatalf("dev overview: status %d body=%s", recDev.Code, recDev.Body.String())
	}
	var ovDev domain.SecurityOverview
	_ = json.Unmarshal(recDev.Body.Bytes(), &ovDev)

	// Hardened config
	stProd := store.NewMemoryStore()
	cfgProd := config.Load()
	cfgProd.AuthAllowDemoLogin = false
	cfgProd.AuthAllowDemoLoginSet = true
	cfgProd.JWTSecret = "super-strong-production-hmac-secret-at-least-48-chars-long"
	cfgProd.CORSAllowedOrigins = []string{"https://popdeploy.dev"}
	cfgProd.EncryptionKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	cfgProd.ResendAPIKey = "re_live_example"
	hProd := server.NewHandler(cfgProd, stProd, logger)

	// Mint token using same secret (demo login is disabled on hProd so use loginAs with a passwordless? No, create token via Signer or test dev handler for policy/alerts)
	// We can sign up a real user or use a PAT; even simpler, test overview with a temporary handler or register?
	// Let's sign up a user? Wait: new signup creates its own org! Let's check:
	suRec := doHandlerReq(t, hProd, http.MethodPost, "/api/v1/auth/signup", "", map[string]any{
		"name":     "Hardened Admin",
		"email":    "hardened@popdeploy.dev",
		"password": "StrongPassword123!",
		"org_name": "Hardened Org",
	})
	if suRec.Code != http.StatusCreated {
		t.Fatalf("signup on hardened server: status %d body=%s", suRec.Code, suRec.Body.String())
	}
	var suResp struct {
		Token string `json:"token"`
		Org   struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.Unmarshal(suRec.Body.Bytes(), &suResp)

	recProd := doHandlerReq(t, hProd, http.MethodGet, "/api/v1/orgs/"+suResp.Org.ID+"/security/overview", suResp.Token, nil)
	if recProd.Code != http.StatusOK {
		t.Fatalf("prod overview: status %d body=%s", recProd.Code, recProd.Body.String())
	}
	var ovProd domain.SecurityOverview
	_ = json.Unmarshal(recProd.Body.Bytes(), &ovProd)
	if ovProd.Score <= ovDev.Score || ovProd.Score != 100 || ovProd.Grade != "A" {
		t.Fatalf("expected hardened score 100/A > dev score %d/%s, got %d/%s", ovDev.Score, ovDev.Grade, ovProd.Score, ovProd.Grade)
	}

	// 2. Policy GET/PUT + webhook dispatch on Test Alert + Acknowledge
	var webhookHits atomic.Int32
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	// Viewer cannot PUT policy
	tokViewer := loginAs(t, hDev, "auditor@acmecloud.dev")
	recForbid := doHandlerReq(t, hDev, http.MethodPut, "/api/v1/orgs/org_acme_01/security/policy", tokViewer, map[string]any{
		"alert_email": "sec@acmecloud.dev",
	})
	if recForbid.Code != http.StatusForbidden {
		t.Fatalf("viewer PUT policy: want 403, got %d", recForbid.Code)
	}

	// Owner updates policy
	recPut := doHandlerReq(t, hDev, http.MethodPut, "/api/v1/orgs/org_acme_01/security/policy", tokDev, map[string]any{
		"alert_email":              "sec@acmecloud.dev",
		"alert_webhook_url":        whSrv.URL,
		"notify_on_rate_limit":     true,
		"notify_on_auth_failures":  true,
		"notify_on_quota_exceeded": true,
		"require_verified_email":   true,
	})
	if recPut.Code != http.StatusOK {
		t.Fatalf("PUT policy: status %d body=%s", recPut.Code, recPut.Body.String())
	}

	recGet := doHandlerReq(t, hDev, http.MethodGet, "/api/v1/orgs/org_acme_01/security/policy", tokViewer, nil)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET policy: status %d", recGet.Code)
	}
	var gotPol domain.OrgSecurityPolicy
	_ = json.Unmarshal(recGet.Body.Bytes(), &gotPol)
	if gotPol.AlertEmail != "sec@acmecloud.dev" || !gotPol.RequireVerifiedEmail {
		t.Fatalf("unexpected persisted policy: %+v", gotPol)
	}

	// Send Test Alert
	recTest := doHandlerReq(t, hDev, http.MethodPost, "/api/v1/orgs/org_acme_01/security/alerts/test", tokDev, nil)
	if recTest.Code != http.StatusCreated {
		t.Fatalf("POST alerts/test: status %d body=%s", recTest.Code, recTest.Body.String())
	}
	var testResp struct {
		Alert      domain.SecurityAlert `json:"alert"`
		Dispatched struct {
			Email   bool `json:"email"`
			Webhook bool `json:"webhook"`
		} `json:"dispatched"`
	}
	_ = json.Unmarshal(recTest.Body.Bytes(), &testResp)
	if testResp.Alert.ID == "" || !testResp.Dispatched.Email || !testResp.Dispatched.Webhook || webhookHits.Load() != 1 {
		t.Fatalf("unexpected test alert response: %+v hits=%d", testResp, webhookHits.Load())
	}

	// List Alerts
	recList := doHandlerReq(t, hDev, http.MethodGet, "/api/v1/orgs/org_acme_01/security/alerts", tokDev, nil)
	if recList.Code != http.StatusOK {
		t.Fatalf("GET alerts: status %d", recList.Code)
	}
	var listResp struct {
		Alerts              []domain.SecurityAlert `json:"alerts"`
		UnacknowledgedCount int                    `json:"unacknowledged_count"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listResp)
	if len(listResp.Alerts) < 1 || listResp.UnacknowledgedCount < 1 {
		t.Fatalf("expected unacknowledged alert, got %+v", listResp)
	}

	// Acknowledge Alert
	recAck := doHandlerReq(t, hDev, http.MethodPost, "/api/v1/orgs/org_acme_01/security/alerts/"+testResp.Alert.ID+"/ack", tokDev, nil)
	if recAck.Code != http.StatusOK {
		t.Fatalf("POST alerts/ack: status %d body=%s", recAck.Code, recAck.Body.String())
	}
	var acked domain.SecurityAlert
	_ = json.Unmarshal(recAck.Body.Bytes(), &acked)
	if acked.AcknowledgedAt == nil || acked.AcknowledgedBy == "" {
		t.Fatalf("expected acknowledged_at and acknowledged_by, got %+v", acked)
	}
}

func TestUpgrade4AuthRateLimitOnServer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Load()
	cfg.RateLimitEnabled = true
	cfg.RateLimitEnabledSet = true
	cfg.RateLimitAuthPerMin = 2
	h := server.NewHandler(cfg, store.NewMemoryStore(), logger)

	body, _ := json.Marshal(map[string]string{"email": "gidion@acmecloud.dev"})
	for i := 1; i <= 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.55:4444"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i <= 2 && rec.Code != http.StatusOK {
			t.Fatalf("login %d: want 200, got %d", i, rec.Code)
		}
		if i == 3 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("login 3: want 429, got %d", rec.Code)
		}
	}
	// /healthz remains exempt
	reqH := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	reqH.RemoteAddr = "203.0.113.55:4444"
	recH := httptest.NewRecorder()
	h.ServeHTTP(recH, reqH)
	if recH.Code != http.StatusOK {
		t.Fatalf("/healthz should remain exempt, got %d", recH.Code)
	}
}

func doHandlerReq(t *testing.T, h http.Handler, method, path, token string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
