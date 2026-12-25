package domain

import "time"

const (
	PreflightStatusPending = "pending"
	PreflightStatusPassed  = "passed"
	PreflightStatusFailed  = "failed"

	ReleaseStatusCandidate  = "candidate"
	ReleaseStatusCanary     = "canary"
	ReleaseStatusLive       = "live"
	ReleaseStatusSuperseded = "superseded"
	ReleaseStatusRolledBack = "rolled_back"
	ReleaseStatusAborted    = "aborted"

	OperationStatePending           = "pending"
	OperationStateRunning           = "running"
	OperationStateSucceeded         = "succeeded"
	OperationStateFailed            = "failed"
	OperationStateRequiresAttention = "requires_attention"
)

type ReleasePreflightCheck struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // passed | warn | failed
	Message  string `json:"message"`
	Blocking bool   `json:"blocking"`
}

type ReleasePreflightReport struct {
	EvaluatedAt time.Time        `json:"evaluated_at"`
	Passed      bool             `json:"passed"`
	Checks      []ReleasePreflightCheck `json:"checks"`
}

type ReleaseManifest struct {
	ID                 string          `json:"id"`
	OrgID              string          `json:"org_id"`
	ProjectID          string          `json:"project_id"`
	Environment        string          `json:"environment"`
	VersionNumber      int             `json:"version_number"`
	ArtifactDigest     string          `json:"artifact_digest"`
	CommitSHA          string          `json:"commit_sha"`
	FrameworkAdapter   string          `json:"framework_adapter"`
	RuntimeCompatDate  string          `json:"runtime_compat_date"`
	SchemaVersion      string          `json:"schema_version"`
	EnvConfigDigest    string          `json:"env_config_digest"`
	FlagSnapshotDigest string          `json:"flag_snapshot_digest"`
	PreflightStatus    string          `json:"preflight_status"`
	PreflightReport    ReleasePreflightReport `json:"preflight_report"`
	RolloutPercent     int             `json:"rollout_percent"`
	Status             string          `json:"status"`
	PreviousReleaseID  string          `json:"previous_release_id"`
	PromotedAt         *time.Time      `json:"promoted_at,omitempty"`
	RolledBackAt       *time.Time      `json:"rolled_back_at,omitempty"`
	RollbackDurationMs int64           `json:"rollback_duration_ms"`
	CreatedBy          string          `json:"created_by"`
	CreatedAt          time.Time       `json:"created_at"`
}

type IdempotentOperation struct {
	ID             string         `json:"id"`
	OrgID          string         `json:"org_id"`
	ProjectID      string         `json:"project_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	OperationType  string         `json:"operation_type"`
	ResourceKey    string         `json:"resource_key"`
	State          string         `json:"state"`
	ProviderRef    string         `json:"provider_ref"`
	Checkpoint     map[string]any `json:"checkpoint"`
	Attempts       int            `json:"attempts"`
	LeaseOwner     string         `json:"lease_owner"`
	LeaseExpiresAt *time.Time     `json:"lease_expires_at,omitempty"`
	LastError      string         `json:"last_error"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

type OperationAcquireResult struct {
	Operation     IdempotentOperation `json:"operation"`
	Acquired      bool                `json:"acquired"`
	Existing      bool                `json:"existing"`
	LockedByOther bool                `json:"locked_by_other"`
}

type ProjectRevokedToken struct {
	JTI       string    `json:"jti"`
	ProjectID string    `json:"project_id"`
	UserID    string    `json:"user_id"`
	RevokedAt time.Time `json:"revoked_at"`
	ExpiresAt time.Time `json:"expires_at"`
}
