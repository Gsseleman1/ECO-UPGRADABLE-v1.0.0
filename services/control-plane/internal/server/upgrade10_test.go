package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade10_TurnstileEnforcementAndSecurityCheck(t *testing.T) {
	tsMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.FormValue("response") == "ok-turnstile-token" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false}`))
	}))
	defer tsMock.Close()

	st := store.NewMemoryStore()
	cfg := config.Config{
		JWTSecret:          "upgrade10-test-secret-0123456789abcdef",
		EncryptionKey:      "upgrade10-enc-key-0123456789abcdef",
		TurnstileSiteKey:   "0x4AAAAAAA_test_site_key",
		TurnstileSecretKey: "0x4AAAAAAA_test_secret_key",
		TurnstileVerifyURL: tsMock.URL,
	}
	srv := New(cfg, st, slog.Default(), Deps{})

	// 1. /api/v1/auth/config exposes turnstile_enabled + site key
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("auth/config status=%d", rec.Code)
	}
	var cfgResp struct {
		TurnstileEnabled bool   `json:"turnstile_enabled"`
		TurnstileSiteKey string `json:"turnstile_site_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cfgResp)
	if !cfgResp.TurnstileEnabled || cfgResp.TurnstileSiteKey != "0x4AAAAAAA_test_site_key" {
		t.Fatalf("expected turnstile enabled in auth/config, got %+v", cfgResp)
	}

	// 2. Signup without turnstile token fails 400 turnstile_verification_failed
	body, _ := json.Marshal(map[string]any{
		"email":    "ts-user@popdeploy.dev",
		"name":     "TS User",
		"password": "StrongPassword123!",
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", bytes.NewReader(body)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "turnstile_verification_failed") {
		t.Fatalf("expected 400 turnstile_verification_failed on signup, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Signup with valid turnstile token succeeds
	body, _ = json.Marshal(map[string]any{
		"email":           "ts-user@popdeploy.dev",
		"name":            "TS User",
		"password":        "StrongPassword123!",
		"turnstile_token": "ok-turnstile-token",
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", bytes.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on valid turnstile signup, got %d: %s", rec.Code, rec.Body.String())
	}
	var signupResp struct {
		Token string `json:"token"`
		Org   struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &signupResp)

	// 4. Forgot password with invalid token fails
	fpBad, _ := json.Marshal(map[string]any{"email": "ts-user@popdeploy.dev", "turnstile_token": "bad"})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", bytes.NewReader(fpBad)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad turnstile forgot-password, got %d", rec.Code)
	}

	// 5. Security overview reports turnstile_bot_protection pass
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+signupResp.Org.ID+"/security/overview", nil)
	req.Header.Set("Authorization", "Bearer "+signupResp.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("security overview status=%d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"key":"turnstile_bot_protection"`) || !strings.Contains(rec.Body.String(), `"turnstile_enabled":true`) {
		t.Fatalf("expected turnstile_bot_protection check in security overview: %s", rec.Body.String())
	}
}

func TestUpgrade10_TwoStepMFAChallengeAndPopdPATLifecycle(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Config{
		JWTSecret:     "upgrade10-test-secret-0123456789abcdef",
		EncryptionKey: "upgrade10-enc-key-0123456789abcdef",
	}
	srv := New(cfg, st, slog.Default(), Deps{})

	// 1. Sign up user A
	suBody, _ := json.Marshal(map[string]any{
		"email":    "mfa-u10@popdeploy.dev",
		"name":     "MFA User",
		"password": "StrongPassword123!",
	})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", bytes.NewReader(suBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup status=%d: %s", rec.Code, rec.Body.String())
	}
	var su struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &su)

	// 2. Enroll MFA
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/enroll", nil)
	req.Header.Set("Authorization", "Bearer "+su.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mfa enroll status=%d: %s", rec.Code, rec.Body.String())
	}
	var enroll struct {
		Secret        string   `json:"secret"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &enroll)
	if len(enroll.RecoveryCodes) != 8 {
		t.Fatalf("expected 8 recovery codes, got %d", len(enroll.RecoveryCodes))
	}

	// 3. Confirm MFA via /api/v1/auth/mfa/confirm
	code, err := identity.GenerateTOTP(enroll.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateTOTP: %v", err)
	}
	confirmBody, _ := json.Marshal(map[string]any{"code": code})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/confirm", bytes.NewReader(confirmBody))
	req.Header.Set("Authorization", "Bearer "+su.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mfa confirm status=%d: %s", rec.Code, rec.Body.String())
	}

	// 4. Login without mfa_code -> 401 mfa_required WITH mfa_challenge_token
	loginBody, _ := json.Marshal(map[string]any{
		"email":    "mfa-u10@popdeploy.dev",
		"password": "StrongPassword123!",
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 mfa_required, got %d: %s", rec.Code, rec.Body.String())
	}
	var mfaErr struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &mfaErr)
	challengeToken, _ := mfaErr.Error.Details["mfa_challenge_token"].(string)
	if mfaErr.Error.Code != "mfa_required" || challengeToken == "" {
		t.Fatalf("expected mfa_challenge_token in error details, got %s", rec.Body.String())
	}

	// 5. Challenge token CANNOT access /api/v1/auth/me
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+challengeToken)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected challenge token to be rejected on /auth/me, got %d", rec.Code)
	}

	// 6. Exchange challenge token + valid TOTP at POST /api/v1/auth/mfa/challenge
	chBody, _ := json.Marshal(map[string]any{"mfa_challenge_token": challengeToken, "code": code})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/challenge", bytes.NewReader(chBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mfa/challenge with TOTP, got %d: %s", rec.Code, rec.Body.String())
	}
	var chResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &chResp)
	if chResp.Token == "" {
		t.Fatalf("expected full JWT from mfa/challenge")
	}

	// 7. Exchange challenge token + single-use recovery code works ONCE and rejects replay
	rcBody, _ := json.Marshal(map[string]any{"mfa_challenge_token": challengeToken, "code": enroll.RecoveryCodes[0]})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/challenge", bytes.NewReader(rcBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mfa/challenge with recovery code, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/challenge", bytes.NewReader(rcBody)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed recovery code, got %d", rec.Code)
	}

	// 8. Disable MFA using account password fallback
	disBody, _ := json.Marshal(map[string]any{"password": "StrongPassword123!"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/disable", bytes.NewReader(disBody))
	req.Header.Set("Authorization", "Bearer "+chResp.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 disabling MFA with password, got %d: %s", rec.Code, rec.Body.String())
	}

	// 9. Create popd_* PAT, verify auth, verify cross-user isolation, verify revoke
	patBody, _ := json.Marshal(map[string]any{"name": "CI Deploy Token", "expires_in_days": 30})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/tokens", bytes.NewReader(patBody))
	req.Header.Set("Authorization", "Bearer "+chResp.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create PAT status=%d: %s", rec.Code, rec.Body.String())
	}
	var patResp struct {
		PlaintextToken string `json:"plaintext_token"`
		Token          struct {
			ID          string `json:"id"`
			TokenPrefix string `json:"token_prefix"`
		} `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &patResp)
	if !strings.HasPrefix(patResp.PlaintextToken, "popd_") || !strings.HasPrefix(patResp.Token.TokenPrefix, "popd_") {
		t.Fatalf("expected popd_ PAT, got %+v", patResp)
	}

	// Auth with Bearer popd_...
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+patResp.PlaintextToken)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /auth/me with popd_ PAT, got %d: %s", rec.Code, rec.Body.String())
	}

	// Sign up user B and verify user B CANNOT revoke user A's PAT
	suBBody, _ := json.Marshal(map[string]any{
		"email":    "other-u10@popdeploy.dev",
		"name":     "Other User",
		"password": "StrongPassword123!",
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", bytes.NewReader(suBBody)))
	var suB struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &suB)

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/auth/tokens/"+patResp.Token.ID, nil)
	req.Header.Set("Authorization", "Bearer "+suB.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when cross-user attempts to revoke PAT, got %d", rec.Code)
	}

	// Owner revokes PAT -> subsequent request returns 401
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/auth/tokens/"+patResp.Token.ID, nil)
	req.Header.Set("Authorization", "Bearer "+chResp.Token)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 revoking own PAT, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+patResp.PlaintextToken)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked PAT, got %d", rec.Code)
	}
}
