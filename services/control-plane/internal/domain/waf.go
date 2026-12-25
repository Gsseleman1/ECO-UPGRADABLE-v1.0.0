package domain

import "time"

// WafPolicy holds per-project Edge WAF, sliding-window rate limiting, and Geo/Bot Shield settings.
type WafPolicy struct {
	ProjectID                 string    `json:"project_id"`
	OrgID                     string    `json:"org_id"`
	Enabled                   bool      `json:"enabled"`
	Mode                      string    `json:"mode"` // enforce | monitor
	RateLimitRequests         int       `json:"rate_limit_requests"`
	RateLimitWindowSeconds    int       `json:"rate_limit_window_seconds"`
	TurnstileChallengeEnabled bool      `json:"turnstile_challenge_enabled"`
	BlockKnownBots            bool      `json:"block_known_bots"`
	BlockedCountries          []string  `json:"blocked_countries"`
	BlockedIPs                []string  `json:"blocked_ips"`
	AllowedIPs                []string  `json:"allowed_ips"`
	UpdatedAt                 time.Time `json:"updated_at"`
}

// DefaultWafPolicy returns sensible production defaults for a project's Edge WAF.
func DefaultWafPolicy(orgID, projectID string) WafPolicy {
	return WafPolicy{
		ProjectID:                 projectID,
		OrgID:                     orgID,
		Enabled:                   true,
		Mode:                      "enforce",
		RateLimitRequests:         120,
		RateLimitWindowSeconds:    60,
		TurnstileChallengeEnabled: false,
		BlockKnownBots:            true,
		BlockedCountries:          []string{},
		BlockedIPs:                []string{},
		AllowedIPs:                []string{},
		UpdatedAt:                 time.Now().UTC(),
	}
}

// WafRule defines a priority-ordered custom WAF rule for a project.
type WafRule struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"org_id"`
	ProjectID    string    `json:"project_id"`
	Name         string    `json:"name"`
	Priority     int       `json:"priority"`
	MatchField   string    `json:"match_field"` // path | ip | country | user_agent | method | header
	MatchOp      string    `json:"match_op"`    // equals | prefix | contains | regex | in_cidr
	MatchValue   string    `json:"match_value"`
	Action       string    `json:"action"` // block | challenge | rate_limit | allow | log
	RateLimitRPM int       `json:"rate_limit_rpm"`
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// WafEvent records a single evaluated Edge WAF decision.
type WafEvent struct {
	ID         string    `json:"id"`
	OrgID      string    `json:"org_id"`
	ProjectID  string    `json:"project_id"`
	ClientIP   string    `json:"client_ip"`
	Country    string    `json:"country"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	UserAgent  string    `json:"user_agent"`
	Action     string    `json:"action"` // blocked | challenged | rate_limited | allowed | logged
	RuleID     string    `json:"rule_id"`
	RuleName   string    `json:"rule_name"`
	StatusCode int       `json:"status_code"`
	LatencyMs  int       `json:"latency_ms"`
	CreatedAt  time.Time `json:"created_at"`
}

// WafBreakdownItem represents a top country or path count in WafSummary.
type WafBreakdownItem struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// WafSummary aggregates WAF telemetry for a project.
type WafSummary struct {
	ProjectID     string             `json:"project_id"`
	TotalRequests int                `json:"total_requests"`
	Blocked       int                `json:"blocked"`
	Challenged    int                `json:"challenged"`
	RateLimited   int                `json:"rate_limited"`
	Allowed       int                `json:"allowed"`
	Logged        int                `json:"logged"`
	BlockRatePct  float64            `json:"block_rate_pct"`
	TopCountries  []WafBreakdownItem `json:"top_countries"`
	TopPaths      []WafBreakdownItem `json:"top_paths"`
}
