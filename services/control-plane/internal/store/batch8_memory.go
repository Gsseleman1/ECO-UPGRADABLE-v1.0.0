package store

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func monthBounds(now time.Time) (time.Time, time.Time) {
	u := now.UTC()
	start := time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	return start, end
}

func (s *MemoryStore) seedBatch8Data(now time.Time) {
	earlier := now.Add(-48 * time.Hour)
	plans := []domain.BillingPlan{
		{
			ID:               "free",
			Name:             "Free",
			MonthlyBaseCents: 0,
			IncludedQuotas: map[string]float64{
				"deployment.triggered":       50,
				"deployment.preview_created": 10,
				"db.provisioned":             2,
				"db.backup_created":          5,
				"r2.bucket_created":          3,
				"r2.presign_put":             1000,
				"webhook.delivered":          500,
			},
			OverageRates: map[string]float64{
				"deployment.triggered":       5,
				"deployment.preview_created": 3,
				"db.provisioned":             250,
				"db.backup_created":          15,
				"r2.bucket_created":          50,
				"r2.presign_put":             1,
				"webhook.delivered":          1,
			},
			Features: []string{
				"Up to 2 Postgres databases",
				"50 deployments & 10 PR previews / month",
				"Global Cloudflare Edge",
				"Community support",
			},
			IsPublic:  true,
			CreatedAt: earlier,
		},
		{
			ID:               "pro",
			Name:             "Pro",
			MonthlyBaseCents: 2900,
			IncludedQuotas: map[string]float64{
				"deployment.triggered":       500,
				"deployment.preview_created": 150,
				"db.provisioned":             10,
				"db.backup_created":          50,
				"r2.bucket_created":          25,
				"r2.presign_put":             50000,
				"webhook.delivered":          25000,
			},
			OverageRates: map[string]float64{
				"deployment.triggered":       3,
				"deployment.preview_created": 2,
				"db.provisioned":             150,
				"db.backup_created":          10,
				"r2.bucket_created":          25,
				"r2.presign_put":             0.5,
				"webhook.delivered":          0.5,
			},
			Features: []string{
				"10 Postgres databases + PITR backups",
				"500 deployments & 150 PR previews / month",
				"Regional data residency policies",
				"Audit logs & priority support",
			},
			IsPublic:  true,
			CreatedAt: earlier,
		},
		{
			ID:               "enterprise",
			Name:             "Enterprise",
			MonthlyBaseCents: 29900,
			IncludedQuotas: map[string]float64{
				"deployment.triggered":       5000,
				"deployment.preview_created": 1500,
				"db.provisioned":             100,
				"db.backup_created":          500,
				"r2.bucket_created":          250,
				"r2.presign_put":             1000000,
				"webhook.delivered":          500000,
			},
			OverageRates: map[string]float64{
				"deployment.triggered":       1,
				"deployment.preview_created": 1,
				"db.provisioned":             75,
				"db.backup_created":          5,
				"r2.bucket_created":          10,
				"r2.presign_put":             0.2,
				"webhook.delivered":          0.2,
			},
			Features: []string{
				"100 Postgres databases + dedicated hybrid cells",
				"5,000 deployments & 1,500 PR previews / month",
				"Strict EU/US/AF/APAC residency enforcement",
				"Dedicated SLA, BYOC control plane & key rotation",
			},
			IsPublic:  true,
			CreatedAt: earlier,
		},
	}
	for _, p := range plans {
		s.billingPlans[p.ID] = p
	}

	pStart, pEnd := monthBounds(now)
	s.subscriptions["org_acme_01"] = domain.OrgSubscription{
		ID:                 "sub_acme_01",
		OrgID:              "org_acme_01",
		PlanID:             "enterprise",
		Status:             "active",
		BillingEmail:       "billing@acmecloud.dev",
		CurrentPeriodStart: pStart,
		CurrentPeriodEnd:   pEnd,
		CreatedAt:          earlier,
		UpdatedAt:          earlier,
	}

	regs := []domain.Region{
		{
			Code:         "global-edge",
			DisplayName:  "Global Edge (Cloudflare)",
			Provider:     "cloudflare",
			Jurisdiction: "GLOBAL",
			Capabilities: []string{"workers", "pages", "r2"},
			Status:       "active",
			LatencyTier:  "ultra-low",
			CreatedAt:    earlier,
		},
		{
			Code:         "us-east",
			DisplayName:  "US East (Ashburn / IAD)",
			Provider:     "cloudflare",
			Jurisdiction: "US",
			Capabilities: []string{"workers", "r2", "postgres"},
			Status:       "active",
			LatencyTier:  "low",
			CreatedAt:    earlier,
		},
		{
			Code:         "eu-west",
			DisplayName:  "EU West (Frankfurt / FRA)",
			Provider:     "cloudflare",
			Jurisdiction: "EU",
			Capabilities: []string{"workers", "r2", "postgres"},
			Status:       "active",
			LatencyTier:  "low",
			CreatedAt:    earlier,
		},
		{
			Code:         "af-south",
			DisplayName:  "Africa South (Johannesburg / JNB)",
			Provider:     "hybrid",
			Jurisdiction: "AF",
			Capabilities: []string{"workers", "r2", "postgres"},
			Status:       "active",
			LatencyTier:  "standard",
			CreatedAt:    earlier,
		},
		{
			Code:         "ap-south",
			DisplayName:  "Asia Pacific South (Singapore / SIN)",
			Provider:     "hybrid",
			Jurisdiction: "APAC",
			Capabilities: []string{"workers", "r2", "postgres"},
			Status:       "active",
			LatencyTier:  "standard",
			CreatedAt:    earlier,
		},
	}
	for _, r := range regs {
		s.regions[r.Code] = r
	}
}

func cloneBillingPlan(p domain.BillingPlan) domain.BillingPlan {
	cp := p
	cp.IncludedQuotas = maps.Clone(p.IncludedQuotas)
	if cp.IncludedQuotas == nil {
		cp.IncludedQuotas = map[string]float64{}
	}
	cp.OverageRates = maps.Clone(p.OverageRates)
	if cp.OverageRates == nil {
		cp.OverageRates = map[string]float64{}
	}
	cp.Features = slices.Clone(p.Features)
	if cp.Features == nil {
		cp.Features = []string{}
	}
	return cp
}

func cloneRegion(r domain.Region) domain.Region {
	cp := r
	cp.Capabilities = slices.Clone(r.Capabilities)
	if cp.Capabilities == nil {
		cp.Capabilities = []string{}
	}
	return cp
}

func cloneInvoice(inv domain.Invoice) domain.Invoice {
	cp := inv
	cp.LineItems = slices.Clone(inv.LineItems)
	if cp.LineItems == nil {
		cp.LineItems = []domain.InvoiceLineItem{}
	}
	return cp
}

func (s *MemoryStore) ListBillingPlans(_ context.Context, publicOnly bool) ([]domain.BillingPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.BillingPlan, 0, len(s.billingPlans))
	for _, p := range s.billingPlans {
		if publicOnly && !p.IsPublic {
			continue
		}
		out = append(out, cloneBillingPlan(p))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MonthlyBaseCents != out[j].MonthlyBaseCents {
			return out[i].MonthlyBaseCents < out[j].MonthlyBaseCents
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *MemoryStore) GetBillingPlan(_ context.Context, planID string) (domain.BillingPlan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.billingPlans[planID]
	if !ok {
		return domain.BillingPlan{}, ErrNotFound
	}
	return cloneBillingPlan(p), nil
}

func (s *MemoryStore) GetOrgSubscription(_ context.Context, orgID string) (domain.OrgSubscription, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return domain.OrgSubscription{}, ErrNotFound
	}
	sub, ok := s.subscriptions[orgID]
	if !ok {
		return domain.OrgSubscription{}, ErrNotFound
	}
	return sub, nil
}

func (s *MemoryStore) UpsertOrgSubscription(_ context.Context, sub domain.OrgSubscription) (domain.OrgSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	org, ok := s.orgs[sub.OrgID]
	if !ok {
		return domain.OrgSubscription{}, ErrNotFound
	}
	if _, ok := s.billingPlans[sub.PlanID]; !ok {
		return domain.OrgSubscription{}, ErrNotFound
	}
	now := time.Now().UTC()
	pStart, pEnd := monthBounds(now)
	existing, hasExisting := s.subscriptions[sub.OrgID]
	if hasExisting {
		if sub.ID == "" {
			sub.ID = existing.ID
		}
		if sub.CreatedAt.IsZero() {
			sub.CreatedAt = existing.CreatedAt
		}
		if sub.CurrentPeriodStart.IsZero() {
			sub.CurrentPeriodStart = existing.CurrentPeriodStart
		}
		if sub.CurrentPeriodEnd.IsZero() {
			sub.CurrentPeriodEnd = existing.CurrentPeriodEnd
		}
		if sub.BillingEmail == "" {
			sub.BillingEmail = existing.BillingEmail
		}
	} else {
		if sub.ID == "" {
			sub.ID = NewID("sub")
		}
		if sub.CreatedAt.IsZero() {
			sub.CreatedAt = now
		}
		if sub.CurrentPeriodStart.IsZero() {
			sub.CurrentPeriodStart = pStart
		}
		if sub.CurrentPeriodEnd.IsZero() {
			sub.CurrentPeriodEnd = pEnd
		}
	}
	if sub.Status == "" {
		sub.Status = "active"
	}
	sub.UpdatedAt = now
	s.subscriptions[sub.OrgID] = sub
	org.Plan = sub.PlanID
	org.UpdatedAt = now
	s.orgs[org.ID] = org
	return sub, nil
}

func (s *MemoryStore) ListInvoices(_ context.Context, orgID string) ([]domain.Invoice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return nil, ErrNotFound
	}
	out := make([]domain.Invoice, 0)
	for _, inv := range s.invoices {
		if inv.OrgID == orgID {
			out = append(out, cloneInvoice(inv))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].InvoiceNumber > out[j].InvoiceNumber
	})
	return out, nil
}

func (s *MemoryStore) GetInvoice(_ context.Context, orgID, invoiceID string) (domain.Invoice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	inv, ok := s.invoices[invoiceID]
	if !ok || inv.OrgID != orgID {
		return domain.Invoice{}, ErrNotFound
	}
	return cloneInvoice(inv), nil
}

func (s *MemoryStore) CreateInvoice(_ context.Context, inv domain.Invoice) (domain.Invoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[inv.OrgID]; !ok {
		return domain.Invoice{}, ErrNotFound
	}
	for _, existing := range s.invoices {
		if existing.InvoiceNumber == inv.InvoiceNumber {
			return domain.Invoice{}, ErrConflict
		}
	}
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
	s.invoices[inv.ID] = cloneInvoice(inv)
	return cloneInvoice(inv), nil
}

func (s *MemoryStore) UpdateInvoice(_ context.Context, inv domain.Invoice) (domain.Invoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.invoices[inv.ID]
	if !ok || existing.OrgID != inv.OrgID {
		return domain.Invoice{}, ErrNotFound
	}
	if inv.Status != "" {
		existing.Status = inv.Status
	}
	if inv.IssuedAt != nil {
		existing.IssuedAt = inv.IssuedAt
	}
	if inv.PaidAt != nil {
		existing.PaidAt = inv.PaidAt
	}
	if inv.LineItems != nil {
		existing.LineItems = slices.Clone(inv.LineItems)
	}
	s.invoices[existing.ID] = existing
	return cloneInvoice(existing), nil
}

func (s *MemoryStore) GetOrgUsageInPeriod(_ context.Context, orgID string, start, end time.Time) ([]MeterRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	agg := map[string]*MeterRow{}
	for _, ev := range s.usageEvents {
		if ev.OrgID != orgID {
			continue
		}
		if !start.IsZero() && ev.RecordedAt.Before(start) {
			continue
		}
		if !end.IsZero() && !ev.RecordedAt.Before(end) {
			continue
		}
		r, ok := agg[ev.Meter]
		if !ok {
			r = &MeterRow{Meter: ev.Meter, Unit: ev.Unit}
			agg[ev.Meter] = r
		}
		r.Events++
		r.Quantity += ev.Quantity
	}
	out := make([]MeterRow, 0, len(agg))
	for _, r := range agg {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Meter < out[j].Meter })
	return out, nil
}

func (s *MemoryStore) ListRegions(_ context.Context, capability, jurisdiction string) ([]domain.Region, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	capFilter := strings.ToLower(strings.TrimSpace(capability))
	jurFilter := strings.ToUpper(strings.TrimSpace(jurisdiction))
	out := make([]domain.Region, 0, len(s.regions))
	for _, r := range s.regions {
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
		out = append(out, cloneRegion(r))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Code == "global-edge" {
			return true
		}
		if out[j].Code == "global-edge" {
			return false
		}
		return out[i].Code < out[j].Code
	})
	return out, nil
}

func (s *MemoryStore) GetRegion(_ context.Context, code string) (domain.Region, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.regions[strings.ToLower(strings.TrimSpace(code))]
	if !ok {
		return domain.Region{}, ErrNotFound
	}
	return cloneRegion(r), nil
}

func (s *MemoryStore) UpdateProjectRegionPolicy(_ context.Context, projectID, primaryRegion, dataResidency string) (domain.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[projectID]
	if !ok {
		return domain.Project{}, ErrNotFound
	}
	p.PrimaryRegion = primaryRegion
	p.DataResidency = dataResidency
	p.UpdatedAt = time.Now().UTC()
	s.projects[projectID] = p
	return p, nil
}
