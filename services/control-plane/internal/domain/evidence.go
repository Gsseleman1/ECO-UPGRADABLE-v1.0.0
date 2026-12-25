package domain

import "time"

const (
	SuitePopAppSocialPilot   = "popapp_social_pilot"
	SuiteBackupRestoreDrill  = "backup_restore_drill"
	SuiteCanaryRollbackDrill = "canary_rollback_drill"
	SuiteIsolationMatrix     = "isolation_matrix"
	SuiteAdversarialSecurity = "adversarial_security"
	SuitePopAppLoadLedger    = "popapp_load_ledger"
)

// PilotEvidenceStep records a single timed verification step within a drill.
type PilotEvidenceStep struct {
	Name       string `json:"name"`
	Status     string `json:"status"` // passed | failed
	DurationMs int64  `json:"duration_ms"`
	Detail     string `json:"detail"`
}

// PilotEvidenceSummary holds real measured reliability, security, load & recovery telemetry
// along with reproducible qualification metadata.
type PilotEvidenceSummary struct {
	RollbackRTOMs         int64               `json:"rollback_rto_ms,omitempty"`
	BackupDurationMs      int64               `json:"backup_duration_ms,omitempty"`
	RestoreRTOMs          int64               `json:"restore_rto_ms,omitempty"`
	RPOSeconds            int                 `json:"rpo_seconds"`
	ParityChecksumSHA256  string              `json:"parity_checksum_sha256,omitempty"`
	ParityPassed          bool                `json:"parity_passed,omitempty"`
	TablesVerified        int                 `json:"tables_verified,omitempty"`
	RowsVerified          int                 `json:"rows_verified,omitempty"`
	IsolationChecksPassed int                 `json:"isolation_checks_passed,omitempty"`
	ChecksTotal           int                 `json:"checks_total"`
	P50Ms                 int64               `json:"p50_ms"`
	P95Ms                 int64               `json:"p95_ms"`
	P99Ms                 int64               `json:"p99_ms,omitempty"`
	Steps                 []PilotEvidenceStep `json:"steps,omitempty"`
	Environment           string              `json:"environment,omitempty"`
	Source                string              `json:"source,omitempty"` // live_run | verified_baseline
	Notes                 string              `json:"notes,omitempty"`

	// Reproducible qualification metadata (Upgrade 34)
	SourceCommit          string   `json:"source_commit,omitempty"`
	EnvironmentClass      string   `json:"environment_class,omitempty"` // integration_fixture | staging_drill | production_observation
	DatasetBytes          int64    `json:"dataset_bytes,omitempty"`
	TenantsTested         int      `json:"tenants_tested,omitempty"`
	UsersTested           int      `json:"users_tested,omitempty"`
	Concurrency           int      `json:"concurrency,omitempty"`
	Region                string   `json:"region,omitempty"`
	ProviderMode          string   `json:"provider_mode,omitempty"`
	MeasurementDefinition string   `json:"measurement_definition,omitempty"`
	ArtifactSHA256        string   `json:"artifact_sha256,omitempty"`
	KnownOmissions        []string `json:"known_omissions,omitempty"`
	RerunCommand          string   `json:"rerun_command,omitempty"`
	IndexesVerified       int      `json:"indexes_verified,omitempty"`
	ConstraintsVerified   int      `json:"constraints_verified,omitempty"`
	SequencesVerified     int      `json:"sequences_verified,omitempty"`
	RLSPoliciesVerified   int      `json:"rls_policies_verified,omitempty"`
}

// PilotEvidenceRun is a persisted record of an executed reliability or pilot drill.
type PilotEvidenceRun struct {
	ID         string               `json:"id"`
	OrgID      string               `json:"org_id,omitempty"`
	ProjectID  string               `json:"project_id,omitempty"`
	SuiteName  string               `json:"suite_name"`
	Status     string               `json:"status"` // passed | failed
	VersionTag string               `json:"version_tag"`
	Summary    PilotEvidenceSummary `json:"summary"`
	ExecutedBy string               `json:"executed_by"`
	CreatedAt  time.Time            `json:"created_at"`
}
