package waf

import (
	"context"
	"testing"
	"time"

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
