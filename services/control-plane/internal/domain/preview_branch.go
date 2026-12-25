package domain

import "time"

// PreviewDBBranch represents an isolated Postgres database branch paired with a Git PR preview deployment.
type PreviewDBBranch struct {
	ID                  string     `json:"id"`
	ProjectID           string     `json:"project_id"`
	DatabaseID          string     `json:"database_id"`
	PRNumber            int        `json:"pr_number"`
	GitBranch           string     `json:"git_branch"`
	BranchName          string     `json:"branch_name"`
	Provider            string     `json:"provider"` // neon_live | postgres_schema
	ProviderBranchID    string     `json:"provider_branch_id,omitempty"`
	ParentBranch        string     `json:"parent_branch"`
	Status              string     `json:"status"` // provisioning | ready | merged | destroyed | failed
	PreviewURL          string     `json:"preview_url"`
	ConnectionURIMasked string     `json:"connection_uri_masked"`
	SchemaName          string     `json:"schema_name,omitempty"`
	AutoDeleteOnClose   bool       `json:"auto_delete_on_close"`
	LastDiffSummaryJSON string     `json:"last_diff_summary_json"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	DestroyedAt         *time.Time `json:"destroyed_at,omitempty"`
}

// PreviewBranchEvent is an immutable lifecycle audit event for a PR preview database branch.
type PreviewBranchEvent struct {
	ID        string    `json:"id"`
	BranchID  string    `json:"branch_id"`
	ProjectID string    `json:"project_id"`
	EventType string    `json:"event_type"` // created | env_injected | schema_diffed | reseeded | destroyed
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

// PreviewBranchColumnDiff describes an added or modified column between production and a PR preview branch.
type PreviewBranchColumnDiff struct {
	Table      string `json:"table"`
	Column     string `json:"column"`
	DataType   string `json:"data_type"`
	ParentType string `json:"parent_type,omitempty"`
	ChangeType string `json:"change_type"` // added | modified
}

// PreviewBranchSchemaDiff summarizes schema differences between the parent database and a PR preview branch.
type PreviewBranchSchemaDiff struct {
	BranchID        string                    `json:"branch_id"`
	SchemaName      string                    `json:"schema_name"`
	ParentSchema    string                    `json:"parent_schema"`
	Provider        string                    `json:"provider"`
	AddedTables     []string                  `json:"added_tables"`
	RemovedTables   []string                  `json:"removed_tables"`
	AddedColumns    []PreviewBranchColumnDiff `json:"added_columns"`
	ModifiedColumns []PreviewBranchColumnDiff `json:"modified_columns"`
	PromotionSQL    string                    `json:"promotion_sql"`
	HasChanges      bool                      `json:"has_changes"`
	Summary         string                    `json:"summary"`
	ComputedAt      time.Time                 `json:"computed_at"`
}
