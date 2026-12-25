package waf

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/store"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func TestWafEngineCIDRBlockAndAllowOverride(t *testing.T) {
	eng := NewEngine(nil)
	policy := domain.DefaultWafPolicy("org_1", "proj_1")
	policy.BlockedIPs = []string{"203.0.113.0/24"}
	policy.AllowedIPs = []string{"203.0.113.42"}

	blocked := eng.Evaluate(context.Background(), policy, nil, EvalRequest{
		ClientIP: "203.0.113.99", Country: "US", Method: "GET", Path: "/api/users",
	})
	if blocked.Action != "blocked" || blocked.StatusCode != 403 || blocked.RuleName != "ip-blocklist" {
		t.Fatalf("expected CIDR block, got %+v", blocked)
	}

	allowed := eng.Evaluate(context.Background(), policy, nil, EvalRequest{
		ClientIP: "203.0.113.42", Country: "US", Method: "GET", Path: "/api/users",
	})
	if allowed.Action != "allowed" || allowed.StatusCode != 200 || allowed.RuleName != "ip-allowlist" {
		t.Fatalf("expected allowlist override, got %+v", allowed)
	}
}

func TestWafEngineGeoCountryBlock(t *testing.T) {
	eng := NewEngine(nil)
	policy := domain.DefaultWafPolicy("org_1", "proj_1")
	policy.BlockedCountries = []string{"KP", "IR"}

	dec := eng.Evaluate(context.Background(), policy, nil, EvalRequest{
		ClientIP: "198.51.100.10", Country: "kp", Method: "GET", Path: "/",
	})
	if dec.Action != "blocked" || dec.StatusCode != 403 || dec.RuleName != "geo-shield" {
		t.Fatalf("expected geo block, got %+v", dec)
	}
}

func TestWafEngineBotShieldAndTurnstileChallenge(t *testing.T) {
	eng := NewEngine(nil)
	policy := domain.DefaultWafPolicy("org_1", "proj_1")
	policy.BlockKnownBots = true
	policy.TurnstileChallengeEnabled = false

	blocked := eng.Evaluate(context.Background(), policy, nil, EvalRequest{
		ClientIP: "198.51.100.20", Country: "TZ", Method: "GET", Path: "/login", UserAgent: "sqlmap/1.7",
	})
	if blocked.Action != "blocked" || blocked.RuleName != "bot-shield" {
		t.Fatalf("expected bot-shield block, got %+v", blocked)
	}

	policy.TurnstileChallengeEnabled = true
	challenged := eng.Evaluate(context.Background(), policy, nil, EvalRequest{
		ClientIP: "198.51.100.20", Country: "TZ", Method: "GET", Path: "/login", UserAgent: "python-requests/2.31.0",
	})
	if challenged.Action != "challenged" || challenged.Challenge == nil || challenged.Challenge.Provider != "cloudflare-turnstile" {
		t.Fatalf("expected Turnstile challenge, got %+v", challenged)
	}
}

func TestWafEngineCustomRulesPriorityRegexAndPrefix(t *testing.T) {
	eng := NewEngine(nil)
	policy := domain.DefaultWafPolicy("org_1", "proj_1")
	rules := []domain.WafRule{
		{
			ID: "r_low", ProjectID: "proj_1", Name: "Block All Admin",
			Priority: 50, MatchField: "path", MatchOp: "prefix", MatchValue: "/admin",
			Action: "block", Enabled: true, CreatedAt: time.Now(),
		},
		{
			ID: "r_high", ProjectID: "proj_1", Name: "Allow Health Regex",
			Priority: 10, MatchField: "path", MatchOp: "regex", MatchValue: `^/admin/health$`,
			Action: "allow", Enabled: true, CreatedAt: time.Now(),
		},
	}

	allowHealth := eng.Evaluate(context.Background(), policy, rules, EvalRequest{
		ClientIP: "198.51.100.30", Country: "TZ", Method: "GET", Path: "/admin/health",
	})
	if allowHealth.Action != "allowed" || allowHealth.RuleID != "r_high" {
		t.Fatalf("expected high-priority regex allow, got %+v", allowHealth)
	}

	blockAdmin := eng.Evaluate(context.Background(), policy, rules, EvalRequest{
		ClientIP: "198.51.100.30", Country: "TZ", Method: "GET", Path: "/admin/secrets",
	})
	if blockAdmin.Action != "blocked" || blockAdmin.RuleID != "r_low" {
		t.Fatalf("expected prefix block, got %+v", blockAdmin)
	}
}

func TestWafEngineSlidingWindowRateLimitAndMonitorMode(t *testing.T) {
	lim := NewSlidingWindowLimiter(nil)
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	lim.nowFn = func() time.Time { return now }

	eng := NewEngine(lim)
	policy := domain.DefaultWafPolicy("org_1", "proj_1")
	policy.RateLimitRequests = 3
	policy.RateLimitWindowSeconds = 60

	req := EvalRequest{ClientIP: "198.51.100.77", Country: "TZ", Method: "GET", Path: "/api/items", UserAgent: "Mozilla/5.0"}
	for i := 0; i < 3; i++ {
		d := eng.Evaluate(context.Background(), policy, nil, req)
		if d.Action != "allowed" || d.StatusCode != 200 {
			t.Fatalf("hit %d expected allowed, got %+v", i+1, d)
		}
	}
	rl := eng.Evaluate(context.Background(), policy, nil, req)
	if rl.Action != "rate_limited" || rl.StatusCode != 429 || rl.RateLimit.Remaining != 0 {
		t.Fatalf("4th hit expected 429 rate_limited, got %+v", rl)
	}

	// Monitor mode downgrades blocking verdicts to logged (200) with would_have_action
	policy.Mode = "monitor"
	mon := eng.Evaluate(context.Background(), policy, nil, req)
	if mon.Action != "logged" || mon.StatusCode != 200 || mon.WouldHaveAction != "rate_limited" {
		t.Fatalf("expected monitor mode logged with would_have_action=rate_limited, got %+v", mon)
	}

	// Advance clock past sliding window -> allowed again
	now = now.Add(61 * time.Second)
	policy.Mode = "enforce"
	after := eng.Evaluate(context.Background(), policy, nil, req)
	if after.Action != "allowed" || after.StatusCode != 200 {
		t.Fatalf("expected allowed after sliding window expires, got %+v", after)
	}
}

// TestUpgrade27_WafManifestCacheMissHit304AndInvalidation verifies the 15s write-invalidated WAF manifest cache.
func TestUpgrade27_WafManifestCacheMissHit304AndInvalidation(t *testing.T) {
	st := store.NewMemoryStore()
	const projectID = "prj_u27_waf"
	h := &Handler{Store: st, Engine: NewEngine(nil)} // zero-value cache must lazy-initialize
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/waf/{projectId}/manifest.json", h.PublicManifestJSON)
	mux.HandleFunc("PUT /api/v1/orgs/{orgId}/projects/{projectId}/waf/policy", h.ConsoleUpdatePolicy)
	mux.HandleFunc("POST /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules", h.ConsoleCreateRule)
	mux.HandleFunc("PATCH /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules/{ruleId}", h.ConsoleUpdateRule)
	mux.HandleFunc("DELETE /api/v1/orgs/{orgId}/projects/{projectId}/waf/rules/{ruleId}", h.ConsoleDeleteRule)

	get := func(inm string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/waf/"+projectID+"/manifest.json", nil)
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	mutate := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	expect := func(step string, rec *httptest.ResponseRecorder, status int, cache string) {
		t.Helper()
		if rec.Code != status || rec.Header().Get("X-PopDeploy-Manifest-Cache") != cache {
			t.Fatalf("%s: status=%d cache=%q, want status=%d cache=%q body=%s", step, rec.Code, rec.Header().Get("X-PopDeploy-Manifest-Cache"), status, cache, rec.Body.String())
		}
		if rec.Header().Get("ETag") == "" || rec.Header().Get("Cache-Control") != "public, max-age=15" {
			t.Fatalf("%s: missing ETag or Cache-Control: %v", step, rec.Header())
		}
	}
	base := "/api/v1/orgs/org_u27/projects/" + projectID + "/waf"

	miss := get("")
	expect("first", miss, http.StatusOK, "MISS")
	etag := miss.Header().Get("ETag")
	hit := get("")
	expect("second", hit, http.StatusOK, "HIT")
	if hit.Body.String() != miss.Body.String() || hit.Header().Get("ETag") != etag {
		t.Fatalf("HIT must serve the identical cached body and ETag")
	}
	nm := get(etag)
	expect("conditional", nm, http.StatusNotModified, "HIT")
	if nm.Body.Len() != 0 {
		t.Fatalf("304 must have empty body")
	}

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := get(""); rec.Header().Get("X-PopDeploy-Manifest-Cache") != "HIT" {
				t.Errorf("concurrent read expected HIT")
			}
		}()
	}
	wg.Wait()

	if rec := mutate(http.MethodPut, base+"/policy", `{"rate_limit_requests":50,"rate_limit_window_seconds":60,"blocked_countries":["KP"]}`); rec.Code != http.StatusOK {
		t.Fatalf("update policy status=%d body=%s", rec.Code, rec.Body.String())
	}
	afterPolicy := get("")
	expect("after policy", afterPolicy, http.StatusOK, "MISS")
	if !strings.Contains(afterPolicy.Body.String(), `"rate_limit_requests":50`) || !strings.Contains(afterPolicy.Body.String(), "KP") {
		t.Fatalf("manifest after policy update is stale: %s", afterPolicy.Body.String())
	}
	expect("after policy hit", get(""), http.StatusOK, "HIT")

	created := mutate(http.MethodPost, base+"/rules", `{"name":"block-admin","match_field":"path","match_op":"prefix","match_value":"/admin","action":"block"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create rule status=%d body=%s", created.Code, created.Body.String())
	}
	var cr struct {
		Rule domain.WafRule `json:"rule"`
	}
	_ = json.Unmarshal(created.Body.Bytes(), &cr)
	afterCreate := get("")
	expect("after rule create", afterCreate, http.StatusOK, "MISS")
	if !strings.Contains(afterCreate.Body.String(), "block-admin") {
		t.Fatalf("manifest after rule create missing rule: %s", afterCreate.Body.String())
	}
	expect("after rule create hit", get(""), http.StatusOK, "HIT")

	if rec := mutate(http.MethodPatch, base+"/rules/"+cr.Rule.ID, `{"name":"block-admin-v2"}`); rec.Code != http.StatusOK {
		t.Fatalf("update rule status=%d body=%s", rec.Code, rec.Body.String())
	}
	afterUpdate := get("")
	expect("after rule update", afterUpdate, http.StatusOK, "MISS")
	if !strings.Contains(afterUpdate.Body.String(), "block-admin-v2") {
		t.Fatalf("manifest after rule update is stale: %s", afterUpdate.Body.String())
	}
	expect("after rule update hit", get(""), http.StatusOK, "HIT")

	if rec := mutate(http.MethodDelete, base+"/rules/"+cr.Rule.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("delete rule status=%d body=%s", rec.Code, rec.Body.String())
	}
	afterDelete := get("")
	expect("after rule delete", afterDelete, http.StatusOK, "MISS")
	if strings.Contains(afterDelete.Body.String(), "block-admin") {
		t.Fatalf("manifest after rule delete still contains rule: %s", afterDelete.Body.String())
	}
}
