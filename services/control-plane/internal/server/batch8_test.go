package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestBatch8BillingAndMultiRegion(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.APIRateLimit = 0
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := server.New(cfg, st, logger, server.Deps{})

	do := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, r)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	login := func(email string) string {
		w := do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email})
		if w.Code != http.StatusOK {
			t.Fatalf("login %s: %d %s", email, w.Code, w.Body.String())
		}
		var out struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Token
	}

	ownerTok := login("gidion@acmecloud.dev")
	viewerTok := login("auditor@acmecloud.dev")

	// 1. Plan catalog
	w := do(http.MethodGet, "/api/v1/billing/plans", viewerTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list plans: %d %s", w.Code, w.Body.String())
	}
	var plansResp struct {
		Plans []domain.BillingPlan `json:"plans"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &plansResp)
	if len(plansResp.Plans) != 3 || plansResp.Plans[0].ID != "free" || plansResp.Plans[1].ID != "pro" || plansResp.Plans[2].ID != "enterprise" {
		t.Fatalf("unexpected plans: %+v", plansResp.Plans)
	}

	// 2. Create a fresh org and verify GET subscription auto-defaults to the org's plan.
	// Orgs created without an explicit plan get organizations.plan = 'pro'.
	w = do(http.MethodPost, "/api/v1/orgs", ownerTok, map[string]string{"name": "Kilimanjaro Labs", "slug": "kilimanjaro-labs"})
	if w.Code != http.StatusCreated {
		t.Fatalf("create org: %d %s", w.Code, w.Body.String())
	}
	var newOrg domain.Organization
	_ = json.Unmarshal(w.Body.Bytes(), &newOrg)

	w = do(http.MethodGet, "/api/v1/orgs/"+newOrg.ID+"/billing/subscription", ownerTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get default subscription: %d %s", w.Code, w.Body.String())
	}
	var subResp struct {
		Subscription domain.OrgSubscription `json:"subscription"`
		Plan         domain.BillingPlan     `json:"plan"`
		Quotas       []domain.QuotaUsage    `json:"quotas"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &subResp)
	if subResp.Subscription.PlanID != "pro" || subResp.Plan.MonthlyBaseCents != 2900 {
		t.Fatalf("expected default to follow org plan pro, got %+v", subResp)
	}

	// 2b. Explicit free org -> free; enterprise org -> enterprise; unrecognized org plan -> free
	for _, tc := range []struct{ slug, plan, want string }{
		{"billing-free-org", "free", "free"},
		{"billing-ent-org", "enterprise", "enterprise"},
		{"billing-legacy-org", "legacy-tier", "free"},
	} {
		w = do(http.MethodPost, "/api/v1/orgs", ownerTok, map[string]string{"name": tc.slug, "slug": tc.slug, "plan": tc.plan})
		if w.Code != http.StatusCreated {
			t.Fatalf("create org %s: %d %s", tc.slug, w.Code, w.Body.String())
		}
		var o domain.Organization
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		w = do(http.MethodGet, "/api/v1/orgs/"+o.ID+"/billing/subscription", ownerTok, nil)
		var sr struct {
			Subscription domain.OrgSubscription `json:"subscription"`
			Plan         domain.BillingPlan     `json:"plan"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &sr)
		if w.Code != http.StatusOK || sr.Subscription.PlanID != tc.want || sr.Plan.ID != tc.want {
			t.Fatalf("org plan %q: expected default %q, got %d %+v", tc.plan, tc.want, w.Code, sr)
		}
	}

	// 3. RBAC check on plan switch: viewer gets 403
	w = do(http.MethodPut, "/api/v1/orgs/org_acme_01/billing/subscription", viewerTok, map[string]string{"plan_id": "pro"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer plan switch, got %d", w.Code)
	}

	// 4. Switch org_acme_01 to pro + record usage events exceeding db.provisioned quota (10)
	w = do(http.MethodPut, "/api/v1/orgs/org_acme_01/billing/subscription", ownerTok, map[string]string{
		"plan_id":       "pro",
		"billing_email": "finance@acmecloud.dev",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("switch to pro: %d %s", w.Code, w.Body.String())
	}

	// Seed 12 db.provisioned usage events in current period (pro includes 10 -> 2 overage @ 150 cents = 300 cents)
	now := time.Now().UTC()
	_, _ = st.RecordUsageEvent(context.Background(), domain.UsageEvent{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01", Meter: "db.provisioned", Quantity: 12, Unit: "count", RecordedAt: now,
	})

	// Generate invoice
	w = do(http.MethodPost, "/api/v1/orgs/org_acme_01/billing/invoices/generate", ownerTok, map[string]any{})
	if w.Code != http.StatusCreated {
		t.Fatalf("generate invoice: %d %s", w.Code, w.Body.String())
	}
	var inv domain.Invoice
	_ = json.Unmarshal(w.Body.Bytes(), &inv)
	if !strings.HasPrefix(inv.InvoiceNumber, "INV-"+now.Format("200601")+"-") {
		t.Fatalf("unexpected invoice number: %s", inv.InvoiceNumber)
	}
	if inv.SubtotalCents != 2900 || inv.OverageCents != 300 || inv.TotalCents != 3200 || inv.Status != "issued" {
		t.Fatalf("unexpected invoice totals: base=%d overage=%d total=%d status=%s items=%+v",
			inv.SubtotalCents, inv.OverageCents, inv.TotalCents, inv.Status, inv.LineItems)
	}

	// List invoices
	w = do(http.MethodGet, "/api/v1/orgs/org_acme_01/billing/invoices", viewerTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list invoices: %d %s", w.Code, w.Body.String())
	}

	// Mark invoice paid
	w = do(http.MethodPost, "/api/v1/orgs/org_acme_01/billing/invoices/"+inv.ID+"/mark-paid", ownerTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("mark paid: %d %s", w.Code, w.Body.String())
	}
	var paid domain.Invoice
	_ = json.Unmarshal(w.Body.Bytes(), &paid)
	if paid.Status != "paid" || paid.PaidAt == nil {
		t.Fatalf("expected paid invoice with paid_at, got %+v", paid)
	}

	// 5. Regions list & filters
	w = do(http.MethodGet, "/api/v1/regions", viewerTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list regions: %d %s", w.Code, w.Body.String())
	}
	var regResp struct {
		Regions []domain.Region `json:"regions"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &regResp)
	if len(regResp.Regions) != 5 {
		t.Fatalf("expected 5 regions, got %d", len(regResp.Regions))
	}

	w = do(http.MethodGet, "/api/v1/regions?capability=postgres&jurisdiction=EU", viewerTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("filtered regions: %d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &regResp)
	if len(regResp.Regions) != 1 || regResp.Regions[0].Code != "eu-west" {
		t.Fatalf("expected only eu-west, got %+v", regResp.Regions)
	}

	// 6. Project region policy & residency violation check
	w = do(http.MethodPut, "/api/v1/projects/prj_edge_01/region-policy", ownerTok, map[string]string{
		"primary_region": "us-east",
		"data_residency": "eu",
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "residency_violation") {
		t.Fatalf("expected 400 residency_violation, got %d %s", w.Code, w.Body.String())
	}

	// Valid EU residency update
	w = do(http.MethodPut, "/api/v1/projects/prj_edge_01/region-policy", ownerTok, map[string]string{
		"primary_region": "eu-west",
		"data_residency": "eu",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("valid EU policy update failed: %d %s", w.Code, w.Body.String())
	}
	var pol domain.ProjectRegionPolicy
	_ = json.Unmarshal(w.Body.Bytes(), &pol)
	if pol.PrimaryRegion != "eu-west" || pol.DataResidency != "eu" || len(pol.AllowedRegions) != 1 {
		t.Fatalf("unexpected policy response: %+v", pol)
	}

	// 7. Residency enforcement on DB & R2 bucket creation
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/databases", ownerTok, map[string]any{
		"name":   "violating-db",
		"region": "us-east",
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "residency_violation") {
		t.Fatalf("expected DB residency_violation, got %d %s", w.Code, w.Body.String())
	}

	// Omitted DB region defaults cleanly to eu-west
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/databases", ownerTok, map[string]any{
		"name": "eu-default-db",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected DB creation with default EU region, got %d %s", w.Code, w.Body.String())
	}
	var createdDB domain.DatabaseInstance
	_ = json.Unmarshal(w.Body.Bytes(), &createdDB)
	if createdDB.Region != "eu-west" {
		t.Fatalf("expected default region eu-west, got %s", createdDB.Region)
	}

	// Bucket residency violation (fedramp on eu project)
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets", ownerTok, map[string]any{
		"name":         "violating-bucket",
		"jurisdiction": "fedramp",
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "residency_violation") {
		t.Fatalf("expected bucket residency_violation, got %d %s", w.Code, w.Body.String())
	}

	// Bucket omitted jurisdiction defaults cleanly to eu
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets", ownerTok, map[string]any{
		"name": "eu-default-bucket",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected bucket creation with default EU jurisdiction, got %d %s", w.Code, w.Body.String())
	}
	var createdBucket domain.R2Bucket
	_ = json.Unmarshal(w.Body.Bytes(), &createdBucket)
	if createdBucket.Jurisdiction != "eu" {
		t.Fatalf("expected default jurisdiction eu, got %s", createdBucket.Jurisdiction)
	}
}
