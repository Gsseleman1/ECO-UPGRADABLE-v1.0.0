package domain

import "time"

// Upgrade 30: 6-Step Migration Safety System & Per-Project Budget Guardrails

type MigrationTableInventory struct {
	Name      string `json:"name"`
	RowCount  int64  `json:"row_count"`
	Checksum  string `json:"checksum"`
	HasRLS    bool   `json:"has_rls"`
}

type MigrationSafetyRun struct {
	ID                  string         `json:"id"`
	OrgID               string         `json:"org_id"`
	ProjectID           string         `json:"project_id"`
	SourceMode          string         `json:"source_mode"`
	Stage               string         `json:"stage"`
	SourceSummary       map[string]any `json:"source_summary"`
	Plan                map[string]any `json:"plan"`
	RehearsalReport     map[string]any `json:"rehearsal_report"`
	ParityPassed        bool           `json:"parity_passed"`
	CutoverApprovedBy   string         `json:"cutover_approved_by"`
	CutoverApprovedAt   *time.Time     `json:"cutover_approved_at,omitempty"`
	CutoverAt           *time.Time     `json:"cutover_at,omitempty"`
	RollbackReason      string         `json:"rollback_reason"`
	ExportManifest      map[string]any `json:"export_manifest"`
	CreatedBy           string         `json:"created_by"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

type ProjectBudget struct {
	ID                 string    `json:"id"`
	OrgID              string    `json:"org_id"`
	ProjectID          string    `json:"project_id"`
	MonthlyLimitCents  int64     `json:"monthly_limit_cents"`
	CurrentSpendCents  int64     `json:"current_spend_cents"`
	AlertThresholds    []int     `json:"alert_thresholds"`
	EnforcementMode    string    `json:"enforcement_mode"`
	HardCapTriggered   bool      `json:"hard_cap_triggered"`
	LastAlertThreshold int       `json:"last_alert_threshold"`
	UpdatedBy          string    `json:"updated_by"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type ProjectBudgetEvent struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"org_id"`
	ProjectID    string    `json:"project_id"`
	EventType    string    `json:"event_type"`
	ThresholdPct int       `json:"threshold_pct"`
	SpendCents   int64     `json:"spend_cents"`
	LimitCents   int64     `json:"limit_cents"`
	Message      string    `json:"message"`
	CreatedAt    time.Time `json:"created_at"`
}
