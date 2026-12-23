package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// cmdBilling handles:
//
//	popdeploy billing status --org <orgId> [--json]
//	popdeploy billing invoices --org <orgId> [--json]
func cmdBilling(args []string, env Env, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: popdeploy billing <status|invoices|checkout> --org <orgId> [--json]")
	}
	switch args[0] {
	case "status":
		return cmdBillingStatus(args[1:], env, configPath)
	case "invoices":
		return cmdBillingInvoices(args[1:], env, configPath)
	case "checkout":
		return cmdBillingCheckout(args[1:], env, configPath)
	default:
		return fmt.Errorf("unknown billing subcommand %q (expected status or invoices)", args[0])
	}
}

func formatCents(cents int) string {
	return fmt.Sprintf("$%.2f", float64(cents)/100.0)
}

func cmdBillingStatus(args []string, env Env, configPath string) error {
	fs := newFlagSet("billing status", env)
	orgID := fs.String("org", "", "organization ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *orgID == "" {
		return errors.New("billing status requires --org <orgId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Subscription struct {
			ID                 string `json:"id"`
			OrgID              string `json:"org_id"`
			PlanID             string `json:"plan_id"`
			Status             string `json:"status"`
			BillingEmail       string `json:"billing_email"`
			CurrentPeriodStart string `json:"current_period_start"`
			CurrentPeriodEnd   string `json:"current_period_end"`
		} `json:"subscription"`
		Plan struct {
			ID               string `json:"id"`
			Name             string `json:"name"`
			MonthlyBaseCents int    `json:"monthly_base_cents"`
		} `json:"plan"`
		Quotas []struct {
			Meter          string  `json:"meter"`
			Included       float64 `json:"included"`
			Used           float64 `json:"used"`
			Overage        float64 `json:"overage"`
			UtilizationPct float64 `json:"utilization_pct"`
			Status         string  `json:"status"`
		} `json:"quotas"`
		EstimatedOverageCents int      `json:"estimated_overage_cents"`
		EstimatedTotalCents   int      `json:"estimated_total_cents"`
		Warnings              []string `json:"warnings"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/orgs/"+*orgID+"/billing/subscription", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Organization: %s\nPlan:         %s (%s/mo)\nStatus:       %s\nBilling Email:%s\nEst. Overage: %s\nEst. Total:   %s\n\n",
		res.Subscription.OrgID,
		res.Plan.Name, formatCents(res.Plan.MonthlyBaseCents),
		res.Subscription.Status,
		" "+orDash(res.Subscription.BillingEmail),
		formatCents(res.EstimatedOverageCents),
		formatCents(res.EstimatedTotalCents),
	)
	if len(res.Quotas) > 0 {
		rows := make([][]string, 0, len(res.Quotas))
		for _, q := range res.Quotas {
			rows = append(rows, []string{
				q.Meter,
				fmt.Sprintf("%.0f", q.Used),
				fmt.Sprintf("%.0f", q.Included),
				fmt.Sprintf("%.0f", q.Overage),
				fmt.Sprintf("%.1f%%", q.UtilizationPct),
				q.Status,
			})
		}
		printTable(env.Stdout, []string{"METER", "USED", "INCLUDED", "OVERAGE", "UTIL", "STATUS"}, rows)
	}
	return nil
}

func cmdBillingInvoices(args []string, env Env, configPath string) error {
	fs := newFlagSet("billing invoices", env)
	orgID := fs.String("org", "", "organization ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *orgID == "" {
		return errors.New("billing invoices requires --org <orgId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Invoices []struct {
			ID            string `json:"id"`
			InvoiceNumber string `json:"invoice_number"`
			Status        string `json:"status"`
			SubtotalCents int    `json:"subtotal_cents"`
			OverageCents  int    `json:"overage_cents"`
			TotalCents    int    `json:"total_cents"`
			Currency      string `json:"currency"`
			PeriodStart   string `json:"period_start"`
			PeriodEnd     string `json:"period_end"`
		} `json:"invoices"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/orgs/"+*orgID+"/billing/invoices", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	if len(res.Invoices) == 0 {
		fmt.Fprintln(env.Stdout, "No invoices found.")
		return nil
	}
	rows := make([][]string, 0, len(res.Invoices))
	for _, inv := range res.Invoices {
		rows = append(rows, []string{
			inv.InvoiceNumber,
			inv.Status,
			formatCents(inv.SubtotalCents),
			formatCents(inv.OverageCents),
			formatCents(inv.TotalCents),
			inv.Currency,
			inv.ID,
		})
	}
	printTable(env.Stdout, []string{"NUMBER", "STATUS", "BASE", "OVERAGE", "TOTAL", "CUR", "ID"}, rows)
	return nil
}

// cmdRegions handles: popdeploy regions list [--capability <c>] [--jurisdiction <j>] [--json]
func cmdRegions(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "list" {
		return errors.New("usage: popdeploy regions list [--capability <c>] [--jurisdiction <j>] [--json]")
	}
	fs := newFlagSet("regions list", env)
	capability := fs.String("capability", "", "filter by capability (e.g. postgres)")
	jurisdiction := fs.String("jurisdiction", "", "filter by jurisdiction (e.g. EU)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	q := url.Values{}
	if strings.TrimSpace(*capability) != "" {
		q.Set("capability", strings.TrimSpace(*capability))
	}
	if strings.TrimSpace(*jurisdiction) != "" {
		q.Set("jurisdiction", strings.TrimSpace(*jurisdiction))
	}
	path := "/api/v1/regions"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var res struct {
		Regions []struct {
			Code         string   `json:"code"`
			DisplayName  string   `json:"display_name"`
			Provider     string   `json:"provider"`
			Jurisdiction string   `json:"jurisdiction"`
			Capabilities []string `json:"capabilities"`
			Status       string   `json:"status"`
			LatencyTier  string   `json:"latency_tier"`
		} `json:"regions"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, path, cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	if len(res.Regions) == 0 {
		fmt.Fprintln(env.Stdout, "No matching regions found.")
		return nil
	}
	rows := make([][]string, 0, len(res.Regions))
	for _, r := range res.Regions {
		rows = append(rows, []string{
			r.Code,
			r.DisplayName,
			r.Provider,
			r.Jurisdiction,
			strings.Join(r.Capabilities, ","),
			r.Status,
			r.LatencyTier,
		})
	}
	printTable(env.Stdout, []string{"CODE", "NAME", "PROVIDER", "JURISDICTION", "CAPABILITIES", "STATUS", "LATENCY"}, rows)
	return nil
}
