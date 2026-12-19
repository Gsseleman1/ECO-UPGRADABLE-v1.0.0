package cloudflare

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
)

const DefaultAPIBaseURL = "https://api.cloudflare.com/client/v4"

// HTTPClient is a minimal HTTP client interface for injecting mocks in tests.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// Check represents one diagnostic check in a Cloudflare status or verify report.
// Both Detail and Message are populated for backwards compatibility with older callers.
type Check struct {
	Name      string `json:"name"`
	Status    string `json:"status"` // pass | warn | fail | stub | skipped
	Detail    string `json:"detail,omitempty"`
	Message   string `json:"message"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
}

// StatusReport is the credential-safe Cloudflare adapter configuration summary.
type StatusReport struct {
	Status             string    `json:"status"` // stub_ready | live_ready | live_misconfigured
	R2Mode             string    `json:"r2_mode"`
	DeployMode         string    `json:"deploy_mode"`
	Configured         bool      `json:"configured"`
	AccountIDMasked    string    `json:"account_id_masked"`
	APITokenConfigured bool      `json:"api_token_configured"`
	R2S3KeysConfigured bool      `json:"r2_s3_keys_configured"`
	MissingEnvVars     []string  `json:"missing_env_vars"`
	Checks             []Check   `json:"checks"`
	CheckedAt          time.Time `json:"checked_at"`
}

// VerifyResult is returned by POST /api/v1/system/cloudflare/verify.
type VerifyResult struct {
	StatusReport
	Verified     bool   `json:"verified"`
	ReadyForLive bool   `json:"ready_for_live"`
	TokenStatus  string `json:"token_status"` // stub_skipped | active | invalid | error | missing_credentials
	TokenID      string `json:"token_id,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
}

// Service inspects and verifies Cloudflare adapter configuration without exposing secrets.
type Service struct {
	Config  config.Config
	HTTP    HTTPClient
	BaseURL string
}

func NewService(cfg config.Config) *Service {
	return &Service{
		Config:  cfg,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
		BaseURL: DefaultAPIBaseURL,
	}
}

func MaskAccountID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return s[:min(3, len(s))] + "..."
	}
	return s[:6] + "..."
}

func isDemoAccountID(raw string) bool {
	s := strings.TrimSpace(raw)
	return s == "" || s == "demo-cf-account-001"
}

func normalizeMode(m string) string {
	if strings.EqualFold(strings.TrimSpace(m), "live") {
		return "live"
	}
	return "stub"
}

func newCheck(name, status, detail string, latencyMs int64) Check {
	return Check{
		Name:      name,
		Status:    status,
		Detail:    detail,
		Message:   detail,
		LatencyMs: latencyMs,
	}
}

// Status inspects configuration cleanly without making any external network calls.
func (s *Service) Status() StatusReport {
	r2Mode := normalizeMode(s.Config.R2Mode)
	deployMode := normalizeMode(s.Config.DeployMode)

	accountOK := !isDemoAccountID(s.Config.CFAccountID)
	tokenOK := strings.TrimSpace(s.Config.CFAPIToken) != ""
	r2KeysOK := strings.TrimSpace(s.Config.R2AccessKeyID) != "" && strings.TrimSpace(s.Config.R2SecretKey) != ""

	missingSet := map[string]bool{}
	var missing []string
	addMissing := func(name string) {
		if !missingSet[name] {
			missingSet[name] = true
			missing = append(missing, name)
		}
	}

	checks := make([]Check, 0, 5)

	if r2Mode == "live" {
		if !accountOK {
			addMissing("CLOUDFLARE_ACCOUNT_ID")
		}
		if !tokenOK {
			addMissing("CLOUDFLARE_API_TOKEN")
		}
		if strings.TrimSpace(s.Config.R2AccessKeyID) == "" {
			addMissing("R2_ACCESS_KEY_ID")
		}
		if strings.TrimSpace(s.Config.R2SecretKey) == "" {
			addMissing("R2_SECRET_ACCESS_KEY")
		}
		if accountOK && tokenOK && r2KeysOK {
			checks = append(checks, newCheck("r2_adapter", "pass", "R2 live mode credentials are present", 0))
		} else {
			checks = append(checks, newCheck("r2_adapter", "fail", "R2 live mode requested but required credentials are missing", 0))
		}
	} else {
		checks = append(checks, newCheck("r2_adapter", "stub", "R2 adapter running in safe local stub mode (no external calls)", 0))
	}

	if deployMode == "live" {
		if !accountOK {
			addMissing("CLOUDFLARE_ACCOUNT_ID")
		}
		if !tokenOK {
			addMissing("CLOUDFLARE_API_TOKEN")
		}
		if accountOK && tokenOK {
			checks = append(checks, newCheck("deploy_adapter", "pass", "Workers/Pages live deploy credentials are present", 0))
		} else {
			checks = append(checks, newCheck("deploy_adapter", "fail", "Workers/Pages live deploy requested but CLOUDFLARE_ACCOUNT_ID / CLOUDFLARE_API_TOKEN are missing", 0))
		}
	} else {
		checks = append(checks, newCheck("deploy_adapter", "stub", "Workers/Pages deploy adapter running in safe local stub mode (no external calls)", 0))
	}

	status := "stub_ready"
	if r2Mode == "live" || deployMode == "live" {
		if len(missing) > 0 {
			status = "live_misconfigured"
		} else {
			status = "live_ready"
		}
	}
	if missing == nil {
		missing = []string{}
	}

	return StatusReport{
		Status:             status,
		R2Mode:             r2Mode,
		DeployMode:         deployMode,
		Configured:         accountOK && tokenOK,
		AccountIDMasked:    MaskAccountID(s.Config.CFAccountID),
		APITokenConfigured: tokenOK,
		R2S3KeysConfigured: r2KeysOK,
		MissingEnvVars:     missing,
		Checks:             checks,
		CheckedAt:          time.Now().UTC(),
	}
}

type cfVerifyResponse struct {
	Success bool `json:"success"`
	Result  struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"result"`
	Errors []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

type cfListResponse struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

func (s *Service) doCFGet(ctx context.Context, client HTTPClient, endpoint string) (int, []byte, int64, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, nil, time.Since(start).Milliseconds(), err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(s.Config.CFAPIToken))
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		return 0, nil, latencyMs, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, body, latencyMs, nil
}

// Verify runs a safe configuration check. In stub mode, no network calls are made.
// In live mode, performs read-only Cloudflare API probes:
//  1. GET /user/tokens/verify
//  2. GET /accounts/{accountId}/r2/buckets?per_page=1 (when CLOUDFLARE_R2_MODE=live)
//  3. GET /accounts/{accountId}/workers/scripts (when CLOUDFLARE_DEPLOY_MODE=live)
func (s *Service) Verify(ctx context.Context) VerifyResult {
	report := s.Status()
	res := VerifyResult{StatusReport: report}

	if report.R2Mode == "stub" && report.DeployMode == "stub" {
		res.Verified = true
		res.ReadyForLive = false
		res.TokenStatus = "stub_skipped"
		res.Checks = append(res.Checks,
			newCheck("token_verify", "skipped", "Skipped external token verification because both R2 and deploy adapters are in stub mode", 0),
			newCheck("r2_buckets_probe", "skipped", "Skipped R2 buckets probe (CLOUDFLARE_R2_MODE=stub)", 0),
			newCheck("workers_scripts_probe", "skipped", "Skipped Workers scripts probe (CLOUDFLARE_DEPLOY_MODE=stub)", 0),
		)
		return res
	}

	if len(report.MissingEnvVars) > 0 {
		res.Verified = false
		res.ReadyForLive = false
		res.TokenStatus = "missing_credentials"
		res.ErrorCode = "cloudflare_credentials_missing"
		res.Checks = append(res.Checks,
			newCheck("token_verify", "fail", "Missing required environment variables: "+strings.Join(report.MissingEnvVars, ", "), 0),
			newCheck("r2_buckets_probe", "skipped", "Skipped R2 buckets probe because credentials are incomplete", 0),
			newCheck("workers_scripts_probe", "skipped", "Skipped Workers scripts probe because credentials are incomplete", 0),
		)
		return res
	}

	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	base := strings.TrimRight(s.BaseURL, "/")
	if base == "" {
		base = DefaultAPIBaseURL
	}
	accountEsc := url.PathEscape(strings.TrimSpace(s.Config.CFAccountID))

	// Probe 1: Token verify
	statusCode, body, latencyMs, err := s.doCFGet(ctx, client, base+"/user/tokens/verify")
	if err != nil {
		res.Verified = false
		res.ReadyForLive = false
		res.TokenStatus = "error"
		res.ErrorCode = "cloudflare_unreachable"
		res.Checks = append(res.Checks,
			newCheck("token_verify", "fail", "unable to reach Cloudflare token verify endpoint", latencyMs),
			newCheck("r2_buckets_probe", "skipped", "Skipped after token verification error", 0),
			newCheck("workers_scripts_probe", "skipped", "Skipped after token verification error", 0),
		)
		return res
	}
	var parsed cfVerifyResponse
	_ = json.Unmarshal(body, &parsed)

	if statusCode != http.StatusOK || !parsed.Success || !strings.EqualFold(parsed.Result.Status, "active") {
		res.Verified = false
		res.ReadyForLive = false
		res.TokenStatus = "invalid"
		res.ErrorCode = "cloudflare_token_invalid"
		msg := fmt.Sprintf("Cloudflare token verification failed (HTTP %d)", statusCode)
		if len(parsed.Errors) > 0 && parsed.Errors[0].Message != "" {
			msg += ": " + parsed.Errors[0].Message
		}
		res.Checks = append(res.Checks,
			newCheck("token_verify", "fail", msg, latencyMs),
			newCheck("r2_buckets_probe", "skipped", "Skipped because API token failed verification", 0),
			newCheck("workers_scripts_probe", "skipped", "Skipped because API token failed verification", 0),
		)
		return res
	}

	res.TokenStatus = "active"
	res.TokenID = parsed.Result.ID
	res.Checks = append(res.Checks, newCheck("token_verify", "pass", "Cloudflare API token is active and verified (read-only)", latencyMs))

	allProbesOK := true

	// Probe 2: R2 buckets list (when R2Mode == live)
	if report.R2Mode == "live" {
		sc, b, lat, perr := s.doCFGet(ctx, client, base+"/accounts/"+accountEsc+"/r2/buckets?per_page=1")
		if perr != nil {
			allProbesOK = false
			res.ErrorCode = "cloudflare_r2_probe_failed"
			res.Checks = append(res.Checks, newCheck("r2_buckets_probe", "fail", "unable to reach Cloudflare R2 buckets endpoint", lat))
		} else {
			var lr cfListResponse
			_ = json.Unmarshal(b, &lr)
			if sc == http.StatusOK && lr.Success {
				res.Checks = append(res.Checks, newCheck("r2_buckets_probe", "pass", "R2 buckets read-only probe succeeded", lat))
			} else {
				allProbesOK = false
				res.ErrorCode = "cloudflare_r2_permission_denied"
				msg := fmt.Sprintf("R2 buckets probe failed (HTTP %d)", sc)
				if len(lr.Errors) > 0 && lr.Errors[0].Message != "" {
					msg += ": " + lr.Errors[0].Message
				}
				res.Checks = append(res.Checks, newCheck("r2_buckets_probe", "fail", msg, lat))
			}
		}
	} else {
		res.Checks = append(res.Checks, newCheck("r2_buckets_probe", "skipped", "Skipped R2 buckets probe (CLOUDFLARE_R2_MODE=stub)", 0))
	}

	// Probe 3: Workers scripts list (when DeployMode == live)
	if report.DeployMode == "live" {
		sc, b, lat, perr := s.doCFGet(ctx, client, base+"/accounts/"+accountEsc+"/workers/scripts")
		if perr != nil {
			allProbesOK = false
			if res.ErrorCode == "" {
				res.ErrorCode = "cloudflare_workers_probe_failed"
			}
			res.Checks = append(res.Checks, newCheck("workers_scripts_probe", "fail", "unable to reach Cloudflare Workers scripts endpoint", lat))
		} else {
			var lr cfListResponse
			_ = json.Unmarshal(b, &lr)
			if sc == http.StatusOK && lr.Success {
				res.Checks = append(res.Checks, newCheck("workers_scripts_probe", "pass", "Workers scripts read-only probe succeeded", lat))
			} else {
				allProbesOK = false
				if res.ErrorCode == "" {
					res.ErrorCode = "cloudflare_workers_permission_denied"
				}
				msg := fmt.Sprintf("Workers scripts probe failed (HTTP %d)", sc)
				if len(lr.Errors) > 0 && lr.Errors[0].Message != "" {
					msg += ": " + lr.Errors[0].Message
				}
				res.Checks = append(res.Checks, newCheck("workers_scripts_probe", "fail", msg, lat))
			}
		}
	} else {
		res.Checks = append(res.Checks, newCheck("workers_scripts_probe", "skipped", "Skipped Workers scripts probe (CLOUDFLARE_DEPLOY_MODE=stub)", 0))
	}

	res.Verified = allProbesOK
	res.ReadyForLive = allProbesOK
	return res
}
