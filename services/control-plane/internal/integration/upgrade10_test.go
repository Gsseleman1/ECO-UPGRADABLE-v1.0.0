package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func u10JSONRequest(t *testing.T, method, url, token string, payload any) (int, string) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestUpgrade10_PostgresMFAChallengeAndPopdPATPersistence(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration tests")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}

	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, dbURL)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer st.Close()

	cfg := config.Config{
		DatabaseURL:   dbURL,
		JWTSecret:     "upgrade10-pg-integration-secret-0123456789",
		EncryptionKey: "upgrade10-pg-enc-key-0123456789abcdef",
	}
	ts := httptest.NewServer(server.New(cfg, st, slog.Default(), server.Deps{}))
	defer ts.Close()

	email := fmt.Sprintf("u10-pg-%d@popdeploy.dev", time.Now().UnixNano())
	status, raw := u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/auth/signup", "", map[string]any{
		"email":    email,
		"name":     "PG U10",
		"password": "StrongPassword123!",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup status=%d: %s", status, raw)
	}
	var su struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal([]byte(raw), &su)

	// Enroll & confirm MFA
	status, raw = u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/auth/mfa/enroll", su.Token, nil)
	if status != http.StatusCreated {
		t.Fatalf("enroll status=%d: %s", status, raw)
	}
	var enroll struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal([]byte(raw), &enroll)
	totpCode, err := identity.GenerateTOTP(enroll.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateTOTP: %v", err)
	}
	status, raw = u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/auth/mfa/confirm", su.Token, map[string]any{"code": totpCode})
	if status != http.StatusOK {
		t.Fatalf("confirm status=%d: %s", status, raw)
	}

	// Create popd_ PAT
	status, raw = u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/auth/tokens", su.Token, map[string]any{"name": "PG CLI Token", "expires_in_days": 30})
	if status != http.StatusCreated {
		t.Fatalf("create token status=%d: %s", status, raw)
	}
	var pat struct {
		PlaintextToken string `json:"plaintext_token"`
	}
	_ = json.Unmarshal([]byte(raw), &pat)
	if !strings.HasPrefix(pat.PlaintextToken, "popd_") {
		t.Fatalf("expected popd_ prefix, got %q", pat.PlaintextToken)
	}

	// Restart server instance backed by same Postgres DB and verify both MFA challenge and PAT persist
	ts2 := httptest.NewServer(server.New(cfg, st, slog.Default(), server.Deps{}))
	defer ts2.Close()

	status, raw = u10JSONRequest(t, http.MethodPost, ts2.URL+"/api/v1/auth/login", "", map[string]any{
		"email":    email,
		"password": "StrongPassword123!",
	})
	if status != http.StatusUnauthorized || !strings.Contains(raw, "mfa_challenge_token") {
		t.Fatalf("expected 401 with mfa_challenge_token after restart, got %d: %s", status, raw)
	}
	var errResp struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(raw), &errResp)
	chTok, _ := errResp.Error.Details["mfa_challenge_token"].(string)

	status, raw = u10JSONRequest(t, http.MethodPost, ts2.URL+"/api/v1/auth/mfa/challenge", "", map[string]any{
		"mfa_challenge_token": chTok,
		"code":                totpCode,
	})
	if status != http.StatusOK || !strings.Contains(raw, `"token"`) {
		t.Fatalf("expected 200 completing MFA challenge after restart, got %d: %s", status, raw)
	}

	status, raw = u10JSONRequest(t, http.MethodGet, ts2.URL+"/api/v1/auth/me", pat.PlaintextToken, nil)
	if status != http.StatusOK || !strings.Contains(raw, email) {
		t.Fatalf("expected popd_ PAT to authenticate /auth/me after restart, got %d: %s", status, raw)
	}
}
