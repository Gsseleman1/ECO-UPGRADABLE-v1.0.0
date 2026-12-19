package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanBillingPlan(row pgx.Row) (domain.BillingPlan, error) {
	var p domain.BillingPlan
	var quotasRaw, ratesRaw, featuresRaw []byte
	err := row.Scan(&p.ID, &p.Name, &p.MonthlyBaseCents, &quotasRaw, &ratesRaw, &featuresRaw, &p.IsPublic, &p.CreatedAt)
	if err != nil {
		return p, err
	}
	p.IncludedQuotas = map[string]float64{}
	p.OverageRates = map[string]float64{}
	p.Features = []string{}
	_ = json.Unmarshal(quotasRaw, &p.IncludedQuotas)
	_ = json.Unmarshal(ratesRaw, &p.OverageRates)
	_ = json.Unmarshal(featuresRaw, &p.Features)
	return p, nil
}

func (s *PostgresStore) ListBillingPlans(ctx context.Context, publicOnly bool) ([]domain.BillingPlan, error) {
	q := `SELECT id, name, monthly_base_cents, included_quotas, overage_rates, features, is_public, created_at FROM billing_plans`
	if publicOnly {
		q += ` WHERE is_public = TRUE`
	}
	q += ` ORDER BY monthly_base_cents ASC, id ASC`
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.BillingPlan, 0)
	for rows.Next() {
		p, err := scanBillingPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetBillingPlan(ctx context.Context, planID string) (domain.BillingPlan, error) {
	p, err := scanBillingPlan(s.pool.QueryRow(ctx,
		`SELECT id, name, monthly_base_cents, included_quotas, overage_rates, features, is_public, created_at FROM billing_plans WHERE id=$1`, planID))
	return p, mapPGError(err)
}

func (s *PostgresStore) GetOrgSubscription(ctx context.Context, orgID string) (domain.OrgSubscription, error) {
	var sub domain.OrgSubscription
	err := s.pool.QueryRow(ctx,
		`SELECT id, org_id, plan_id, status, billing_email, current_period_start, current_period_end, created_at, updated_at FROM org_subscriptions WHERE org_id=$1`, orgID).
		Scan(&sub.ID, &sub.OrgID, &sub.PlanID, &sub.Status, &sub.BillingEmail, &sub.CurrentPeriodStart, &sub.CurrentPeriodEnd, &sub.CreatedAt, &sub.UpdatedAt)
	return sub, mapPGError(err)
}

func (s *PostgresStore) UpsertOrgSubscription(ctx context.Context, sub domain.OrgSubscription) (domain.OrgSubscription, error) {
	if sub.ID == "" {
		sub.ID = NewID("sub")
	}
	if sub.Status == "" {
		sub.Status = "active"
	}
	now := time.Now().UTC()
	pStart, pEnd := monthBounds(now)
	if sub.CurrentPeriodStart.IsZero() {
		sub.CurrentPeriodStart = pStart
	}
	if sub.CurrentPeriodEnd.IsZero() {
		sub.CurrentPeriodEnd = pEnd
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.OrgSubscription{}, mapPGError(err)
	}
	defer tx.Rollback(ctx)

	var out domain.OrgSubscription
	err = tx.QueryRow(ctx, `
		INSERT INTO org_subscriptions (id, org_id, plan_id, status, billing_email, current_period_start, current_period_end, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)
		ON CONFLICT (org_id) DO UPDATE SET
			plan_id = EXCLUDED.plan_id,
			status = EXCLUDED.status,
			billing_email = CASE WHEN EXCLUDED.billing_email <> '' THEN EXCLUDED.billing_email ELSE org_subscriptions.billing_email END,
			updated_at = NOW()
		RETURNING id, org_id, plan_id, status, billing_email, current_period_start, current_period_end, created_at, updated_at
	`, sub.ID, sub.OrgID, sub.PlanID, sub.Status, sub.BillingEmail, sub.CurrentPeriodStart, sub.CurrentPeriodEnd, now).
		Scan(&out.ID, &out.OrgID, &out.PlanID, &out.Status, &out.BillingEmail, &out.CurrentPeriodStart, &out.CurrentPeriodEnd, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return domain.OrgSubscription{}, mapPGError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE organizations SET plan=$2, updated_at=NOW() WHERE id=$1`, sub.OrgID, sub.PlanID); err != nil {
		return domain.OrgSubscription{}, mapPGError(err)
	}
	return out, mapPGError(tx.Commit(ctx))
}

func scanInvoice(row pgx.Row) (domain.Invoice, error) {
	var inv domain.Invoice
	var subID *string
	var itemsRaw []byte
	err := row.Scan(&inv.ID, &inv.OrgID, &subID, &inv.InvoiceNumber, &inv.PeriodStart, &inv.PeriodEnd, &inv.Status,
		&inv.SubtotalCents, &inv.OverageCents, &inv.TotalCents, &inv.Currency, &itemsRaw, &inv.IssuedAt, &inv.PaidAt, &inv.CreatedAt)
	if err != nil {
		return inv, err
	}
	if subID != nil {
		inv.SubscriptionID = *subID
	}
	inv.LineItems = []domain.InvoiceLineItem{}
	_ = json.Unmarshal(itemsRaw, &inv.LineItems)
	return inv, nil
}

func (s *PostgresStore) ListInvoices(ctx context.Context, orgID string) ([]domain.Invoice, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, subscription_id, invoice_number, period_start, period_end, status, subtotal_cents, overage_cents, total_cents, currency, line_items, issued_at, paid_at, created_at
		FROM invoices WHERE org_id=$1 ORDER BY created_at DESC, invoice_number DESC
	`, orgID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.Invoice, 0)
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetInvoice(ctx context.Context, orgID, invoiceID string) (domain.Invoice, error) {
	inv, err := scanInvoice(s.pool.QueryRow(ctx, `
		SELECT id, org_id, subscription_id, invoice_number, period_start, period_end, status, subtotal_cents, overage_cents, total_cents, currency, line_items, issued_at, paid_at, created_at
		FROM invoices WHERE org_id=$1 AND id=$2
	`, orgID, invoiceID))
	return inv, mapPGError(err)
}

func (s *PostgresStore) CreateInvoice(ctx context.Context, inv domain.Invoice) (domain.Invoice, error) {
	if inv.ID == "" {
		inv.ID = NewID("inv")
	}
	if inv.Currency == "" {
		inv.Currency = "USD"
	}
	if inv.Status == "" {
		inv.Status = "issued"
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	if inv.LineItems == nil {
		inv.LineItems = []domain.InvoiceLineItem{}
	}
	itemsJSON, _ := json.Marshal(inv.LineItems)
	var subArg any
	if inv.SubscriptionID != "" {
		subArg = inv.SubscriptionID
	}
	out, err := scanInvoice(s.pool.QueryRow(ctx, `
		INSERT INTO invoices (id, org_id, subscription_id, invoice_number, period_start, period_end, status, subtotal_cents, overage_cents, total_cents, currency, line_items, issued_at, paid_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14,$15)
		RETURNING id, org_id, subscription_id, invoice_number, period_start, period_end, status, subtotal_cents, overage_cents, total_cents, currency, line_items, issued_at, paid_at, created_at
	`, inv.ID, inv.OrgID, subArg, inv.InvoiceNumber, inv.PeriodStart, inv.PeriodEnd, inv.Status,
		inv.SubtotalCents, inv.OverageCents, inv.TotalCents, inv.Currency, itemsJSON, inv.IssuedAt, inv.PaidAt, inv.CreatedAt))
	return out, mapPGError(err)
}

func (s *PostgresStore) UpdateInvoice(ctx context.Context, inv domain.Invoice) (domain.Invoice, error) {
	var itemsArg any
	if inv.LineItems != nil {
		itemsArg, _ = json.Marshal(inv.LineItems)
	}
	out, err := scanInvoice(s.pool.QueryRow(ctx, `
		UPDATE invoices SET
			status = COALESCE(NULLIF($3,''), status),
			issued_at = COALESCE($4, issued_at),
			paid_at = COALESCE($5, paid_at),
			line_items = COALESCE($6::jsonb, line_items)
		WHERE org_id=$1 AND id=$2
		RETURNING id, org_id, subscription_id, invoice_number, period_start, period_end, status, subtotal_cents, overage_cents, total_cents, currency, line_items, issued_at, paid_at, created_at
	`, inv.OrgID, inv.ID, inv.Status, inv.IssuedAt, inv.PaidAt, itemsArg))
	return out, mapPGError(err)
}

func (s *PostgresStore) GetOrgUsageInPeriod(ctx context.Context, orgID string, start, end time.Time) ([]MeterRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT meter, COUNT(*), COALESCE(SUM(quantity), 0), COALESCE(MIN(unit), 'count')
		FROM usage_events
		WHERE org_id=$1 AND recorded_at >= $2 AND recorded_at < $3
		GROUP BY meter
		ORDER BY meter ASC
	`, orgID, start, end)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]MeterRow, 0)
	for rows.Next() {
		var r MeterRow
		if err := rows.Scan(&r.Meter, &r.Events, &r.Quantity, &r.Unit); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanRegion(row pgx.Row) (domain.Region, error) {
	var r domain.Region
	var capsRaw []byte
	err := row.Scan(&r.Code, &r.DisplayName, &r.Provider, &r.Jurisdiction, &capsRaw, &r.Status, &r.LatencyTier, &r.CreatedAt)
	if err != nil {
		return r, err
	}
	r.Capabilities = []string{}
	_ = json.Unmarshal(capsRaw, &r.Capabilities)
	return r, nil
}

func (s *PostgresStore) ListRegions(ctx context.Context, capability, jurisdiction string) ([]domain.Region, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT code, display_name, provider, jurisdiction, capabilities, status, latency_tier, created_at
		FROM regions
		ORDER BY CASE WHEN code='global-edge' THEN 0 ELSE 1 END, code ASC
	`)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	capFilter := strings.ToLower(strings.TrimSpace(capability))
	jurFilter := strings.ToUpper(strings.TrimSpace(jurisdiction))
	out := make([]domain.Region, 0)
	for rows.Next() {
		r, err := scanRegion(rows)
		if err != nil {
			return nil, err
		}
		if jurFilter != "" && strings.ToUpper(r.Jurisdiction) != jurFilter {
			continue
		}
		if capFilter != "" {
			matched := false
			for _, c := range r.Capabilities {
				if strings.ToLower(c) == capFilter {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetRegion(ctx context.Context, code string) (domain.Region, error) {
	r, err := scanRegion(s.pool.QueryRow(ctx, `
		SELECT code, display_name, provider, jurisdiction, capabilities, status, latency_tier, created_at
		FROM regions WHERE code=$1
	`, strings.ToLower(strings.TrimSpace(code))))
	return r, mapPGError(err)
}

func (s *PostgresStore) UpdateProjectRegionPolicy(ctx context.Context, projectID, primaryRegion, dataResidency string) (domain.Project, error) {
	p, err := scanProject(s.pool.QueryRow(ctx, `
		UPDATE projects SET primary_region=$2, data_residency=$3, updated_at=NOW()
		WHERE id=$1
		RETURNING `+projectCols, projectID, primaryRegion, dataResidency))
	return p, mapPGError(err)
}
