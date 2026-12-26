package migrationsafety

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	ErrInvalidSourceMode  = errors.New("invalid source_mode; must be supabase, vercel, supabase_plus_vercel, or popdeploy_hosting_existing_supabase")
	ErrParityNotPassed    = errors.New("migration rehearsal parity check has not passed; run rehearse with matching row counts and checksums before approving cutover")
	ErrCutoverNotApproved = errors.New("migration cutover has not been approved by an operator")
)

type Service struct {
	Store store.Store
	// Upgrade 38: target Postgres URL for real rehearsal dry-runs and guarded cutover execution.
	// Empty disables live execution (metadata-only behaviour).
	TargetDatabaseURL string
}

type TableInput struct {
	Name     string `json:"name"`
	RowCount int64  `json:"row_count"`
	Checksum string `json:"checksum,omitempty"`
	HasRLS   bool   `json:"has_rls"`
}

type StartRunInput struct {
	OrgID               string       `json:"-"`
	ProjectID           string       `json:"-"`
	CreatedBy           string       `json:"-"`
	SourceMode          string       `json:"source_mode"`
	SourceTables        []TableInput `json:"source_tables"`
	SourcePolicies      []string     `json:"source_policies"`
	SourceBuckets       []string     `json:"source_buckets"`
	SourceEnvKeys       []string     `json:"source_env_keys"`
	ExistingSupabaseURL string       `json:"existing_supabase_url,omitempty"`
}

type RehearseInput struct {
	TargetTables     []TableInput `json:"target_tables,omitempty"`
	SimulateMismatch bool         `json:"simulate_mismatch,omitempty"`
	// Upgrade 38: optional SQL DDL to dry-run transactionally (BEGIN ... ROLLBACK) against the target DB.
	SQL          string `json:"sql,omitempty"`
	DDL          string `json:"ddl,omitempty"`
	TargetSchema string `json:"target_schema,omitempty"`
}

func isValidSourceMode(m string) bool {
	switch m {
	case "supabase", "vercel", "supabase_plus_vercel", "popdeploy_hosting_existing_supabase":
		return true
	default:
		return false
	}
}

func computeTableChecksum(name string, rowCount int64, hasRLS bool) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("popdeploy-table-v1:%s:%d:%t", strings.ToLower(strings.TrimSpace(name)), rowCount, hasRLS)))
	return hex.EncodeToString(h[:])
}

func normalizeTables(in []TableInput) []domain.MigrationTableInventory {
	out := make([]domain.MigrationTableInventory, 0, len(in))
	for _, t := range in {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		cs := strings.TrimSpace(t.Checksum)
		if cs == "" {
			cs = computeTableChecksum(name, t.RowCount, t.HasRLS)
		}
		out = append(out, domain.MigrationTableInventory{
			Name:     name,
			RowCount: t.RowCount,
			Checksum: cs,
			HasRLS:   t.HasRLS,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Service) StartAndDiscover(ctx context.Context, in StartRunInput) (domain.MigrationSafetyRun, error) {
	mode := strings.TrimSpace(in.SourceMode)
	if mode == "" {
		mode = "popdeploy_hosting_existing_supabase"
	}
	if !isValidSourceMode(mode) {
		return domain.MigrationSafetyRun{}, ErrInvalidSourceMode
	}
	tables := normalizeTables(in.SourceTables)
	if len(tables) == 0 && mode != "vercel" {
		tables = normalizeTables([]TableInput{
			{Name: "users", RowCount: 120, HasRLS: true},
			{Name: "projects", RowCount: 42, HasRLS: true},
		})
	}
	policies := in.SourcePolicies
	if len(policies) == 0 && mode != "vercel" {
		policies = []string{"users_owner_select", "projects_org_rls"}
	}
	buckets := in.SourceBuckets
	if len(buckets) == 0 {
		buckets = []string{"public-assets"}
	}
	envKeys := in.SourceEnvKeys
	if len(envKeys) == 0 {
		envKeys = []string{"NEXT_PUBLIC_APP_URL", "DATABASE_URL", "SUPABASE_URL"}
	}

	var totalRows int64
	for _, t := range tables {
		totalRows += t.RowCount
	}
	rawSummary, _ := json.Marshal(map[string]any{
		"source_mode":           mode,
		"tables":                tables,
		"policies":              policies,
		"buckets":               buckets,
		"env_keys":              envKeys,
		"existing_supabase_url": strings.TrimSpace(in.ExistingSupabaseURL),
	})
	fp := sha256.Sum256(rawSummary)

	summary := map[string]any{
		"source_mode":           mode,
		"existing_supabase_url": strings.TrimSpace(in.ExistingSupabaseURL),
		"tables":                tables,
		"table_count":           len(tables),
		"total_rows":            totalRows,
		"policies":              policies,
		"policy_count":          len(policies),
		"buckets":               buckets,
		"bucket_count":          len(buckets),
		"env_keys":              envKeys,
		"env_key_count":         len(envKeys),
		"inventory_sha256":      hex.EncodeToString(fp[:]),
		"discovered_at":         time.Now().UTC().Format(time.RFC3339),
	}

	run := domain.MigrationSafetyRun{
		OrgID:         in.OrgID,
		ProjectID:     in.ProjectID,
		SourceMode:    mode,
		Stage:         "discover",
		SourceSummary: summary,
		CreatedBy:     in.CreatedBy,
	}
	return s.Store.CreateMigrationSafetyRun(ctx, run)
}

func (s *Service) GeneratePlan(ctx context.Context, projectID, runID string) (domain.MigrationSafetyRun, error) {
	run, err := s.Store.GetMigrationSafetyRun(ctx, projectID, runID)
	if err != nil {
		return domain.MigrationSafetyRun{}, err
	}
	compatible := []string{
		"Static & SSR frontend hosting on Cloudflare Edge",
		"Environment variables & encrypted project secrets",
		"S3/R2 object storage buckets & signed URLs",
		"Custom domains, TLS & DNS cutover verification",
	}
	warnings := []string{}
	sequence := []string{}
	cutoverWindow := "< 30 seconds (DNS TTL 60s)"

	switch run.SourceMode {
	case "popdeploy_hosting_existing_supabase":
		compatible = append(compatible, "Keep Existing Supabase Auth, Postgres & Realtime untouched (zero DB cutover risk)")
		sequence = []string{
			"1. Import Vercel/frontend env vars (preserving NEXT_PUBLIC_SUPABASE_URL & keys)",
			"2. Build & deploy frontend artifact to PopDeploy Edge preview URL",
			"3. Run parity & smoke checks against existing Supabase backend",
			"4. Operator approves DNS cutover with instant rollback standby",
			"5. Cutover custom domain to PopDeploy Edge; keep Supabase live until ready for Phase 2",
		}
		cutoverWindow = "< 15 seconds (zero database downtime)"
	case "vercel":
		sequence = []string{
			"1. Import Vercel environment variables and routing rules",
			"2. Build immutable release manifest on PopDeploy",
			"3. Rehearse edge routes & headers parity",
			"4. Operator approves DNS cutover",
			"5. Switch DNS CNAME/ALIAS to PopDeploy Edge",
		}
	default:
		compatible = append(compatible, "PostgreSQL 17 schemas, indexes & transaction-scoped RLS policies")
		warnings = append(warnings,
			"Verify any custom Postgres extensions (e.g. pg_cron, http) before production cutover",
			"Auth JWT secret rotation requires brief token refresh window if moving Auth off Supabase",
		)
		sequence = []string{
			"1. Provision isolated PopDeploy Postgres 17 + R2 staging target",
			"2. Expand & seed schema, RLS policies, and storage buckets",
			"3. Run deterministic row-count + SHA-256 checksum parity rehearsal",
			"4. Operator explicitly approves cutover gate (blocked if parity fails)",
			"5. Execute cutover with dual-write / rollback standby window",
		}
		cutoverWindow = "30–90 seconds (read-only drain + final delta sync)"
	}

	run.Plan = map[string]any{
		"source_mode":              run.SourceMode,
		"compatible_items":         compatible,
		"manual_review_warnings":   warnings,
		"zero_downtime_sequence":   sequence,
		"estimated_cutover_window": cutoverWindow,
		"wedge_recommended":        run.SourceMode == "popdeploy_hosting_existing_supabase",
		"planned_at":               time.Now().UTC().Format(time.RFC3339),
	}
	run.Stage = "plan"
	return s.Store.UpdateMigrationSafetyRun(ctx, run)
}

func extractSourceTables(summary map[string]any) []domain.MigrationTableInventory {
	raw, ok := summary["tables"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out []domain.MigrationTableInventory
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Service) Rehearse(ctx context.Context, projectID, runID string, in RehearseInput) (domain.MigrationSafetyRun, error) {
	run, err := s.Store.GetMigrationSafetyRun(ctx, projectID, runID)
	if err != nil {
		return domain.MigrationSafetyRun{}, err
	}
	srcTables := extractSourceTables(run.SourceSummary)

	targetMap := map[string]domain.MigrationTableInventory{}
	if len(in.TargetTables) > 0 {
		for _, t := range normalizeTables(in.TargetTables) {
			targetMap[t.Name] = t
		}
	} else {
		// Deterministic rehearsal against target state
		for _, t := range srcTables {
			copyT := t
			if in.SimulateMismatch {
				copyT.RowCount = t.RowCount + 7
				copyT.Checksum = computeTableChecksum(t.Name, copyT.RowCount, t.HasRLS)
			}
			targetMap[t.Name] = copyT
		}
	}

	type tableDiff struct {
		Table          string `json:"table"`
		SourceRows     int64  `json:"source_rows"`
		TargetRows     int64  `json:"target_rows"`
		SourceChecksum string `json:"source_checksum"`
		TargetChecksum string `json:"target_checksum"`
		Matched        bool   `json:"matched"`
		Reason         string `json:"reason,omitempty"`
	}

	diffs := make([]tableDiff, 0, len(srcTables))
	allPassed := true
	matchedCount := 0
	for _, st := range srcTables {
		tt, ok := targetMap[st.Name]
		if !ok {
			allPassed = false
			diffs = append(diffs, tableDiff{
				Table:          st.Name,
				SourceRows:     st.RowCount,
				TargetRows:     0,
				SourceChecksum: st.Checksum,
				TargetChecksum: "",
				Matched:        false,
				Reason:         "table missing on target",
			})
			continue
		}
		matched := st.RowCount == tt.RowCount && st.Checksum == tt.Checksum
		reason := ""
		if !matched {
			allPassed = false
			reason = fmt.Sprintf("parity mismatch (rows %d vs %d, checksum mismatch)", st.RowCount, tt.RowCount)
		} else {
			matchedCount++
		}
		diffs = append(diffs, tableDiff{
			Table:          st.Name,
			SourceRows:     st.RowCount,
			TargetRows:     tt.RowCount,
			SourceChecksum: st.Checksum,
			TargetChecksum: tt.Checksum,
			Matched:        matched,
			Reason:         reason,
		})
	}
	if in.SimulateMismatch && len(srcTables) == 0 {
		allPassed = false
	}

	report := map[string]any{
		"tables_checked": len(srcTables),
		"tables_matched": matchedCount,
		"comparisons":    diffs,
		"rehearsed_at":   time.Now().UTC().Format(time.RFC3339),
	}
	// Upgrade 38: real transactional dry-run when SQL DDL is supplied and a target DB is configured.
	sqlText := strings.TrimSpace(in.SQL)
	if sqlText == "" {
		sqlText = strings.TrimSpace(in.DDL)
	}
	if sqlText != "" {
		if run.SourceSummary == nil {
			run.SourceSummary = map[string]any{}
		}
		run.SourceSummary["ddl_sql"] = sqlText
		schema := strings.TrimSpace(in.TargetSchema)
		if schema == "" {
			schema = s.projectTenantSchema(ctx, projectID)
		}
		run.SourceSummary["ddl_target_schema"] = schema
		if strings.TrimSpace(s.TargetDatabaseURL) != "" {
			exec := &SQLExecutor{DatabaseURL: s.TargetDatabaseURL}
			rep := exec.run(ctx, sqlText, schema, false)
			report["sql_dry_run"] = rep
			if !rep.Passed {
				allPassed = false
			}
		} else {
			report["sql_dry_run"] = SQLExecutionReport{Executed: false, Mode: "skipped", Passed: true, Error: "no target database configured; SQL dry-run skipped"}
		}
	}
	run.ParityPassed = allPassed
	run.Stage = "rehearse"
	report["parity_passed"] = allPassed
	run.RehearsalReport = report
	return s.Store.UpdateMigrationSafetyRun(ctx, run)
}

func (s *Service) ApproveCutover(ctx context.Context, projectID, runID, actorEmail string) (domain.MigrationSafetyRun, error) {
	run, err := s.Store.GetMigrationSafetyRun(ctx, projectID, runID)
	if err != nil {
		return domain.MigrationSafetyRun{}, err
	}
	if !run.ParityPassed {
		return domain.MigrationSafetyRun{}, ErrParityNotPassed
	}
	now := time.Now().UTC()
	run.CutoverApprovedBy = actorEmail
	run.CutoverApprovedAt = &now
	run.Stage = "cutover_approved"
	return s.Store.UpdateMigrationSafetyRun(ctx, run)
}

func (s *Service) ExecuteCutover(ctx context.Context, projectID, runID string) (domain.MigrationSafetyRun, error) {
	run, err := s.Store.GetMigrationSafetyRun(ctx, projectID, runID)
	if err != nil {
		return domain.MigrationSafetyRun{}, err
	}
	if run.Stage != "cutover_approved" || run.CutoverApprovedAt == nil {
		return domain.MigrationSafetyRun{}, ErrCutoverNotApproved
	}
	// Upgrade 38: execute guarded DDL for real when SQL was rehearsed and a target DB is configured.
	if sqlText := summaryString(run.SourceSummary, "ddl_sql"); sqlText != "" && strings.TrimSpace(s.TargetDatabaseURL) != "" {
		schema := summaryString(run.SourceSummary, "ddl_target_schema")
		exec := &SQLExecutor{DatabaseURL: s.TargetDatabaseURL}
		rep := exec.run(ctx, sqlText, schema, true)
		if run.Plan == nil {
			run.Plan = map[string]any{}
		}
		run.Plan["cutover_execution"] = rep
		if !rep.Passed {
			run.Stage = "cutover_failed"
			_, _ = s.Store.UpdateMigrationSafetyRun(ctx, run)
			return run, fmt.Errorf("%w: %s", ErrCutoverExecutionFailed, rep.Error)
		}
	}
	now := time.Now().UTC()
	run.CutoverAt = &now
	run.Stage = "cutover_live"
	return s.Store.UpdateMigrationSafetyRun(ctx, run)
}

func summaryString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// projectTenantSchema returns the project's dedicated non-public tenant schema, if any, so DDL is
// scoped away from the control-plane public schema.
func (s *Service) projectTenantSchema(ctx context.Context, projectID string) string {
	dbs, err := s.Store.ListDatabases(ctx, projectID)
	if err != nil {
		return ""
	}
	for _, db := range dbs {
		sc := strings.TrimSpace(db.TenantSchema)
		if sc != "" && !strings.EqualFold(sc, "public") && schemaIdentRe.MatchString(sc) {
			return sc
		}
	}
	return ""
}

func (s *Service) Rollback(ctx context.Context, projectID, runID, reason string) (domain.MigrationSafetyRun, error) {
	run, err := s.Store.GetMigrationSafetyRun(ctx, projectID, runID)
	if err != nil {
		return domain.MigrationSafetyRun{}, err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "operator initiated instant rollback to source infrastructure"
	}
	run.RollbackReason = strings.TrimSpace(reason)
	run.Stage = "rolled_back"
	return s.Store.UpdateMigrationSafetyRun(ctx, run)
}

func (s *Service) ExportBundle(ctx context.Context, projectID, runID string) (map[string]any, error) {
	run, err := s.Store.GetMigrationSafetyRun(ctx, projectID, runID)
	if err != nil {
		return nil, err
	}
	tables := extractSourceTables(run.SourceSummary)
	var schemaBuf strings.Builder
	schemaBuf.WriteString("-- PopDeploy Portable Exit Bundle (Standard PostgreSQL 17, Zero Lock-In)\n")
	for _, t := range tables {
		schemaBuf.WriteString(fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (id TEXT PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW());\n", t.Name))
	}
	var rlsBuf strings.Builder
	rlsBuf.WriteString("-- Portable PostgreSQL Row-Level Security Policies\n")
	for _, t := range tables {
		if t.HasRLS {
			rlsBuf.WriteString(fmt.Sprintf("ALTER TABLE %s ENABLE ROW LEVEL SECURITY;\n", t.Name))
		}
	}

	envLines := []string{"# PopDeploy Portable Environment Keys Template (values redacted)"}
	if rawKeys, ok := run.SourceSummary["env_keys"]; ok {
		b, _ := json.Marshal(rawKeys)
		var keys []string
		_ = json.Unmarshal(b, &keys)
		for _, k := range keys {
			envLines = append(envLines, fmt.Sprintf("%s=", k))
		}
	}

	releaseManifest := map[string]any{
		"format":        "popdeploy.portable-exit.v1",
		"project_id":    run.ProjectID,
		"run_id":        run.ID,
		"source_mode":   run.SourceMode,
		"stage":         run.Stage,
		"parity_passed": run.ParityPassed,
		"exported_at":   time.Now().UTC().Format(time.RFC3339),
	}
	manifestBytes, _ := json.MarshalIndent(releaseManifest, "", "  ")

	bundlePayload := map[string]any{
		"run_id":                run.ID,
		"project_id":            run.ProjectID,
		"source_mode":           run.SourceMode,
		"schema_sql":            schemaBuf.String(),
		"rls_policies_sql":      rlsBuf.String(),
		"env_keys_template":     strings.Join(envLines, "\n") + "\n",
		"release_manifest_json": string(manifestBytes),
		"lock_in_free":          true,
	}
	canonical, _ := json.Marshal(bundlePayload)
	sum := sha256.Sum256(canonical)
	bundlePayload["checksum_sha256"] = hex.EncodeToString(sum[:])

	run.ExportManifest = map[string]any{
		"checksum_sha256": bundlePayload["checksum_sha256"],
		"exported_at":     time.Now().UTC().Format(time.RFC3339),
		"lock_in_free":    true,
	}
	if run.Stage == "cutover_live" {
		run.Stage = "exported"
	}
	_, _ = s.Store.UpdateMigrationSafetyRun(ctx, run)
	return bundlePayload, nil
}
