package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/webhooks"
)

const DefaultWebhookSecretPlaceholder = "whsec_eco_dev_payment_placeholder"

const DefaultWebhookTimestampTolerance = 300 * time.Second

var (
	ErrInvalidSignature        = errors.New("missing or invalid payment webhook signature")
	ErrWebhookTimestampExpired = errors.New("webhook timestamp outside allowed replay window")
)

type Handler struct {
	Store         store.Store
	Mode          string // "stub" (default) | "live"
	WebhookSecret string
	Events        *webhooks.Dispatcher
	Obs           *observability.Hub
}

func (h *Handler) effectiveMode() string {
	m := strings.ToLower(strings.TrimSpace(h.Mode))
	if m == "" {
		return "stub"
	}
	return m
}

func (h *Handler) effectiveSecret() string {
	if s := strings.TrimSpace(h.WebhookSecret); s != "" {
		return s
	}
	return DefaultWebhookSecretPlaceholder
}

// SignPayload returns "sha256=<hex>" HMAC-SHA256 signature for X-Eco-Payment-Signature.
func SignPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// SignStripePayload returns a Stripe-Signature header value: "t=<unix>,v1=<hmac_sha256(t.payload)>".
func SignStripePayload(secret string, ts time.Time, payload []byte) string {
	tStr := strconv.FormatInt(ts.Unix(), 10)
	v1 := computeHMAC(secret, append([]byte(tStr+"."), payload...))
	return "t=" + tStr + ",v1=" + v1
}

// VerifySignature validates either X-Eco-Payment-Signature or Stripe-Signature cryptographically.
func VerifySignature(secret, ecoHeader, stripeHeader string, payload []byte) bool {
	return VerifySignatureWithTimestamp(secret, ecoHeader, stripeHeader, payload, time.Now().UTC(), 0) == nil
}

// VerifySignatureWithTimestamp validates X-Eco-Payment-Signature or Stripe-Signature,
// and when tolerance > 0 enforces replay protection on the Stripe-Signature t=<unix> timestamp.
func VerifySignatureWithTimestamp(secret, ecoHeader, stripeHeader string, payload []byte, now time.Time, tolerance time.Duration) error {
	if strings.TrimSpace(secret) == "" {
		return ErrInvalidSignature
	}
	if sig := strings.TrimSpace(ecoHeader); sig != "" {
		sig = strings.TrimPrefix(sig, "sha256=")
		expected := computeHMAC(secret, payload)
		if hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
			return nil
		}
		return ErrInvalidSignature
	}
	if stripe := strings.TrimSpace(stripeHeader); stripe != "" {
		var ts string
		var v1s []string
		for _, part := range strings.Split(stripe, ",") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok {
				continue
			}
			switch k {
			case "t":
				ts = v
			case "v1":
				v1s = append(v1s, strings.ToLower(v))
			}
		}
		if len(v1s) == 0 {
			return ErrInvalidSignature
		}
		if tolerance > 0 {
			if ts == "" {
				return ErrWebhookTimestampExpired
			}
			unixSec, err := strconv.ParseInt(ts, 10, 64)
			if err != nil {
				return ErrInvalidSignature
			}
			diff := now.Sub(time.Unix(unixSec, 0).UTC())
			if diff < 0 {
				diff = -diff
			}
			if diff > tolerance {
				return ErrWebhookTimestampExpired
			}
		}
		var expected string
		if ts != "" {
			expected = computeHMAC(secret, append([]byte(ts+"."), payload...))
		} else {
			expected = computeHMAC(secret, payload)
		}
		for _, v1 := range v1s {
			if hmac.Equal([]byte(v1), []byte(expected)) {
				return nil
			}
		}
		return ErrInvalidSignature
	}
	return ErrInvalidSignature
}

func computeHMAC(secret string, data []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

type createCheckoutRequest struct {
	InvoiceID string `json:"invoice_id,omitempty"`
	PlanID    string `json:"plan_id,omitempty"`
}

// CreateCheckout handles POST /api/v1/orgs/{orgId}/billing/checkout (admin+).
func (h *Handler) CreateCheckout(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(r.Context())

	var req createCheckoutRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}

	var inv domain.Invoice
	var err error
	invoiceID := strings.TrimSpace(req.InvoiceID)
	if invoiceID != "" {
		inv, err = h.Store.GetInvoice(r.Context(), orgID, invoiceID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				httputil.WriteError(w, r, http.StatusNotFound, "invoice_not_found", "invoice not found", nil)
				return
			}
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load invoice", nil)
			return
		}
	} else {
		// Fall back to latest issued invoice for the org (optionally matching plan_id).
		invs, lerr := h.Store.ListInvoices(r.Context(), orgID)
		if lerr != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list invoices", nil)
			return
		}
		found := false
		for _, item := range invs {
			if item.Status == "issued" {
				inv = item
				found = true
				break
			}
		}
		if !found {
			httputil.WriteError(w, r, http.StatusBadRequest, "no_open_invoice", "invoice_id is required or no issued invoice exists for this organization", nil)
			return
		}
	}

	if inv.Status == "paid" {
		httputil.WriteError(w, r, http.StatusConflict, "invoice_already_paid", "invoice has already been paid", nil)
		return
	}
	if inv.Status == "void" {
		httputil.WriteError(w, r, http.StatusConflict, "invoice_void", "cannot create checkout for a void invoice", nil)
		return
	}

	// Ensure payment_customers record exists for org
	cust, err := h.Store.GetPaymentCustomerByOrg(r.Context(), orgID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load payment customer", nil)
			return
		}
		email := actor.Email
		if sub, serr := h.Store.GetOrgSubscription(r.Context(), orgID); serr == nil && strings.TrimSpace(sub.BillingEmail) != "" {
			email = sub.BillingEmail
		}
		shortID := strings.TrimPrefix(store.NewID("c"), "c_")
		if len(shortID) > 10 {
			shortID = shortID[:10]
		}
		cust, err = h.Store.UpsertPaymentCustomer(r.Context(), domain.PaymentCustomer{
			OrgID:                orgID,
			Provider:             "stripe_" + h.effectiveMode(),
			ExternalCustomerID:   "cus_stub_" + shortID,
			Email:                email,
			DefaultPaymentMethod: "pm_card_visa_stub",
		})
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create payment customer", nil)
			return
		}
	}

	shortSess := strings.TrimPrefix(store.NewID("s"), "s_")
	if len(shortSess) > 12 {
		shortSess = shortSess[:12]
	}
	extSessionID := "cs_stub_" + shortSess
	checkoutURL := fmt.Sprintf("https://checkout.eco-stub.local/pay/%s?org=%s&invoice=%s", extSessionID, orgID, inv.ID)

	sess, err := h.Store.CreateCheckoutSession(r.Context(), domain.CheckoutSession{
		OrgID:             orgID,
		InvoiceID:         inv.ID,
		Provider:          "stripe_" + h.effectiveMode(),
		ExternalSessionID: extSessionID,
		Status:            "open",
		AmountCents:       inv.TotalCents,
		Currency:          inv.Currency,
		CheckoutURL:       checkoutURL,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create checkout session", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ActorID:      actor.ID,
		ActorEmail:   actor.Email,
		Action:       "payments.checkout_created",
		ResourceType: "checkout_session",
		ResourceID:   sess.ID,
		Summary:      "created checkout session " + sess.ExternalSessionID + " for invoice " + inv.InvoiceNumber,
		Metadata: map[string]any{
			"invoice_id":          inv.ID,
			"invoice_number":      inv.InvoiceNumber,
			"external_session_id": sess.ExternalSessionID,
			"amount_cents":        sess.AmountCents,
			"currency":            sess.Currency,
			"provider":            sess.Provider,
		},
	})

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"session":  sess,
		"customer": cust,
	})
}

// GetCheckout handles GET /api/v1/orgs/{orgId}/billing/checkout/{sessionId} (viewer+).
func (h *Handler) GetCheckout(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	sessionID := r.PathValue("sessionId")
	sess, err := h.Store.GetCheckoutSession(r.Context(), orgID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "checkout_session_not_found", "checkout session not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load checkout session", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sess)
}

type paymentWebhookEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		SessionID         string `json:"session_id,omitempty"`
		ExternalSessionID string `json:"external_session_id,omitempty"`
	} `json:"data"`
}

// Webhook handles POST /api/v1/webhooks/payments (public, HMAC-SHA256 verified).
func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "read_error", "failed to read webhook payload", nil)
		return
	}
	if sigErr := VerifySignatureWithTimestamp(
		h.effectiveSecret(),
		r.Header.Get("X-Eco-Payment-Signature"),
		r.Header.Get("Stripe-Signature"),
		body,
		time.Now().UTC(),
		DefaultWebhookTimestampTolerance,
	); sigErr != nil {
		if errors.Is(sigErr, ErrWebhookTimestampExpired) {
			httputil.WriteError(w, r, http.StatusUnauthorized, "webhook_timestamp_expired", "Stripe-Signature timestamp is outside the 300s replay tolerance window", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_signature", "missing or invalid payment webhook signature", nil)
		return
	}

	var ev paymentWebhookEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid webhook JSON: "+err.Error(), nil)
		return
	}

	eventID := strings.TrimSpace(ev.ID)
	if eventID != "" {
		if _, gerr := h.Store.GetPaymentWebhookEvent(r.Context(), eventID); gerr == nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"status":            "already_processed",
				"idempotent_replay": true,
				"event_id":          eventID,
			})
			return
		}
	}

	lookupID := strings.TrimSpace(ev.Data.ExternalSessionID)
	if lookupID == "" {
		lookupID = strings.TrimSpace(ev.Data.SessionID)
	}
	if lookupID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_session_id", "webhook data must include external_session_id or session_id", nil)
		return
	}

	sess, inv, statusCode, errCode, errMsg := h.processWebhookEvent(r.Context(), ev.Type, lookupID, "payment-webhook")
	if statusCode != http.StatusOK {
		httputil.WriteError(w, r, statusCode, errCode, errMsg, nil)
		return
	}

	if eventID != "" {
		provider := "stripe_stub"
		if h.effectiveMode() == "live" {
			provider = "stripe"
		}
		invoiceID := ""
		if inv != nil {
			invoiceID = inv.ID
		}
		_, _ = h.Store.RecordPaymentWebhookEvent(r.Context(), domain.PaymentWebhookEvent{
			EventID:           eventID,
			Provider:          provider,
			EventType:         ev.Type,
			CheckoutSessionID: sess.ID,
			InvoiceID:         invoiceID,
			ProcessedAt:       time.Now().UTC(),
		})
	}

	resp := map[string]any{
		"received":          true,
		"idempotent_replay": false,
		"event_id":          eventID,
		"type":              ev.Type,
		"session":           sess,
	}
	if inv != nil {
		resp["invoice"] = inv
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// CompleteStub handles POST /api/v1/orgs/{orgId}/billing/checkout/{sessionId}/complete-stub (admin+).
// Only enabled when PAYMENT_MODE=stub (default). Signs and processes a checkout.session.completed event.
func (h *Handler) CompleteStub(w http.ResponseWriter, r *http.Request) {
	if h.effectiveMode() != "stub" {
		httputil.WriteError(w, r, http.StatusForbidden, "stub_mode_disabled", "complete-stub is only available when PAYMENT_MODE=stub", nil)
		return
	}
	orgID := r.PathValue("orgId")
	sessionID := r.PathValue("sessionId")
	actor, _ := identity.CurrentUser(r.Context())

	sess, err := h.Store.GetCheckoutSession(r.Context(), orgID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "checkout_session_not_found", "checkout session not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load checkout session", nil)
		return
	}

	// Build and verify a real HMAC-signed webhook payload to exercise the full settlement path.
	payloadObj := map[string]any{
		"id":   "evt_stub_" + strings.TrimPrefix(store.NewID("e"), "e_"),
		"type": "checkout.session.completed",
		"data": map[string]any{
			"session_id":          sess.ID,
			"external_session_id": sess.ExternalSessionID,
		},
	}
	raw, _ := json.Marshal(payloadObj)
	sig := SignPayload(h.effectiveSecret(), raw)
	if !VerifySignature(h.effectiveSecret(), sig, "", raw) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "signature_error", "failed to verify stub webhook signature", nil)
		return
	}

	updatedSess, inv, statusCode, errCode, errMsg := h.processWebhookEvent(r.Context(), "checkout.session.completed", sess.ExternalSessionID, actor.Email)
	if statusCode != http.StatusOK {
		httputil.WriteError(w, r, statusCode, errCode, errMsg, nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"session":   updatedSess,
		"invoice":   inv,
		"signature": sig,
		"stub_mode": true,
	})
}

func (h *Handler) processWebhookEvent(ctx context.Context, eventType, sessionLookupID, actorLabel string) (domain.CheckoutSession, *domain.Invoice, int, string, string) {
	sess, err := h.Store.GetCheckoutSessionByExternalID(ctx, sessionLookupID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.CheckoutSession{}, nil, http.StatusNotFound, "checkout_session_not_found", "checkout session not found"
		}
		return domain.CheckoutSession{}, nil, http.StatusInternalServerError, "store_error", "failed to load checkout session"
	}

	now := time.Now().UTC()
	switch eventType {
	case "checkout.session.completed":
		if sess.Status != "completed" {
			sess.Status = "completed"
			sess.CompletedAt = &now
			sess, err = h.Store.UpdateCheckoutSession(ctx, sess)
			if err != nil {
				return sess, nil, http.StatusInternalServerError, "store_error", "failed to update checkout session"
			}
		}
		inv, ierr := h.Store.GetInvoice(ctx, sess.OrgID, sess.InvoiceID)
		if ierr != nil {
			return sess, nil, http.StatusInternalServerError, "store_error", "failed to load linked invoice"
		}
		if inv.Status != "paid" && inv.Status != "void" {
			inv.Status = "paid"
			inv.PaidAt = &now
			inv, ierr = h.Store.UpdateInvoice(ctx, inv)
			if ierr != nil {
				return sess, nil, http.StatusInternalServerError, "store_error", "failed to mark invoice paid"
			}
		}
		_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
			OrgID:        sess.OrgID,
			ActorID:      "system_payments",
			ActorEmail:   actorLabel,
			Action:       "payments.webhook_settled",
			ResourceType: "invoice",
			ResourceID:   inv.ID,
			Summary:      "settled invoice " + inv.InvoiceNumber + " via checkout session " + sess.ExternalSessionID,
			Metadata: map[string]any{
				"session_id":          sess.ID,
				"external_session_id": sess.ExternalSessionID,
				"invoice_id":          inv.ID,
				"invoice_number":      inv.InvoiceNumber,
				"amount_cents":        inv.TotalCents,
			},
		})
		// Record usage event & emit webhook notifications if org has projects
		if projs, perr := h.Store.ListProjectsByOrg(ctx, sess.OrgID); perr == nil && len(projs) > 0 {
			_, _ = h.Store.RecordUsageEvent(ctx, domain.UsageEvent{
				OrgID:     sess.OrgID,
				ProjectID: projs[0].ID,
				Meter:     "billing.invoice_paid",
				Quantity:  1,
				Unit:      "invoice",
				Metadata: map[string]any{
					"invoice_id":          inv.ID,
					"invoice_number":      inv.InvoiceNumber,
					"total_cents":         inv.TotalCents,
					"external_session_id": sess.ExternalSessionID,
				},
			})
			if h.Events != nil {
				h.Events.Emit(projs[0].ID, "billing.invoice_paid", map[string]any{
					"org_id":              sess.OrgID,
					"invoice_id":          inv.ID,
					"invoice_number":      inv.InvoiceNumber,
					"total_cents":         inv.TotalCents,
					"external_session_id": sess.ExternalSessionID,
				})
			}
		}
		return sess, &inv, http.StatusOK, "", ""

	case "checkout.session.expired":
		if sess.Status == "open" {
			sess.Status = "expired"
			sess, err = h.Store.UpdateCheckoutSession(ctx, sess)
			if err != nil {
				return sess, nil, http.StatusInternalServerError, "store_error", "failed to expire checkout session"
			}
		}
		return sess, nil, http.StatusOK, "", ""

	default:
		return sess, nil, http.StatusBadRequest, "unsupported_event_type", "unsupported payment webhook event type: " + eventType
	}
}
