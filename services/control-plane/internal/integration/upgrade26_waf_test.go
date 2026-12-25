package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade26_PostgresEdgeWafAndShieldEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	cfg := config.Config{
		JWTSecret:             "upgrade26-pg-secret",
		EncryptionKey:         "0123456789abcdef0123456789abcdef",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
		APIRateWindow:         time.Minute,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{}))
	defer srv.Close()

	suffix := time.Now().UnixNano()
	regBody, _ := json.Marshal(map[string]string{
		"email":    fmt.Sprintf("u26-%d@popdeploy.dev", suffix),
		"password": "Password123!",
		"name":     "U26 Tester",
	})
	regResp, err := http.Post(srv.URL+"/api/v1/auth/register", "application/json", bytes.NewReader(regBody))
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed: err=%v status=%d", err, regResp.StatusCode)
	}
	var regParsed struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regParsed)
	regResp.Body.Close()
	jwt := regParsed.Token

	doJSON := func(method, path string, body any) (int, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	st, orgOut := doJSON(http.MethodPost, "/api/v1/orgs", map[string]string{
		"name": fmt.Sprintf("U26 Org %d", suffix),
		"slug": fmt.Sprintf("u26-org-%d", suffix),
	})
	if st != http.StatusCreated {
		t.Fatalf("create org status=%d out=%v", st, orgOut)
	}
	orgID := orgOut["id"].(string)

	st, projOut := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects", orgID), map[string]string{
		"name": fmt.Sprintf("U26 Proj %d", suffix),
		"slug": fmt.Sprintf("u26-proj-%d", suffix),
	})
	if st != http.StatusCreated {
		t.Fatalf("create proj status=%d out=%v", st, projOut)
	}
	projID := projOut["id"].(string)

	// 1. Update WAF policy: block country KP, rate limit 3 req / 60s, enable Turnstile
	st, polOut := doJSON(http.MethodPut, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/waf/policy", orgID, projID), map[string]any{
		"enabled":                     true,
		"mode":                        "enforce",
		"rate_limit_requests":         3,
		"rate_limit_window_seconds":   60,
		"turnstile_challenge_enabled": true,
		"block_known_bots":            true,
		"blocked_countries":           []string{"KP"},
		"blocked_ips":                 []string{"203.0.113.0/24"},
		"allowed_ips":                 []string{"203.0.113.10"},
	})
	if st != http.StatusOK {
		t.Fatalf("PUT waf policy status=%d out=%v", st, polOut)
	}

	// 2. Create custom rule blocking /admin prefix
	st, ruleOut := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/waf/rules", orgID, projID), map[string]any{
		"name":        "Block Admin Path",
		"priority":    10,
		"match_field": "path",
		"match_op":    "prefix",
		"match_value": "/admin",
		"action":      "block",
		"enabled":     true,
	})
	if st != http.StatusCreated {
		t.Fatalf("POST waf rule status=%d out=%v", st, ruleOut)
	}
	ruleMap := ruleOut["rule"].(map[string]any)
	ruleID := ruleMap["id"].(string)

	// 3. Public manifest.json returns policy + enabled rule with 15s cache header
	mResp, err := http.Get(fmt.Sprintf("%s/api/v1/waf/%s/manifest.json", srv.URL, projID))
	if err != nil {
		t.Fatalf("GET manifest.json: %v", err)
	}
	mResp.Body.Close()
	if mResp.StatusCode != http.StatusOK {
		t.Fatalf("GET manifest.json status=%d", mResp.StatusCode)
	}
	if cc := mResp.Header.Get("Cache-Control"); cc != "public, max-age=15" {
		t.Fatalf("unexpected Cache-Control: %q", cc)
	}

	// 4. Public /evaluate blocks /admin and records event
	evalBody, _ := json.Marshal(map[string]any{
		"ip":         "198.51.100.55",
		"country":    "TZ",
		"method":     "GET",
		"path":       "/admin/panel",
		"user_agent": "Mozilla/5.0",
	})
	eResp, err := http.Post(fmt.Sprintf("%s/api/v1/waf/%s/evaluate", srv.URL, projID), "application/json", bytes.NewReader(evalBody))
	if err != nil {
		t.Fatalf("POST evaluate: %v", err)
	}
	eResp.Body.Close()
	if eResp.StatusCode != http.StatusOK {
		t.Fatalf("POST evaluate status=%d", eResp.StatusCode)
	}
	if hdr := eResp.Header.Get("X-PopDeploy-WAF-Action"); hdr != "blocked" {
		t.Fatalf("expected X-PopDeploy-WAF-Action=blocked, got %q", hdr)
	}

	// 5. Console summary reflects persisted Postgres event
	st, sumOut := doJSON(http.MethodGet, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/waf/summary", orgID, projID), nil)
	if st != http.StatusOK {
		t.Fatalf("GET summary status=%d", st)
	}
	summary := sumOut["summary"].(map[string]any)
	if int(summary["total_requests"].(float64)) < 1 || int(summary["blocked"].(float64)) < 1 {
		t.Fatalf("expected >=1 blocked request in summary, got %+v", summary)
	}

	// 6. Delete custom rule cleanly
	st, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/waf/rules/%s", orgID, projID, ruleID), nil)
	if st != http.StatusOK {
		t.Fatalf("DELETE rule status=%d", st)
	}
}
