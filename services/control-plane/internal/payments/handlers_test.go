package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestVerifySignatureEcoAndStripe(t *testing.T) {
	secret := "whsec_test_secret_123"
	payload := []byte(`{"id":"evt_1","type":"checkout.session.completed","data":{"external_session_id":"cs_stub_abc"}}`)

	ecoSig := SignPayload(secret, payload)
	if !VerifySignature(secret, ecoSig, "", payload) {
		t.Fatalf("expected valid X-Eco-Payment-Signature to verify")
	}
	if VerifySignature(secret, "sha256=deadbeef", "", payload) {
		t.Fatalf("expected invalid X-Eco-Payment-Signature to fail")
	}
	if VerifySignature(secret, "", "", payload) {
		t.Fatalf("expected missing signature to fail")
	}

	// Stripe-style t=<ts>,v1=<hmac(ts.payload)>
	ts := "1734567890"
	v1 := computeHMAC(secret, append([]byte(ts+"."), payload...))
	stripeHdr := "t=" + ts + ",v1=" + v1
	if !VerifySignature(secret, "", stripeHdr, payload) {
		t.Fatalf("expected valid Stripe-Signature to verify")
	}
	if VerifySignature(secret, "", "t=1734567890,v1=0000", payload) {
		t.Fatalf("expected forged Stripe-Signature to fail")
	}
}

func TestStripeTimestampReplayProtection(t *testing.T) {
	secret := "whsec_replay_test"
	payload := []byte(`{"id":"evt_ts_1","type":"checkout.session.completed","data":{"external_session_id":"cs_1"}}`)
	now := time.Now().UTC()

	fresh := SignStripePayload(secret, now.Add(-60*time.Second), payload)
	if err := VerifySignatureWithTimestamp(secret, "", fresh, payload, now, DefaultWebhookTimestampTolerance); err != nil {
		t.Fatalf("expected fresh Stripe-Signature to pass, got %v", err)
	}

	expired := SignStripePayload(secret, now.Add(-301*time.Second), payload)
	if err := VerifySignatureWithTimestamp(secret, "", expired, payload, now, DefaultWebhookTimestampTolerance); !errors.Is(err, ErrWebhookTimestampExpired) {
		t.Fatalf("expected ErrWebhookTimestampExpired for 301s old timestamp, got %v", err)
	}

	future := SignStripePayload(secret, now.Add(305*time.Second), payload)
	if err := VerifySignatureWithTimestamp(secret, "", future, payload, now, DefaultWebhookTimestampTolerance); !errors.Is(err, ErrWebhookTimestampExpired) {
		t.Fatalf("expected ErrWebhookTimestampExpired for 305s future timestamp, got %v", err)
	}
}

func TestWebhookIdempotencyAndReplayRejectionHTTP(t *testing.T) {
	st := store.NewMemoryStore()
	secret := "whsec_idemp_secret"
	h := &Handler{
		Store:         st,
		Mode:          "stub",
		WebhookSecret: secret,
	}

	ctx := context.Background()
	inv, err := st.CreateInvoice(ctx, domain.Invoice{
		OrgID:         "org_acme_01",
		InvoiceNumber: "INV-202612-IDEMP",
		Status:        "issued",
		Currency:      "USD",
		TotalCents:    2900,
	})
	if err != nil {
		t.Fatalf("create invoice: %v", err)
	}
	sess, err := st.CreateCheckoutSession(ctx, domain.CheckoutSession{
		OrgID:             "org_acme_01",
		InvoiceID:         inv.ID,
		Provider:          "stripe_stub",
		ExternalSessionID: "cs_test_idemp_1",
		Status:            "open",
		AmountCents:       2900,
		Currency:          "USD",
		CheckoutURL:       "https://checkout.eco.local/stub/cs_test_idemp_1",
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	payload, _ := json.Marshal(map[string]any{
		"id":   "evt_idemp_999",
		"type": "checkout.session.completed",
		"data": map[string]any{"external_session_id": sess.ExternalSessionID},
	})

	// 1. Expired Stripe timestamp -> 401 webhook_timestamp_expired
	reqExp := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(payload))
	reqExp.Header.Set("Stripe-Signature", SignStripePayload(secret, time.Now().UTC().Add(-10*time.Minute), payload))
	recExp := httptest.NewRecorder()
	h.Webhook(recExp, reqExp)
	if recExp.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired timestamp, got %d: %s", recExp.Code, recExp.Body.String())
	}
	if !bytes.Contains(recExp.Body.Bytes(), []byte("webhook_timestamp_expired")) {
		t.Fatalf("expected webhook_timestamp_expired error code, got %s", recExp.Body.String())
	}

	// 2. Fresh Stripe signature -> 200 and settles invoice
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(payload))
	req1.Header.Set("Stripe-Signature", SignStripePayload(secret, time.Now().UTC(), payload))
	rec1 := httptest.NewRecorder()
	h.Webhook(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first webhook delivery, got %d: %s", rec1.Code, rec1.Body.String())
	}

	// 3. Re-deliver same event_id -> 200 already_processed, idempotent_replay: true
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(payload))
	req2.Header.Set("Stripe-Signature", SignStripePayload(secret, time.Now().UTC(), payload))
	rec2 := httptest.NewRecorder()
	h.Webhook(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on replay, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var body2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &body2)
	if body2["status"] != "already_processed" || body2["idempotent_replay"] != true || body2["event_id"] != "evt_idemp_999" {
		t.Fatalf("unexpected idempotent replay body: %+v", body2)
	}
}
