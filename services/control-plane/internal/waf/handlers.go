package waf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Handler serves Console RBAC and Public/SDK/Edge WAF endpoints.
type Handler struct {
	Store  store.Store
	Engine *Engine

	// manifests is the Upgrade 27 15s write-invalidated cache for PublicManifestJSON (lazy-initialized).
	manifests manifestSnapshotCache
}

// manifestCacheTTL is the Upgrade 27 in-memory TTL for public Edge manifest snapshots.
const manifestCacheTTL = 15 * time.Second

// manifestCacheMaxEntries bounds the per-isolate manifest cache.
const manifestCacheMaxEntries = 10000

type manifestCacheEntry struct {
	body      []byte
	etag      string
	expiresAt time.Time
}

// manifestSnapshotCache is a thread-safe, lazily-initialized TTL cache keyed by projectID.
// The zero value is ready to use, so &Handler{...} literals keep working unchanged.
type manifestSnapshotCache struct {
	mu      sync.RWMutex
	entries map[string]manifestCacheEntry
	gens    map[string]uint64
}

func (c *manifestSnapshotCache) get(projectID string) (manifestCacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.entries == nil {
		return manifestCacheEntry{}, false
	}
	e, ok := c.entries[projectID]
	if !ok || !time.Now().Before(e.expiresAt) {
		return manifestCacheEntry{}, false
	}
	return e, true
}

// generation returns the current invalidation generation for projectID; callers capture it
// before loading from the store so a concurrent write cannot be overwritten by a stale fill.
func (c *manifestSnapshotCache) generation(projectID string) uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.gens == nil {
		return 0
	}
	return c.gens[projectID]
}

func (c *manifestSnapshotCache) put(projectID string, gen uint64, body []byte, etag string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]manifestCacheEntry)
	}
	if c.gens[projectID] != gen {
		return
	}
	if len(c.entries) >= manifestCacheMaxEntries {
		now := time.Now()
		for k, e := range c.entries {
			if !now.Before(e.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= manifestCacheMaxEntries {
			c.entries = make(map[string]manifestCacheEntry)
		}
	}
	c.entries[projectID] = manifestCacheEntry{body: body, etag: etag, expiresAt: time.Now().Add(manifestCacheTTL)}
}

func (c *manifestSnapshotCache) invalidate(projectID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries != nil {
		delete(c.entries, projectID)
	}
	if c.gens == nil {
		c.gens = make(map[string]uint64)
	}
	c.gens[projectID]++
}

// serveManifestEntry writes a cached or freshly built manifest with ETag / 304 handling.
func serveManifestEntry(w http.ResponseWriter, r *http.Request, entry manifestCacheEntry, cacheState string) {
	w.Header().Set("X-PopDeploy-Manifest-Cache", cacheState)
	w.Header().Set("ETag", entry.etag)
	w.Header().Set("Cache-Control", "public, max-age=15")
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == entry.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.body)
}

func setPublicCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-PopDeploy-Key, CF-IPCountry")
}

// PublicPreflight handles CORS preflight for /evaluate and /manifest.json.
func (h *Handler) PublicPreflight(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ConsoleGetPolicy(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	policy, err := h.Store.GetWafPolicy(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF policy", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"policy": policy})
}

type updatePolicyRequest struct {
	Enabled                   *bool    `json:"enabled"`
	Mode                      string   `json:"mode"`
	RateLimitRequests         *int     `json:"rate_limit_requests"`
	RateLimitWindowSeconds    *int     `json:"rate_limit_window_seconds"`
	TurnstileChallengeEnabled *bool    `json:"turnstile_challenge_enabled"`
	BlockKnownBots            *bool    `json:"block_known_bots"`
	BlockedCountries          []string `json:"blocked_countries"`
	BlockedIPs                []string `json:"blocked_ips"`
	AllowedIPs                []string `json:"allowed_ips"`
}

func cleanStringList(items []string, upper bool) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if upper {
			s = strings.ToUpper(s)
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (h *Handler) ConsoleUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	orgID := strings.TrimSpace(r.PathValue("orgId"))
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	var req updatePolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid policy payload", nil)
		return
	}
	cur, err := h.Store.GetWafPolicy(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF policy", nil)
		return
	}
	if cur.OrgID == "" {
		cur.OrgID = orgID
	}
	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}
	if req.Mode != "" {
		m := strings.ToLower(strings.TrimSpace(req.Mode))
		if m != "enforce" && m != "monitor" {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_mode", "mode must be enforce or monitor", nil)
			return
		}
		cur.Mode = m
	}
	if req.RateLimitRequests != nil {
		if *req.RateLimitRequests < 1 || *req.RateLimitRequests > 100000 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rate_limit", "rate_limit_requests must be between 1 and 100000", nil)
			return
		}
		cur.RateLimitRequests = *req.RateLimitRequests
	}
	if req.RateLimitWindowSeconds != nil {
		if *req.RateLimitWindowSeconds < 1 || *req.RateLimitWindowSeconds > 3600 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_window", "rate_limit_window_seconds must be between 1 and 3600", nil)
			return
		}
		cur.RateLimitWindowSeconds = *req.RateLimitWindowSeconds
	}
	if req.TurnstileChallengeEnabled != nil {
		cur.TurnstileChallengeEnabled = *req.TurnstileChallengeEnabled
	}
	if req.BlockKnownBots != nil {
		cur.BlockKnownBots = *req.BlockKnownBots
	}
	if req.BlockedCountries != nil {
		cur.BlockedCountries = cleanStringList(req.BlockedCountries, true)
	}
	if req.BlockedIPs != nil {
		cur.BlockedIPs = cleanStringList(req.BlockedIPs, false)
	}
	if req.AllowedIPs != nil {
		cur.AllowedIPs = cleanStringList(req.AllowedIPs, false)
	}
	saved, err := h.Store.UpsertWafPolicy(r.Context(), cur)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save WAF policy", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"policy": saved})
}

func (h *Handler) ConsoleListRules(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	rules, err := h.Store.ListWafRules(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list WAF rules", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

type ruleInput struct {
	Name         string `json:"name"`
	Priority     *int   `json:"priority"`
	MatchField   string `json:"match_field"`
	MatchOp      string `json:"match_op"`
	MatchValue   string `json:"match_value"`
	Action       string `json:"action"`
	RateLimitRPM *int   `json:"rate_limit_rpm"`
	Enabled      *bool  `json:"enabled"`
}

func validateRule(r domain.WafRule) string {
	if strings.TrimSpace(r.Name) == "" {
		return "rule name is required"
	}
	switch r.MatchField {
	case "path", "ip", "country", "user_agent", "method", "header":
	default:
		return "match_field must be one of path, ip, country, user_agent, method, header"
	}
	switch r.MatchOp {
	case "equals", "prefix", "contains", "regex", "in_cidr":
	default:
		return "match_op must be one of equals, prefix, contains, regex, in_cidr"
	}
	if strings.TrimSpace(r.MatchValue) == "" {
		return "match_value is required"
	}
	if r.MatchOp == "regex" {
		if _, err := regexp.Compile(r.MatchValue); err != nil {
			return "invalid regex pattern: " + err.Error()
		}
	}
	if r.MatchOp == "in_cidr" && strings.Contains(r.MatchValue, "/") {
		if _, _, err := net.ParseCIDR(r.MatchValue); err != nil {
			return "invalid CIDR block: " + err.Error()
		}
	}
	switch r.Action {
	case "block", "challenge", "rate_limit", "allow", "log":
	default:
		return "action must be one of block, challenge, rate_limit, allow, log"
	}
	return ""
}

func (h *Handler) ConsoleCreateRule(w http.ResponseWriter, r *http.Request) {
	orgID := strings.TrimSpace(r.PathValue("orgId"))
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	var req ruleInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid rule payload", nil)
		return
	}
	priority := 100
	if req.Priority != nil {
		priority = *req.Priority
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	rpm := 0
	if req.RateLimitRPM != nil && *req.RateLimitRPM > 0 {
		rpm = *req.RateLimitRPM
	}
	rule := domain.WafRule{
		OrgID:        orgID,
		ProjectID:    projectID,
		Name:         strings.TrimSpace(req.Name),
		Priority:     priority,
		MatchField:   strings.ToLower(strings.TrimSpace(req.MatchField)),
		MatchOp:      strings.ToLower(strings.TrimSpace(req.MatchOp)),
		MatchValue:   strings.TrimSpace(req.MatchValue),
		Action:       strings.ToLower(strings.TrimSpace(req.Action)),
		RateLimitRPM: rpm,
		Enabled:      enabled,
	}
	if msg := validateRule(rule); msg != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rule", msg, nil)
		return
	}
	created, err := h.Store.CreateWafRule(r.Context(), rule)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create WAF rule", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"rule": created})
}

func (h *Handler) ConsoleUpdateRule(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	existing, err := h.Store.GetWafRule(r.Context(), projectID, ruleID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "WAF rule not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF rule", nil)
		return
	}
	var req ruleInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid rule payload", nil)
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}
	if strings.TrimSpace(req.MatchField) != "" {
		existing.MatchField = strings.ToLower(strings.TrimSpace(req.MatchField))
	}
	if strings.TrimSpace(req.MatchOp) != "" {
		existing.MatchOp = strings.ToLower(strings.TrimSpace(req.MatchOp))
	}
	if strings.TrimSpace(req.MatchValue) != "" {
		existing.MatchValue = strings.TrimSpace(req.MatchValue)
	}
	if strings.TrimSpace(req.Action) != "" {
		existing.Action = strings.ToLower(strings.TrimSpace(req.Action))
	}
	if req.RateLimitRPM != nil {
		existing.RateLimitRPM = *req.RateLimitRPM
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if msg := validateRule(existing); msg != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rule", msg, nil)
		return
	}
	updated, err := h.Store.UpdateWafRule(r.Context(), existing)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update WAF rule", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"rule": updated})
}

func (h *Handler) ConsoleDeleteRule(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	ruleID := strings.TrimSpace(r.PathValue("ruleId"))
	err := h.Store.DeleteWafRule(r.Context(), projectID, ruleID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "WAF rule not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete WAF rule", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": ruleID})
}

type simulateRequest struct {
	IP        string            `json:"ip"`
	Country   string            `json:"country"`
	Method    string            `json:"method"`
	Path      string            `json:"path"`
	UserAgent string            `json:"user_agent"`
	Headers   map[string]string `json:"headers"`
	Record    *bool             `json:"record"`
	Burst     int               `json:"burst"`
}

func (h *Handler) runEvaluation(w http.ResponseWriter, r *http.Request, projectID string, req simulateRequest, defaultRecord bool) {
	policy, err := h.Store.GetWafPolicy(r.Context(), projectID)
	if err != nil {
		if publicWAFRequest(r) && FailClosed() {
			writeRulesUnavailable(w, r)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF policy", nil)
		return
	}
	rules, err := h.Store.ListWafRules(r.Context(), projectID)
	if err != nil {
		if publicWAFRequest(r) && FailClosed() {
			writeRulesUnavailable(w, r)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF rules", nil)
		return
	}
	if req.Country == "" {
		req.Country = strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	}
	if req.IP == "" {
		req.IP = extractClientIP(r)
	}
	evalReq := EvalRequest{
		ClientIP:  req.IP,
		Country:   req.Country,
		Method:    req.Method,
		Path:      req.Path,
		UserAgent: req.UserAgent,
		Headers:   req.Headers,
	}
	record := defaultRecord
	if req.Record != nil {
		record = *req.Record
	}
	burst := req.Burst
	if burst < 1 {
		burst = 1
	}
	if burst > 25 {
		burst = 25
	}

	var lastDecision EvalDecision
	var lastEvent *domain.WafEvent
	decisions := make([]EvalDecision, 0, burst)
	for i := 0; i < burst; i++ {
		d := h.Engine.Evaluate(r.Context(), policy, rules, evalReq)
		lastDecision = d
		decisions = append(decisions, d)
		if record {
			norm := normalizeRequest(evalReq)
			ev, recErr := h.Store.RecordWafEvent(r.Context(), domain.WafEvent{
				OrgID:      policy.OrgID,
				ProjectID:  projectID,
				ClientIP:   norm.ClientIP,
				Country:    norm.Country,
				Method:     norm.Method,
				Path:       norm.Path,
				UserAgent:  norm.UserAgent,
				Action:     d.Action,
				RuleID:     d.RuleID,
				RuleName:   d.RuleName,
				StatusCode: d.StatusCode,
				LatencyMs:  d.LatencyMs,
			})
			if recErr == nil {
				evCopy := ev
				lastEvent = &evCopy
			}
		}
	}

	respHeaders := map[string]string{
		"X-PopDeploy-WAF-Action": lastDecision.Action,
		"X-RateLimit-Limit":      strconv.Itoa(lastDecision.RateLimit.Limit),
		"X-RateLimit-Remaining":  strconv.Itoa(lastDecision.RateLimit.Remaining),
	}
	if lastDecision.Action == "rate_limited" {
		respHeaders["Retry-After"] = strconv.Itoa(lastDecision.RateLimit.ResetSeconds)
	}
	for k, v := range respHeaders {
		w.Header().Set(k, v)
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"decision":  lastDecision,
		"decisions": decisions,
		"headers":   respHeaders,
		"event":     lastEvent,
	})
}

func (h *Handler) ConsoleSimulate(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	var req simulateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid simulation payload", nil)
		return
	}
	h.runEvaluation(w, r, projectID, req, true)
}

func (h *Handler) PublicEvaluate(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	var req simulateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid evaluation payload", nil)
		return
	}
	h.runEvaluation(w, r, projectID, req, true)
}

func (h *Handler) ConsoleListEvents(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	events, err := h.Store.ListWafEvents(r.Context(), projectID, action, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list WAF events", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (h *Handler) ConsoleGetSummary(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	events, err := h.Store.ListWafEvents(r.Context(), projectID, "", 500)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to compute WAF summary", nil)
		return
	}
	summary := ComputeSummary(projectID, events)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"summary": summary})
}

// PublicManifestJSON returns sanitized WAF policy + enabled rules for Edge Router Workers.
func (h *Handler) PublicManifestJSON(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	if cached, ok := h.manifests.get(projectID); ok {
		serveManifestEntry(w, r, cached, "HIT")
		return
	}
	gen := h.manifests.generation(projectID)
	policy, err := h.Store.GetWafPolicy(r.Context(), projectID)
	if err != nil {
		if FailClosed() {
			writeRulesUnavailable(w, r)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF policy", nil)
		return
	}
	allRules, err := h.Store.ListWafRules(r.Context(), projectID)
	if err != nil {
		if FailClosed() {
			writeRulesUnavailable(w, r)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load WAF rules", nil)
		return
	}
	enabledRules := make([]domain.WafRule, 0, len(allRules))
	for _, rule := range allRules {
		if rule.Enabled {
			enabledRules = append(enabledRules, rule)
		}
	}
	policyPayload := map[string]any{
		"enabled":                     policy.Enabled,
		"mode":                        policy.Mode,
		"rate_limit_requests":         policy.RateLimitRequests,
		"rate_limit_window_seconds":   policy.RateLimitWindowSeconds,
		"turnstile_challenge_enabled": policy.TurnstileChallengeEnabled,
		"block_known_bots":            policy.BlockKnownBots,
		"blocked_countries":           policy.BlockedCountries,
		"blocked_ips":                 policy.BlockedIPs,
		"allowed_ips":                 policy.AllowedIPs,
	}
	// Hash only deterministic content (excluding generated_at) so ETag remains
	// stable across 15s cache TTL refreshes when neither policy nor rules changed.
	etagRaw, _ := json.Marshal(map[string]any{
		"project_id": projectID,
		"policy":     policyPayload,
		"rules":      enabledRules,
	})
	sum := sha256.Sum256(etagRaw)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	payload := map[string]any{
		"project_id":   projectID,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"policy":       policyPayload,
		"rules":        enabledRules,
	}
	raw, _ := json.Marshal(payload)
	entry := manifestCacheEntry{body: raw, etag: etag}
	h.manifests.put(projectID, gen, raw, etag)
	serveManifestEntry(w, r, entry, "MISS")
}

func extractClientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.TrimSpace(parts[0])
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "127.0.0.1"
}
