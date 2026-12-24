package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func readWebhookBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "read_error", "failed to read webhook payload", nil)
		return nil, false
	}
	return body, true
}

// claimEvent records the event id; returns false if it was already processed.
func (h *LiveHandler) claimEvent(ctx context.Context, provider, eventID string) (bool, error) {
	if eventID == "" {
		return true, nil
	}
	return h.Store.RecordBillingWebhookEvent(ctx, provider, eventID)
}

func (h *LiveHandler) releaseEvent(ctx context.Context, provider, eventID string) {
	if eventID != "" {
		_ = h.Store.DeleteBillingWebhookEvent(ctx, provider, eventID)
	}
}

func replayResponse(w http.ResponseWriter, provider, eventID string) {
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"received": true, "provider": provider, "event_id": eventID, "idempotent_replay": true, "status": "already_processed",
	})
}

// flexString accepts JSON strings or numbers (Stripe ids are strings, Flutterwave ids numbers).
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, "\"") {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexString(v)
		return nil
	}
	if strings.HasPrefix(s, "{") {
		var obj struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(b, &obj); err == nil {
			*f = flexString(obj.ID)
		}
		return nil
	}
	*f = flexString(s)
	return nil
}

type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID                  string            `json:"id"`
			Customer            flexString        `json:"customer"`
			Subscription        flexString        `json:"subscription"`
			ClientReferenceID   string            `json:"client_reference_id"`
			PaymentStatus       string            `json:"payment_status"`
			Status              string            `json:"status"`
			Metadata            map[string]string `json:"metadata"`
			SubscriptionDetails *struct {
				Metadata map[string]string `json:"metadata"`
			} `json:"subscription_details"`
			Lines *struct {
				Data []struct {
					Metadata map[string]string `json:"metadata"`
					Price    *struct {
						ID string `json:"id"`
					} `json:"price"`
				} `json:"data"`
			} `json:"lines"`
		} `json:"object"`
	} `json:"data"`
}

// StripeWebhook handles POST /api/v1/billing/webhooks/stripe (public, Stripe-Signature verified).
func (h *LiveHandler) StripeWebhook(w http.ResponseWriter, r *http.Request) {
	body, ok := readWebhookBody(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(h.Cfg.StripeWebhookSecret) == "" {
		httputil.WriteError(w, r, http.StatusServiceUnavailable, "stripe_webhook_not_configured", "STRIPE_WEBHOOK_SECRET is not configured", nil)
		return
	}
	if err := VerifyStripeSignature(h.Cfg.StripeWebhookSecret, r.Header.Get("Stripe-Signature"), body, time.Now().UTC(), DefaultStripeTolerance); err != nil {
		code := "invalid_signature"
		if errors.Is(err, ErrStripeSignatureExpired) {
			code = "webhook_timestamp_expired"
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, code, err.Error(), nil)
		return
	}
	var ev stripeEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid webhook JSON: "+err.Error(), nil)
		return
	}
	fresh, err := h.claimEvent(r.Context(), "stripe", ev.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record webhook event", nil)
		return
	}
	if !fresh {
		replayResponse(w, "stripe", ev.ID)
		return
	}

	obj := ev.Data.Object
	result := map[string]any{"received": true, "provider": "stripe", "event_id": ev.ID, "type": ev.Type, "idempotent_replay": false, "handled": false}
	ctx := r.Context()
	fail := func(err error) {
		h.releaseEvent(ctx, "stripe", ev.ID)
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to process webhook: "+err.Error(), nil)
	}

	switch ev.Type {
	case "checkout.session.completed":
		orgID := obj.Metadata["org_id"]
		if orgID == "" {
			orgID = obj.ClientReferenceID
		}
		planID := obj.Metadata["plan_id"]
		if orgID == "" {
			result["note"] = "no org reference"
			break
		}
		if _, err := h.Store.GetOrg(ctx, orgID); err != nil {
			result["note"] = "unknown organization"
			break
		}
		pay, perr := h.Store.GetBillingPaymentByExternalRef(ctx, "stripe", obj.ID)
		if perr != nil && obj.Metadata["payment_id"] != "" {
			pay, perr = h.Store.GetBillingPayment(ctx, obj.Metadata["payment_id"])
		}
		if planID == "" && perr == nil {
			planID = pay.PlanID
		}
		if obj.PaymentStatus != "" && obj.PaymentStatus != "paid" && obj.PaymentStatus != "no_payment_required" {
			result["note"] = "payment not completed: " + obj.PaymentStatus
			break
		}
		if perr == nil {
			pay.Status = "succeeded"
			pay, _ = h.Store.UpdateBillingPayment(ctx, pay)
			h.audit(ctx, orgID, "stripe-webhook", "billing.payment_succeeded", pay, map[string]any{"event_id": ev.ID})
		}
		if err := h.activatePlan(ctx, orgID, planID, "stripe", string(obj.Customer), string(obj.Subscription), "card", "USD", "active"); err != nil {
			fail(err)
			return
		}
		result["handled"], result["org_id"], result["plan_id"] = true, orgID, planID

	case "customer.subscription.updated", "customer.subscription.deleted":
		subID := obj.ID
		orgID := obj.Metadata["org_id"]
		if orgID == "" {
			orgID, _ = h.Store.FindOrgByBillingExternalID(ctx, "stripe", string(obj.Customer), subID)
		}
		if orgID == "" {
			result["note"] = "unknown subscription"
			break
		}
		if _, err := h.Store.GetOrg(ctx, orgID); err != nil {
			result["note"] = "unknown organization"
			break
		}
		if ev.Type == "customer.subscription.deleted" || obj.Status == "canceled" || obj.Status == "incomplete_expired" {
			if err := h.activatePlan(ctx, orgID, "free", "stripe", string(obj.Customer), subID, "card", "USD", "canceled"); err != nil {
				fail(err)
				return
			}
			result["handled"], result["org_id"], result["plan_id"] = true, orgID, "free"
			break
		}
		status := "active"
		if obj.Status == "past_due" || obj.Status == "unpaid" {
			status = "past_due"
		}
		planID := obj.Metadata["plan_id"]
		if planID == "" {
			if cur, err := h.Store.GetOrgSubscription(ctx, orgID); err == nil {
				planID = cur.PlanID
			}
		}
		if err := h.activatePlan(ctx, orgID, planID, "stripe", string(obj.Customer), subID, "card", "USD", status); err != nil {
			fail(err)
			return
		}
		result["handled"], result["org_id"], result["plan_id"], result["subscription_status"] = true, orgID, planID, status

	case "invoice.payment_succeeded":
		subID := string(obj.Subscription)
		orgID := ""
		if obj.SubscriptionDetails != nil {
			orgID = obj.SubscriptionDetails.Metadata["org_id"]
		}
		if orgID == "" {
			orgID, _ = h.Store.FindOrgByBillingExternalID(ctx, "stripe", string(obj.Customer), subID)
		}
		if orgID == "" {
			result["note"] = "unknown subscription"
			break
		}
		cur, err := h.Store.GetOrgSubscription(ctx, orgID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			fail(err)
			return
		}
		if err := h.activatePlan(ctx, orgID, cur.PlanID, "stripe", string(obj.Customer), subID, "card", "USD", "active"); err != nil {
			fail(err)
			return
		}
		result["handled"], result["org_id"] = true, orgID
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

type flutterwaveEvent struct {
	Event string `json:"event"`
	Type  string `json:"event.type"`
	Data  struct {
		ID       flexString        `json:"id"`
		TxRef    string            `json:"tx_ref"`
		FlwRef   string            `json:"flw_ref"`
		Status   string            `json:"status"`
		Amount   float64           `json:"amount"`
		Currency string            `json:"currency"`
		Meta     map[string]string `json:"-"`
	} `json:"data"`
}

// FlutterwaveWebhook handles POST /api/v1/billing/webhooks/flutterwave (public, verif-hash verified).
func (h *LiveHandler) FlutterwaveWebhook(w http.ResponseWriter, r *http.Request) {
	body, ok := readWebhookBody(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(h.Cfg.FlutterwaveWebhookHash) == "" {
		httputil.WriteError(w, r, http.StatusServiceUnavailable, "flutterwave_webhook_not_configured", "FLUTTERWAVE_WEBHOOK_HASH is not configured", nil)
		return
	}
	if !VerifyFlutterwaveHash(h.Cfg.FlutterwaveWebhookHash, r.Header.Get("verif-hash")) {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_signature", "missing or invalid verif-hash header", nil)
		return
	}
	var ev flutterwaveEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid webhook JSON: "+err.Error(), nil)
		return
	}
	var metaProbe struct {
		Data struct {
			Meta map[string]any `json:"meta"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &metaProbe)
	meta := map[string]string{}
	for k, v := range metaProbe.Data.Meta {
		meta[k] = fmt.Sprint(v)
	}

	eventName := ev.Event
	if eventName == "" {
		eventName = ev.Type
	}
	eventID := strings.TrimSpace(string(ev.Data.ID))
	if eventID == "" {
		eventID = ev.Data.TxRef
	}
	eventID = eventName + ":" + eventID + ":" + strings.ToLower(ev.Data.Status)

	ctx := r.Context()
	fresh, err := h.claimEvent(ctx, "flutterwave", eventID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record webhook event", nil)
		return
	}
	if !fresh {
		replayResponse(w, "flutterwave", eventID)
		return
	}
	result := map[string]any{"received": true, "provider": "flutterwave", "event_id": eventID, "event": eventName, "idempotent_replay": false, "handled": false}

	if eventName != "" && eventName != "charge.completed" {
		httputil.WriteJSON(w, http.StatusOK, result)
		return
	}

	// Locate the pending payment by tx_ref (we use the payment id as tx_ref) or meta.payment_id.
	pay, perr := h.Store.GetBillingPayment(ctx, ev.Data.TxRef)
	if perr != nil {
		pay, perr = h.Store.GetBillingPaymentByExternalRef(ctx, "flutterwave", ev.Data.TxRef)
	}
	if perr != nil && meta["payment_id"] != "" {
		pay, perr = h.Store.GetBillingPayment(ctx, meta["payment_id"])
	}
	if perr != nil || pay.Provider != "flutterwave" {
		result["note"] = "unknown transaction reference"
		httputil.WriteJSON(w, http.StatusOK, result)
		return
	}

	status := strings.ToLower(ev.Data.Status)
	amount := ev.Data.Amount
	currency := strings.ToUpper(ev.Data.Currency)
	verified := false
	if h.Flutterwave != nil {
		var tx FlutterwaveTransaction
		var verr error
		if id, ierr := strconv.ParseInt(string(ev.Data.ID), 10, 64); ierr == nil && id > 0 {
			tx, verr = h.Flutterwave.VerifyTransaction(ctx, id)
		} else {
			tx, verr = h.Flutterwave.VerifyTransactionByReference(ctx, pay.ExternalRef)
		}
		if verr != nil {
			h.releaseEvent(ctx, "flutterwave", eventID)
			httputil.WriteError(w, r, http.StatusBadGateway, "flutterwave_verify_failed", "could not verify transaction with Flutterwave: "+verr.Error(), nil)
			return
		}
		verified = true
		status = strings.ToLower(tx.Status)
		amount = tx.Amount
		currency = strings.ToUpper(tx.Currency)
		if tx.TxRef != "" && tx.TxRef != pay.ExternalRef && tx.TxRef != pay.ID {
			result["note"] = "verified tx_ref mismatch"
			httputil.WriteJSON(w, http.StatusOK, result)
			return
		}
	}

	switch status {
	case "successful", "success":
		if currency != "" && currency != pay.Currency {
			pay.Status = "failed"
			_, _ = h.Store.UpdateBillingPayment(ctx, pay)
			result["note"] = "currency mismatch"
			httputil.WriteJSON(w, http.StatusOK, result)
			return
		}
		if amount+0.0001 < majorUnits(pay.AmountCents) {
			pay.Status = "failed"
			_, _ = h.Store.UpdateBillingPayment(ctx, pay)
			result["note"] = "amount lower than expected"
			httputil.WriteJSON(w, http.StatusOK, result)
			return
		}
		if pay.Status != "succeeded" {
			pay.Status = "succeeded"
			pay, _ = h.Store.UpdateBillingPayment(ctx, pay)
		}
		if err := h.activatePlan(ctx, pay.OrgID, pay.PlanID, "flutterwave", "", "", "mobile_money", pay.Currency, "active"); err != nil {
			h.releaseEvent(ctx, "flutterwave", eventID)
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to activate plan", nil)
			return
		}
		h.audit(ctx, pay.OrgID, "flutterwave-webhook", "billing.payment_succeeded", pay, map[string]any{"event_id": eventID, "verified": verified, "flw_ref": ev.Data.FlwRef})
		result["handled"], result["org_id"], result["plan_id"], result["payment_id"] = true, pay.OrgID, pay.PlanID, pay.ID
	case "failed":
		pay.Status = "failed"
		_, _ = h.Store.UpdateBillingPayment(ctx, pay)
		result["payment_id"], result["payment_status"] = pay.ID, "failed"
	case "cancelled", "canceled":
		pay.Status = "canceled"
		_, _ = h.Store.UpdateBillingPayment(ctx, pay)
		result["payment_id"], result["payment_status"] = pay.ID, "canceled"
	default:
		result["note"] = "transaction still " + status
	}
	result["verified"] = verified
	httputil.WriteJSON(w, http.StatusOK, result)
}
