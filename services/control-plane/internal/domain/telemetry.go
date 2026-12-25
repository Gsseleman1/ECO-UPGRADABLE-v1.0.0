package domain

import "time"

// TelemetryRouteBucket stores 1-minute aggregated request counts and latency percentiles
// for a normalized HTTP route and region, persisted outside the API process.
type TelemetryRouteBucket struct {
	BucketStart   time.Time `json:"bucket_start"`
	Route         string    `json:"route"`
	Region        string    `json:"region"`
	TotalRequests int64     `json:"total_requests"`
	Status2xx     int64     `json:"status_2xx"`
	Status4xx     int64     `json:"status_4xx"`
	Status5xx     int64     `json:"status_5xx"`
	LatencySumMs  float64   `json:"latency_sum_ms"`
	LatencyP50Ms  float64   `json:"latency_p50_ms"`
	LatencyP95Ms  float64   `json:"latency_p95_ms"`
	LatencyP99Ms  float64   `json:"latency_p99_ms"`
	CacheHits     int64     `json:"cache_hits"`
	CacheMisses   int64     `json:"cache_misses"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// RollingSLOWindow represents a durable rolling availability & error-budget window
// computed from persisted telemetry_route_buckets (survives deploys/restarts).
type RollingSLOWindow struct {
	Window                  string     `json:"window"` // 1h | 24h | 7d | 30d
	WindowHours             int        `json:"window_hours"`
	TotalRequests           int64      `json:"total_requests"`
	Error5xxRequests        int64      `json:"error_5xx_requests"`
	AvailabilityPct         float64    `json:"availability_pct"`
	SLOTargetPct            float64    `json:"slo_target_pct"`
	DenominatorType         string     `json:"denominator_type"`
	DenominatorDefinition   string     `json:"denominator_definition"`
	ObservationHours        float64    `json:"observation_hours"`
	FirstSampleAt           *time.Time `json:"first_sample_at,omitempty"`
	LastSampleAt            *time.Time `json:"last_sample_at,omitempty"`
	WindowSufficient        bool       `json:"window_sufficient"`
	BurnRate                float64    `json:"burn_rate"`
	ErrorBudgetRemainingPct float64    `json:"error_budget_remaining_pct"`
	DataLossIndicator       bool       `json:"data_loss_indicator"`
}

// RouteLatencySummary aggregates durable per-route latency and error metrics over a rolling window.
type RouteLatencySummary struct {
	Route           string  `json:"route"`
	Region          string  `json:"region"`
	SampleCount     int64   `json:"sample_count"`
	P50Ms           float64 `json:"p50_ms"`
	P95Ms           float64 `json:"p95_ms"`
	P99Ms           float64 `json:"p99_ms"`
	Error5xxCount   int64   `json:"error_5xx_count"`
	ErrorRatePct    float64 `json:"error_rate_pct"`
	CacheHitRatePct float64 `json:"cache_hit_rate_pct"`
}

// SyntheticJourneyProbe records one synthetic customer-journey check across control or data plane.
type SyntheticJourneyProbe struct {
	ID          string    `json:"id"`
	JourneyName string    `json:"journey_name"` // control_plane_health | auth_session | authenticated_db_rw | private_storage_signed | realtime_sse
	Plane       string    `json:"plane"`        // control_plane | data_plane
	Region      string    `json:"region"`
	Status      string    `json:"status"` // pass | fail | timeout
	LatencyMs   int       `json:"latency_ms"`
	HTTPStatus  int       `json:"http_status"`
	ErrorDetail string    `json:"error_detail,omitempty"`
	ProbedAt    time.Time `json:"probed_at"`
}

// JourneyProbeSummary aggregates recent probe outcomes for one synthetic journey.
type JourneyProbeSummary struct {
	JourneyName      string     `json:"journey_name"`
	Plane            string     `json:"plane"`
	LatestStatus     string     `json:"latest_status"`
	LatestLatencyMs  int        `json:"latest_latency_ms"`
	LatestHTTPStatus int        `json:"latest_http_status"`
	PassCount        int        `json:"pass_count"`
	TotalCount       int        `json:"total_count"`
	PassRatePct      float64    `json:"pass_rate_pct"`
	LastProbedAt     *time.Time `json:"last_probed_at,omitempty"`
}
