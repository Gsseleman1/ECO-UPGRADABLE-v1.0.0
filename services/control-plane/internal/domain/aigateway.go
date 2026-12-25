package domain

import "time"

// Upgrade 22: AI Edge Gateway, Semantic Cache & pgvector Studio

type AIGatewayConfig struct {
	ProjectID                 string            `json:"project_id"`
	Enabled                   bool              `json:"enabled"`
	DefaultProvider           string            `json:"default_provider"`
	DefaultModel              string            `json:"default_model"`
	FallbackProviders         []string          `json:"fallback_providers"`
	CacheEnabled              bool              `json:"cache_enabled"`
	CacheTTLSeconds           int               `json:"cache_ttl_seconds"`
	MonthlyBudgetUSD          float64           `json:"monthly_budget_usd"`
	RateLimitRPM              int               `json:"rate_limit_rpm"`
	ProviderKeysEncryptedJSON string            `json:"-"`
	ProviderKeysMasked        map[string]string `json:"provider_keys_masked,omitempty"`
	UpdatedAt                 time.Time         `json:"updated_at"`
}

type AIGatewayRequest struct {
	ID               string    `json:"id"`
	ProjectID        string    `json:"project_id"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model"`
	PromptHash       string    `json:"prompt_hash"`
	CacheHit         bool      `json:"cache_hit"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	CostUSD          float64   `json:"cost_usd"`
	LatencyMS        int       `json:"latency_ms"`
	StatusCode       int       `json:"status_code"`
	FallbackUsed     bool      `json:"fallback_used"`
	ErrorMessage     string    `json:"error_message,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type AIProviderBreakdown struct {
	Provider      string  `json:"provider"`
	Requests      int     `json:"requests"`
	CacheHits     int     `json:"cache_hits"`
	TotalTokens   int     `json:"total_tokens"`
	TotalSpendUSD float64 `json:"total_spend_usd"`
	AvgLatencyMS  int     `json:"avg_latency_ms"`
}

type AIGatewayStats struct {
	ProjectID            string                `json:"project_id"`
	Range                string                `json:"range"`
	TotalRequests        int                   `json:"total_requests"`
	CacheHits            int                   `json:"cache_hits"`
	CacheHitRatePct      float64               `json:"cache_hit_rate_pct"`
	TotalTokens          int                   `json:"total_tokens"`
	TotalSpendUSD        float64               `json:"total_spend_usd"`
	MonthlySpendUSD      float64               `json:"monthly_spend_usd"`
	MonthlyBudgetUSD     float64               `json:"monthly_budget_usd"`
	BudgetUtilizationPct float64               `json:"budget_utilization_pct"`
	AvgLatencyMS         int                   `json:"avg_latency_ms"`
	EstimatedSavingsUSD  float64               `json:"estimated_savings_usd"`
	FallbackCount        int                   `json:"fallback_count"`
	Providers            []AIProviderBreakdown `json:"providers"`
	RecentRequests       []AIGatewayRequest    `json:"recent_requests"`
}

type AIVectorCollection struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	Name            string    `json:"name"`
	Dimensions      int       `json:"dimensions"`
	DistanceMetric  string    `json:"distance_metric"`
	EmbeddingModel  string    `json:"embedding_model"`
	PgVectorEnabled bool      `json:"pgvector_enabled"`
	DocumentCount   int       `json:"document_count"`
	CreatedAt       time.Time `json:"created_at"`
}

type AIVectorDocument struct {
	ID           string         `json:"id"`
	CollectionID string         `json:"collection_id"`
	ProjectID    string         `json:"project_id"`
	ExternalID   string         `json:"external_id,omitempty"`
	Content      string         `json:"content"`
	Metadata     map[string]any `json:"metadata"`
	Embedding    []float64      `json:"embedding,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

type AIVectorSearchMatch struct {
	DocumentID string         `json:"document_id"`
	ExternalID string         `json:"external_id,omitempty"`
	Content    string         `json:"content"`
	Metadata   map[string]any `json:"metadata"`
	Score      float64        `json:"score"`
	Distance   float64        `json:"distance"`
}
