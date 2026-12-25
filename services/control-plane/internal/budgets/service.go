package budgets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	ErrInvalidEnforcementMode = errors.New("enforcement_mode must be warn_only, throttle_non_critical, or block_paid_overages")
	ErrInvalidLimit           = errors.New("monthly_limit_cents must be >= 0")
	ErrBudgetNotConfigured    = errors.New("project budget is not configured")
	ErrBudgetHardCapExceeded  = errors.New("project monthly spend cap reached; paid overages are blocked by budget guardrail")
)

type Service struct {
	Store store.Store
}

// CheckSpendAllowed returns ErrBudgetHardCapExceeded when the project has configured
// a budget guardrail with enforcement_mode == "block_paid_overages" and hard_cap_triggered == true.
// Projects without a configured budget are completely unaffected.
func CheckSpendAllowed(ctx context.Context, st store.Store, projectID string) error {
	if st == nil || strings.TrimSpace(projectID) == "" {
		return nil
	}
	b, ok, err := st.GetProjectBudget(ctx, projectID)
	if err != nil || !ok {
		return nil
	}
	if b.HardCapTriggered && b.EnforcementMode == "block_paid_overages" {
		return ErrBudgetHardCapExceeded
	}
	return nil
}

func isValidEnforcementMode(mode string) bool {
	switch mode {
	case "warn_only", "throttle_non_critical", "block_paid_overages":
		return true
	default:
		return false
	}
}

func normalizeThresholds(in []int) []int {
	if len(in) == 0 {
		return []int{50, 80, 100}
	}
	seen := map[int]bool{}
	out := make([]int, 0, len(in))
	for _, t := range in {
		if t > 0 && t <= 1000 && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []int{50, 80, 100}
	}
	sort.Ints(out)
	return out
}

func utilizationPct(spend, limit int64) float64 {
	if limit <= 0 {
		return 0
	}
	return math.Round((float64(spend)/float64(limit))*10000) / 100
}

func budgetStatus(b domain.ProjectBudget, configured bool) string {
	if !configured || b.MonthlyLimitCents <= 0 {
		return "unconfigured"
	}
	if b.HardCapTriggered {
		return "hard_cap_triggered"
	}
	pct := utilizationPct(b.CurrentSpendCents, b.MonthlyLimitCents)
	if pct >= 100 {
		return "over_limit"
	}
	if pct >= 80 {
		return "warning"
	}
	return "healthy"
}

type BudgetSummary struct {
	Configured     bool                        `json:"configured"`
	Budget         domain.ProjectBudget        `json:"budget"`
	UtilizationPct float64                     `json:"utilization_pct"`
	Status         string                      `json:"status"`
	Events         []domain.ProjectBudgetEvent `json:"events"`
}

func (s *Service) GetSummary(ctx context.Context, orgID, projectID string) (BudgetSummary, error) {
	b, ok, err := s.Store.GetProjectBudget(ctx, projectID)
	if err != nil {
		return BudgetSummary{}, err
	}
	if !ok {
		b = domain.ProjectBudget{
			OrgID:           orgID,
			ProjectID:       projectID,
			AlertThresholds: []int{50, 80, 100},
			EnforcementMode: "warn_only",
		}
	}
	events, err := s.Store.ListProjectBudgetEvents(ctx, projectID, 30)
	if err != nil {
		return BudgetSummary{}, err
	}
	return BudgetSummary{
		Configured:     ok,
		Budget:         b,
		UtilizationPct: utilizationPct(b.CurrentSpendCents, b.MonthlyLimitCents),
		Status:         budgetStatus(b, ok),
		Events:         events,
	}, nil
}

type UpsertInput struct {
	OrgID             string
	ProjectID         string
	MonthlyLimitCents int64
	AlertThresholds   []int
	EnforcementMode   string
	UpdatedBy         string
}

func (s *Service) Upsert(ctx context.Context, in UpsertInput) (BudgetSummary, error) {
	if in.MonthlyLimitCents < 0 {
		return BudgetSummary{}, ErrInvalidLimit
	}
	mode := strings.TrimSpace(in.EnforcementMode)
	if mode == "" {
		mode = "warn_only"
	}
	if !isValidEnforcementMode(mode) {
		return BudgetSummary{}, ErrInvalidEnforcementMode
	}
	existing, ok, err := s.Store.GetProjectBudget(ctx, in.ProjectID)
	if err != nil {
		return BudgetSummary{}, err
	}
	b := domain.ProjectBudget{
		OrgID:              in.OrgID,
		ProjectID:          in.ProjectID,
		MonthlyLimitCents:  in.MonthlyLimitCents,
		AlertThresholds:    normalizeThresholds(in.AlertThresholds),
		EnforcementMode:    mode,
		UpdatedBy:          in.UpdatedBy,
	}
	if ok {
		b.ID = existing.ID
		b.CurrentSpendCents = existing.CurrentSpendCents
		b.LastAlertThreshold = existing.LastAlertThreshold
		b.HardCapTriggered = existing.HardCapTriggered
		b.CreatedAt = existing.CreatedAt
	}
	if b.MonthlyLimitCents > 0 && b.CurrentSpendCents >= b.MonthlyLimitCents && b.EnforcementMode != "warn_only" {
		b.HardCapTriggered = true
	} else if b.MonthlyLimitCents == 0 || b.CurrentSpendCents < b.MonthlyLimitCents || b.EnforcementMode == "warn_only" {
		b.HardCapTriggered = false
	}
	if _, err := s.Store.UpsertProjectBudget(ctx, b); err != nil {
		return BudgetSummary{}, err
	}
	return s.GetSummary(ctx, in.OrgID, in.ProjectID)
}

func (s *Service) RecordSpend(ctx context.Context, orgID, projectID string, deltaCents int64, source, note string) (BudgetSummary, error) {
	b, ok, err := s.Store.GetProjectBudget(ctx, projectID)
	if err != nil {
		return BudgetSummary{}, err
	}
	if !ok {
		return BudgetSummary{}, ErrBudgetNotConfigured
	}
	if deltaCents < 0 {
		deltaCents = 0
	}
	b.CurrentSpendCents += deltaCents

	msg := fmt.Sprintf("Recorded %d cents spend", deltaCents)
	if strings.TrimSpace(source) != "" {
		msg += " from " + strings.TrimSpace(source)
	}
	if strings.TrimSpace(note) != "" {
		msg += " (" + strings.TrimSpace(note) + ")"
	}
	_, _ = s.Store.RecordProjectBudgetEvent(ctx, domain.ProjectBudgetEvent{
		OrgID:      orgID,
		ProjectID:  projectID,
		EventType:  "spend_recorded",
		SpendCents: b.CurrentSpendCents,
		LimitCents: b.MonthlyLimitCents,
		Message:    msg,
	})

	if b.MonthlyLimitCents > 0 {
		pct := utilizationPct(b.CurrentSpendCents, b.MonthlyLimitCents)
		for _, th := range normalizeThresholds(b.AlertThresholds) {
			if pct >= float64(th) && th > b.LastAlertThreshold {
				b.LastAlertThreshold = th
				_, _ = s.Store.RecordProjectBudgetEvent(ctx, domain.ProjectBudgetEvent{
					OrgID:        orgID,
					ProjectID:    projectID,
					EventType:    "threshold_alert",
					ThresholdPct: th,
					SpendCents:   b.CurrentSpendCents,
					LimitCents:   b.MonthlyLimitCents,
					Message:      fmt.Sprintf("Budget alert: spend reached %.1f%% (threshold %d%%)", pct, th),
				})
			}
		}
		if b.CurrentSpendCents >= b.MonthlyLimitCents && b.EnforcementMode != "warn_only" && !b.HardCapTriggered {
			b.HardCapTriggered = true
			_, _ = s.Store.RecordProjectBudgetEvent(ctx, domain.ProjectBudgetEvent{
				OrgID:        orgID,
				ProjectID:    projectID,
				EventType:    "hard_cap_triggered",
				ThresholdPct: 100,
				SpendCents:   b.CurrentSpendCents,
				LimitCents:   b.MonthlyLimitCents,
				Message:      fmt.Sprintf("Hard spend cap triggered (%s): %d/%d cents", b.EnforcementMode, b.CurrentSpendCents, b.MonthlyLimitCents),
			})
		}
	}

	if _, err := s.Store.UpsertProjectBudget(ctx, b); err != nil {
		return BudgetSummary{}, err
	}
	return s.GetSummary(ctx, orgID, projectID)
}

func (s *Service) Reset(ctx context.Context, orgID, projectID, actorEmail string) (BudgetSummary, error) {
	b, ok, err := s.Store.GetProjectBudget(ctx, projectID)
	if err != nil {
		return BudgetSummary{}, err
	}
	if !ok {
		return BudgetSummary{}, ErrBudgetNotConfigured
	}
	b.CurrentSpendCents = 0
	b.HardCapTriggered = false
	b.LastAlertThreshold = 0
	b.UpdatedBy = actorEmail
	if _, err := s.Store.UpsertProjectBudget(ctx, b); err != nil {
		return BudgetSummary{}, err
	}
	_, _ = s.Store.RecordProjectBudgetEvent(ctx, domain.ProjectBudgetEvent{
		OrgID:      orgID,
		ProjectID:  projectID,
		EventType:  "hard_cap_cleared",
		SpendCents: 0,
		LimitCents: b.MonthlyLimitCents,
		Message:    "Monthly spend reset and hard cap cleared by " + actorEmail,
	})
	return s.GetSummary(ctx, orgID, projectID)
}
