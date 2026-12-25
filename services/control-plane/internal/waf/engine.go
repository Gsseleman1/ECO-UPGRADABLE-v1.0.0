package waf

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// EvalRequest describes an incoming HTTP request to evaluate against a project's Edge WAF.
type EvalRequest struct {
	ClientIP  string            `json:"ip"`
	Country   string            `json:"country"`
	Method    string            `json:"method"`
	Path      string            `json:"path"`
	UserAgent string            `json:"user_agent"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// TurnstileChallenge holds challenge metadata returned when a request triggers a Turnstile check.
type TurnstileChallenge struct {
	Provider string `json:"provider"`
	Mode     string `json:"mode"`
	SiteKey  string `json:"site_key"`
	Reason   string `json:"reason"`
}

// EvalDecision is the deterministic result of evaluating a request through the Edge WAF.
type EvalDecision struct {
	Action          string              `json:"action"` // blocked | challenged | rate_limited | allowed | logged
	WouldHaveAction string              `json:"would_have_action,omitempty"`
	StatusCode      int                 `json:"status_code"`
	RuleID          string              `json:"rule_id,omitempty"`
	RuleName        string              `json:"rule_name,omitempty"`
	Reason          string              `json:"reason"`
	Challenge       *TurnstileChallenge `json:"challenge,omitempty"`
	RateLimit       RateLimitResult     `json:"rate_limit"`
	LatencyMs       int                 `json:"latency_ms"`
}

// Engine evaluates requests against WafPolicy, custom WafRules, and the SlidingWindowLimiter.
type Engine struct {
	Limiter *SlidingWindowLimiter
}

// NewEngine builds a WAF Engine with the given limiter (or a default in-memory limiter if nil).
func NewEngine(limiter *SlidingWindowLimiter) *Engine {
	if limiter == nil {
		limiter = NewSlidingWindowLimiter(nil)
	}
	return &Engine{Limiter: limiter}
}

var knownBadBotSignatures = []string{
	"sqlmap",
	"nikto",
	"masscan",
	"python-requests",
	"scrapy",
	"curl/",
	"zgrab",
	"nmap",
	"acunetix",
	"nessus",
	"gobuster",
	"dirbuster",
	"wfuzz",
	"headlesschrome",
	"phantomjs",
}

// Evaluate runs the deterministic 8-step Edge WAF pipeline.
func (e *Engine) Evaluate(ctx context.Context, policy domain.WafPolicy, rules []domain.WafRule, req EvalRequest) EvalDecision {
	start := time.Now()
	req = normalizeRequest(req)

	defaultRL := RateLimitResult{
		Allowed:      true,
		Remaining:    policy.RateLimitRequests,
		Limit:        policy.RateLimitRequests,
		ResetSeconds: policy.RateLimitWindowSeconds,
	}

	finish := func(d EvalDecision) EvalDecision {
		d.LatencyMs = int(time.Since(start).Milliseconds())
		if strings.EqualFold(policy.Mode, "monitor") &&
			(d.Action == "blocked" || d.Action == "challenged" || d.Action == "rate_limited") {
			d.WouldHaveAction = d.Action
			d.Action = "logged"
			d.StatusCode = 200
		}
		return d
	}

	// 1. Policy disabled -> allowed
	if !policy.Enabled {
		return finish(EvalDecision{
			Action:     "allowed",
			StatusCode: 200,
			RuleName:   "policy-disabled",
			Reason:     "WAF policy is disabled for this project",
			RateLimit:  defaultRL,
		})
	}

	// 2. IP allowlist (exact IP or CIDR) -> allowed
	if matchIPList(req.ClientIP, policy.AllowedIPs) {
		return finish(EvalDecision{
			Action:     "allowed",
			StatusCode: 200,
			RuleName:   "ip-allowlist",
			Reason:     "client IP matched project allowlist",
			RateLimit:  defaultRL,
		})
	}

	// 3. IP/CIDR blocklist -> blocked
	if matchIPList(req.ClientIP, policy.BlockedIPs) {
		return finish(EvalDecision{
			Action:     "blocked",
			StatusCode: 403,
			RuleName:   "ip-blocklist",
			Reason:     "client IP matched project blocklist",
			RateLimit:  defaultRL,
		})
	}

	// 4. Geo country blocklist (ISO-2 uppercase) -> blocked
	if req.Country != "" && matchCountryList(req.Country, policy.BlockedCountries) {
		return finish(EvalDecision{
			Action:     "blocked",
			StatusCode: 403,
			RuleName:   "geo-shield",
			Reason:     fmt.Sprintf("country %s is blocked by Geo Shield", req.Country),
			RateLimit:  defaultRL,
		})
	}

	// 5. Known-bot shield -> challenged (if Turnstile enabled) or blocked
	if policy.BlockKnownBots && isKnownBadBot(req.UserAgent) {
		if policy.TurnstileChallengeEnabled {
			return finish(EvalDecision{
				Action:     "challenged",
				StatusCode: 403,
				RuleName:   "bot-shield",
				Reason:     "automated bot signature detected; Turnstile challenge required",
				Challenge: &TurnstileChallenge{
					Provider: "cloudflare-turnstile",
					Mode:     "managed",
					SiteKey:  "popdeploy-edge-turnstile-" + policy.ProjectID,
					Reason:   "bot-shield",
				},
				RateLimit: defaultRL,
			})
		}
		return finish(EvalDecision{
			Action:     "blocked",
			StatusCode: 403,
			RuleName:   "bot-shield",
			Reason:     "automated bot signature blocked by Bot Shield",
			RateLimit:  defaultRL,
		})
	}

	// 6. Priority-ordered enabled custom waf_rules
	ordered := make([]domain.WafRule, 0, len(rules))
	for _, r := range rules {
		if r.Enabled {
			ordered = append(ordered, r)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Priority != ordered[j].Priority {
			return ordered[i].Priority < ordered[j].Priority
		}
		return ordered[i].CreatedAt.Before(ordered[j].CreatedAt)
	})

	for _, rule := range ordered {
		if !matchRule(rule, req) {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(rule.Action)) {
		case "allow":
			return finish(EvalDecision{
				Action:     "allowed",
				StatusCode: 200,
				RuleID:     rule.ID,
				RuleName:   rule.Name,
				Reason:     fmt.Sprintf("allowed by custom rule %q", rule.Name),
				RateLimit:  defaultRL,
			})
		case "block":
			return finish(EvalDecision{
				Action:     "blocked",
				StatusCode: 403,
				RuleID:     rule.ID,
				RuleName:   rule.Name,
				Reason:     fmt.Sprintf("blocked by custom rule %q", rule.Name),
				RateLimit:  defaultRL,
			})
		case "challenge":
			return finish(EvalDecision{
				Action:     "challenged",
				StatusCode: 403,
				RuleID:     rule.ID,
				RuleName:   rule.Name,
				Reason:     fmt.Sprintf("challenged by custom rule %q", rule.Name),
				Challenge: &TurnstileChallenge{
					Provider: "cloudflare-turnstile",
					Mode:     "managed",
					SiteKey:  "popdeploy-edge-turnstile-" + policy.ProjectID,
					Reason:   rule.Name,
				},
				RateLimit: defaultRL,
			})
		case "rate_limit":
			rpm := rule.RateLimitRPM
			if rpm <= 0 {
				rpm = policy.RateLimitRequests
			}
			key := fmt.Sprintf("rule:%s:%s:%s", policy.ProjectID, rule.ID, req.ClientIP)
			rl := e.Limiter.Allow(ctx, key, rpm, time.Minute)
			if !rl.Allowed {
				return finish(EvalDecision{
					Action:     "rate_limited",
					StatusCode: 429,
					RuleID:     rule.ID,
					RuleName:   rule.Name,
					Reason:     fmt.Sprintf("rate limit (%d req/min) exceeded on rule %q", rpm, rule.Name),
					RateLimit:  rl,
				})
			}
			defaultRL = rl
		case "log":
			return finish(EvalDecision{
				Action:     "logged",
				StatusCode: 200,
				RuleID:     rule.ID,
				RuleName:   rule.Name,
				Reason:     fmt.Sprintf("logged by custom rule %q", rule.Name),
				RateLimit:  defaultRL,
			})
		}
	}

	// 7. Project global sliding-window rate limit
	if policy.RateLimitRequests > 0 && policy.RateLimitWindowSeconds > 0 {
		win := time.Duration(policy.RateLimitWindowSeconds) * time.Second
		key := fmt.Sprintf("global:%s:%s", policy.ProjectID, req.ClientIP)
		rl := e.Limiter.Allow(ctx, key, policy.RateLimitRequests, win)
		if !rl.Allowed {
			return finish(EvalDecision{
				Action:     "rate_limited",
				StatusCode: 429,
				RuleName:   "sliding-window-rate-limit",
				Reason:     fmt.Sprintf("project rate limit (%d req / %ds) exceeded", policy.RateLimitRequests, policy.RateLimitWindowSeconds),
				RateLimit:  rl,
			})
		}
		defaultRL = rl
	}

	return finish(EvalDecision{
		Action:     "allowed",
		StatusCode: 200,
		RuleName:   "default-allow",
		Reason:     "request passed all Edge WAF checks",
		RateLimit:  defaultRL,
	})
}

func normalizeRequest(req EvalRequest) EvalRequest {
	req.ClientIP = strings.TrimSpace(req.ClientIP)
	if req.ClientIP == "" {
		req.ClientIP = "0.0.0.0"
	}
	req.Country = strings.ToUpper(strings.TrimSpace(req.Country))
	if req.Country == "" {
		req.Country = "ZZ"
	}
	req.Method = strings.ToUpper(strings.TrimSpace(req.Method))
	if req.Method == "" {
		req.Method = "GET"
	}
	req.Path = strings.TrimSpace(req.Path)
	if req.Path == "" {
		req.Path = "/"
	}
	return req
}

func matchIPList(ipStr string, list []string) bool {
	if len(list) == 0 || ipStr == "" {
		return false
	}
	parsedIP := net.ParseIP(strings.TrimSpace(ipStr))
	for _, entry := range list {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if parsedIP != nil {
				if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(parsedIP) {
					return true
				}
			}
			continue
		}
		if entry == ipStr {
			return true
		}
		if parsedIP != nil {
			if other := net.ParseIP(entry); other != nil && other.Equal(parsedIP) {
				return true
			}
		}
	}
	return false
}

func matchCountryList(country string, list []string) bool {
	country = strings.ToUpper(strings.TrimSpace(country))
	for _, c := range list {
		if strings.ToUpper(strings.TrimSpace(c)) == country {
			return true
		}
	}
	return false
}

func isKnownBadBot(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return false
	}
	for _, sig := range knownBadBotSignatures {
		if strings.Contains(lower, sig) {
			return true
		}
	}
	return false
}

func matchRule(rule domain.WafRule, req EvalRequest) bool {
	field := strings.ToLower(strings.TrimSpace(rule.MatchField))
	op := strings.ToLower(strings.TrimSpace(rule.MatchOp))
	val := strings.TrimSpace(rule.MatchValue)
	if val == "" {
		return false
	}

	var target string
	switch field {
	case "path":
		target = req.Path
	case "ip":
		target = req.ClientIP
	case "country":
		target = strings.ToUpper(req.Country)
		val = strings.ToUpper(val)
	case "user_agent":
		target = req.UserAgent
	case "method":
		target = strings.ToUpper(req.Method)
		val = strings.ToUpper(val)
	case "header":
		// Support "Header-Name:expected" or "Header-Name" presence/substring match.
		if idx := strings.Index(val, ":"); idx > 0 {
			hKey := strings.TrimSpace(val[:idx])
			hVal := strings.TrimSpace(val[idx+1:])
			for k, v := range req.Headers {
				if strings.EqualFold(strings.TrimSpace(k), hKey) {
					return applyOp(op, v, hVal)
				}
			}
			return false
		}
		for k, v := range req.Headers {
			if strings.EqualFold(strings.TrimSpace(k), val) || applyOp(op, v, val) {
				return true
			}
		}
		return false
	default:
		return false
	}

	return applyOp(op, target, val)
}

func applyOp(op, target, val string) bool {
	switch op {
	case "equals":
		return target == val
	case "prefix":
		return strings.HasPrefix(target, val)
	case "contains":
		return strings.Contains(strings.ToLower(target), strings.ToLower(val))
	case "regex":
		re, err := regexp.Compile(val)
		if err != nil {
			return false
		}
		return re.MatchString(target)
	case "in_cidr":
		ip := net.ParseIP(strings.TrimSpace(target))
		if ip == nil {
			return false
		}
		if strings.Contains(val, "/") {
			_, cidr, err := net.ParseCIDR(val)
			return err == nil && cidr.Contains(ip)
		}
		other := net.ParseIP(val)
		return other != nil && other.Equal(ip)
	default:
		return false
	}
}

// ComputeSummary aggregates WAF telemetry from recent events.
func ComputeSummary(projectID string, events []domain.WafEvent) domain.WafSummary {
	sum := domain.WafSummary{
		ProjectID:    projectID,
		TopCountries: []domain.WafBreakdownItem{},
		TopPaths:     []domain.WafBreakdownItem{},
	}
	countryCounts := map[string]int{}
	pathCounts := map[string]int{}

	for _, ev := range events {
		sum.TotalRequests++
		switch ev.Action {
		case "blocked":
			sum.Blocked++
		case "challenged":
			sum.Challenged++
		case "rate_limited":
			sum.RateLimited++
		case "logged":
			sum.Logged++
		default:
			sum.Allowed++
		}
		if ev.Country != "" {
			countryCounts[ev.Country]++
		}
		if ev.Path != "" {
			pathCounts[ev.Path]++
		}
	}

	if sum.TotalRequests > 0 {
		mitigated := sum.Blocked + sum.Challenged + sum.RateLimited
		sum.BlockRatePct = float64(int(float64(mitigated)/float64(sum.TotalRequests)*1000+0.5)) / 10.0
	}

	sum.TopCountries = topN(countryCounts, 5)
	sum.TopPaths = topN(pathCounts, 5)
	return sum
}

func topN(counts map[string]int, n int) []domain.WafBreakdownItem {
	items := make([]domain.WafBreakdownItem, 0, len(counts))
	for k, c := range counts {
		items = append(items, domain.WafBreakdownItem{Key: k, Count: c})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Key < items[j].Key
	})
	if len(items) > n {
		items = items[:n]
	}
	return items
}
