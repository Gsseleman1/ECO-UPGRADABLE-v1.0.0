package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// ---------- fake Stripe ----------

type fakeStripe struct {
	mu       sync.Mutex
	checkout []url.Values
	portal   []url.Values
}

func startFakeStripe(t *testing.T) (*fakeStripe, *httptest.Server) {
	f := &fakeStripe{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk_test_fake" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid API Key"}}`))
			return
		}
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/v1/checkout/sessions":
			f.checkout = append(f.checkout, r.PostForm)
			if r.PostForm.Get("mode") != "subscription" || r.PostForm.Get("line_items[0][price]") == "" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":{"message":"bad checkout params"}}`))
				return
			}
			id := "cs_test_" + strings.TrimPrefix(r.PostForm.Get("metadata[payment_id]"), "bpay_")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": "https://checkout.stripe.com/c/pay/" + id, "status": "open"})
		case "/v1/billing_portal/sessions":
			f.portal = append(f.portal, r.PostForm)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "bps_1", "url": "https://billing.stripe.com/p/session/bps_1"})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

// ---------- fake Flutterwave ----------

type fakeFLW struct {
	mu       sync.Mutex
	charges  []map[string]any
	types    []string
	hosted   []map[string]any
	verified []string
	txStatus map[string]string // tx id -> status
	txAmount map[string]float64
	txRef    map[string]string
	txCur    map[string]string
}

func startFakeFLW(t *testing.T) (*fakeFLW, *httptest.Server) {
	f := &fakeFLW{txStatus: map[string]string{}, txAmount: map[string]float64{}, txRef: map[string]string{}, txCur: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer FLWSECK_TEST-fake" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"status":"error","message":"Invalid authorization key"}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.Method == "POST" && r.URL.Path == "/charges":
			f.charges = append(f.charges, body)
			f.types = append(f.types, r.URL.Query().Get("type"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success", "message": "Charge initiated",
				"data": map[string]any{"id": 9001, "tx_ref": body["tx_ref"], "flw_ref": "FLW-MOCK-1", "status": "pending"},
			})
		case r.Method == "POST" && r.URL.Path == "/payments":
			f.hosted = append(f.hosted, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "message": "Hosted Link", "data": map[string]any{"link": "https://checkout.flutterwave.com/v3/hosted/pay/mock"}})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/transactions/") && strings.HasSuffix(r.URL.Path, "/verify"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/transactions/"), "/verify")
			f.verified = append(f.verified, id)
			st, ok := f.txStatus[id]
			if !ok {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"status":"error","message":"No transaction was found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "message": "Transaction fetched",
				"data": map[string]any{"id": 1, "tx_ref": f.txRef[id], "flw_ref": "FLW-MOCK", "status": st, "amount": f.txAmount[id], "currency": f.txCur[id]}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func billingServer(cfg config.Config) http.Handler {
	cfg.Port, cfg.Env, cfg.JWTSecret = "8080", "test", "test-secret-key"
	cfg.CORSAllowedOrigins = []string{"http://localhost:3000"}
	return server.NewHandler(cfg, store.NewMemoryStore(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func rawPost(t *testing.T, h http.Handler, path string, body []byte, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func planOf(t *testing.T, h http.Handler, tok, org string) string {
	t.Helper()
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+org+"/billing/subscription", tok, nil)
	if rec.Code != 200 {
		t.Fatalf("subscription %d %s", rec.Code, rec.Body.String())
	}
	plan, _ := out["plan"].(map[string]any)
	id, _ := plan["id"].(string)
	return id
}

func paymentField(out map[string]any, key string) any {
	p, _ := out["payment"].(map[string]any)
	if p == nil {
		return nil
	}
	return p[key]
}

const billingOrg = "org_acme_01"

func TestBillingProvidersAndStubFallback(t *testing.T) {
	h := billingServer(config.Config{})
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	viewer := loginAs(t, h, "auditor@acmecloud.dev")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/providers", viewer, nil)
	if rec.Code != 200 || out["billing_mode"] != "stub" || out["stripe_enabled"] != false || out["mobile_money_enabled"] != false {
		t.Fatalf("providers: %d %s", rec.Code, rec.Body.String())
	}
	if nets, _ := out["mobile_money_networks"].([]any); len(nets) != 7 {
		t.Fatalf("expected 7 mobile money networks, got %v", out["mobile_money_networks"])
	}

	// Viewer cannot start plan checkout
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", viewer, map[string]any{"plan_id": "pro", "provider": "stripe"})
	if rec.Code != 403 {
		t.Fatalf("viewer checkout expected 403, got %d", rec.Code)
	}

	// live requested but stub mode -> simulated
	before := planOf(t, h, owner, billingOrg)
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/orgs/"+billingOrg+"/billing/subscription", owner, map[string]any{"plan_id": "free"})
	if rec.Code != 200 {
		t.Fatalf("downgrade %d", rec.Code)
	}
	_ = before
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "stripe"})
	if rec.Code != 201 || out["simulated"] != true || paymentField(out, "status") != "succeeded" {
		t.Fatalf("stub stripe checkout: %d %s", rec.Code, rec.Body.String())
	}
	if got := planOf(t, h, owner, billingOrg); got != "pro" {
		t.Fatalf("expected pro after simulated checkout, got %s", got)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{
		"plan_id": "enterprise", "provider": "flutterwave", "currency": "TZS", "network": "Tigo Pesa", "phone_number": "+255 712 345 678",
	})
	if rec.Code != 201 || out["simulated"] != true || paymentField(out, "currency") != "TZS" || paymentField(out, "network") != "TIGOPESA" {
		t.Fatalf("stub momo checkout: %d %s", rec.Code, rec.Body.String())
	}
	if amt, _ := paymentField(out, "amount_cents").(float64); amt != 77740000 {
		t.Fatalf("expected TZS amount 77740000 minor units (299*2600), got %v", paymentField(out, "amount_cents"))
	}
	if got := planOf(t, h, owner, billingOrg); got != "enterprise" {
		t.Fatalf("expected enterprise, got %s", got)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/payments", viewer, nil)
	if rec.Code != 200 {
		t.Fatalf("payments %d", rec.Code)
	}
	if pays, _ := out["payments"].([]any); len(pays) != 2 {
		t.Fatalf("expected 2 payments, got %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/portal", owner, nil)
	if rec.Code != 200 || out["available"] != false {
		t.Fatalf("stub portal: %d %s", rec.Code, rec.Body.String())
	}

	// Legacy invoice checkout (no provider) still returns the legacy shape.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/invoices/generate", owner, map[string]any{})
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{})
	if rec.Code != 201 || out["session"] == nil {
		t.Fatalf("legacy checkout broken: %d %s", rec.Code, rec.Body.String())
	}
}

func TestBillingLiveModeMissingKeysFallsBackToStub(t *testing.T) {
	h := billingServer(config.Config{BillingProviderMode: "live"})
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/providers", owner, nil)
	if rec.Code != 200 || out["billing_mode"] != "stub" || out["configured_mode"] != "live" {
		t.Fatalf("providers: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "flutterwave"})
	if rec.Code != 201 || out["simulated"] != true {
		t.Fatalf("missing key fallback: %d %s", rec.Code, rec.Body.String())
	}
	// Webhooks unconfigured -> 503, never processed
	rec, _ = rawPost(t, h, "/api/v1/billing/webhooks/stripe", []byte(`{"id":"evt"}`), nil)
	if rec.Code != 503 {
		t.Fatalf("stripe webhook unconfigured expected 503, got %d", rec.Code)
	}
	rec, _ = rawPost(t, h, "/api/v1/billing/webhooks/flutterwave", []byte(`{}`), nil)
	if rec.Code != 503 {
		t.Fatalf("flw webhook unconfigured expected 503, got %d", rec.Code)
	}
}

func TestStripeLiveCheckoutPortalWebhookAndIdempotency(t *testing.T) {
	fs, stripe := startFakeStripe(t)
	const whsec = "whsec_test_secret"
	h := billingServer(config.Config{
		BillingProviderMode: "live", StripeSecretKey: "sk_test_fake", StripeWebhookSecret: whsec,
		StripePricePro: "price_pro", StripePriceTeam: "price_team", StripeAPIBaseURL: stripe.URL,
		ConsolePublicURL: "https://console.popdeploy.test",
	})
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	_, _ = doJSON(t, h, http.MethodPut, "/api/v1/orgs/"+billingOrg+"/billing/subscription", owner, map[string]any{"plan_id": "free"})

	rec, prov := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/providers", owner, nil)
	if rec.Code != 200 || prov["billing_mode"] != "live" || prov["stripe_enabled"] != true {
		t.Fatalf("providers: %d %s", rec.Code, rec.Body.String())
	}

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "stripe"})
	if rec.Code != 201 || out["simulated"] != false || paymentField(out, "status") != "pending" {
		t.Fatalf("live stripe checkout: %d %s", rec.Code, rec.Body.String())
	}
	sessionID, _ := paymentField(out, "external_ref").(string)
	if u, _ := out["checkout_url"].(string); !strings.HasPrefix(u, "https://checkout.stripe.com/") {
		t.Fatalf("checkout_url %v", out["checkout_url"])
	}
	if got := planOf(t, h, owner, billingOrg); got != "free" {
		t.Fatalf("plan must stay free until webhook, got %s", got)
	}
	fs.mu.Lock()
	form := fs.checkout[0]
	fs.mu.Unlock()
	if form.Get("line_items[0][price]") != "price_pro" || form.Get("metadata[org_id]") != billingOrg || form.Get("metadata[plan_id]") != "pro" ||
		form.Get("client_reference_id") != billingOrg || !strings.HasPrefix(form.Get("success_url"), "https://console.popdeploy.test/usage") || form.Get("cancel_url") == "" {
		t.Fatalf("stripe form mismatch: %v", form)
	}

	event := func(id, typ string, obj map[string]any) []byte {
		b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": map[string]any{"object": obj}})
		return b
	}
	completed := event("evt_checkout_1", "checkout.session.completed", map[string]any{
		"id": sessionID, "customer": "cus_live_1", "subscription": "sub_live_1", "client_reference_id": billingOrg,
		"payment_status": "paid", "metadata": map[string]string{"org_id": billingOrg, "plan_id": "pro"},
	})

	// bad signature
	rec, _ = rawPost(t, h, "/api/v1/billing/webhooks/stripe", completed, map[string]string{"Stripe-Signature": billing.SignStripeWebhook("wrong", time.Now(), completed)})
	if rec.Code != 401 {
		t.Fatalf("bad signature expected 401, got %d", rec.Code)
	}
	rec, _ = rawPost(t, h, "/api/v1/billing/webhooks/stripe", completed, nil)
	if rec.Code != 401 {
		t.Fatalf("missing signature expected 401, got %d", rec.Code)
	}
	// expired timestamp
	rec, out = rawPost(t, h, "/api/v1/billing/webhooks/stripe", completed, map[string]string{"Stripe-Signature": billing.SignStripeWebhook(whsec, time.Now().Add(-10*time.Minute), completed)})
	if rec.Code != 401 {
		t.Fatalf("expired signature expected 401, got %d %s", rec.Code, rec.Body.String())
	}
	if got := planOf(t, h, owner, billingOrg); got != "free" {
		t.Fatalf("plan changed despite invalid signature: %s", got)
	}

	sig := billing.SignStripeWebhook(whsec, time.Now(), completed)
	rec, out = rawPost(t, h, "/api/v1/billing/webhooks/stripe", completed, map[string]string{"Stripe-Signature": sig})
	if rec.Code != 200 || out["handled"] != true {
		t.Fatalf("stripe webhook: %d %s", rec.Code, rec.Body.String())
	}
	if got := planOf(t, h, owner, billingOrg); got != "pro" {
		t.Fatalf("expected pro after webhook, got %s", got)
	}
	// replay -> idempotent
	rec, out = rawPost(t, h, "/api/v1/billing/webhooks/stripe", completed, map[string]string{"Stripe-Signature": sig})
	if rec.Code != 200 || out["idempotent_replay"] != true {
		t.Fatalf("replay expected idempotent, got %d %s", rec.Code, rec.Body.String())
	}
	_, pays := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/payments", owner, nil)
	list, _ := pays["payments"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["status"] != "succeeded" {
		t.Fatalf("payment not succeeded: %s", pays)
	}
	state, _ := pays["billing_state"].(map[string]any)
	if state["external_customer_id"] != "cus_live_1" || state["external_subscription_id"] != "sub_live_1" || state["billing_provider"] != "stripe" {
		t.Fatalf("billing state: %v", state)
	}

	// Portal
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/portal", owner, map[string]any{})
	if rec.Code != 200 || out["portal_url"] != "https://billing.stripe.com/p/session/bps_1" {
		t.Fatalf("portal: %d %s", rec.Code, rec.Body.String())
	}
	fs.mu.Lock()
	if len(fs.portal) != 1 || fs.portal[0].Get("customer") != "cus_live_1" {
		t.Fatalf("portal form: %v", fs.portal)
	}
	fs.mu.Unlock()

	send := func(b []byte) (*httptest.ResponseRecorder, map[string]any) {
		return rawPost(t, h, "/api/v1/billing/webhooks/stripe", b, map[string]string{"Stripe-Signature": billing.SignStripeWebhook(whsec, time.Now(), b)})
	}
	// subscription updated -> enterprise via metadata, past_due
	upd := event("evt_sub_upd_1", "customer.subscription.updated", map[string]any{"id": "sub_live_1", "customer": "cus_live_1", "status": "past_due", "metadata": map[string]string{"plan_id": "enterprise"}})
	if rec, out = send(upd); rec.Code != 200 || out["handled"] != true {
		t.Fatalf("sub updated: %d %s", rec.Code, rec.Body.String())
	}
	rec, sub := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/subscription", owner, nil)
	if s, _ := sub["subscription"].(map[string]any); s["status"] != "past_due" || s["plan_id"] != "enterprise" {
		t.Fatalf("expected enterprise past_due: %s", rec.Body.String())
	}
	// invoice paid -> active
	inv := event("evt_inv_1", "invoice.payment_succeeded", map[string]any{"id": "in_1", "customer": "cus_live_1", "subscription": "sub_live_1"})
	if rec, out = send(inv); rec.Code != 200 || out["handled"] != true {
		t.Fatalf("invoice paid: %d %s", rec.Code, rec.Body.String())
	}
	_, sub = doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+billingOrg+"/billing/subscription", owner, nil)
	if s, _ := sub["subscription"].(map[string]any); s["status"] != "active" {
		t.Fatalf("expected active: %v", s)
	}
	// deleted -> free canceled
	del := event("evt_sub_del_1", "customer.subscription.deleted", map[string]any{"id": "sub_live_1", "customer": "cus_live_1", "status": "canceled"})
	if rec, out = send(del); rec.Code != 200 || out["handled"] != true {
		t.Fatalf("sub deleted: %d %s", rec.Code, rec.Body.String())
	}
	if got := planOf(t, h, owner, billingOrg); got != "free" {
		t.Fatalf("expected free after deletion, got %s", got)
	}
}

func TestStripeSignatureVerifierUnit(t *testing.T) {
	payload := []byte(`{"id":"evt_1"}`)
	now := time.Now()
	good := billing.SignStripeWebhook("s", now, payload)
	if err := billing.VerifyStripeSignature("s", good, payload, now, billing.DefaultStripeTolerance); err != nil {
		t.Fatalf("good signature rejected: %v", err)
	}
	// multiple v1 signatures (secret rotation): one valid is enough
	multi := good + ",v1=deadbeef"
	if err := billing.VerifyStripeSignature("s", multi, payload, now, billing.DefaultStripeTolerance); err != nil {
		t.Fatalf("rotated signature rejected: %v", err)
	}
	if err := billing.VerifyStripeSignature("s", good, []byte(`{"id":"evt_2"}`), now, billing.DefaultStripeTolerance); err == nil {
		t.Fatal("tampered payload accepted")
	}
	if err := billing.VerifyStripeSignature("s", "t=abc,v1=00", payload, now, billing.DefaultStripeTolerance); err == nil {
		t.Fatal("malformed timestamp accepted")
	}
	if err := billing.VerifyStripeSignature("s", good, payload, now.Add(6*time.Minute), billing.DefaultStripeTolerance); err != billing.ErrStripeSignatureExpired {
		t.Fatalf("expected expired, got %v", err)
	}
	if !billing.VerifyFlutterwaveHash("hash", "hash") || billing.VerifyFlutterwaveHash("hash", "Hash") || billing.VerifyFlutterwaveHash("", "") {
		t.Fatal("verif-hash comparison broken")
	}
}

func TestFlutterwaveMobileMoneyLiveAndWebhookUpgrade(t *testing.T) {
	ff, flw := startFakeFLW(t)
	const hash = "flw-secret-hash"
	h := billingServer(config.Config{
		BillingProviderMode: "live", FlutterwaveSecretKey: "FLWSECK_TEST-fake", FlutterwaveWebhookHash: hash, FlutterwaveAPIBaseURL: flw.URL,
	})
	owner := loginAs(t, h, "gidion@acmecloud.dev")

	cases := []struct {
		currency, network, phone, chargeType string
		plan                                 string
	}{
		{"TZS", "MPESA", "+255712345678", "mobile_money_tanzania", "pro"},
		{"KES", "MPESA", "+254712345678", "mpesa", "pro"},
		{"UGX", "MTN", "+256772345678", "mobile_money_uganda", "enterprise"},
	}
	for i, c := range cases {
		_, _ = doJSON(t, h, http.MethodPut, "/api/v1/orgs/"+billingOrg+"/billing/subscription", owner, map[string]any{"plan_id": "free"})
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{
			"plan_id": c.plan, "provider": "flutterwave", "currency": c.currency, "network": c.network, "phone_number": c.phone,
		})
		if rec.Code != 201 || out["status"] != "pending" || paymentField(out, "status") != "pending" || out["flw_ref"] != "FLW-MOCK-1" {
			t.Fatalf("%s checkout: %d %s", c.currency, rec.Code, rec.Body.String())
		}
		payID, _ := paymentField(out, "id").(string)
		ff.mu.Lock()
		if ff.types[i] != c.chargeType || ff.charges[i]["currency"] != c.currency || ff.charges[i]["tx_ref"] != payID || ff.charges[i]["phone_number"] != c.phone {
			t.Fatalf("%s charge mismatch: type=%s body=%v", c.currency, ff.types[i], ff.charges[i])
		}
		amount, _ := ff.charges[i]["amount"].(float64)
		ff.mu.Unlock()
		if got := planOf(t, h, owner, billingOrg); got != "free" {
			t.Fatalf("plan upgraded before payment: %s", got)
		}

		txID := 5000 + i
		ff.mu.Lock()
		idStr := string(rune('0'))
		_ = idStr
		key := itoa(txID)
		ff.txStatus[key], ff.txAmount[key], ff.txRef[key], ff.txCur[key] = "successful", amount, payID, c.currency
		ff.mu.Unlock()
		wh, _ := json.Marshal(map[string]any{"event": "charge.completed", "data": map[string]any{
			"id": txID, "tx_ref": payID, "flw_ref": "FLW-MOCK", "status": "successful", "amount": amount, "currency": c.currency,
		}})
		rec, _ = rawPost(t, h, "/api/v1/billing/webhooks/flutterwave", wh, map[string]string{"verif-hash": "wrong"})
		if rec.Code != 401 {
			t.Fatalf("bad verif-hash expected 401, got %d", rec.Code)
		}
		rec, out = rawPost(t, h, "/api/v1/billing/webhooks/flutterwave", wh, map[string]string{"verif-hash": hash})
		if rec.Code != 200 || out["handled"] != true || out["verified"] != true {
			t.Fatalf("%s webhook: %d %s", c.currency, rec.Code, rec.Body.String())
		}
		if got := planOf(t, h, owner, billingOrg); got != c.plan {
			t.Fatalf("%s expected %s after webhook, got %s", c.currency, c.plan, got)
		}
		rec, out = rawPost(t, h, "/api/v1/billing/webhooks/flutterwave", wh, map[string]string{"verif-hash": hash})
		if rec.Code != 200 || out["idempotent_replay"] != true {
			t.Fatalf("flw replay expected idempotent: %d %s", rec.Code, rec.Body.String())
		}
	}

	// Hosted checkout when no phone number is supplied
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "flutterwave", "currency": "TZS"})
	if rec.Code != 201 || out["checkout_url"] != "https://checkout.flutterwave.com/v3/hosted/pay/mock" || out["flow"] != "hosted" {
		t.Fatalf("hosted: %d %s", rec.Code, rec.Body.String())
	}
	// Validation
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "flutterwave", "currency": "KES", "network": "MTN"})
	if rec.Code != 400 {
		t.Fatalf("MTN on KES expected 400, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+billingOrg+"/billing/checkout", owner, map[string]any{"plan_id": "pro", "provider": "paypal"})
	if rec.Code != 400 {
		t.Fatalf("unknown provider expected 400, got %d", rec.Code)
	}

	// Failed verification status does not upgrade
	_, _ = doJSON(t, h, http.MethodPut, "/api/v1/orgs/"+billingOrg+"/billing/subscription", owner, map[string]any{"plan_id": "free"})
	payID, _ := paymentField(out, "id").(string)
	ff.mu.Lock()
	ff.txStatus["6001"], ff.txAmount["6001"], ff.txRef["6001"], ff.txCur["6001"] = "failed", 75400, payID, "TZS"
	ff.mu.Unlock()
	wh, _ := json.Marshal(map[string]any{"event": "charge.completed", "data": map[string]any{"id": 6001, "tx_ref": payID, "status": "successful", "amount": 75400, "currency": "TZS"}})
	rec, out = rawPost(t, h, "/api/v1/billing/webhooks/flutterwave", wh, map[string]string{"verif-hash": hash})
	if rec.Code != 200 || out["handled"] == true {
		t.Fatalf("failed tx must not be handled: %d %s", rec.Code, rec.Body.String())
	}
	if got := planOf(t, h, owner, billingOrg); got != "free" {
		t.Fatalf("failed verification upgraded plan to %s", got)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
