package server_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/middleware"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func newHardenedServer(t *testing.T) (http.Handler, *store.MemoryStore, config.Config) {
	t.Helper()
	st := store.NewMemoryStore()
	cfg := config.Config{
		Env:                       "production",
		JWTSecret:                 "upgrade9-super-strong-hmac-secret-32bytes!",
		CORSAllowedOrigins:        []string{"https://popdeploy.dev", "https://www.popdeploy.dev"},
		AuthAllowDemoLogin:        false,
		AuthAllowDemoLoginSet:     true,
		RateLimitEnabled:          false, // disabled in this test so lockout & SSRF tests don't collide with generic rate limit
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: false,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return server.New(cfg, st, logger, server.Deps{}), st, cfg
}

func reqJSON(t *testing.T, h http.Handler, method, path, token string, body any, extraHeaders ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, kv := range extraHeaders {
		req.Header.Set(kv[0], kv[1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestUpgrade9_SSRFBlockingAcrossAllSinks(t *testing.T) {
	h, st, cfg := newHardenedServer(t)
	signer := identity.NewTokenSigner(cfg.JWTSecret, time.Hour)
	ownerTok, err := signer.Sign("usr_owner_01", "gidion@acmecloud.dev", "Gidion Seleman")
	if err != nil {
		t.Fatal(err)
	}

	// Ensure a target DB exists for migration verify-postgres
	dbs, _ := st.ListDatabases(context.Background(), "prj_edge_01")
	targetDBID := dbs[0].ID

	privatePG := []string{
		"postgres://user:pass@127.0.0.1:5432/postgres",
		"postgresql://user:pass@169.254.169.254:5432/meta",
		"postgres://user:pass@10.0.0.1:5432/internal",
		"postgres://user:pass@[::1]:5432/local",
		"postgres://user:pass@localhost:5432/local",
	}
	for _, u := range privatePG {
		rec := reqJSON(t, h, http.MethodPost, "/api/v1/orgs/org_acme_01/projects/prj_edge_01/migrations/verify-postgres", ownerTok, map[string]any{
			"target_database_id":    targetDBID,
			"source_connection_url": u,
		})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ssrf_blocked") {
			t.Errorf("verify-postgres(%s): want 400 ssrf_blocked, got %d %s", u, rec.Code, rec.Body.String())
		}
	}

	privateHTTP := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://127.0.0.1:8080/internal",
		"http://10.0.0.5/hook",
		"http://[::1]:8080/hook",
		"http://localhost/hook",
	}
	for _, u := range privateHTTP {
		// 1. Project Webhooks
		rec := reqJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", ownerTok, map[string]any{
			"url":    u,
			"events": []string{"deployment.*"},
		})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ssrf_blocked") {
			t.Errorf("webhooks.Create(%s): want 400 ssrf_blocked, got %d %s", u, rec.Code, rec.Body.String())
		}

		// 2. Security Policy Alert Webhook
		recSec := reqJSON(t, h, http.MethodPut, "/api/v1/orgs/org_acme_01/security/policy", ownerTok, map[string]any{
			"alert_webhook_url": u,
		})
		if recSec.Code != http.StatusBadRequest || !strings.Contains(recSec.Body.String(), "ssrf_blocked") {
			t.Errorf("security.UpdatePolicy(%s): want 400 ssrf_blocked, got %d %s", u, recSec.Code, recSec.Body.String())
		}
	}
}

func TestUpgrade9_BruteForceLoginLockoutAndReset(t *testing.T) {
	h, _, _ := newHardenedServer(t)
	// Upgrade 38: lockout now uses trusted-proxy client IP resolution, so forwarding headers are
	// honored only when the immediate peer (httptest default 192.0.2.1) is a trusted proxy.
	t.Setenv("TRUSTED_PROXIES", "192.0.2.0/24")
	middleware.SetTrustedProxies("192.0.2.0/24")
	defer middleware.SetTrustedProxies("")

	// Register a real password-protected user
	recReg := reqJSON(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email":    "lockout-victim@popdeploy.dev",
		"name":     "Lockout Victim",
		"password": "CorrectPassword123!",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", recReg.Code, recReg.Body.String())
	}

	// Send 7 failed attempts (should be 401), then 8th triggers 429 account_temporarily_locked
	for i := 1; i <= 7; i++ {
		rec := reqJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
			"email":    "lockout-victim@popdeploy.dev",
			"password": "WrongPassword!",
		}, [2]string{"X-Forwarded-For", "198.51.100.77"})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: want 401, got %d %s", i, rec.Code, rec.Body.String())
		}
	}

	rec8 := reqJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "lockout-victim@popdeploy.dev",
		"password": "WrongPassword!",
	}, [2]string{"X-Forwarded-For", "198.51.100.77"})
	if rec8.Code != http.StatusTooManyRequests || !strings.Contains(rec8.Body.String(), "account_temporarily_locked") {
		t.Fatalf("attempt 8: want 429 account_temporarily_locked, got %d %s", rec8.Code, rec8.Body.String())
	}
	if rec8.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 lockout")
	}

	// Even correct password from the SAME locked IP is blocked while locked out
	recLocked := reqJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "lockout-victim@popdeploy.dev",
		"password": "CorrectPassword123!",
	}, [2]string{"X-Forwarded-For", "198.51.100.77"})
	if recLocked.Code != http.StatusTooManyRequests {
		t.Fatalf("locked IP with valid password: want 429, got %d", recLocked.Code)
	}

	// Different IP can still log in cleanly with valid password
	recOtherIP := reqJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "lockout-victim@popdeploy.dev",
		"password": "CorrectPassword123!",
	}, [2]string{"X-Forwarded-For", "203.0.113.9"})
	if recOtherIP.Code != http.StatusOK {
		t.Fatalf("different IP valid login: want 200, got %d %s", recOtherIP.Code, recOtherIP.Body.String())
	}
}

func TestUpgrade9_BodySizeLimit_JWTAlgNone_PasswordBounds_IDOR_CORS_Headers(t *testing.T) {
	h, st, cfg := newHardenedServer(t)

	// 1. /healthz service name & security headers (HSTS + CSP + X-Frame-Options)
	recHealth := reqJSON(t, h, http.MethodGet, "/healthz", "", nil)
	if recHealth.Code != http.StatusOK || !strings.Contains(recHealth.Body.String(), "popdeploy-control-plane") {
		t.Fatalf("healthz want popdeploy-control-plane, got %d %s", recHealth.Code, recHealth.Body.String())
	}
	if recHealth.Header().Get("Strict-Transport-Security") == "" {
		t.Errorf("missing Strict-Transport-Security header")
	}
	if recHealth.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("missing Content-Security-Policy header")
	}

	// 2. CORS untrusted origin rejection vs allowed origin
	recEvilCORS := reqJSON(t, h, http.MethodOptions, "/api/v1/auth/login", "", nil, [2]string{"Origin", "https://evil.example"})
	if got := recEvilCORS.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("untrusted origin must not receive Access-Control-Allow-Origin, got %q", got)
	}
	recGoodCORS := reqJSON(t, h, http.MethodOptions, "/api/v1/auth/login", "", nil, [2]string{"Origin", "https://popdeploy.dev"})
	if got := recGoodCORS.Header().Get("Access-Control-Allow-Origin"); got != "https://popdeploy.dev" {
		t.Errorf("allowed origin want https://popdeploy.dev, got %q", got)
	}

	// 3. Request body size limit (>2 MB -> 413 Request Entity Too Large)
	bigPayload := bytes.Repeat([]byte("a"), (2<<20)+1024)
	reqBig := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(bigPayload))
	reqBig.Header.Set("Content-Type", "application/json")
	recBig := httptest.NewRecorder()
	h.ServeHTTP(recBig, reqBig)
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: want 413, got %d %s", recBig.Code, recBig.Body.String())
	}

	// 4. Password > 72 bytes rejected on Register & Login
	longPw := strings.Repeat("A", 73)
	recLongReg := reqJSON(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "longpw@popdeploy.dev", "name": "Long PW", "password": longPw,
	})
	if recLongReg.Code != http.StatusBadRequest {
		t.Fatalf("register >72 byte password: want 400, got %d %s", recLongReg.Code, recLongReg.Body.String())
	}
	recLongLogin := reqJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "longpw@popdeploy.dev", "password": longPw,
	})
	if recLongLogin.Code != http.StatusBadRequest {
		t.Fatalf("login >72 byte password: want 400, got %d %s", recLongLogin.Code, recLongLogin.Body.String())
	}

	// 5. JWT alg:none rejection
	noneHdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	nonePay := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"usr_owner_01","email":"gidion@acmecloud.dev","exp":9999999999}`))
	forgedNone := noneHdr + "." + nonePay + "."
	recAlgNone := reqJSON(t, h, http.MethodGet, "/api/v1/auth/me", forgedNone, nil)
	if recAlgNone.Code != http.StatusUnauthorized {
		t.Fatalf("alg:none JWT: want 401, got %d %s", recAlgNone.Code, recAlgNone.Body.String())
	}

	// 6. Cross-tenant IDOR rejection: outsider in Org B cannot access Org A's project, databases, or migrations
	outsider, err := st.CreateUserWithPassword(context.Background(), "outsider@other.dev", "Outsider", "")
	if err != nil {
		t.Fatal(err)
	}
	otherOrg, err := st.CreateOrg(context.Background(), domain.Organization{Name: "Other Corp", Slug: "other-corp"}, outsider.ID)
	if err != nil {
		t.Fatal(err)
	}
	signer := identity.NewTokenSigner(cfg.JWTSecret, time.Hour)
	outsiderTok, _ := signer.Sign(outsider.ID, outsider.Email, outsider.Name)

	recIDOR1 := reqJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/databases", outsiderTok, nil)
	if recIDOR1.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant project databases: want 403, got %d", recIDOR1.Code)
	}
	recIDOR2 := reqJSON(t, h, http.MethodGet, "/api/v1/orgs/"+otherOrg.ID+"/projects/prj_edge_01/migrations/state", outsiderTok, nil)
	if recIDOR2.Code != http.StatusNotFound && recIDOR2.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant mismatched orgId/projectId migration: want 403/404, got %d", recIDOR2.Code)
	}
}
