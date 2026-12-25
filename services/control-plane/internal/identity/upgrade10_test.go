package identity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTurnstileVerifier(t *testing.T) {
	// 1. Disabled verifier is a no-op
	disabled := NewTurnstileVerifier("", "", "")
	if disabled.Enabled() {
		t.Fatalf("expected verifier with empty keys to be disabled")
	}
	if err := disabled.Verify(context.Background(), "", "1.2.3.4"); err != nil {
		t.Fatalf("expected disabled verifier to return nil, got %v", err)
	}

	// 2. Enabled verifier against mock Cloudflare siteverify server
	var gotSecret, gotResponse, gotRemoteIP string
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotSecret = r.FormValue("secret")
		gotResponse = r.FormValue("response")
		gotRemoteIP = r.FormValue("remoteip")
		w.Header().Set("Content-Type", "application/json")
		if gotResponse == "valid-token" && gotSecret == "test-secret" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	defer mockSrv.Close()

	enabled := NewTurnstileVerifier("test-site-key", "test-secret", mockSrv.URL)
	if !enabled.Enabled() {
		t.Fatalf("expected verifier with both keys to be enabled")
	}
	if err := enabled.Verify(context.Background(), "", "1.2.3.4"); err == nil {
		t.Fatalf("expected missing token to fail")
	}
	if err := enabled.Verify(context.Background(), "bad-token", "1.2.3.4"); err == nil {
		t.Fatalf("expected invalid token to fail")
	}
	if err := enabled.Verify(context.Background(), "valid-token", "203.0.113.5"); err != nil {
		t.Fatalf("expected valid token to pass, got %v", err)
	}
	if gotSecret != "test-secret" || gotResponse != "valid-token" || gotRemoteIP != "203.0.113.5" {
		t.Fatalf("unexpected form payload: secret=%q response=%q remoteip=%q", gotSecret, gotResponse, gotRemoteIP)
	}
}

func TestMFAChallengeTokenIsolation(t *testing.T) {
	signer := NewTokenSigner("super-secret-signing-key-for-upgrade-10-tests", time.Hour)

	challenge, err := signer.SignMFAChallenge("usr_123", "alice@popdeploy.dev", "Alice")
	if err != nil {
		t.Fatalf("SignMFAChallenge: %v", err)
	}
	// Regular session Verify MUST reject challenge tokens
	if _, err := signer.Verify(challenge); err == nil {
		t.Fatalf("expected regular Verify to reject MFA challenge token")
	}
	// VerifyMFAChallenge MUST accept challenge tokens
	claims, err := signer.VerifyMFAChallenge(challenge)
	if err != nil {
		t.Fatalf("VerifyMFAChallenge failed: %v", err)
	}
	if claims.Sub != "usr_123" || claims.Email != "alice@popdeploy.dev" || claims.Purpose != "mfa_challenge" {
		t.Fatalf("unexpected challenge claims: %+v", claims)
	}

	// Regular session JWT MUST be rejected by VerifyMFAChallenge
	sessionJWT, err := signer.Sign("usr_123", "alice@popdeploy.dev", "Alice")
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if _, err := signer.VerifyMFAChallenge(sessionJWT); err == nil {
		t.Fatalf("expected VerifyMFAChallenge to reject regular session JWT")
	}
}

func TestPATPopdPrefixAndLegacyCompatibility(t *testing.T) {
	plain, prefix, hash, err := GeneratePAT()
	if err != nil {
		t.Fatalf("GeneratePAT: %v", err)
	}
	if !strings.HasPrefix(plain, "popd_") {
		t.Fatalf("expected popd_ prefix, got %q", plain)
	}
	if len(plain) != len("popd_")+64 {
		t.Fatalf("expected 69-char token, got len=%d", len(plain))
	}
	if !strings.HasPrefix(prefix, "popd_") || len(prefix) != len("popd_")+8 {
		t.Fatalf("unexpected display prefix %q", prefix)
	}
	if hash != HashPAT(plain) {
		t.Fatalf("hash mismatch")
	}
	if !IsPAT(plain) {
		t.Fatalf("IsPAT should accept popd_ token")
	}
	if !IsPAT("eco_pat_1234567890abcdef") {
		t.Fatalf("IsPAT should remain backward compatible with legacy eco_pat_ tokens")
	}
	if IsPAT("eyJhbGciOiJIUzI1NiJ9.payload.sig") {
		t.Fatalf("IsPAT must reject JWTs")
	}
}
