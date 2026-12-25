package domain

import "time"

// PlatformIncident tracks active or historical service incidents and scheduled maintenance windows.
type PlatformIncident struct {
	ID                 string     `json:"id"`
	Title              string     `json:"title"`
	Severity           string     `json:"severity"` // minor | major | critical | maintenance
	Status             string     `json:"status"`   // investigating | identified | monitoring | resolved | scheduled
	AffectedComponents []string   `json:"affected_components"`
	Summary            string     `json:"summary"`
	PostmortemURL      string     `json:"postmortem_url,omitempty"`
	StartedAt          time.Time  `json:"started_at"`
	ResolvedAt         *time.Time `json:"resolved_at,omitempty"`
	CreatedBy          string     `json:"created_by,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// ComponentHealth reports live probed health for one PopDeploy platform subsystem.
type ComponentHealth struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Status    string  `json:"status"` // operational | degraded_performance | partial_outage | major_outage
	LatencyMs float64 `json:"latency_ms"`
	Detail    string  `json:"detail"`
}

// SubprocessorInfo documents a verified infrastructure subprocessor for transparency.
type SubprocessorInfo struct {
	Name      string `json:"name"`
	Purpose   string `json:"purpose"`
	DataFlow  string `json:"data_flow"`
	StatusURL string `json:"status_url"`
}

// SLOReport summarizes real-time availability, error-budget consumption, and burn rate.
type SLOReport struct {
	GeneratedAt             time.Time `json:"generated_at"`
	SLOTargetPct            float64   `json:"slo_target_pct"`
	AvailabilityPct         float64   `json:"availability_pct"`
	TotalRequests           uint64    `json:"total_requests"`
	Error5xxRequests        uint64    `json:"error_5xx_requests"`
	ErrorBudgetTotalPct     float64   `json:"error_budget_total_pct"`
	ErrorBudgetRemainingPct float64   `json:"error_budget_remaining_pct"`
	BurnRate                float64   `json:"burn_rate"`
	BurnStatus              string    `json:"burn_status"` // healthy | warning | critical
	P50Ms                   float64   `json:"p50_ms"`
	P95Ms                   float64   `json:"p95_ms"`
	P99Ms                   float64   `json:"p99_ms"`
	UptimeSeconds           float64   `json:"uptime_seconds"`
}
