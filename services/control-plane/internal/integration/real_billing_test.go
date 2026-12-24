package integration

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestIntegrationRealBillingPostgres verifies migration 021 and that billing payments,
// provider state and webhook idempotency persist in Postgres 17 across a restart.
func TestIntegrationRealBillingPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	// Migration 021 is idempotent: re-applying it succeeds.
	mig, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", "021_real_billing.sql"))
	if err != nil {
		t.Fatalf("read migration 021: %v", err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(mig)); err != nil {
		t.Fatalf("re-apply 021: %v", err)
	}
	for _, tbl := range []string{"billing_subscriptions", "billing_payments", "billing_webhook_events"} {
		var ok bool
		if err := conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", tbl).Scan(&ok); err != nil || !ok {
			t.Fatalf("table %s missing (%v)", tbl, err)
		}
	}
	conn.Close(ctx)

	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/v1/checkout/sessions":
			id := "cs_it_" + r.PostForm.Get("metadata[payment_id]")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": "https://checkout.stripe.com/c/pay/" + id})
		case "/v1/billing_portal/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "bps_it", "url": "https://billing.stripe.com/p/session/it"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer stripe.Close()
	flw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.URL.Path == "/charges":
			if r.URL.Query().Get("type") != "mobile_money_tanzania" {
				t.Errorf("unexpected charge type %s", r.URL.Query().Get("type"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"id": 77, "tx_ref": body["tx_ref"], "flw_ref": "FLW-IT", "status": "pending"}})
		case strings.HasPrefix(r.URL.Path, "/transactions/") && strings.HasSuffix(r.URL.Path, "/verify"):
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"id": 4242, "tx_ref": itTxRef, "status": "successful", "amount": itAmount, "currency": "TZS"}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer flw.Close()

	const whsec, hash = "whsec_it", "flw_it_hash"
	cfg := config.Config{
		Port: "8080", Env: "test", JWTSecret: "it-secret", CORSAllowedOrigins: []string{"http://localhost:3000"},
		BillingProviderMode: "live", StripeSecretKey: "sk", StripeWebhookSecret: whsec, StripePricePro: "price_pro", StripePriceTeam: "price_team", StripeAPIBaseURL: stripe.URL,
		FlutterwaveSecretKey: "flw", FlutterwaveWebhookHash: hash, FlutterwaveAPIBaseURL: flw.URL,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	h := server.NewHandler(cfg, pg, logger)
	owner := neonLogin(t, h, "gidion@acmecloud.dev")
	org := "org_acme_01"

	rec, _ := neonDo(t, h, http.MethodPut, "/api/v1/orgs/"+org+"/billing/subscription", owner, map[string]any{"plan_id": "free"})
	if rec.Code != 200 {
		t.Fatalf("downgrade %d %s", rec.Code, rec.Body.String())
	}

	// Stripe checkout -> pending payment persisted
	rec, out := neonDo(t, h, http.MethodPost, "/api/v1/orgs/"+org+"/billing/checkout", owner, map[string]any{"plan_id": "enterprise", "provider": "stripe"})
	if rec.Code != 201 {
		t.Fatalf("stripe checkout %d %s", rec.Code, rec.Body.String())
	}
	pay := out["payment"].(map[string]any)
	sessionID := pay["external_ref"].(string)

	// Flutterwave checkout -> pending
	rec, out = neonDo(t, h, http.MethodPost, "/api/v1/orgs/"+org+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "flutterwave", "currency": "TZS", "network": "HALOPESA", "phone_number": "+255621234567"})
	if rec.Code != 201 {
		t.Fatalf("flw checkout %d %s", rec.Code, rec.Body.String())
	}
	flwPay := out["payment"].(map[string]any)
	itTxRef = flwPay["id"].(string)
	itAmount = flwPay["amount_cents"].(float64) / 100

	// Restart: new pool
	pg.Close()
	pg2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg2.Close()
	h2 := server.NewHandler(cfg, pg2, logger)

	rec, out = neonDo(t, h2, http.MethodGet, "/api/v1/orgs/"+org+"/billing/payments", owner, nil)
	if rec.Code != 200 || len(out["payments"].([]any)) != 2 {
		t.Fatalf("payments after restart %d %s", rec.Code, rec.Body.String())
	}

	post := func(path string, body []byte, hdr map[string]string) (*httptest.ResponseRecorder, map[string]any) {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rr := httptest.NewRecorder()
		h2.ServeHTTP(rr, req)
		o := map[string]any{}
		_ = json.Unmarshal(rr.Body.Bytes(), &o)
		return rr, o
	}

	ev, _ := json.Marshal(map[string]any{"id": "evt_it_1", "type": "checkout.session.completed", "data": map[string]any{"object": map[string]any{
		"id": sessionID, "customer": "cus_it", "subscription": "sub_it", "payment_status": "paid",
		"metadata": map[string]string{"org_id": org, "plan_id": "enterprise"},
	}}})
	rec, out = post("/api/v1/billing/webhooks/stripe", ev, map[string]string{"Stripe-Signature": billing.SignStripeWebhook(whsec, time.Now(), ev)})
	if rec.Code != 200 || out["handled"] != true {
		t.Fatalf("stripe webhook %d %s", rec.Code, rec.Body.String())
	}
	rec, out = post("/api/v1/billing/webhooks/stripe", ev, map[string]string{"Stripe-Signature": billing.SignStripeWebhook(whsec, time.Now(), ev)})
	if rec.Code != 200 || out["idempotent_replay"] != true {
		t.Fatalf("stripe replay %d %s", rec.Code, rec.Body.String())
	}
	sub, err := pg2.GetOrgSubscription(ctx, org)
	if err != nil || sub.PlanID != "enterprise" {
		t.Fatalf("expected enterprise, got %+v %v", sub, err)
	}
	st, err := pg2.GetBillingProviderState(ctx, org)
	if err != nil || st.ExternalCustomerID != "cus_it" || st.BillingProvider != "stripe" {
		t.Fatalf("billing state %+v %v", st, err)
	}
	if orgFound, err := pg2.FindOrgByBillingExternalID(ctx, "stripe", "", "sub_it"); err != nil || orgFound != org {
		t.Fatalf("find by subscription: %s %v", orgFound, err)
	}

	wh, _ := json.Marshal(map[string]any{"event": "charge.completed", "data": map[string]any{"id": 4242, "tx_ref": itTxRef, "status": "successful", "amount": itAmount, "currency": "TZS"}})
	rec, out = post("/api/v1/billing/webhooks/flutterwave", wh, map[string]string{"verif-hash": hash})
	if rec.Code != 200 || out["handled"] != true {
		t.Fatalf("flw webhook %d %s", rec.Code, rec.Body.String())
	}
	rec, out = post("/api/v1/billing/webhooks/flutterwave", wh, map[string]string{"verif-hash": hash})
	if rec.Code != 200 || out["idempotent_replay"] != true {
		t.Fatalf("flw replay %d %s", rec.Code, rec.Body.String())
	}
	sub, _ = pg2.GetOrgSubscription(ctx, org)
	if sub.PlanID != "pro" {
		t.Fatalf("expected pro after mobile money, got %s", sub.PlanID)
	}
	st, _ = pg2.GetBillingProviderState(ctx, org)
	if st.BillingProvider != "flutterwave" || st.PaymentChannel != "mobile_money" || st.Currency != "TZS" || st.ExternalCustomerID != "cus_it" {
		t.Fatalf("state after momo %+v", st)
	}
	p, err := pg2.GetBillingPayment(ctx, itTxRef)
	if err != nil || p.Status != "succeeded" || p.Network != "HALOPESA" {
		t.Fatalf("payment %+v %v", p, err)
	}

	// Store-level checks
	if _, err := pg2.UpsertBillingProviderState(ctx, domain.BillingProviderState{OrgID: "org_missing", BillingProvider: "stub"}); err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound for missing org, got %v", err)
	}
	if fresh, err := pg2.RecordBillingWebhookEvent(ctx, "stripe", "evt_store"); err != nil || !fresh {
		t.Fatalf("record event %v %v", fresh, err)
	}
	if fresh, _ := pg2.RecordBillingWebhookEvent(ctx, "stripe", "evt_store"); fresh {
		t.Fatal("duplicate event recorded as fresh")
	}
}

var (
	itTxRef  string
	itAmount float64
)
