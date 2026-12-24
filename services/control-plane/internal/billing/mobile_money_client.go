package billing

import (
	"bytes"
	"context"
	"crypto/subtle"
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

// MobileMoneyNetwork describes a supported East Africa mobile money network.
type MobileMoneyNetwork struct {
	Country  string `json:"country"`  // TZ | KE | UG
	Currency string `json:"currency"` // TZS | KES | UGX
	Network  string `json:"network"`  // MPESA | TIGOPESA | AIRTEL | HALOPESA | MTN
	Label    string `json:"label"`
}

// SupportedMobileMoneyNetworks lists Tanzania, Kenya and Uganda mobile money networks.
var SupportedMobileMoneyNetworks = []MobileMoneyNetwork{
	{Country: "TZ", Currency: "TZS", Network: "MPESA", Label: "M-Pesa (Vodacom Tanzania)"},
	{Country: "TZ", Currency: "TZS", Network: "TIGOPESA", Label: "Tigo Pesa (Mixx by Yas)"},
	{Country: "TZ", Currency: "TZS", Network: "AIRTEL", Label: "Airtel Money Tanzania"},
	{Country: "TZ", Currency: "TZS", Network: "HALOPESA", Label: "Halopesa"},
	{Country: "KE", Currency: "KES", Network: "MPESA", Label: "M-Pesa Kenya"},
	{Country: "UG", Currency: "UGX", Network: "MTN", Label: "MTN Mobile Money Uganda"},
	{Country: "UG", Currency: "UGX", Network: "AIRTEL", Label: "Airtel Money Uganda"},
}

// MobileMoneyCurrencies are the supported local currencies.
var MobileMoneyCurrencies = []string{"TZS", "KES", "UGX"}

func chargeTypeForCurrency(currency string) string {
	switch currency {
	case "TZS":
		return "mobile_money_tanzania"
	case "KES":
		return "mpesa" // Kenya M-Pesa STK push
	case "UGX":
		return "mobile_money_uganda"
	}
	return ""
}

func paymentOptionForCurrency(currency string) string {
	switch currency {
	case "TZS":
		return "mobilemoneytanzania"
	case "KES":
		return "mpesa"
	case "UGX":
		return "mobilemoneyuganda"
	}
	return ""
}

// IsSupportedMobileMoney reports whether currency+network is a supported combination.
func IsSupportedMobileMoney(currency, network string) bool {
	for _, n := range SupportedMobileMoneyNetworks {
		if n.Currency == currency && (network == "" || n.Network == network) {
			return true
		}
	}
	return false
}

// NetworksForCurrency lists networks for a currency.
func NetworksForCurrency(currency string) []string {
	out := []string{}
	for _, n := range SupportedMobileMoneyNetworks {
		if n.Currency == currency {
			out = append(out, n.Network)
		}
	}
	return out
}

// NormalizeNetwork upper-cases and strips separators ("Tigo Pesa" -> "TIGOPESA", "m-pesa" -> "MPESA").
func NormalizeNetwork(network string) string {
	n := strings.ToUpper(strings.TrimSpace(network))
	n = strings.NewReplacer(" ", "", "-", "", "_", "").Replace(n)
	switch n {
	case "MIXX", "MIXXBYYAS", "TIGO", "YAS":
		return "TIGOPESA"
	case "VODACOM", "MPESATZ":
		return "MPESA"
	case "HALOTEL", "HALO":
		return "HALOPESA"
	case "AIRTELMONEY":
		return "AIRTEL"
	case "MTNMOMO", "MOMO":
		return "MTN"
	}
	return n
}

// FlutterwaveClient talks to the Flutterwave v3 API.
type FlutterwaveClient struct {
	BaseURL    string
	SecretKey  string
	HTTPClient *http.Client
}

func NewFlutterwaveClient(baseURL, secretKey string) *FlutterwaveClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.flutterwave.com/v3"
	}
	return &FlutterwaveClient{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		SecretKey:  secretKey,
		HTTPClient: &http.Client{Timeout: 25 * time.Second},
	}
}

// MobileMoneyPaymentRequest initiates an East Africa mobile money payment.
type MobileMoneyPaymentRequest struct {
	TxRef       string
	Amount      float64 // major units (e.g. 75400 TZS)
	Currency    string  // TZS | KES | UGX
	PhoneNumber string  // optional: when set, a direct push (charges API) is used
	Network     string
	Email       string
	RedirectURL string
	Title       string
	OrgID       string
	PlanID      string
	PaymentID   string
}

// MobileMoneyPaymentResult is the normalized initiation result.
type MobileMoneyPaymentResult struct {
	TxRef       string `json:"tx_ref"`
	FlwRef      string `json:"flw_ref"`
	ID          int64  `json:"id"`
	CheckoutURL string `json:"checkout_url"`
	Status      string `json:"status"` // pending
	Mode        string `json:"mode"`   // hosted | push
	Message     string `json:"message"`
}

type flwEnvelope struct {
	Status  string          `json:"status"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Meta    struct {
		Authorization struct {
			Mode        string `json:"mode"`
			Redirect    string `json:"redirect"`
			RedirectURL string `json:"redirect_url"`
		} `json:"authorization"`
	} `json:"meta"`
}

func (c *FlutterwaveClient) do(ctx context.Context, method, path string, body any) (flwEnvelope, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return flwEnvelope{}, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return flwEnvelope{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.SecretKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return flwEnvelope{}, fmt.Errorf("flutterwave request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var env flwEnvelope
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.EqualFold(env.Status, "error") {
		msg := env.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return env, fmt.Errorf("flutterwave api returned %d: %s", resp.StatusCode, msg)
	}
	return env, nil
}

// InitiateMobileMoneyPayment starts a mobile money payment. With a phone number it uses the
// direct charge API (POST /charges?type=mobile_money_tanzania | mpesa | mobile_money_uganda),
// otherwise the hosted checkout (POST /payments).
func (c *FlutterwaveClient) InitiateMobileMoneyPayment(ctx context.Context, r MobileMoneyPaymentRequest) (MobileMoneyPaymentResult, error) {
	currency := strings.ToUpper(strings.TrimSpace(r.Currency))
	if chargeTypeForCurrency(currency) == "" {
		return MobileMoneyPaymentResult{}, fmt.Errorf("unsupported mobile money currency %q", r.Currency)
	}
	email := r.Email
	if email == "" {
		email = "billing@popdeploy.dev"
	}
	meta := map[string]string{"org_id": r.OrgID, "plan_id": r.PlanID, "payment_id": r.PaymentID}
	res := MobileMoneyPaymentResult{TxRef: r.TxRef, Status: "pending"}

	if strings.TrimSpace(r.PhoneNumber) != "" {
		body := map[string]any{
			"tx_ref":       r.TxRef,
			"amount":       r.Amount,
			"currency":     currency,
			"email":        email,
			"phone_number": r.PhoneNumber,
			"redirect_url": r.RedirectURL,
			"meta":         meta,
		}
		if currency != "KES" && r.Network != "" {
			body["network"] = r.Network
		}
		env, err := c.do(ctx, http.MethodPost, "/charges?type="+chargeTypeForCurrency(currency), body)
		if err != nil {
			return MobileMoneyPaymentResult{}, err
		}
		var data struct {
			ID     int64  `json:"id"`
			TxRef  string `json:"tx_ref"`
			FlwRef string `json:"flw_ref"`
		}
		_ = json.Unmarshal(env.Data, &data)
		res.ID, res.FlwRef, res.Mode, res.Message = data.ID, data.FlwRef, "push", env.Message
		if data.TxRef != "" {
			res.TxRef = data.TxRef
		}
		res.CheckoutURL = env.Meta.Authorization.Redirect
		if res.CheckoutURL == "" {
			res.CheckoutURL = env.Meta.Authorization.RedirectURL
		}
		return res, nil
	}

	body := map[string]any{
		"tx_ref":          r.TxRef,
		"amount":          r.Amount,
		"currency":        currency,
		"redirect_url":    r.RedirectURL,
		"payment_options": paymentOptionForCurrency(currency),
		"customer":        map[string]string{"email": email},
		"customizations":  map[string]string{"title": r.Title},
		"meta":            meta,
	}
	env, err := c.do(ctx, http.MethodPost, "/payments", body)
	if err != nil {
		return MobileMoneyPaymentResult{}, err
	}
	var data struct {
		Link string `json:"link"`
	}
	_ = json.Unmarshal(env.Data, &data)
	if data.Link == "" {
		return MobileMoneyPaymentResult{}, errors.New("flutterwave hosted payment response missing link")
	}
	res.CheckoutURL, res.Mode, res.Message = data.Link, "hosted", env.Message
	return res, nil
}

// FlutterwaveTransaction is the subset of a verified transaction PopDeploy uses.
type FlutterwaveTransaction struct {
	ID       int64             `json:"id"`
	TxRef    string            `json:"tx_ref"`
	FlwRef   string            `json:"flw_ref"`
	Status   string            `json:"status"`
	Amount   float64           `json:"amount"`
	Currency string            `json:"currency"`
	Meta     map[string]string `json:"-"`
}

// VerifyTransaction verifies a transaction by id (GET /transactions/{id}/verify).
func (c *FlutterwaveClient) VerifyTransaction(ctx context.Context, id int64) (FlutterwaveTransaction, error) {
	env, err := c.do(ctx, http.MethodGet, "/transactions/"+strconv.FormatInt(id, 10)+"/verify", nil)
	if err != nil {
		return FlutterwaveTransaction{}, err
	}
	return decodeFlwTransaction(env.Data)
}

// VerifyTransactionByReference verifies a transaction by tx_ref (GET /transactions/verify_by_reference?tx_ref=).
func (c *FlutterwaveClient) VerifyTransactionByReference(ctx context.Context, txRef string) (FlutterwaveTransaction, error) {
	env, err := c.do(ctx, http.MethodGet, "/transactions/verify_by_reference?tx_ref="+url.QueryEscape(txRef), nil)
	if err != nil {
		return FlutterwaveTransaction{}, err
	}
	return decodeFlwTransaction(env.Data)
}

func decodeFlwTransaction(raw json.RawMessage) (FlutterwaveTransaction, error) {
	var tx FlutterwaveTransaction
	if err := json.Unmarshal(raw, &tx); err != nil {
		return FlutterwaveTransaction{}, fmt.Errorf("flutterwave verify decode failed: %w", err)
	}
	var m struct {
		Meta map[string]any `json:"meta"`
	}
	if json.Unmarshal(raw, &m) == nil && m.Meta != nil {
		tx.Meta = map[string]string{}
		for k, v := range m.Meta {
			tx.Meta[k] = fmt.Sprint(v)
		}
	}
	return tx, nil
}

// VerifyFlutterwaveHash compares the verif-hash header with the configured secret hash in constant time.
func VerifyFlutterwaveHash(secretHash, header string) bool {
	secretHash = strings.TrimSpace(secretHash)
	header = strings.TrimSpace(header)
	if secretHash == "" || header == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(secretHash), []byte(header)) == 1
}
