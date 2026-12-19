package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/payments"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func newPhase2Batch3Server(t *testing.T) (*httptest.Server, string, config.Config) {
	t.Helper()
	cfg := config.Load()
	cfg.PaymentMode = "stub"
	cfg.PaymentWebhookSecret = "whsec_test_p2b3_secret"
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(server.NewHandler(cfg, st, logger))
	t.Cleanup(ts.Close)

	// Login as seeded owner gidion@acmecloud.dev
	res := doReq(t, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]any{
		"email": "gidion@acmecloud.dev",
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d", res.StatusCode)
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	res.Body.Close()
	return ts, out.Token, cfg
}

func doReq(t *testing.T, method, url, bearer string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestPhase2Batch3_PaymentsCheckoutAndHMACWebhook(t *testing.T) {
	ts, jwtTok, cfg := newPhase2Batch3Server(t)

	// 1. Generate an issued invoice
	invResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/invoices/generate", jwtTok, map[string]any{})
	if invResp.StatusCode != http.StatusCreated {
		t.Fatalf("generate invoice: expected 201, got %d", invResp.StatusCode)
	}
	var inv struct {
		ID            string `json:"id"`
		InvoiceNumber string `json:"invoice_number"`
		Status        string `json:"status"`
	}
	_ = json.NewDecoder(invResp.Body).Decode(&inv)
	invResp.Body.Close()
	if inv.Status != "issued" {
		t.Fatalf("expected issued invoice, got %q", inv.Status)
	}

	// 2. Create checkout session
	chkResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/checkout", jwtTok, map[string]any{
		"invoice_id": inv.ID,
	})
	if chkResp.StatusCode != http.StatusCreated {
		t.Fatalf("create checkout: expected 201, got %d", chkResp.StatusCode)
	}
	var chkOut struct {
		Session struct {
			ID                string `json:"id"`
			ExternalSessionID string `json:"external_session_id"`
			Status            string `json:"status"`
			CheckoutURL       string `json:"checkout_url"`
		} `json:"session"`
		Customer struct {
			ExternalCustomerID string `json:"external_customer_id"`
		} `json:"customer"`
	}
	_ = json.NewDecoder(chkResp.Body).Decode(&chkOut)
	chkResp.Body.Close()
	if !strings.HasPrefix(chkOut.Session.ExternalSessionID, "cs_stub_") || !strings.HasPrefix(chkOut.Customer.ExternalCustomerID, "cus_stub_") {
		t.Fatalf("unexpected stub IDs: session=%+v customer=%+v", chkOut.Session, chkOut.Customer)
	}

	// 3. GET checkout session status
	getResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/orgs/org_acme_01/billing/checkout/"+chkOut.Session.ID, jwtTok, nil)
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get checkout: expected 200, got %d", getResp.StatusCode)
	}
	getResp.Body.Close()

	// 4. Forged webhook signature must return 401
	whBody, _ := json.Marshal(map[string]any{
		"id":   "evt_forged",
		"type": "checkout.session.completed",
		"data": map[string]any{"external_session_id": chkOut.Session.ExternalSessionID},
	})
	forgedReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/webhooks/payments", bytes.NewReader(whBody))
	forgedReq.Header.Set("Content-Type", "application/json")
	forgedReq.Header.Set("X-Eco-Payment-Signature", "sha256=badbadbad")
	forgedResp, err := http.DefaultClient.Do(forgedReq)
	if err != nil {
		t.Fatal(err)
	}
	forgedResp.Body.Close()
	if forgedResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid payment webhook signature, got %d", forgedResp.StatusCode)
	}

	// 5. Valid HMAC webhook settles checkout & marks invoice paid
	validReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/webhooks/payments", bytes.NewReader(whBody))
	validReq.Header.Set("Content-Type", "application/json")
	validReq.Header.Set("X-Eco-Payment-Signature", payments.SignPayload(cfg.PaymentWebhookSecret, whBody))
	validResp, err := http.DefaultClient.Do(validReq)
	if err != nil {
		t.Fatal(err)
	}
	var settled struct {
		Session struct {
			Status string `json:"status"`
		} `json:"session"`
		Invoice struct {
			Status string `json:"status"`
		} `json:"invoice"`
	}
	_ = json.NewDecoder(validResp.Body).Decode(&settled)
	validResp.Body.Close()
	if validResp.StatusCode != http.StatusOK || settled.Session.Status != "completed" || settled.Invoice.Status != "paid" {
		t.Fatalf("expected settled paid invoice, status=%d out=%+v", validResp.StatusCode, settled)
	}

	// 6. Test complete-stub flow on a second invoice
	inv2Resp := doReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/invoices/generate", jwtTok, map[string]any{})
	var inv2 struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(inv2Resp.Body).Decode(&inv2)
	inv2Resp.Body.Close()

	chk2Resp := doReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/checkout", jwtTok, map[string]any{"invoice_id": inv2.ID})
	var chk2 struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	_ = json.NewDecoder(chk2Resp.Body).Decode(&chk2)
	chk2Resp.Body.Close()

	compResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/checkout/"+chk2.Session.ID+"/complete-stub", jwtTok, map[string]any{})
	if compResp.StatusCode != http.StatusOK {
		t.Fatalf("complete-stub expected 200, got %d", compResp.StatusCode)
	}
	var compOut struct {
		Session struct {
			Status string `json:"status"`
		} `json:"session"`
		Invoice struct {
			Status string `json:"status"`
		} `json:"invoice"`
	}
	_ = json.NewDecoder(compResp.Body).Decode(&compOut)
	compResp.Body.Close()
	if compOut.Session.Status != "completed" || compOut.Invoice.Status != "paid" {
		t.Fatalf("complete-stub failed to settle: %+v", compOut)
	}
}

func TestPhase2Batch3_MFAAndOrgSSOAndPATScopes(t *testing.T) {
	ts, jwtTok, _ := newPhase2Batch3Server(t)

	// --- 1. TOTP MFA lifecycle ---
	stResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/auth/mfa/status", jwtTok, nil)
	var stOut struct {
		Enabled  bool `json:"enabled"`
		Enrolled bool `json:"enrolled"`
	}
	_ = json.NewDecoder(stResp.Body).Decode(&stOut)
	stResp.Body.Close()
	if stOut.Enabled || stOut.Enrolled {
		t.Fatalf("expected MFA disabled initially: %+v", stOut)
	}

	enrollResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/auth/mfa/enroll", jwtTok, map[string]any{})
	if enrollResp.StatusCode != http.StatusCreated {
		t.Fatalf("mfa enroll expected 201, got %d", enrollResp.StatusCode)
	}
	var enrollOut struct {
		Secret        string   `json:"secret"`
		OTPAuthURI    string   `json:"otpauth_uri"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.NewDecoder(enrollResp.Body).Decode(&enrollOut)
	enrollResp.Body.Close()
	if enrollOut.Secret == "" || !strings.HasPrefix(enrollOut.OTPAuthURI, "otpauth://totp/") || len(enrollOut.RecoveryCodes) != 8 {
		t.Fatalf("unexpected enroll output: %+v", enrollOut)
	}

	code, err := identity.GenerateTOTP(enrollOut.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	verResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/auth/mfa/verify", jwtTok, map[string]any{"code": code})
	if verResp.StatusCode != http.StatusOK {
		t.Fatalf("mfa verify expected 200, got %d", verResp.StatusCode)
	}
	verResp.Body.Close()

	// Disable MFA using a recovery code
	delResp := doReq(t, http.MethodDelete, ts.URL+"/api/v1/auth/mfa", jwtTok, map[string]any{"code": enrollOut.RecoveryCodes[0]})
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("mfa disable expected 200, got %d", delResp.StatusCode)
	}
	delResp.Body.Close()

	// --- 2. Org SSO config & public authorize stub ---
	putSSO := doReq(t, http.MethodPut, ts.URL+"/api/v1/orgs/org_acme_01/sso", jwtTok, map[string]any{
		"provider":      "oidc",
		"issuer_url":    "https://idp.acmecloud.dev",
		"client_id":     "eco-acme-client",
		"client_secret": "super-secret-oidc-val",
		"sso_domains":   []string{"acmecloud.dev"},
		"enforced":      false,
		"enabled":       true,
	})
	if putSSO.StatusCode != http.StatusOK {
		t.Fatalf("put sso expected 200, got %d", putSSO.StatusCode)
	}
	rawSSO, _ := io.ReadAll(putSSO.Body)
	putSSO.Body.Close()
	if strings.Contains(string(rawSSO), "super-secret-oidc-val") {
		t.Fatalf("SSO response leaked plaintext client_secret!")
	}

	authSSO := doReq(t, http.MethodPost, ts.URL+"/api/v1/auth/sso/authorize", "", map[string]any{
		"email": "gidion@acmecloud.dev",
	})
	if authSSO.StatusCode != http.StatusOK {
		t.Fatalf("sso authorize expected 200, got %d", authSSO.StatusCode)
	}
	var authSSOOut struct {
		RedirectURL string `json:"redirect_url"`
		State       string `json:"state"`
		StubMode    bool   `json:"stub_mode"`
	}
	_ = json.NewDecoder(authSSO.Body).Decode(&authSSOOut)
	authSSO.Body.Close()
	if !authSSOOut.StubMode || !strings.HasPrefix(authSSOOut.RedirectURL, "https://idp.acmecloud.dev/authorize?") || authSSOOut.State == "" {
		t.Fatalf("unexpected sso authorize output: %+v", authSSOOut)
	}

	// --- 3. Real PAT Scope Enforcement ---
	patResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/auth/tokens", jwtTok, map[string]any{
		"name":   "ci-readonly",
		"scopes": []string{"read:projects"},
	})
	if patResp.StatusCode != http.StatusCreated {
		t.Fatalf("create scoped PAT expected 201, got %d", patResp.StatusCode)
	}
	var patOut struct {
		PlaintextToken string `json:"plaintext_token"`
	}
	_ = json.NewDecoder(patResp.Body).Decode(&patOut)
	patResp.Body.Close()

	// Allowed: GET /api/v1/orgs/org_acme_01/projects
	okGet := doReq(t, http.MethodGet, ts.URL+"/api/v1/orgs/org_acme_01/projects", patOut.PlaintextToken, nil)
	okGet.Body.Close()
	if okGet.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for read:projects PAT on GET projects, got %d", okGet.StatusCode)
	}

	// Rejected: POST /api/v1/projects/prj_edge_01/deployments -> 403 insufficient_token_scope
	denyDep := doReq(t, http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/deployments", patOut.PlaintextToken, map[string]any{
		"target": "cloudflare-workers",
		"branch": "main",
	})
	var errBody struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(denyDep.Body).Decode(&errBody)
	denyDep.Body.Close()
	if denyDep.StatusCode != http.StatusForbidden || errBody.Error.Code != "insufficient_token_scope" {
		t.Fatalf("expected 403 insufficient_token_scope on POST deployments, got %d (%+v)", denyDep.StatusCode, errBody)
	}

	// Rejected: POST /api/v1/orgs/org_acme_01/billing/checkout -> 403 insufficient_token_scope
	denyBill := doReq(t, http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/checkout", patOut.PlaintextToken, map[string]any{})
	denyBill.Body.Close()
	if denyBill.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on POST billing/checkout with read:projects PAT, got %d", denyBill.StatusCode)
	}
}
