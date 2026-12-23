package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// cmdTokensCreate handles:
//
//	popdeploy tokens create --name <name> [--scopes read:projects,write:deployments] [--expires-days 90] [--json]
func cmdTokensCreate(args []string, env Env, configPath string) error {
	fs := newFlagSet("tokens create", env)
	name := fs.String("name", "", "token display name")
	scopesRaw := fs.String("scopes", "", "comma-separated scopes (default: *)")
	expiresDays := fs.Int("expires-days", 90, "expiration in days (0 for no expiry)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*name) == "" {
		return errors.New("tokens create requires --name <name>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"name": strings.TrimSpace(*name),
	}
	if *expiresDays > 0 {
		payload["expires_in_days"] = *expiresDays
	}
	if strings.TrimSpace(*scopesRaw) != "" {
		parts := strings.Split(*scopesRaw, ",")
		scopes := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				scopes = append(scopes, s)
			}
		}
		if len(scopes) > 0 {
			payload["scopes"] = scopes
		}
	}

	var res struct {
		Token struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			TokenPrefix string   `json:"token_prefix"`
			Scopes      []string `json:"scopes"`
		} `json:"token"`
		PlaintextToken string `json:"plaintext_token"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/auth/tokens", cfg.Token, payload, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Created PAT %s (%s)\n", res.Token.Name, res.Token.ID)
	fmt.Fprintf(env.Stdout, "Scopes: %s\n", strings.Join(res.Token.Scopes, ", "))
	fmt.Fprintf(env.Stdout, "Token (shown once): %s\n", res.PlaintextToken)
	return nil
}

// cmdBillingCheckout handles:
//
//	popdeploy billing checkout --org <orgId> --invoice <invoiceId> [--complete-stub] [--json]
func cmdBillingCheckout(args []string, env Env, configPath string) error {
	fs := newFlagSet("billing checkout", env)
	orgID := fs.String("org", "", "organization ID")
	invoiceID := fs.String("invoice", "", "invoice ID")
	completeStub := fs.Bool("complete-stub", false, "immediately complete stub checkout")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*orgID) == "" || strings.TrimSpace(*invoiceID) == "" {
		return errors.New("billing checkout requires --org <orgId> and --invoice <invoiceId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	path := "/api/v1/orgs/" + url.PathEscape(*orgID) + "/billing/checkout"
	var created struct {
		Session struct {
			ID                string `json:"id"`
			InvoiceID         string `json:"invoice_id"`
			ExternalSessionID string `json:"external_session_id"`
			Status            string `json:"status"`
			AmountCents       int    `json:"amount_cents"`
			Currency          string `json:"currency"`
			CheckoutURL       string `json:"checkout_url"`
		} `json:"session"`
		Customer struct {
			ExternalCustomerID string `json:"external_customer_id"`
		} `json:"customer"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, path, cfg.Token, map[string]any{
		"invoice_id": strings.TrimSpace(*invoiceID),
	}, &created); err != nil {
		return err
	}

	if *completeStub {
		compPath := "/api/v1/orgs/" + url.PathEscape(*orgID) + "/billing/checkout/" + url.PathEscape(created.Session.ID) + "/complete-stub"
		var completed map[string]any
		if err := call(context.Background(), http.MethodPost, cfg.APIURL, compPath, cfg.Token, map[string]any{}, &completed); err != nil {
			return err
		}
		if *asJSON {
			printJSON(env.Stdout, completed)
			return nil
		}
		fmt.Fprintf(env.Stdout, "Checkout %s completed (stub) — invoice %s settled (%s)\n",
			created.Session.ExternalSessionID, created.Session.InvoiceID, formatCents(created.Session.AmountCents))
		return nil
	}

	if *asJSON {
		printJSON(env.Stdout, created)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Checkout Session: %s (%s)\n", created.Session.ExternalSessionID, created.Session.ID)
	fmt.Fprintf(env.Stdout, "Amount:           %s %s\n", formatCents(created.Session.AmountCents), created.Session.Currency)
	fmt.Fprintf(env.Stdout, "Status:           %s\n", created.Session.Status)
	fmt.Fprintf(env.Stdout, "Checkout URL:     %s\n", created.Session.CheckoutURL)
	return nil
}

// cmdMFA handles:
//
//	popdeploy mfa status [--json]
func cmdMFA(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "status" {
		return errors.New("usage: popdeploy mfa status [--json]")
	}
	fs := newFlagSet("mfa status", env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Enabled                bool   `json:"enabled"`
		Enrolled               bool   `json:"enrolled"`
		RecoveryCodesRemaining int    `json:"recovery_codes_remaining"`
		VerifiedAt             string `json:"verified_at,omitempty"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/auth/mfa/status", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	status := "disabled"
	if res.Enabled {
		status = "enabled"
	} else if res.Enrolled {
		status = "pending-verification"
	}
	fmt.Fprintf(env.Stdout, "MFA Status:      %s\n", status)
	fmt.Fprintf(env.Stdout, "Recovery Codes:  %d remaining\n", res.RecoveryCodesRemaining)
	return nil
}
