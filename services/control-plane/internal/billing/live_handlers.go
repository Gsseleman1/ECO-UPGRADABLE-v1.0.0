package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// LiveConfig configures Milestone 3 real billing.
type LiveConfig struct {
	Mode                   string // stub | live
	StripeSecretKey        string
	StripeWebhookSecret    string
	StripePricePro         string
	StripePriceTeam        string // price for the Enterprise plan
	StripeAPIBaseURL       string
	FlutterwaveSecretKey   string
	FlutterwaveWebhookHash string
	FlutterwaveAPIBaseURL  string
	ConsolePublicURL       string
}

// LiveHandler serves plan checkout, customer portal, payment history and provider webhooks.
type LiveHandler struct {
	*Handler
	Cfg         LiveConfig
	Stripe      *StripeClient
	Flutterwave *FlutterwaveClient
	Logger      *slog.Logger
	Legacy      http.HandlerFunc // existing invoice checkout (payments.Handler.CreateCheckout)
}

// FXRates are indicative USD -> local currency rates used for mobile money plan pricing.
var FXRates = map[string]float64{"USD": 1, "TZS": 2600, "KES": 130, "UGX": 3700}

func NewLiveHandler(base *Handler, cfg LiveConfig, logger *slog.Logger) *LiveHandler {
	h := &LiveHandler{Handler: base, Cfg: cfg, Logger: logger}
	h.Cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if h.Cfg.Mode == "" {
		h.Cfg.Mode = "stub"
	}
	if h.Cfg.Mode == "live" && cfg.StripeSecretKey != "" {
		h.Stripe = NewStripeClient(cfg.StripeAPIBaseURL, cfg.StripeSecretKey)
	}
	if h.Cfg.Mode == "live" && cfg.FlutterwaveSecretKey != "" {
		h.Flutterwave = NewFlutterwaveClient(cfg.FlutterwaveAPIBaseURL, cfg.FlutterwaveSecretKey)
	}
	if logger != nil && h.Cfg.Mode == "live" && h.Stripe == nil && h.Flutterwave == nil {
		logger.Warn("BILLING_PROVIDER_MODE=live but neither STRIPE_SECRET_KEY nor FLUTTERWAVE_SECRET_KEY is set; plan checkout falls back to the stub simulator")
	}
	return h
}

func (h *LiveHandler) stripeEnabled() bool      { return h.Stripe != nil }
func (h *LiveHandler) mobileMoneyEnabled() bool { return h.Flutterwave != nil }

func (h *LiveHandler) effectiveMode() string {
	if h.Cfg.Mode == "live" && (h.stripeEnabled() || h.mobileMoneyEnabled()) {
		return "live"
	}
	return "stub"
}

func (h *LiveHandler) consoleURL() string {
	u := strings.TrimRight(strings.TrimSpace(h.Cfg.ConsolePublicURL), "/")
	if u == "" {
		return "http://localhost:3000"
	}
	return u
}

// localAmount converts a USD cents plan price into minor units of currency.
func localAmount(usdCents int, currency string) int64 {
	rate := FXRates[currency]
	if rate == 0 {
		rate = 1
	}
	if currency == "USD" {
		return int64(usdCents)
	}
	// Round to whole major units for local currencies, stored as minor units.
	major := math.Round(float64(usdCents) / 100 * rate)
	return int64(major) * 100
}

func majorUnits(amountMinor int64) float64 { return float64(amountMinor) / 100 }

var phoneRe = regexp.MustCompile(`^\+?[0-9]{9,15}$`)

func normalizePhone(p string) string {
	return strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(p))
}

// ---------- providers ----------

// Providers handles GET /api/v1/orgs/{orgId}/billing/providers.
func (h *LiveHandler) Providers(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	if _, err := h.Store.GetOrg(r.Context(), orgID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load organization", nil)
		return
	}
	plans, err := h.Store.ListBillingPlans(r.Context(), true)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list billing plans", nil)
		return
	}
	pricing := make([]map[string]any, 0, len(plans))
	for _, p := range plans {
		prices := map[string]any{}
		for _, cur := range []string{"USD", "TZS", "KES", "UGX"} {
			amt := localAmount(p.MonthlyBaseCents, cur)
			prices[cur] = map[string]any{"amount_minor": amt, "amount": majorUnits(amt)}
		}
		pricing = append(pricing, map[string]any{
			"plan_id": p.ID, "name": p.Name, "monthly_base_cents": p.MonthlyBaseCents, "prices": prices,
		})
	}
	state, _ := h.Store.GetBillingProviderState(r.Context(), orgID)
	if state.BillingProvider == "" {
		state = domain.BillingProviderState{OrgID: orgID, BillingProvider: "stub", PaymentChannel: "card", Currency: "USD"}
	}
	sub, plan, _ := h.ensureSubscription(r.Context(), orgID)
	stripeCustomer := state.BillingProvider == "stripe" && state.ExternalCustomerID != ""
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"billing_mode":            h.effectiveMode(),
		"configured_mode":         h.Cfg.Mode,
		"stripe_enabled":          h.stripeEnabled(),
		"mobile_money_enabled":    h.mobileMoneyEnabled(),
		"mobile_money_currencies": MobileMoneyCurrencies,
		"mobile_money_networks":   SupportedMobileMoneyNetworks,
		"fx_rates_per_usd":        FXRates,
		"plans":                   pricing,
		"billing_state":           state,
		"stripe_customer_exists":  stripeCustomer,
		"portal_available":        stripeCustomer && h.stripeEnabled(),
		"current_plan_id":         plan.ID,
		"subscription_status":     sub.Status,
	})
}

// ---------- checkout ----------

type planCheckoutRequest struct {
	PlanID      string `json:"plan_id"`
	Provider    string `json:"provider"`
	Currency    string `json:"currency"`
	PhoneNumber string `json:"phone_number"`
	Network     string `json:"network"`
	SuccessURL  string `json:"success_url"`
	CancelURL   string `json:"cancel_url"`
}

// CheckoutDispatch keeps the legacy invoice checkout byte-for-byte compatible: only requests that
// explicitly carry a "provider" field are routed to the new plan checkout.
func (h *LiveHandler) CheckoutDispatch(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "read_error", "failed to read request body", nil)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var probe map[string]json.RawMessage
	if len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &probe) == nil {
		if _, ok := probe["provider"]; ok {
			h.PlanCheckout(w, r)
			return
		}
	}
	if h.Legacy != nil {
		h.Legacy(w, r)
		return
	}
	httputil.WriteError(w, r, http.StatusBadRequest, "missing_provider", "provider is required", nil)
}

func safeReturnURL(candidate, fallback string) string {
	c := strings.TrimSpace(candidate)
	if c == "" {
		return fallback
	}
	if strings.HasPrefix(c, "https://") || strings.HasPrefix(c, "http://localhost") || strings.HasPrefix(c, "http://127.0.0.1") {
		return c
	}
	return fallback
}

// PlanCheckout handles POST /api/v1/orgs/{orgId}/billing/checkout when the body includes "provider".
func (h *LiveHandler) PlanCheckout(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(r.Context())

	var req planCheckoutRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	planID := strings.ToLower(strings.TrimSpace(req.PlanID))
	if planID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_plan_id", "plan_id is required", nil)
		return
	}
	plan, err := h.Store.GetBillingPlan(r.Context(), planID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_plan", "unknown billing plan: "+planID, nil)
		return
	}
	if plan.MonthlyBaseCents <= 0 && planID == "free" {
		httputil.WriteError(w, r, http.StatusBadRequest, "free_plan_checkout", "the free plan does not require payment; use PUT /billing/subscription", nil)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = "stub"
	}
	if provider != "stub" && provider != "stripe" && provider != "flutterwave" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_provider", "provider must be stripe, flutterwave, or stub", nil)
		return
	}

	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	channel := "card"
	network := NormalizeNetwork(req.Network)
	phone := normalizePhone(req.PhoneNumber)
	if provider == "flutterwave" {
		channel = "mobile_money"
		if currency == "" {
			currency = "TZS"
		}
		if currency != "TZS" && currency != "KES" && currency != "UGX" {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_currency", "mobile money currency must be TZS, KES, or UGX", nil)
			return
		}
		if network != "" && !IsSupportedMobileMoney(currency, network) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_network", "network "+network+" is not supported for "+currency, map[string]any{"supported": NetworksForCurrency(currency)})
			return
		}
		if phone != "" && !phoneRe.MatchString(phone) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_phone_number", "phone_number must be 9-15 digits, optionally starting with +", nil)
			return
		}
	} else {
		if currency == "" || provider == "stripe" {
			currency = "USD"
		}
		if currency != "USD" && currency != "TZS" && currency != "KES" && currency != "UGX" {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_currency", "currency must be USD, TZS, KES, or UGX", nil)
			return
		}
		if provider == "stub" && currency != "USD" {
			channel = "mobile_money"
		}
	}

	successURL := safeReturnURL(req.SuccessURL, h.consoleURL()+"/usage?billing=success")
	cancelURL := safeReturnURL(req.CancelURL, h.consoleURL()+"/usage?billing=canceled")
	amount := localAmount(plan.MonthlyBaseCents, currency)

	live := (provider == "stripe" && h.stripeEnabled()) || (provider == "flutterwave" && h.mobileMoneyEnabled())
	if provider != "stub" && h.Cfg.Mode == "live" && !live {
		// live mode but this provider's key is unset -> simulated checkout (demo-safe)
		live = false
	}

	payment := domain.BillingPayment{
		OrgID: orgID, Provider: provider, PaymentChannel: channel, PlanID: plan.ID,
		AmountCents: amount, Currency: currency, Status: "pending", PhoneNumber: phone, Network: network,
	}
	if !live {
		payment.Provider = "stub"
	}

	if !live {
		payment.Status = "succeeded"
		payment.ExternalRef = "stub_" + strings.TrimPrefix(store.NewID("ref"), "ref_")
		created, err := h.Store.CreateBillingPayment(r.Context(), payment)
		if err != nil {
			h.storeErr(w, r, err, "failed to record payment")
			return
		}
		created.CheckoutURL = h.consoleURL() + "/usage?billing=stub&payment=" + created.ID
		created, _ = h.Store.UpdateBillingPayment(r.Context(), created)
		if err := h.activatePlan(r.Context(), orgID, plan.ID, "stub", "", "", channel, currency, "active"); err != nil {
			h.storeErr(w, r, err, "failed to activate plan")
			return
		}
		h.audit(r.Context(), orgID, actor.ID, "billing.payment_succeeded", created, map[string]any{"simulated": true, "requested_provider": provider})
		sub, newPlan, _ := h.ensureSubscription(r.Context(), orgID)
		httputil.WriteJSON(w, http.StatusCreated, map[string]any{
			"billing_mode": h.effectiveMode(), "provider": "stub", "simulated": true,
			"payment": created, "checkout_url": created.CheckoutURL, "status": created.Status,
			"subscription": sub, "plan": newPlan,
			"message": "Simulated checkout completed; organization is now on the " + newPlan.Name + " plan.",
		})
		return
	}

	created, err := h.Store.CreateBillingPayment(r.Context(), payment)
	if err != nil {
		h.storeErr(w, r, err, "failed to record payment")
		return
	}

	if provider == "stripe" {
		price := h.Cfg.StripePricePro
		if plan.ID != "pro" {
			price = h.Cfg.StripePriceTeam
		}
		if price == "" {
			created.Status = "failed"
			_, _ = h.Store.UpdateBillingPayment(r.Context(), created)
			httputil.WriteError(w, r, http.StatusServiceUnavailable, "stripe_price_not_configured", "no Stripe price id configured for plan "+plan.ID+" (set STRIPE_PRICE_PRO / STRIPE_PRICE_TEAM)", nil)
			return
		}
		state, _ := h.Store.GetBillingProviderState(r.Context(), orgID)
		params := StripeCheckoutParams{
			PriceID: price, SuccessURL: successURL, CancelURL: cancelURL,
			OrgID: orgID, PlanID: plan.ID, PaymentID: created.ID,
		}
		if state.BillingProvider == "stripe" && strings.HasPrefix(state.ExternalCustomerID, "cus_") {
			params.CustomerID = state.ExternalCustomerID
		} else {
			params.CustomerEmail = actor.Email
			if sub, serr := h.Store.GetOrgSubscription(r.Context(), orgID); serr == nil && strings.TrimSpace(sub.BillingEmail) != "" {
				params.CustomerEmail = sub.BillingEmail
			}
		}
		sess, err := h.Stripe.CreateCheckoutSession(r.Context(), params)
		if err != nil {
			created.Status = "failed"
			_, _ = h.Store.UpdateBillingPayment(r.Context(), created)
			if h.Logger != nil {
				h.Logger.Warn("stripe checkout session failed", "org_id", orgID, "error", err.Error())
			}
			httputil.WriteError(w, r, http.StatusBadGateway, "stripe_error", err.Error(), nil)
			return
		}
		created.ExternalRef = sess.ID
		created.CheckoutURL = sess.URL
		created, _ = h.Store.UpdateBillingPayment(r.Context(), created)
		h.audit(r.Context(), orgID, actor.ID, "billing.checkout_created", created, nil)
		httputil.WriteJSON(w, http.StatusCreated, map[string]any{
			"billing_mode": "live", "provider": "stripe", "simulated": false,
			"payment": created, "checkout_url": created.CheckoutURL, "status": created.Status,
		})
		return
	}

	// Flutterwave mobile money
	txRef := created.ID
	res, err := h.Flutterwave.InitiateMobileMoneyPayment(r.Context(), MobileMoneyPaymentRequest{
		TxRef: txRef, Amount: majorUnits(amount), Currency: currency, PhoneNumber: phone, Network: network,
		Email: actor.Email, RedirectURL: successURL, Title: "PopDeploy " + plan.Name + " plan",
		OrgID: orgID, PlanID: plan.ID, PaymentID: created.ID,
	})
	if err != nil {
		created.Status = "failed"
		_, _ = h.Store.UpdateBillingPayment(r.Context(), created)
		if h.Logger != nil {
			h.Logger.Warn("flutterwave mobile money initiation failed", "org_id", orgID, "error", err.Error())
		}
		httputil.WriteError(w, r, http.StatusBadGateway, "flutterwave_error", err.Error(), nil)
		return
	}
	created.ExternalRef = txRef
	created.CheckoutURL = res.CheckoutURL
	created, _ = h.Store.UpdateBillingPayment(r.Context(), created)
	h.audit(r.Context(), orgID, actor.ID, "billing.checkout_created", created, map[string]any{"flw_ref": res.FlwRef, "mode": res.Mode})
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"billing_mode": "live", "provider": "flutterwave", "simulated": false,
		"payment": created, "checkout_url": created.CheckoutURL, "status": "pending",
		"tx_ref": res.TxRef, "flw_ref": res.FlwRef, "flow": res.Mode,
		"message": res.Message,
	})
}

func (h *LiveHandler) storeErr(w http.ResponseWriter, r *http.Request, err error, msg string) {
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
		return
	}
	httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", msg, nil)
}

func (h *LiveHandler) audit(ctx context.Context, orgID, actorID, action string, p domain.BillingPayment, extra map[string]any) {
	meta := map[string]any{
		"provider": p.Provider, "payment_channel": p.PaymentChannel, "plan_id": p.PlanID,
		"amount_cents": p.AmountCents, "currency": p.Currency, "status": p.Status, "external_ref": p.ExternalRef,
	}
	for k, v := range extra {
		meta[k] = v
	}
	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: orgID, ActorID: actorID, Action: action, ResourceType: "billing_payment", ResourceID: p.ID, Metadata: meta,
	})
}

// activatePlan upserts the org subscription plan/status and billing provider metadata.
func (h *LiveHandler) activatePlan(ctx context.Context, orgID, planID, provider, customerID, subscriptionID, channel, currency, status string) error {
	existing, err := h.Store.GetOrgSubscription(ctx, orgID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if planID == "" {
		planID = existing.PlanID
		if planID == "" {
			planID = "free"
		}
	}
	if _, err := h.Store.UpsertOrgSubscription(ctx, domain.OrgSubscription{
		OrgID: orgID, PlanID: planID, Status: status, BillingEmail: existing.BillingEmail,
		CurrentPeriodStart: existing.CurrentPeriodStart, CurrentPeriodEnd: existing.CurrentPeriodEnd,
	}); err != nil {
		return err
	}
	_, err = h.Store.UpsertBillingProviderState(ctx, domain.BillingProviderState{
		OrgID: orgID, BillingProvider: provider, ExternalCustomerID: customerID, ExternalSubscriptionID: subscriptionID,
		PaymentChannel: channel, Currency: currency,
	})
	return err
}

// ---------- portal & payments ----------

// Portal handles POST /api/v1/orgs/{orgId}/billing/portal.
func (h *LiveHandler) Portal(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	var req struct {
		ReturnURL string `json:"return_url"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		_ = httputil.DecodeJSON(r, &req)
	}
	state, err := h.Store.GetBillingProviderState(r.Context(), orgID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load billing state", nil)
		return
	}
	if _, oerr := h.Store.GetOrg(r.Context(), orgID); oerr != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
		return
	}
	if !h.stripeEnabled() || state.BillingProvider != "stripe" || state.ExternalCustomerID == "" {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"billing_mode": h.effectiveMode(), "portal_url": "", "available": false,
			"message": "Stripe Customer Portal is available after a live Stripe card subscription checkout.",
		})
		return
	}
	sess, err := h.Stripe.CreatePortalSession(r.Context(), state.ExternalCustomerID, safeReturnURL(req.ReturnURL, h.consoleURL()+"/usage"))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadGateway, "stripe_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"billing_mode": "live", "portal_url": sess.URL, "available": true})
}

// ListPayments handles GET /api/v1/orgs/{orgId}/billing/payments.
func (h *LiveHandler) ListPayments(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	payments, err := h.Store.ListBillingPayments(r.Context(), orgID)
	if err != nil {
		h.storeErr(w, r, err, "failed to list payments")
		return
	}
	state, _ := h.Store.GetBillingProviderState(r.Context(), orgID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"payments": payments, "billing_state": state, "billing_mode": h.effectiveMode()})
}
