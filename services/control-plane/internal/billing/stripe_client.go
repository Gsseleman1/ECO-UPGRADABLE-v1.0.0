package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// StripeClient is a minimal Stripe REST client (form-encoded requests, Bearer secret key).
type StripeClient struct {
	BaseURL    string
	SecretKey  string
	HTTPClient *http.Client
}

func NewStripeClient(baseURL, secretKey string) *StripeClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.stripe.com"
	}
	return &StripeClient{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		SecretKey:  secretKey,
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
	}
}

// StripeCheckoutParams describes a subscription Checkout Session.
type StripeCheckoutParams struct {
	PriceID       string
	CustomerID    string // optional existing Stripe customer
	CustomerEmail string // optional, used when CustomerID is empty
	SuccessURL    string
	CancelURL     string
	OrgID         string
	PlanID        string
	PaymentID     string
}

// StripeCheckoutSession is the subset of a Checkout Session PopDeploy uses.
type StripeCheckoutSession struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	Customer     string `json:"customer"`
	Subscription string `json:"subscription"`
	Status       string `json:"status"`
}

// StripePortalSession is the subset of a Billing Portal Session PopDeploy uses.
type StripePortalSession struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type stripeError struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (c *StripeClient) postForm(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.SecretKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("stripe request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var se stripeError
		_ = json.Unmarshal(body, &se)
		msg := se.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		return fmt.Errorf("stripe api returned %d: %s", resp.StatusCode, msg)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("stripe response decode failed: %w", err)
		}
	}
	return nil
}

// CreateCheckoutSession creates a subscription-mode Checkout Session (POST /v1/checkout/sessions).
func (c *StripeClient) CreateCheckoutSession(ctx context.Context, p StripeCheckoutParams) (StripeCheckoutSession, error) {
	form := url.Values{}
	form.Set("mode", "subscription")
	form.Set("line_items[0][price]", p.PriceID)
	form.Set("line_items[0][quantity]", "1")
	form.Set("success_url", p.SuccessURL)
	form.Set("cancel_url", p.CancelURL)
	form.Set("metadata[org_id]", p.OrgID)
	form.Set("metadata[plan_id]", p.PlanID)
	form.Set("subscription_data[metadata][org_id]", p.OrgID)
	form.Set("subscription_data[metadata][plan_id]", p.PlanID)
	if p.PaymentID != "" {
		form.Set("metadata[payment_id]", p.PaymentID)
	}
	form.Set("client_reference_id", p.OrgID)
	if p.CustomerID != "" {
		form.Set("customer", p.CustomerID)
	} else if p.CustomerEmail != "" {
		form.Set("customer_email", p.CustomerEmail)
	}
	var out StripeCheckoutSession
	if err := c.postForm(ctx, "/v1/checkout/sessions", form, &out); err != nil {
		return StripeCheckoutSession{}, err
	}
	if out.URL == "" {
		return StripeCheckoutSession{}, errors.New("stripe checkout session response missing url")
	}
	return out, nil
}

// CreatePortalSession creates a Customer Portal session (POST /v1/billing_portal/sessions).
func (c *StripeClient) CreatePortalSession(ctx context.Context, customerID, returnURL string) (StripePortalSession, error) {
	form := url.Values{}
	form.Set("customer", customerID)
	if returnURL != "" {
		form.Set("return_url", returnURL)
	}
	var out StripePortalSession
	if err := c.postForm(ctx, "/v1/billing_portal/sessions", form, &out); err != nil {
		return StripePortalSession{}, err
	}
	return out, nil
}

// Stripe signature verification errors.
var (
	ErrStripeSignatureMissing = errors.New("missing Stripe-Signature header")
	ErrStripeSignatureInvalid = errors.New("invalid Stripe-Signature")
	ErrStripeSignatureExpired = errors.New("Stripe-Signature timestamp outside tolerance")
)

// DefaultStripeTolerance is Stripe's recommended replay tolerance (5 minutes).
const DefaultStripeTolerance = 5 * time.Minute

// SignStripeWebhook builds a Stripe-Signature header value for payload at time ts (used by tests / simulators).
func SignStripeWebhook(secret string, ts time.Time, payload []byte) string {
	t := strconv.FormatInt(ts.Unix(), 10)
	return "t=" + t + ",v1=" + stripeHMAC(secret, t, payload)
}

func stripeHMAC(secret, t string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t))
	mac.Write([]byte("."))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyStripeSignature verifies a Stripe-Signature header ("t=<unix>,v1=<hex>[,v1=...]")
// with HMAC-SHA256 over "<t>.<payload>", constant-time comparison, and timestamp tolerance.
func VerifyStripeSignature(secret, header string, payload []byte, now time.Time, tolerance time.Duration) error {
	if strings.TrimSpace(secret) == "" || strings.TrimSpace(header) == "" {
		return ErrStripeSignatureMissing
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	if ts == "" || len(sigs) == 0 {
		return ErrStripeSignatureInvalid
	}
	unixSec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return ErrStripeSignatureInvalid
	}
	if tolerance > 0 {
		diff := now.Sub(time.Unix(unixSec, 0))
		if diff < 0 {
			diff = -diff
		}
		if diff > tolerance {
			return ErrStripeSignatureExpired
		}
	}
	expected := []byte(stripeHMAC(secret, ts, payload))
	for _, s := range sigs {
		if hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(s))), expected) {
			return nil
		}
	}
	return ErrStripeSignatureInvalid
}
