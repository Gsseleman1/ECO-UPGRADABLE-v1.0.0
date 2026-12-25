package aigateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/budgets"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Handler serves the OpenAI-compatible AI Edge Gateway, config/telemetry endpoints,
// and the built-in pgvector Embeddings & Similarity Search Studio.
type Handler struct {
	Store        store.Store
	Cache        *SemanticCache
	Cipher       *envvars.KeyRing
	Tokens       *identity.TokenSigner
	APIPublicURL string
	HTTPClient   *http.Client
}

func (h *Handler) ensureCache() *SemanticCache {
	if h.Cache == nil {
		h.Cache = NewSemanticCache("")
	}
	return h.Cache
}

func setGatewayCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, apikey, x-popdeploy-simulate-fail")
	w.Header().Set("Access-Control-Expose-Headers", "X-PopDeploy-Cache, X-PopDeploy-Provider, X-PopDeploy-Fallback, X-PopDeploy-Cost-USD")
}

// ChatCompletionsPreflight handles CORS preflight for browser/edge SDK calls.
func (h *Handler) ChatCompletionsPreflight(w http.ResponseWriter, _ *http.Request) {
	setGatewayCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func hashKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

// authenticateGateway accepts either a project BaaS API key (pk_live_* / sk_live_*)
// or a Control Plane JWT belonging to a member of the project's organization.
func (h *Handler) authenticateGateway(ctx context.Context, r *http.Request, projectID string) error {
	rawKey := strings.TrimSpace(r.Header.Get("apikey"))
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if rawKey == "" && strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		rawKey = strings.TrimSpace(authHdr[7:])
	}
	if rawKey == "" {
		return errors.New("missing Authorization Bearer token or apikey header")
	}
	// 1. Check project BaaS API key
	if strings.HasPrefix(rawKey, "pk_live_") || strings.HasPrefix(rawKey, "sk_live_") {
		key, err := h.Store.GetProjectAPIKeyByHash(ctx, projectID, hashKey(rawKey))
		if err != nil || key.RevokedAt != nil {
			return errors.New("invalid or revoked project API key")
		}
		_ = h.Store.TouchProjectAPIKey(ctx, key.ID, time.Now().UTC())
		return nil
	}
	// 2. Fallback to Control Plane JWT for Console Playground testing
	if h.Tokens != nil {
		claims, err := h.Tokens.Verify(rawKey)
		if err == nil && claims.Sub != "" {
			proj, err := h.Store.GetProject(ctx, projectID)
			if err != nil {
				return errors.New("project not found")
			}
			if _, err := h.Store.GetOrgMemberRole(ctx, proj.OrgID, claims.Sub); err == nil {
				return nil
			}
		}
	}
	return errors.New("unauthorized AI gateway credentials")
}

type chatCompletionReq struct {
	Model       string        `json:"model"`
	Provider    string        `json:"provider"`
	Messages    []ChatMessage `json:"messages"`
	Temperature *float64      `json:"temperature"`
	BypassCache bool          `json:"bypass_cache"`
}

// ChatCompletions serves OpenAI-compatible POST /api/v1/ai/{projectId}/v1/chat/completions.
func (h *Handler) ChatCompletions(w http.ResponseWriter, r *http.Request) {
	setGatewayCORS(w)
	ctx := r.Context()
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	if err := h.authenticateGateway(ctx, r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "unauthorized", err.Error(), nil)
		return
	}
	if err := budgets.CheckSpendAllowed(ctx, h.Store, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusPaymentRequired, "budget_hard_cap_exceeded", err.Error(), map[string]any{
			"project_id":   projectID,
			"upgrade_path": "/billing",
		})
		return
	}
	cfg, err := h.Store.GetAIGatewayConfig(ctx, projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "config_error", "failed to load AI gateway config", nil)
		return
	}
	if !cfg.Enabled {
		httputil.WriteError(w, r, http.StatusForbidden, "gateway_disabled", "AI Edge Gateway is disabled for this project", nil)
		return
	}

	var req chatCompletionReq
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid chat completion payload", nil)
		return
	}
	if len(req.Messages) == 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_messages", "messages array must not be empty", nil)
		return
	}

	cache := h.ensureCache()
	if !cache.AllowRPM(projectID, cfg.RateLimitRPM) {
		httputil.WriteError(w, r, http.StatusTooManyRequests, "rate_limit_exceeded", "project AI gateway RPM limit reached", nil)
		return
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if !IsValidProvider(provider) {
		provider = cfg.DefaultProvider
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		if provider == cfg.DefaultProvider && cfg.DefaultModel != "" {
			model = cfg.DefaultModel
		} else {
			model = DefaultModelForProvider(provider)
		}
	}
	temp := 0.2
	if req.Temperature != nil {
		temp = *req.Temperature
	}

	start := time.Now()
	promptHash := ComputePromptHash(projectID, provider, model, temp, req.Messages)

	// 1. Semantic Cache lookup (served at $0.00 marginal cost)
	if cfg.CacheEnabled && !req.BypassCache {
		if hit, ok := cache.Get(projectID, promptHash); ok {
			latencyMS := int(time.Since(start).Milliseconds())
			if latencyMS < 1 {
				latencyMS = 1
			}
			_, _ = h.Store.InsertAIGatewayRequest(ctx, domain.AIGatewayRequest{
				ProjectID:        projectID,
				Provider:         hit.Provider,
				Model:            hit.Model,
				PromptHash:       promptHash,
				CacheHit:         true,
				PromptTokens:     hit.PromptTokens,
				CompletionTokens: hit.CompletionTokens,
				TotalTokens:      hit.TotalTokens,
				CostUSD:          0,
				LatencyMS:        latencyMS,
				StatusCode:       http.StatusOK,
			})
			w.Header().Set("X-PopDeploy-Cache", "HIT")
			w.Header().Set("X-PopDeploy-Provider", hit.Provider)
			w.Header().Set("X-PopDeploy-Fallback", "false")
			w.Header().Set("X-PopDeploy-Cost-USD", "0.000000")
			writeOpenAIResponse(w, hit.Provider, hit.Model, hit.Content, hit.PromptTokens, hit.CompletionTokens, 0, latencyMS, true, false)
			return
		}
	}

	// 2. Enforce monthly spend cap before hitting upstream
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if cfg.MonthlyBudgetUSD > 0 {
		spent, err := h.Store.SumAIGatewayMonthlySpend(ctx, projectID, monthStart)
		if err == nil && spent >= cfg.MonthlyBudgetUSD {
			_, _ = h.Store.InsertAIGatewayRequest(ctx, domain.AIGatewayRequest{
				ProjectID:    projectID,
				Provider:     provider,
				Model:        model,
				PromptHash:   promptHash,
				StatusCode:   http.StatusTooManyRequests,
				ErrorMessage: "monthly_budget_exceeded",
			})
			httputil.WriteError(w, r, http.StatusTooManyRequests, "budget_exceeded", "project AI gateway monthly spend cap reached", map[string]any{
				"monthly_spend_usd":  spent,
				"monthly_budget_usd": cfg.MonthlyBudgetUSD,
			})
			return
		}
	}

	// 3. Execute upstream or deterministic sandbox with fallback chain
	keys := DecryptProviderKeys(h.Cipher, cfg.ProviderKeysEncryptedJSON)
	simFail := strings.TrimSpace(r.Header.Get("x-popdeploy-simulate-fail"))
	res, err := ExecuteWithFallback(ctx, h.HTTPClient, provider, model, cfg.FallbackProviders, keys, req.Messages, temp, simFail)
	latencyMS := int(time.Since(start).Milliseconds())
	if latencyMS < 12 {
		latencyMS = 12
	}
	if err != nil {
		_, _ = h.Store.InsertAIGatewayRequest(ctx, domain.AIGatewayRequest{
			ProjectID:    projectID,
			Provider:     provider,
			Model:        model,
			PromptHash:   promptHash,
			LatencyMS:    latencyMS,
			StatusCode:   http.StatusBadGateway,
			ErrorMessage: err.Error(),
		})
		httputil.WriteError(w, r, http.StatusBadGateway, "upstream_failed", err.Error(), nil)
		return
	}

	if cfg.CacheEnabled {
		cache.Set(projectID, promptHash, CachedCompletion{
			Provider:         res.Provider,
			Model:            res.Model,
			Content:          res.Content,
			PromptTokens:     res.PromptTokens,
			CompletionTokens: res.CompletionTokens,
			TotalTokens:      res.TotalTokens,
			EstimatedCostUSD: res.CostUSD,
		}, cfg.CacheTTLSeconds)
	}

	_, _ = h.Store.InsertAIGatewayRequest(ctx, domain.AIGatewayRequest{
		ProjectID:        projectID,
		Provider:         res.Provider,
		Model:            res.Model,
		PromptHash:       promptHash,
		CacheHit:         false,
		PromptTokens:     res.PromptTokens,
		CompletionTokens: res.CompletionTokens,
		TotalTokens:      res.TotalTokens,
		CostUSD:          res.CostUSD,
		LatencyMS:        latencyMS,
		StatusCode:       http.StatusOK,
		FallbackUsed:     res.FallbackUsed,
	})

	w.Header().Set("X-PopDeploy-Cache", "MISS")
	w.Header().Set("X-PopDeploy-Provider", res.Provider)
	w.Header().Set("X-PopDeploy-Fallback", boolStr(res.FallbackUsed))
	w.Header().Set("X-PopDeploy-Cost-USD", formatUSD(res.CostUSD))
	writeOpenAIResponse(w, res.Provider, res.Model, res.Content, res.PromptTokens, res.CompletionTokens, res.CostUSD, latencyMS, false, res.FallbackUsed)
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func formatUSD(v float64) string {
	return strings.TrimRight(strings.TrimRight(jsonNumber(v), "0"), ".")
}

func jsonNumber(v float64) string {
	b, _ := json.Marshal(math.Round(v*1e6) / 1e6)
	return string(b)
}

func writeOpenAIResponse(w http.ResponseWriter, provider, model, content string, pTok, cTok int, costUSD float64, latencyMS int, cacheHit, fallbackUsed bool) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":      "chatcmpl-" + hex.EncodeToString(sha256.New().Sum([]byte(content))[:6]),
		"object":  "chat.completion",
		"created": time.Now().UTC().Unix(),
		"model":   model,
		"choices": []map[string]any{
			{
				"index":         0,
				"message":       map[string]string{"role": "assistant", "content": content},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     pTok,
			"completion_tokens": cTok,
			"total_tokens":      pTok + cTok,
		},
		"popdeploy": map[string]any{
			"provider":      provider,
			"cache_hit":     cacheHit,
			"fallback_used": fallbackUsed,
			"cost_usd":      math.Round(costUSD*1e6) / 1e6,
			"latency_ms":    latencyMS,
		},
	})
}

// GetConfig returns the project's AI Gateway configuration with masked provider keys.
func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	cfg, err := h.Store.GetAIGatewayConfig(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "config_error", "failed to fetch AI gateway config", nil)
		return
	}
	cfg.ProviderKeysMasked = MaskProviderKeys(h.Cipher, cfg.ProviderKeysEncryptedJSON)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"config": cfg})
}

type updateConfigReq struct {
	Enabled           *bool             `json:"enabled"`
	DefaultProvider   string            `json:"default_provider"`
	DefaultModel      string            `json:"default_model"`
	FallbackProviders []string          `json:"fallback_providers"`
	CacheEnabled      *bool             `json:"cache_enabled"`
	CacheTTLSeconds   *int              `json:"cache_ttl_seconds"`
	MonthlyBudgetUSD  *float64          `json:"monthly_budget_usd"`
	RateLimitRPM      *int              `json:"rate_limit_rpm"`
	ProviderKeys      map[string]string `json:"provider_keys"`
}

// UpdateConfig updates routing, fallback chain, semantic cache, spend cap, and encrypted provider keys.
func (h *Handler) UpdateConfig(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	cfg, err := h.Store.GetAIGatewayConfig(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "config_error", "failed to load AI gateway config", nil)
		return
	}
	var req updateConfigReq
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid config body", nil)
		return
	}
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.DefaultProvider != "" {
		if !IsValidProvider(req.DefaultProvider) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_provider", "provider must be xai, openai, anthropic, or gemini", nil)
			return
		}
		cfg.DefaultProvider = strings.ToLower(strings.TrimSpace(req.DefaultProvider))
	}
	if strings.TrimSpace(req.DefaultModel) != "" {
		cfg.DefaultModel = strings.TrimSpace(req.DefaultModel)
	}
	if req.FallbackProviders != nil {
		clean := make([]string, 0, len(req.FallbackProviders))
		for _, p := range req.FallbackProviders {
			p = strings.ToLower(strings.TrimSpace(p))
			if IsValidProvider(p) && p != cfg.DefaultProvider {
				clean = append(clean, p)
			}
		}
		cfg.FallbackProviders = clean
	}
	if req.CacheEnabled != nil {
		cfg.CacheEnabled = *req.CacheEnabled
	}
	if req.CacheTTLSeconds != nil {
		ttl := *req.CacheTTLSeconds
		if ttl < 30 {
			ttl = 30
		}
		if ttl > 86400*7 {
			ttl = 86400 * 7
		}
		cfg.CacheTTLSeconds = ttl
	}
	if req.MonthlyBudgetUSD != nil && *req.MonthlyBudgetUSD >= 0 {
		cfg.MonthlyBudgetUSD = *req.MonthlyBudgetUSD
	}
	if req.RateLimitRPM != nil && *req.RateLimitRPM > 0 {
		cfg.RateLimitRPM = *req.RateLimitRPM
	}
	if len(req.ProviderKeys) > 0 {
		encJSON, err := EncryptProviderKeys(h.Cipher, cfg.ProviderKeysEncryptedJSON, req.ProviderKeys)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "encrypt_error", "failed to encrypt provider keys", nil)
			return
		}
		cfg.ProviderKeysEncryptedJSON = encJSON
	}
	cfg.UpdatedAt = time.Now().UTC()
	saved, err := h.Store.UpsertAIGatewayConfig(r.Context(), cfg)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "save_error", "failed to save AI gateway config", nil)
		return
	}
	saved.ProviderKeysMasked = MaskProviderKeys(h.Cipher, saved.ProviderKeysEncryptedJSON)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"config": saved})
}

// GetStats returns aggregated AI Gateway telemetry, cache savings, and recent requests.
func (h *Handler) GetStats(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	rng := strings.TrimSpace(r.URL.Query().Get("range"))
	dur := 7 * 24 * time.Hour
	switch rng {
	case "24h":
		dur = 24 * time.Hour
	case "30d":
		dur = 30 * 24 * time.Hour
	default:
		rng = "7d"
	}
	since := time.Now().UTC().Add(-dur)
	cfg, _ := h.Store.GetAIGatewayConfig(r.Context(), projectID)
	reqs, err := h.Store.ListAIGatewayRequests(r.Context(), projectID, since, 500)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "stats_error", "failed to query AI gateway requests", nil)
		return
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthlySpend, _ := h.Store.SumAIGatewayMonthlySpend(r.Context(), projectID, monthStart)

	stats := domain.AIGatewayStats{
		ProjectID:        projectID,
		Range:            rng,
		MonthlySpendUSD:  math.Round(monthlySpend*1e6) / 1e6,
		MonthlyBudgetUSD: cfg.MonthlyBudgetUSD,
		Providers:        []domain.AIProviderBreakdown{},
		RecentRequests:   []domain.AIGatewayRequest{},
	}
	provMap := make(map[string]*domain.AIProviderBreakdown)
	provLatSum := make(map[string]int)
	var latSum int
	for _, rq := range reqs {
		stats.TotalRequests++
		stats.TotalTokens += rq.TotalTokens
		stats.TotalSpendUSD += rq.CostUSD
		latSum += rq.LatencyMS
		if rq.CacheHit {
			stats.CacheHits++
			stats.EstimatedSavingsUSD += EstimateCostUSD(rq.Provider, rq.PromptTokens, rq.CompletionTokens)
		}
		if rq.FallbackUsed {
			stats.FallbackCount++
		}
		pb, ok := provMap[rq.Provider]
		if !ok {
			pb = &domain.AIProviderBreakdown{Provider: rq.Provider}
			provMap[rq.Provider] = pb
		}
		pb.Requests++
		if rq.CacheHit {
			pb.CacheHits++
		}
		pb.TotalTokens += rq.TotalTokens
		pb.TotalSpendUSD += rq.CostUSD
		provLatSum[rq.Provider] += rq.LatencyMS
	}
	if stats.TotalRequests > 0 {
		stats.CacheHitRatePct = math.Round((float64(stats.CacheHits)/float64(stats.TotalRequests))*1000) / 10
		stats.AvgLatencyMS = latSum / stats.TotalRequests
	}
	stats.TotalSpendUSD = math.Round(stats.TotalSpendUSD*1e6) / 1e6
	stats.EstimatedSavingsUSD = math.Round(stats.EstimatedSavingsUSD*1e6) / 1e6
	if cfg.MonthlyBudgetUSD > 0 {
		stats.BudgetUtilizationPct = math.Round((monthlySpend/cfg.MonthlyBudgetUSD)*1000) / 10
	}
	for name, pb := range provMap {
		if pb.Requests > 0 {
			pb.AvgLatencyMS = provLatSum[name] / pb.Requests
		}
		pb.TotalSpendUSD = math.Round(pb.TotalSpendUSD*1e6) / 1e6
		stats.Providers = append(stats.Providers, *pb)
	}
	limit := len(reqs)
	if limit > 30 {
		limit = 30
	}
	stats.RecentRequests = reqs[:limit]
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"stats": stats})
}

// ListCollections returns all pgvector collections for a project.
func (h *Handler) ListCollections(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	cols, err := h.Store.ListAIVectorCollections(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "list_error", "failed to list vector collections", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"collections": cols})
}

// CreateCollection creates a new pgvector collection.
func (h *Handler) CreateCollection(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	var req struct {
		Name           string `json:"name"`
		Dimensions     int    `json:"dimensions"`
		DistanceMetric string `json:"distance_metric"`
		EmbeddingModel string `json:"embedding_model"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid collection payload", nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_name", "collection name is required", nil)
		return
	}
	dims := req.Dimensions
	if dims <= 0 {
		dims = 64
	}
	if dims > 1536 {
		dims = 1536
	}
	metric := strings.ToLower(strings.TrimSpace(req.DistanceMetric))
	if metric != "cosine" && metric != "l2" && metric != "inner_product" {
		metric = "cosine"
	}
	embModel := strings.TrimSpace(req.EmbeddingModel)
	if embModel == "" {
		embModel = "popdeploy-embed-v1"
	}
	col, err := h.Store.CreateAIVectorCollection(r.Context(), domain.AIVectorCollection{
		ProjectID:       projectID,
		Name:            name,
		Dimensions:      dims,
		DistanceMetric:  metric,
		EmbeddingModel:  embModel,
		PgVectorEnabled: true,
	})
	if errors.Is(err, store.ErrConflict) {
		httputil.WriteError(w, r, http.StatusConflict, "duplicate_collection", "collection with that name already exists", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "create_error", "failed to create vector collection", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"collection":   col,
		"pgvector_sql": GeneratePgVectorSQL(col, 5),
	})
}

// DeleteCollection removes a vector collection and its documents.
func (h *Handler) DeleteCollection(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	collectionID := r.PathValue("collectionId")
	err := h.Store.DeleteAIVectorCollection(r.Context(), projectID, collectionID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "vector collection not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "delete_error", "failed to delete vector collection", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": collectionID})
}

// UpsertDocument embeds (if needed) and upserts a document into a vector collection.
func (h *Handler) UpsertDocument(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	collectionID := r.PathValue("collectionId")
	col, err := h.Store.GetAIVectorCollection(r.Context(), projectID, collectionID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "vector collection not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "lookup_error", "failed to load collection", nil)
		return
	}
	var req struct {
		ExternalID string         `json:"external_id"`
		Content    string         `json:"content"`
		Metadata   map[string]any `json:"metadata"`
		Embedding  []float64      `json:"embedding"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid document payload", nil)
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_content", "document content is required", nil)
		return
	}
	vec := req.Embedding
	if len(vec) == 0 {
		vec = EmbedText(content, col.Dimensions)
	} else {
		vec = AlignVector(vec, col.Dimensions)
	}
	meta := req.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	doc, err := h.Store.UpsertAIVectorDocument(r.Context(), domain.AIVectorDocument{
		CollectionID: col.ID,
		ProjectID:    projectID,
		ExternalID:   strings.TrimSpace(req.ExternalID),
		Content:      content,
		Metadata:     meta,
		Embedding:    vec,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "upsert_error", "failed to upsert vector document", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"document": doc})
}

// SearchDocuments performs exact similarity ranking and returns the generated pgvector SQL snippet.
func (h *Handler) SearchDocuments(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	collectionID := r.PathValue("collectionId")
	col, err := h.Store.GetAIVectorCollection(r.Context(), projectID, collectionID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "vector collection not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "lookup_error", "failed to load collection", nil)
		return
	}
	var req struct {
		Query     string    `json:"query"`
		Embedding []float64 `json:"embedding"`
		TopK      int       `json:"top_k"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid search payload", nil)
		return
	}
	if strings.TrimSpace(req.Query) == "" && len(req.Embedding) == 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_query", "query text or embedding vector is required", nil)
		return
	}
	topK := req.TopK
	if topK <= 0 {
		topK = 5
	}
	qVec := req.Embedding
	if len(qVec) == 0 {
		qVec = EmbedText(req.Query, col.Dimensions)
	} else {
		qVec = AlignVector(qVec, col.Dimensions)
	}
	docs, err := h.Store.ListAIVectorDocuments(r.Context(), projectID, col.ID, 2000)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "search_error", "failed to load vector documents", nil)
		return
	}
	matches := RankDocuments(col.DistanceMetric, qVec, docs, topK)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"collection":   col,
		"matches":      matches,
		"pgvector_sql": GeneratePgVectorSQL(col, topK),
	})
}
