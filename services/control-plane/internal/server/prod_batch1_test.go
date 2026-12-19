package server_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func newProdTestServer(t *testing.T) http.Handler {
	t.Helper()
	st := store.NewMemoryStore()
	cfg := config.Config{
		Port:                 "8080",
		Env:                  "test",
		JWTSecret:            "test-jwt-secret-prod-b1",
		R2Mode:               "stub",
		DeployMode:           "stub",
		DBProvisionMode:      "stub",
		DBIsolationMode:      "database",
		PaymentMode:          "stub",
		PaymentWebhookSecret: "whsec_test_prod_b1",
		APIRateLimit:         1000,
		APIRateWindow:        time.Minute,
	}
	return server.New(cfg, st, slog.Default(), server.Deps{})
}

func doJSONReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMFALoginEnforcementAndRecoveryRegeneration(t *testing.T) {
	h := newProdTestServer(t)

	// 1. Demo owner logs in normally when MFA is disabled
	rec := doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email": "gidion@acmecloud.dev",
	})
	if rec.Code != 200 {
		t.Fatalf("expected 200 login without MFA, got %d: %s", rec.Code, rec.Body.String())
	}
	var login1 struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &login1)

	// 2. Enroll MFA
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/mfa/enroll", login1.Token, map[string]any{})
	if rec.Code != 201 {
		t.Fatalf("expected 201 enroll MFA, got %d: %s", rec.Code, rec.Body.String())
	}
	var enroll struct {
		Secret        string   `json:"secret"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &enroll)
	if enroll.Secret == "" || len(enroll.RecoveryCodes) != 8 {
		t.Fatalf("unexpected enroll payload: %+v", enroll)
	}

	// 3. Verify & enable MFA
	totpCode, err := identity.GenerateTOTP(enroll.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("generate totp: %v", err)
	}
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/mfa/verify", login1.Token, map[string]any{"code": totpCode})
	if rec.Code != 200 {
		t.Fatalf("expected 200 verify MFA, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Login without mfa_code -> 401 mfa_required
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email": "gidion@acmecloud.dev",
	})
	if rec.Code != 401 || !bytes.Contains(rec.Body.Bytes(), []byte("mfa_required")) {
		t.Fatalf("expected 401 mfa_required, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Login with invalid mfa_code -> 401 invalid_mfa_code
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email":    "gidion@acmecloud.dev",
		"mfa_code": "000000",
	})
	if rec.Code != 401 || !bytes.Contains(rec.Body.Bytes(), []byte("invalid_mfa_code")) {
		t.Fatalf("expected 401 invalid_mfa_code, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Login with valid TOTP -> 200
	totpNow, _ := identity.GenerateTOTP(enroll.Secret, time.Now().UTC())
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email":    "gidion@acmecloud.dev",
		"mfa_code": totpNow,
	})
	if rec.Code != 200 {
		t.Fatalf("expected 200 login with valid TOTP, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Regenerate recovery codes (requires valid current TOTP)
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/mfa/recovery-codes/regenerate", login1.Token, map[string]any{
		"code": totpNow,
	})
	if rec.Code != 200 {
		t.Fatalf("expected 200 regenerate recovery codes, got %d: %s", rec.Code, rec.Body.String())
	}
	var regen struct {
		RecoveryCodes          []string `json:"recovery_codes"`
		RecoveryCodesRemaining int      `json:"recovery_codes_remaining"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &regen)
	if len(regen.RecoveryCodes) != 8 || regen.RecoveryCodesRemaining != 8 {
		t.Fatalf("expected 8 regenerated recovery codes, got %+v", regen)
	}

	// 8. Old recovery code rejected, new recovery code accepted & consumed
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email":    "gidion@acmecloud.dev",
		"mfa_code": enroll.RecoveryCodes[0],
	})
	if rec.Code != 401 {
		t.Fatalf("expected old recovery code to fail after regeneration, got %d", rec.Code)
	}
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email":    "gidion@acmecloud.dev",
		"mfa_code": regen.RecoveryCodes[0],
	})
	if rec.Code != 200 {
		t.Fatalf("expected new recovery code to succeed, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSSODomainEnforcementOnLogin(t *testing.T) {
	h := newProdTestServer(t)

	// Login as owner first to configure enforced SSO for acmecloud.dev
	rec := doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{"email": "gidion@acmecloud.dev"})
	var login struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &login)

	rec = doJSONReq(t, h, "PUT", "/api/v1/orgs/org_acme_01/sso", login.Token, map[string]any{
		"provider":    "oidc",
		"issuer_url":  "https://acme.okta.com/oauth2/default",
		"client_id":   "eco_okta_client_1",
		"sso_domains": []string{"acmecloud.dev"},
		"enabled":     true,
		"enforced":    true,
	})
	if rec.Code != 200 {
		t.Fatalf("expected 200 upsert SSO, got %d: %s", rec.Code, rec.Body.String())
	}

	// Password/email login without sso_assertion -> 403 sso_enforced
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{"email": "gidion@acmecloud.dev"})
	if rec.Code != 403 || !bytes.Contains(rec.Body.Bytes(), []byte("sso_enforced")) {
		t.Fatalf("expected 403 sso_enforced, got %d: %s", rec.Code, rec.Body.String())
	}

	// Login with sso_assertion -> 200
	rec = doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{
		"email":         "gidion@acmecloud.dev",
		"sso_assertion": "stub_oidc_id_token",
	})
	if rec.Code != 200 {
		t.Fatalf("expected 200 with sso_assertion, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDatabaseIsolationAndBackupRestoreDryRun(t *testing.T) {
	h := newProdTestServer(t)

	rec := doJSONReq(t, h, "POST", "/api/v1/auth/login", "", map[string]any{"email": "gidion@acmecloud.dev"})
	var login struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &login)

	// Create DB (server configured with DBIsolationMode="database")
	rec = doJSONReq(t, h, "POST", "/api/v1/projects/prj_edge_01/databases", login.Token, map[string]any{
		"name": "orders-isolated",
		"tier": "micro",
	})
	if rec.Code != 201 && rec.Code != 202 {
		t.Fatalf("expected 201/202 create DB, got %d: %s", rec.Code, rec.Body.String())
	}
	var createdDB struct {
		ID             string `json:"id"`
		IsolationLevel string `json:"isolation_level"`
		TenantDB       string `json:"tenant_db"`
		TenantRole     string `json:"tenant_role"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createdDB)
	if createdDB.IsolationLevel != "database" || createdDB.TenantDB == "" || createdDB.TenantRole == "" {
		t.Fatalf("expected database isolation metadata, got %+v", createdDB)
	}

	// Create backup with pg_basebackup_stub & retention_days=90
	rec = doJSONReq(t, h, "POST", "/api/v1/projects/prj_edge_01/databases/"+createdDB.ID+"/backups", login.Token, map[string]any{
		"label":          "pre-cutover-basebackup",
		"backup_type":    "pre_upgrade",
		"backup_format":  "pg_basebackup_stub",
		"retention_days": 90,
	})
	if rec.Code != 201 {
		t.Fatalf("expected 201 create backup, got %d: %s", rec.Code, rec.Body.String())
	}
	var bkpResp struct {
		Backup struct {
			ID            string `json:"id"`
			BackupFormat  string `json:"backup_format"`
			RetentionDays int    `json:"retention_days"`
		} `json:"backup"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bkpResp)
	if bkpResp.Backup.BackupFormat != "pg_basebackup_stub" || bkpResp.Backup.RetentionDays != 90 {
		t.Fatalf("unexpected backup format/retention: %+v", bkpResp.Backup)
	}

	// Run non-destructive restore-dry-run
	rec = doJSONReq(t, h, "POST", "/api/v1/projects/prj_edge_01/databases/"+createdDB.ID+"/backups/"+bkpResp.Backup.ID+"/restore-dry-run", login.Token, map[string]any{})
	if rec.Code != 200 {
		t.Fatalf("expected 200 restore-dry-run, got %d: %s", rec.Code, rec.Body.String())
	}
	var dryRun struct {
		SafeToRestore       bool   `json:"safe_to_restore"`
		BackupID            string `json:"backup_id"`
		BackupFormat        string `json:"backup_format"`
		EstimatedRTOSeconds int    `json:"estimated_rto_seconds"`
		Checks              []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"checks"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dryRun)
	if !dryRun.SafeToRestore || dryRun.BackupFormat != "pg_basebackup_stub" || dryRun.EstimatedRTOSeconds <= 0 || len(dryRun.Checks) < 4 {
		t.Fatalf("unexpected restore-dry-run response: %+v", dryRun)
	}
}
