package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

func findCheck(checks []Check, name string) (Check, bool) {
	for _, c := range checks {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

func TestStubModeNeverCallsNetwork(t *testing.T) {
	called := false
	svc := &Service{
		Config: config.Config{
			R2Mode:      "stub",
			DeployMode:  "stub",
			CFAccountID: "demo-cf-account-001",
		},
		HTTP: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			called = true
			return nil, nil
		}),
	}
	res := svc.Verify(context.Background())
	if called {
		t.Fatal("expected no external HTTP call in stub mode")
	}
	if res.Status != "stub_ready" || !res.Verified || res.ReadyForLive || res.TokenStatus != "stub_skipped" {
		t.Fatalf("unexpected stub verify result: %+v", res)
	}
	for _, name := range []string{"token_verify", "r2_buckets_probe", "workers_scripts_probe"} {
		c, ok := findCheck(res.Checks, name)
		if !ok || c.Status != "skipped" {
			t.Fatalf("expected check %s to be skipped, got %+v", name, c)
		}
	}
}

func TestLiveModeMissingCredentials(t *testing.T) {
	svc := NewService(config.Config{
		R2Mode:      "live",
		DeployMode:  "live",
		CFAccountID: "demo-cf-account-001",
	})
	res := svc.Verify(context.Background())
	if res.Status != "live_misconfigured" || res.Verified || res.ReadyForLive || res.ErrorCode != "cloudflare_credentials_missing" {
		t.Fatalf("unexpected misconfigured result: %+v", res)
	}
	if len(res.MissingEnvVars) < 4 {
		t.Fatalf("expected missing env vars, got %v", res.MissingEnvVars)
	}
}

func TestLiveModeAllThreeProbesPassAndNoSecretLeak(t *testing.T) {
	secret := "super-secret-cf-token-99999"
	r2Secret := "r2-secret-key-88888"
	cfg := config.Config{
		R2Mode:        "live",
		DeployMode:    "live",
		CFAccountID:   "cf_acc_1234567890abcdef",
		CFAPIToken:    secret,
		R2AccessKeyID: "r2_ak_123456",
		R2SecretKey:   r2Secret,
	}

	var paths []string
	svc := &Service{
		Config:  cfg,
		BaseURL: "https://mock.cloudflare.local/client/v4",
		HTTP: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer "+secret {
				t.Fatalf("missing bearer token header on %s", req.URL.Path)
			}
			paths = append(paths, req.URL.Path+"?"+req.URL.RawQuery)
			switch req.URL.Path {
			case "/client/v4/user/tokens/verify":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(`{"success":true,"result":{"id":"tok_cf_abc123","status":"active"},"errors":[]}`))}, nil
			case "/client/v4/accounts/cf_acc_1234567890abcdef/r2/buckets":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(`{"success":true,"result":{"buckets":[]},"errors":[]}`))}, nil
			case "/client/v4/accounts/cf_acc_1234567890abcdef/workers/scripts":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(`{"success":true,"result":[],"errors":[]}`))}, nil
			default:
				t.Fatalf("unexpected probe path: %s", req.URL.Path)
				return nil, nil
			}
		}),
	}

	res := svc.Verify(context.Background())
	if !res.Verified || !res.ReadyForLive || res.TokenStatus != "active" || res.TokenID != "tok_cf_abc123" {
		t.Fatalf("expected verified & ready_for_live, got %+v", res)
	}
	if len(paths) != 3 {
		t.Fatalf("expected 3 probes, got %d: %v", len(paths), paths)
	}
	for _, name := range []string{"token_verify", "r2_buckets_probe", "workers_scripts_probe"} {
		c, ok := findCheck(res.Checks, name)
		if !ok || c.Status != "pass" {
			t.Fatalf("expected check %s pass, got %+v", name, c)
		}
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), r2Secret) {
		t.Fatalf("raw secret leaked in JSON response: %s", string(raw))
	}
	if res.AccountIDMasked != "cf_acc..." {
		t.Fatalf("expected masked account id cf_acc..., got %q", res.AccountIDMasked)
	}
}

func TestLiveModePartialR2PermissionFail(t *testing.T) {
	cfg := config.Config{
		R2Mode:        "live",
		DeployMode:    "live",
		CFAccountID:   "cf_acc_1234567890abcdef",
		CFAPIToken:    "tok_partial_123",
		R2AccessKeyID: "r2_ak_123456",
		R2SecretKey:   "r2_sk_654321",
	}

	svc := &Service{
		Config:  cfg,
		BaseURL: "https://mock.cloudflare.local/client/v4",
		HTTP: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/client/v4/user/tokens/verify":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(`{"success":true,"result":{"id":"tok_cf_partial","status":"active"},"errors":[]}`))}, nil
			case "/client/v4/accounts/cf_acc_1234567890abcdef/r2/buckets":
				return &http.Response{StatusCode: 403, Body: io.NopCloser(bytes.NewBufferString(`{"success":false,"errors":[{"code":10000,"message":"Authentication error: missing R2 Read"}]}`))}, nil
			case "/client/v4/accounts/cf_acc_1234567890abcdef/workers/scripts":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(`{"success":true,"result":[],"errors":[]}`))}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(bytes.NewBufferString(`{}`))}, nil
			}
		}),
	}

	res := svc.Verify(context.Background())
	if res.Verified || res.ReadyForLive {
		t.Fatalf("expected verified=false and ready_for_live=false on partial R2 permission fail, got %+v", res)
	}
	if res.TokenStatus != "active" || res.ErrorCode != "cloudflare_r2_permission_denied" {
		t.Fatalf("unexpected token status or error code: %+v", res)
	}
	if c, _ := findCheck(res.Checks, "r2_buckets_probe"); c.Status != "fail" {
		t.Fatalf("expected r2_buckets_probe fail, got %+v", c)
	}
	if c, _ := findCheck(res.Checks, "workers_scripts_probe"); c.Status != "pass" {
		t.Fatalf("expected workers_scripts_probe pass, got %+v", c)
	}
}

func TestLiveModeInvalidTokenSkipsDownstreamProbes(t *testing.T) {
	secret := "bad-cf-token-12345"
	calls := 0
	svc := &Service{
		Config: config.Config{
			R2Mode:        "live",
			DeployMode:    "live",
			CFAccountID:   "cf_acc_1234567890abcdef",
			CFAPIToken:    secret,
			R2AccessKeyID: "r2_ak",
			R2SecretKey:   "r2_sk",
		},
		BaseURL: "https://mock.cloudflare.local/client/v4",
		HTTP: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			body := `{"success":false,"errors":[{"code":1000,"message":"Invalid API Token"}]}`
			return &http.Response{StatusCode: 401, Body: io.NopCloser(bytes.NewBufferString(body))}, nil
		}),
	}
	res := svc.Verify(context.Background())
	if calls != 1 {
		t.Fatalf("expected downstream probes to be skipped on invalid token, got %d calls", calls)
	}
	if res.Verified || res.ReadyForLive || res.TokenStatus != "invalid" || res.ErrorCode != "cloudflare_token_invalid" {
		t.Fatalf("expected invalid token result, got %+v", res)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), secret) {
		t.Fatalf("raw token leaked in error JSON response: %s", string(raw))
	}
}
