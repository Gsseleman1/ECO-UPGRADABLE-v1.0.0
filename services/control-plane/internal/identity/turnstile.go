package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const DefaultTurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var (
	ErrTurnstileTokenMissing = errors.New("human verification token is required")
	ErrTurnstileFailed       = errors.New("human verification failed; please complete the challenge and try again")
)

// TurnstileVerifier validates Cloudflare Turnstile tokens server-side.
// When SiteKey or SecretKey is empty (local dev / CI), Enabled() is false and Verify() is a no-op.
type TurnstileVerifier struct {
	SiteKey   string
	SecretKey string
	VerifyURL string
	Client    *http.Client
}

func NewTurnstileVerifier(siteKey, secretKey, verifyURL string) *TurnstileVerifier {
	u := strings.TrimSpace(verifyURL)
	if u == "" {
		u = DefaultTurnstileVerifyURL
	}
	return &TurnstileVerifier{
		SiteKey:   strings.TrimSpace(siteKey),
		SecretKey: strings.TrimSpace(secretKey),
		VerifyURL: u,
		Client:    &http.Client{Timeout: 5 * time.Second},
	}
}

func (v *TurnstileVerifier) Enabled() bool {
	return v != nil && v.SiteKey != "" && v.SecretKey != ""
}

type turnstileVerifyResponse struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
}

func (v *TurnstileVerifier) Verify(ctx context.Context, token, remoteIP string) error {
	if !v.Enabled() {
		return nil
	}
	tok := strings.TrimSpace(token)
	if tok == "" {
		return ErrTurnstileTokenMissing
	}
	form := url.Values{}
	form.Set("secret", v.SecretKey)
	form.Set("response", tok)
	if ip := strings.TrimSpace(remoteIP); ip != "" {
		form.Set("remoteip", ip)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.VerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return ErrTurnstileFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := v.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return ErrTurnstileFailed
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrTurnstileFailed
	}
	var parsed turnstileVerifyResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return ErrTurnstileFailed
	}
	if !parsed.Success {
		return ErrTurnstileFailed
	}
	return nil
}
