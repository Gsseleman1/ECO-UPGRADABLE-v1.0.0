package identity

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPGenerationAndValidation(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) < 16 {
		t.Fatalf("expected base32 secret >= 16 chars, got %q", secret)
	}

	now := time.Date(2026, 12, 19, 10, 0, 15, 0, time.UTC)
	code, err := GenerateTOTP(secret, now)
	if err != nil {
		t.Fatalf("GenerateTOTP: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code)
	}
	if !ValidateTOTP(secret, code, now) {
		t.Fatalf("expected current window code %s to validate", code)
	}
	// Adjacent ±30s window should validate
	if !ValidateTOTP(secret, code, now.Add(30*time.Second)) {
		t.Fatalf("expected +1 window to validate")
	}
	if !ValidateTOTP(secret, code, now.Add(-30*time.Second)) {
		t.Fatalf("expected -1 window to validate")
	}
	// 2 minutes later should fail
	if ValidateTOTP(secret, code, now.Add(2*time.Minute)) {
		t.Fatalf("expected expired code to fail")
	}

	uri := BuildOTPAuthURI("gidion@acmecloud.dev", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}
}

func TestRecoveryCodesConsumeOnce(t *testing.T) {
	plain, hashes, err := GenerateRecoveryCodes(8)
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if len(plain) != 8 || len(hashes) != 8 {
		t.Fatalf("expected 8 recovery codes")
	}
	rem, ok := consumeRecoveryCode(hashes, plain[0])
	if !ok || len(rem) != 7 {
		t.Fatalf("expected first recovery code to consume once, ok=%v len=%d", ok, len(rem))
	}
	if _, ok2 := consumeRecoveryCode(rem, plain[0]); ok2 {
		t.Fatalf("expected reused recovery code to fail")
	}
}

func TestPATScopeEvaluation(t *testing.T) {
	scopes, bad := NormalizeAndValidateScopes(nil)
	if bad != "" || len(scopes) != 1 || scopes[0] != "*" {
		t.Fatalf("expected default wildcard scope, got %v (bad=%q)", scopes, bad)
	}
	if _, bad := NormalizeAndValidateScopes([]string{"bogus:scope"}); bad != "bogus:scope" {
		t.Fatalf("expected invalid scope rejection")
	}

	readOnly := []string{"read:projects"}
	if !HasScope(readOnly, RequiredScopeForRequest("GET", "/api/v1/orgs/org_1/projects")) {
		t.Fatalf("read:projects should allow GET projects")
	}
	if HasScope(readOnly, RequiredScopeForRequest("POST", "/api/v1/projects/prj_1/deployments")) {
		t.Fatalf("read:projects must reject POST deployments")
	}
	if HasScope(readOnly, RequiredScopeForRequest("POST", "/api/v1/orgs/org_1/billing/checkout")) {
		t.Fatalf("read:projects must reject POST billing checkout")
	}
	if !HasScope([]string{"admin:billing"}, RequiredScopeForRequest("POST", "/api/v1/orgs/org_1/billing/checkout")) {
		t.Fatalf("admin:billing should allow POST billing checkout")
	}
}
