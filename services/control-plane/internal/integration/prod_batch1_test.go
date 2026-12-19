package integration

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
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/payments"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestProductionBatch1HardeningPersistsAcrossRestart(t *testing.T) {
	requireIntegration(t)
	pg1, dsn := setupPostgres(t)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Load()
	cfg.APIRateLimit = 0
	cfg.DBProvisionMode = "stub"
	cfg.DBIsolationMode = "database"
	cfg.PaymentMode = "stub"
	cfg.PaymentWebhookSecret = "whsec_int_prod_b1_secret"

	doJSON := func(baseURL, method, path, tok string, body any) (int, map[string]any, string) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, baseURL+path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out, string(raw)
	}

	// ---------- Control Plane Instance #1 ----------
	ts1 := httptest.NewServer(server.New(cfg, pg1, logger, server.Deps{}))

	code, loginResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	if code != 200 {
		t.Fatalf("owner login expected 200, got %d: %s", code, raw)
	}
	adminTok := loginResp["token"].(string)

	// 1. Create invoice + checkout session and deliver a Stripe-signed webhook event
	code, invResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/orgs/org_acme_01/billing/invoices/generate", adminTok, map[string]any{})
	if code != 201 && code != 200 {
		t.Fatalf("generate invoice expected 200/201, got %d: %s", code, raw)
	}
	invID := ""
	if invObj, ok := invResp["invoice"].(map[string]any); ok {
		invID, _ = invObj["id"].(string)
	} else {
		invID, _ = invResp["id"].(string)
	}
	if invID == "" {
		t.Fatalf("missing invoice id in response: %s", raw)
	}

	code, csResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/orgs/org_acme_01/billing/checkout", adminTok, map[string]any{
		"invoice_id": invID,
	})
	if code != 201 {
		t.Fatalf("create checkout expected 201, got %d: %s", code, raw)
	}
	sessObj := csResp["session"].(map[string]any)
	extSessionID := sessObj["external_session_id"].(string)

	eventID := "evt_prod_b1_restart_" + store.NewID("p")
	whPayload, _ := json.Marshal(map[string]any{
		"id":   eventID,
		"type": "checkout.session.completed",
		"data": map[string]any{"external_session_id": extSessionID},
	})
	whReq, _ := http.NewRequest(http.MethodPost, ts1.URL+"/api/v1/webhooks/payments", bytes.NewReader(whPayload))
	whReq.Header.Set("Content-Type", "application/json")
	whReq.Header.Set("Stripe-Signature", payments.SignStripePayload(cfg.PaymentWebhookSecret, time.Now().UTC(), whPayload))
	whResp, err := http.DefaultClient.Do(whReq)
	if err != nil {
		t.Fatalf("send payment webhook: %v", err)
	}
	whBody, _ := io.ReadAll(whResp.Body)
	_ = whResp.Body.Close()
	if whResp.StatusCode != 200 {
		t.Fatalf("first payment webhook expected 200, got %d: %s", whResp.StatusCode, string(whBody))
	}

	// 2. Enroll MFA on a dedicated user, verify, and regenerate recovery codes
	mfaEmail := "mfa-prod-b1@acmecloud.dev"
	code, mfaLogin1, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": mfaEmail, "name": "MFA Prod User"})
	if code != 200 {
		t.Fatalf("mfa user login expected 200, got %d: %s", code, raw)
	}
	mfaTok := mfaLogin1["token"].(string)

	code, enrollResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/mfa/enroll", mfaTok, map[string]any{})
	if code != 201 {
		t.Fatalf("mfa enroll expected 201, got %d: %s", code, raw)
	}
	mfaSecret := enrollResp["secret"].(string)
	oldRecovery := enrollResp["recovery_codes"].([]any)[0].(string)

	totp1, err := identity.GenerateTOTP(mfaSecret, time.Now().UTC())
	if err != nil {
		t.Fatalf("generate totp: %v", err)
	}
	if code, _, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/mfa/verify", mfaTok, map[string]string{"code": totp1}); code != 200 {
		t.Fatalf("mfa verify expected 200, got %d: %s", code, raw)
	}

	code, regenResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/mfa/recovery-codes/regenerate", mfaTok, map[string]string{"code": totp1})
	if code != 200 {
		t.Fatalf("mfa recovery regenerate expected 200, got %d: %s", code, raw)
	}
	newRecovery := regenResp["recovery_codes"].([]any)[0].(string)

	// 3. Create DB with database isolation + pg_basebackup_stub backup with retention_days=90
	dbName := "prod-iso-" + strings.TrimPrefix(store.NewID("d"), "d_")[:6]
	code, dbResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", adminTok, map[string]any{
		"name": dbName,
		"tier": "micro",
	})
	if code != 201 && code != 202 {
		t.Fatalf("create db expected 201/202, got %d: %s", code, raw)
	}
	dbID := dbResp["id"].(string)

	code, bkpResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/backups", adminTok, map[string]any{
		"label":          "prod-b1-restart-bkp",
		"backup_type":    "manual",
		"backup_format":  "pg_basebackup_stub",
		"retention_days": 90,
	})
	if code != 201 {
		t.Fatalf("create backup expected 201, got %d: %s", code, raw)
	}
	bkpID := bkpResp["backup"].(map[string]any)["id"].(string)

	// Shut down Control Plane Instance #1
	ts1.Close()
	pg1.Close()

	// ---------- Control Plane Instance #2 (fresh PostgresStore) ----------
	pg2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres: %v", err)
	}
	defer pg2.Close()

	ts2 := httptest.NewServer(server.New(cfg, pg2, logger, server.Deps{}))
	defer ts2.Close()

	// Verify 1: Re-delivering the same payment webhook event_id after restart returns 200 idempotent_replay=true
	whReq2, _ := http.NewRequest(http.MethodPost, ts2.URL+"/api/v1/webhooks/payments", bytes.NewReader(whPayload))
	whReq2.Header.Set("Content-Type", "application/json")
	whReq2.Header.Set("Stripe-Signature", payments.SignStripePayload(cfg.PaymentWebhookSecret, time.Now().UTC(), whPayload))
	whResp2, err := http.DefaultClient.Do(whReq2)
	if err != nil {
		t.Fatalf("replay payment webhook: %v", err)
	}
	whBody2, _ := io.ReadAll(whResp2.Body)
	_ = whResp2.Body.Close()
	if whResp2.StatusCode != 200 {
		t.Fatalf("replayed payment webhook expected 200, got %d: %s", whResp2.StatusCode, string(whBody2))
	}
	var replayJSON map[string]any
	_ = json.Unmarshal(whBody2, &replayJSON)
	if replayJSON["status"] != "already_processed" || replayJSON["idempotent_replay"] != true || replayJSON["event_id"] != eventID {
		t.Fatalf("expected idempotent replay response after restart, got: %s", string(whBody2))
	}

	// Verify 2: MFA login enforcement + regenerated recovery code persisted across restart
	code, _, raw = doJSON(ts2.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": mfaEmail})
	if code != 401 || !strings.Contains(raw, "mfa_required") {
		t.Fatalf("expected 401 mfa_required after restart, got %d: %s", code, raw)
	}
	code, _, raw = doJSON(ts2.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": mfaEmail, "mfa_code": oldRecovery})
	if code != 401 {
		t.Fatalf("expected old recovery code rejected after restart, got %d: %s", code, raw)
	}
	totp2, _ := identity.GenerateTOTP(mfaSecret, time.Now().UTC())
	code, _, raw = doJSON(ts2.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": mfaEmail, "mfa_code": totp2})
	if code != 200 {
		t.Fatalf("expected 200 login with TOTP after restart, got %d: %s", code, raw)
	}
	code, _, raw = doJSON(ts2.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": mfaEmail, "mfa_code": newRecovery})
	if code != 200 {
		t.Fatalf("expected 200 login with regenerated recovery code after restart, got %d: %s", code, raw)
	}

	// Verify 3: Database isolation_level & backup restore-dry-run persisted across restart
	code, dbAfter, raw := doJSON(ts2.URL, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+dbID, adminTok, nil)
	if code != 200 {
		t.Fatalf("get db after restart expected 200, got %d: %s", code, raw)
	}
	if dbAfter["isolation_level"] != "database" || dbAfter["tenant_db"] == "" || dbAfter["tenant_role"] == "" {
		t.Fatalf("expected persisted database isolation fields, got: %s", raw)
	}

	code, dryRunResp, raw := doJSON(ts2.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/backups/"+bkpID+"/restore-dry-run", adminTok, map[string]any{})
	if code != 200 {
		t.Fatalf("restore-dry-run after restart expected 200, got %d: %s", code, raw)
	}
	if dryRunResp["safe_to_restore"] != true || dryRunResp["backup_format"] != "pg_basebackup_stub" || dryRunResp["isolation_level"] != "database" {
		t.Fatalf("unexpected restore-dry-run response after restart: %s", raw)
	}
}
