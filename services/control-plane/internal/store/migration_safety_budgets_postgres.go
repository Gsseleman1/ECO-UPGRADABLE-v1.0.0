package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func marshalJSONOrEmpty(v any, fallback string) []byte {
	if v == nil {
		return []byte(fallback)
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return []byte(fallback)
	}
	return b
}

func scanMigrationSafetyRun(row pgx.Row) (domain.MigrationSafetyRun, error) {
	var r domain.MigrationSafetyRun
	var srcRaw, planRaw, rehRaw, expRaw []byte
	err := row.Scan(
		&r.ID, &r.OrgID, &r.ProjectID, &r.SourceMode, &r.Stage,
		&srcRaw, &planRaw, &rehRaw, &r.ParityPassed,
		&r.CutoverApprovedBy, &r.CutoverApprovedAt, &r.CutoverAt,
		&r.RollbackReason, &expRaw, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.MigrationSafetyRun{}, ErrNotFound
		}
		return domain.MigrationSafetyRun{}, mapPGError(err)
	}
	r.SourceSummary = map[string]any{}
	r.Plan = map[string]any{}
	r.RehearsalReport = map[string]any{}
	r.ExportManifest = map[string]any{}
	if len(srcRaw) > 0 {
		_ = json.Unmarshal(srcRaw, &r.SourceSummary)
	}
	if len(planRaw) > 0 {
		_ = json.Unmarshal(planRaw, &r.Plan)
	}
	if len(rehRaw) > 0 {
		_ = json.Unmarshal(rehRaw, &r.RehearsalReport)
	}
	if len(expRaw) > 0 {
		_ = json.Unmarshal(expRaw, &r.ExportManifest)
	}
	return r, nil
}

func (s *PostgresStore) ListMigrationSafetyRuns(ctx context.Context, projectID string, limit int) ([]domain.MigrationSafetyRun, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, project_id, source_mode, stage,
		       source_summary_json, plan_json, rehearsal_report_json, parity_passed,
		       cutover_approved_by, cutover_approved_at, cutover_at,
		       rollback_reason, export_manifest_json, created_by, created_at, updated_at
		FROM migration_safety_runs
		WHERE project_id = $1
		ORDER BY updated_at DESC
		LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.MigrationSafetyRun, 0)
	for rows.Next() {
		r, err := scanMigrationSafetyRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetMigrationSafetyRun(ctx context.Context, projectID, runID string) (domain.MigrationSafetyRun, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, org_id, project_id, source_mode, stage,
		       source_summary_json, plan_json, rehearsal_report_json, parity_passed,
		       cutover_approved_by, cutover_approved_at, cutover_at,
		       rollback_reason, export_manifest_json, created_by, created_at, updated_at
		FROM migration_safety_runs
		WHERE project_id = $1 AND id = $2`, projectID, runID)
	return scanMigrationSafetyRun(row)
}

func (s *PostgresStore) CreateMigrationSafetyRun(ctx context.Context, run domain.MigrationSafetyRun) (domain.MigrationSafetyRun, error) {
	now := time.Now().UTC()
	if run.ID == "" {
		run.ID = NewID("mrun")
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	row := s.pool.QueryRow(ctx, `
		INSERT INTO migration_safety_runs (
			id, org_id, project_id, source_mode, stage,
			source_summary_json, plan_json, rehearsal_report_json, parity_passed,
			cutover_approved_by, cutover_approved_at, cutover_at,
			rollback_reason, export_manifest_json, created_by, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		RETURNING id, org_id, project_id, source_mode, stage,
		          source_summary_json, plan_json, rehearsal_report_json, parity_passed,
		          cutover_approved_by, cutover_approved_at, cutover_at,
		          rollback_reason, export_manifest_json, created_by, created_at, updated_at`,
		run.ID, run.OrgID, run.ProjectID, run.SourceMode, run.Stage,
		marshalJSONOrEmpty(run.SourceSummary, "{}"),
		marshalJSONOrEmpty(run.Plan, "{}"),
		marshalJSONOrEmpty(run.RehearsalReport, "{}"),
		run.ParityPassed,
		run.CutoverApprovedBy, run.CutoverApprovedAt, run.CutoverAt,
		run.RollbackReason,
		marshalJSONOrEmpty(run.ExportManifest, "{}"),
		run.CreatedBy, run.CreatedAt, run.UpdatedAt,
	)
	return scanMigrationSafetyRun(row)
}

func (s *PostgresStore) UpdateMigrationSafetyRun(ctx context.Context, run domain.MigrationSafetyRun) (domain.MigrationSafetyRun, error) {
	run.UpdatedAt = time.Now().UTC()
	row := s.pool.QueryRow(ctx, `
		UPDATE migration_safety_runs
		SET source_mode = $3,
		    stage = $4,
		    source_summary_json = $5,
		    plan_json = $6,
		    rehearsal_report_json = $7,
		    parity_passed = $8,
		    cutover_approved_by = $9,
		    cutover_approved_at = $10,
		    cutover_at = $11,
		    rollback_reason = $12,
		    export_manifest_json = $13,
		    updated_at = $14
		WHERE project_id = $1 AND id = $2
		RETURNING id, org_id, project_id, source_mode, stage,
		          source_summary_json, plan_json, rehearsal_report_json, parity_passed,
		          cutover_approved_by, cutover_approved_at, cutover_at,
		          rollback_reason, export_manifest_json, created_by, created_at, updated_at`,
		run.ProjectID, run.ID, run.SourceMode, run.Stage,
		marshalJSONOrEmpty(run.SourceSummary, "{}"),
		marshalJSONOrEmpty(run.Plan, "{}"),
		marshalJSONOrEmpty(run.RehearsalReport, "{}"),
		run.ParityPassed,
		run.CutoverApprovedBy, run.CutoverApprovedAt, run.CutoverAt,
		run.RollbackReason,
		marshalJSONOrEmpty(run.ExportManifest, "{}"),
		run.UpdatedAt,
	)
	return scanMigrationSafetyRun(row)
}

func (s *PostgresStore) GetProjectBudget(ctx context.Context, projectID string) (domain.ProjectBudget, bool, error) {
	var b domain.ProjectBudget
	var threshRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, org_id, project_id, monthly_limit_cents, current_spend_cents,
		       alert_thresholds_json, enforcement_mode, hard_cap_triggered,
		       last_alert_threshold, updated_by, created_at, updated_at
		FROM project_budgets
		WHERE project_id = $1`, projectID).Scan(
		&b.ID, &b.OrgID, &b.ProjectID, &b.MonthlyLimitCents, &b.CurrentSpendCents,
		&threshRaw, &b.EnforcementMode, &b.HardCapTriggered,
		&b.LastAlertThreshold, &b.UpdatedBy, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ProjectBudget{}, false, nil
		}
		return domain.ProjectBudget{}, false, mapPGError(err)
	}
	b.AlertThresholds = []int{50, 80, 100}
	if len(threshRaw) > 0 {
		_ = json.Unmarshal(threshRaw, &b.AlertThresholds)
	}
	return b, true, nil
}

func (s *PostgresStore) UpsertProjectBudget(ctx context.Context, b domain.ProjectBudget) (domain.ProjectBudget, error) {
	now := time.Now().UTC()
	if b.ID == "" {
		b.ID = NewID("bdg")
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = now
	}
	b.UpdatedAt = now
	if len(b.AlertThresholds) == 0 {
		b.AlertThresholds = []int{50, 80, 100}
	}
	var out domain.ProjectBudget
	var threshRaw []byte
	err := s.pool.QueryRow(ctx, `
		INSERT INTO project_budgets (
			id, org_id, project_id, monthly_limit_cents, current_spend_cents,
			alert_thresholds_json, enforcement_mode, hard_cap_triggered,
			last_alert_threshold, updated_by, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (project_id) DO UPDATE SET
			monthly_limit_cents = EXCLUDED.monthly_limit_cents,
			current_spend_cents = EXCLUDED.current_spend_cents,
			alert_thresholds_json = EXCLUDED.alert_thresholds_json,
			enforcement_mode = EXCLUDED.enforcement_mode,
			hard_cap_triggered = EXCLUDED.hard_cap_triggered,
			last_alert_threshold = EXCLUDED.last_alert_threshold,
			updated_by = EXCLUDED.updated_by,
			updated_at = EXCLUDED.updated_at
		RETURNING id, org_id, project_id, monthly_limit_cents, current_spend_cents,
		          alert_thresholds_json, enforcement_mode, hard_cap_triggered,
		          last_alert_threshold, updated_by, created_at, updated_at`,
		b.ID, b.OrgID, b.ProjectID, b.MonthlyLimitCents, b.CurrentSpendCents,
		marshalJSONOrEmpty(b.AlertThresholds, "[50,80,100]"),
		b.EnforcementMode, b.HardCapTriggered, b.LastAlertThreshold,
		b.UpdatedBy, b.CreatedAt, b.UpdatedAt,
	).Scan(
		&out.ID, &out.OrgID, &out.ProjectID, &out.MonthlyLimitCents, &out.CurrentSpendCents,
		&threshRaw, &out.EnforcementMode, &out.HardCapTriggered,
		&out.LastAlertThreshold, &out.UpdatedBy, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return domain.ProjectBudget{}, mapPGError(err)
	}
	out.AlertThresholds = []int{50, 80, 100}
	if len(threshRaw) > 0 {
		_ = json.Unmarshal(threshRaw, &out.AlertThresholds)
	}
	return out, nil
}

func (s *PostgresStore) RecordProjectBudgetEvent(ctx context.Context, ev domain.ProjectBudgetEvent) (domain.ProjectBudgetEvent, error) {
	if ev.ID == "" {
		ev.ID = NewID("bev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO project_budget_events (
			id, org_id, project_id, event_type, threshold_pct, spend_cents, limit_cents, message, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id, org_id, project_id, event_type, threshold_pct, spend_cents, limit_cents, message, created_at`,
		ev.ID, ev.OrgID, ev.ProjectID, ev.EventType, ev.ThresholdPct, ev.SpendCents, ev.LimitCents, ev.Message, ev.CreatedAt,
	).Scan(&ev.ID, &ev.OrgID, &ev.ProjectID, &ev.EventType, &ev.ThresholdPct, &ev.SpendCents, &ev.LimitCents, &ev.Message, &ev.CreatedAt)
	if err != nil {
		return domain.ProjectBudgetEvent{}, mapPGError(err)
	}
	return ev, nil
}

func (s *PostgresStore) ListProjectBudgetEvents(ctx context.Context, projectID string, limit int) ([]domain.ProjectBudgetEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, project_id, event_type, threshold_pct, spend_cents, limit_cents, message, created_at
		FROM project_budget_events
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.ProjectBudgetEvent, 0)
	for rows.Next() {
		var ev domain.ProjectBudgetEvent
		if err := rows.Scan(&ev.ID, &ev.OrgID, &ev.ProjectID, &ev.EventType, &ev.ThresholdPct, &ev.SpendCents, &ev.LimitCents, &ev.Message, &ev.CreatedAt); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
