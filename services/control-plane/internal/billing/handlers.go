package billing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store store.Store
}

func currentMonthWindow(now time.Time) (time.Time, time.Time) {
	u := now.UTC()
	start := time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0)
}

// defaultPlanForOrg returns the plan an org without an org_subscriptions row should
// start on: organizations.plan when it names a known billing plan, otherwise "free".
func (h *Handler) defaultPlanForOrg(ctx context.Context, org domain.Organization) string {
	candidate := strings.ToLower(strings.TrimSpace(org.Plan))
	if candidate == "" || candidate == "free" {
		return "free"
	}
	if _, err := h.Store.GetBillingPlan(ctx, candidate); err == nil {
		return candidate
	}
	return "free"
}

func (h *Handler) ensureSubscription(ctx context.Context, orgID string) (domain.OrgSubscription, domain.BillingPlan, error) {
	sub, err := h.Store.GetOrgSubscription(ctx, orgID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return domain.OrgSubscription{}, domain.BillingPlan{}, err
		}
		// Verify org exists
		org, oerr := h.Store.GetOrg(ctx, orgID)
		if oerr != nil {
			return domain.OrgSubscription{}, domain.BillingPlan{}, oerr
		}
		// Fall back to the org's declared plan when it names a known billing plan.
		defaultPlan := h.defaultPlanForOrg(ctx, org)
		pStart, pEnd := currentMonthWindow(time.Now().UTC())
		sub = domain.OrgSubscription{
			ID:                 "sub_default_" + orgID,
			OrgID:              orgID,
			PlanID:             defaultPlan,
			Status:             "active",
			BillingEmail:       "",
			CurrentPeriodStart: pStart,
			CurrentPeriodEnd:   pEnd,
			CreatedAt:          pStart,
			UpdatedAt:          pStart,
		}
	}
	plan, err := h.Store.GetBillingPlan(ctx, sub.PlanID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			plan, err = h.Store.GetBillingPlan(ctx, "free")
		}
		if err != nil {
			return domain.OrgSubscription{}, domain.BillingPlan{}, err
		}
	}
	return sub, plan, nil
}

// ComputeQuotaUsage evaluates period usage rows against a billing plan's included quotas and overage rates.
func ComputeQuotaUsage(plan domain.BillingPlan, rows []store.MeterRow) ([]domain.QuotaUsage, int) {
	usedByMeter := make(map[string]float64, len(rows))
	metersSet := make(map[string]struct{})
	for _, r := range rows {
		usedByMeter[r.Meter] += r.Quantity
		metersSet[r.Meter] = struct{}{}
	}
	for m := range plan.IncludedQuotas {
		metersSet[m] = struct{}{}
	}
	meters := make([]string, 0, len(metersSet))
	for m := range metersSet {
		meters = append(meters, m)
	}
	sort.Strings(meters)

	out := make([]domain.QuotaUsage, 0, len(meters))
	totalOverageCents := 0
	for _, m := range meters {
		included := plan.IncludedQuotas[m]
		used := usedByMeter[m]
		overage := 0.0
		if used > included {
			overage = used - included
		}
		rate, hasRate := plan.OverageRates[m]
		if !hasRate {
			rate = store.MeterPrice(m)
		}
		overageCost := math.Round(overage*rate*100) / 100
		totalOverageCents += int(math.Round(overage * rate))

		pct := 0.0
		if included > 0 {
			pct = math.Round((used/included)*1000) / 10
		} else if used > 0 {
			pct = 100
		}
		status := "ok"
		if overage > 0 {
			status = "exceeded"
		} else if pct >= 80 {
			status = "warning"
		}
		out = append(out, domain.QuotaUsage{
			Meter:            m,
			Included:         included,
			Used:             used,
			Overage:          overage,
			UtilizationPct:   pct,
			OverageRateCents: rate,
			OverageCostCents: overageCost,
			Status:           status,
		})
	}
	return out, totalOverageCents
}

// ListPlans handles GET /api/v1/billing/plans.
func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.Store.ListBillingPlans(r.Context(), true)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list billing plans", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

// GetSubscription handles GET /api/v1/orgs/{orgId}/billing/subscription.
func (h *Handler) GetSubscription(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	sub, plan, err := h.ensureSubscription(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load subscription", nil)
		return
	}
	rows, err := h.Store.GetOrgUsageInPeriod(r.Context(), orgID, sub.CurrentPeriodStart, sub.CurrentPeriodEnd)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to aggregate period usage", nil)
		return
	}
	quotas, overageCents := ComputeQuotaUsage(plan, rows)
	warnings := make([]string, 0)
	for _, q := range quotas {
		if q.Status == "exceeded" {
			warnings = append(warnings, fmt.Sprintf("%s exceeded included quota (%.0f/%.0f)", q.Meter, q.Used, q.Included))
		} else if q.Status == "warning" {
			warnings = append(warnings, fmt.Sprintf("%s at %.1f%% of included quota", q.Meter, q.UtilizationPct))
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"subscription":            sub,
		"plan":                    plan,
		"quotas":                  quotas,
		"estimated_overage_cents": overageCents,
		"estimated_total_cents":   plan.MonthlyBaseCents + overageCents,
		"warnings":                warnings,
	})
}

type updateSubscriptionRequest struct {
	PlanID       string `json:"plan_id"`
	BillingEmail string `json:"billing_email"`
}

// UpdateSubscription handles PUT /api/v1/orgs/{orgId}/billing/subscription.
func (h *Handler) UpdateSubscription(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(r.Context())

	var req updateSubscriptionRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	planID := strings.ToLower(strings.TrimSpace(req.PlanID))
	if planID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_plan_id", "plan_id is required (free, pro, or enterprise)", nil)
		return
	}
	plan, err := h.Store.GetBillingPlan(r.Context(), planID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_plan", "unknown billing plan: "+planID, nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to verify billing plan", nil)
		return
	}

	prevPlan := "free"
	if existing, err := h.Store.GetOrgSubscription(r.Context(), orgID); err == nil {
		prevPlan = existing.PlanID
	}

	pStart, pEnd := currentMonthWindow(time.Now().UTC())
	updated, err := h.Store.UpsertOrgSubscription(r.Context(), domain.OrgSubscription{
		OrgID:              orgID,
		PlanID:             plan.ID,
		Status:             "active",
		BillingEmail:       strings.TrimSpace(req.BillingEmail),
		CurrentPeriodStart: pStart,
		CurrentPeriodEnd:   pEnd,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update subscription", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ActorID:      actor.ID,
		Action:       "billing.plan_changed",
		ResourceType: "org_subscription",
		ResourceID:   updated.ID,
		Metadata: map[string]any{
			"previous_plan": prevPlan,
			"new_plan":      updated.PlanID,
			"billing_email": updated.BillingEmail,
		},
	})

	rows, _ := h.Store.GetOrgUsageInPeriod(r.Context(), orgID, updated.CurrentPeriodStart, updated.CurrentPeriodEnd)
	quotas, overageCents := ComputeQuotaUsage(plan, rows)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"subscription":            updated,
		"plan":                    plan,
		"quotas":                  quotas,
		"estimated_overage_cents": overageCents,
		"estimated_total_cents":   plan.MonthlyBaseCents + overageCents,
	})
}

// ListInvoices handles GET /api/v1/orgs/{orgId}/billing/invoices.
func (h *Handler) ListInvoices(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	invoices, err := h.Store.ListInvoices(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list invoices", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"invoices": invoices})
}

type generateInvoiceRequest struct {
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
}

// GenerateInvoice handles POST /api/v1/orgs/{orgId}/billing/invoices/generate.
func (h *Handler) GenerateInvoice(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(r.Context())

	var req generateInvoiceRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
			return
		}
	}

	sub, plan, err := h.ensureSubscription(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load subscription", nil)
		return
	}

	// Ensure a real persisted subscription exists if generating an invoice for an org on default free plan
	subID := sub.ID
	if strings.HasPrefix(subID, "sub_default_") {
		persisted, err := h.Store.UpsertOrgSubscription(r.Context(), domain.OrgSubscription{
			OrgID:              orgID,
			PlanID:             plan.ID,
			Status:             "active",
			BillingEmail:       sub.BillingEmail,
			CurrentPeriodStart: sub.CurrentPeriodStart,
			CurrentPeriodEnd:   sub.CurrentPeriodEnd,
		})
		if err == nil {
			sub = persisted
			subID = persisted.ID
		} else {
			subID = ""
		}
	}

	periodStart, periodEnd := sub.CurrentPeriodStart, sub.CurrentPeriodEnd
	if strings.TrimSpace(req.PeriodStart) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(req.PeriodStart))
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_period_start", "period_start must be RFC3339", nil)
			return
		}
		periodStart = t.UTC()
	}
	if strings.TrimSpace(req.PeriodEnd) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(req.PeriodEnd))
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_period_end", "period_end must be RFC3339", nil)
			return
		}
		periodEnd = t.UTC()
	}
	if !periodEnd.After(periodStart) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_period", "period_end must be after period_start", nil)
		return
	}

	rows, err := h.Store.GetOrgUsageInPeriod(r.Context(), orgID, periodStart, periodEnd)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to aggregate usage events", nil)
		return
	}
	quotas, _ := ComputeQuotaUsage(plan, rows)

	lineItems := make([]domain.InvoiceLineItem, 0, len(quotas)+1)
	lineItems = append(lineItems, domain.InvoiceLineItem{
		Code:           "plan." + plan.ID,
		Description:    fmt.Sprintf("%s Plan — Monthly Base (%s)", plan.Name, periodStart.Format("Jan 2006")),
		Quantity:       1,
		BillableUnits:  1,
		UnitPriceCents: float64(plan.MonthlyBaseCents),
		AmountCents:    plan.MonthlyBaseCents,
	})

	overageCents := 0
	for _, q := range quotas {
		if q.Overage <= 0 {
			continue
		}
		amt := int(math.Round(q.Overage * q.OverageRateCents))
		overageCents += amt
		lineItems = append(lineItems, domain.InvoiceLineItem{
			Code:           "overage." + q.Meter,
			Description:    fmt.Sprintf("Usage overage: %s (%.0f used vs %.0f included)", q.Meter, q.Used, q.Included),
			Meter:          q.Meter,
			Quantity:       q.Used,
			Included:       q.Included,
			BillableUnits:  q.Overage,
			UnitPriceCents: q.OverageRateCents,
			AmountCents:    amt,
		})
	}

	existing, _ := h.Store.ListInvoices(r.Context(), orgID)
	ym := periodStart.UTC().Format("200601")
	seq := 1
	prefix := "INV-" + ym + "-"
	for _, inv := range existing {
		if strings.HasPrefix(inv.InvoiceNumber, prefix) {
			seq++
		}
	}

	now := time.Now().UTC()
	var created domain.Invoice
	for attempt := 0; attempt < 50; attempt++ {
		num := fmt.Sprintf("INV-%s-%04d", ym, seq+attempt)
		created, err = h.Store.CreateInvoice(r.Context(), domain.Invoice{
			OrgID:          orgID,
			SubscriptionID: subID,
			InvoiceNumber:  num,
			PeriodStart:    periodStart,
			PeriodEnd:      periodEnd,
			Status:         "issued",
			SubtotalCents:  plan.MonthlyBaseCents,
			OverageCents:   overageCents,
			TotalCents:     plan.MonthlyBaseCents + overageCents,
			Currency:       "USD",
			LineItems:      lineItems,
			IssuedAt:       &now,
			CreatedAt:      now,
		})
		if err == nil {
			break
		}
		if !errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create invoice", nil)
			return
		}
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusConflict, "invoice_number_conflict", "could not allocate unique invoice number", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ActorID:      actor.ID,
		Action:       "billing.invoice_generated",
		ResourceType: "invoice",
		ResourceID:   created.ID,
		Metadata: map[string]any{
			"invoice_number": created.InvoiceNumber,
			"plan_id":        plan.ID,
			"total_cents":    created.TotalCents,
			"overage_cents":  created.OverageCents,
		},
	})
	httputil.WriteJSON(w, http.StatusCreated, created)
}

// MarkInvoicePaid handles POST /api/v1/orgs/{orgId}/billing/invoices/{invoiceId}/mark-paid.
func (h *Handler) MarkInvoicePaid(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	invoiceID := r.PathValue("invoiceId")
	actor, _ := identity.CurrentUser(r.Context())

	inv, err := h.Store.GetInvoice(r.Context(), orgID, invoiceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "invoice_not_found", "invoice not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load invoice", nil)
		return
	}
	if inv.Status == "void" {
		httputil.WriteError(w, r, http.StatusConflict, "invoice_void", "cannot mark a void invoice as paid", nil)
		return
	}
	if inv.Status == "paid" {
		httputil.WriteJSON(w, http.StatusOK, inv)
		return
	}
	now := time.Now().UTC()
	inv.Status = "paid"
	inv.PaidAt = &now
	updated, err := h.Store.UpdateInvoice(r.Context(), inv)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update invoice", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ActorID:      actor.ID,
		Action:       "billing.invoice_paid",
		ResourceType: "invoice",
		ResourceID:   updated.ID,
		Metadata: map[string]any{
			"invoice_number": updated.InvoiceNumber,
			"total_cents":    updated.TotalCents,
		},
	})
	httputil.WriteJSON(w, http.StatusOK, updated)
}
