package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// cmdObservabilityRetention handles:
//
//	popdeploy observability retention --org <orgId> [--set] [--log-days 30] [--metric-days 90] [--auto-prune=true] [--interval 60] [--json]
func cmdObservabilityRetention(args []string, env Env, configPath string) error {
	fs := newFlagSet("observability retention", env)
	orgID := fs.String("org", "org_acme_01", "organization ID")
	set := fs.Bool("set", false, "update the retention policy")
	logDays := fs.Int("log-days", 0, "log retention days (1..3650)")
	metricDays := fs.Int("metric-days", 0, "metric rollup retention days (1..3650)")
	autoPrune := fs.String("auto-prune", "", "enable or disable background auto-pruning (true|false)")
	interval := fs.Int("interval", 0, "prune check interval in minutes (5..1440)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/api/v1/orgs/%s/observability/retention", *orgID)

	var res struct {
		Policy struct {
			OrgID                string  `json:"org_id"`
			LogRetentionDays     int     `json:"log_retention_days"`
			MetricRetentionDays  int     `json:"metric_retention_days"`
			AutoPruneEnabled     bool    `json:"auto_prune_enabled"`
			PruneIntervalMinutes int     `json:"prune_interval_minutes"`
			LastPrunedAt         *string `json:"last_pruned_at"`
			UpdatedAt            string  `json:"updated_at"`
		} `json:"policy"`
		Backend string `json:"backend"`
	}

	if *set || *logDays > 0 || *metricDays > 0 || *autoPrune != "" || *interval > 0 {
		body := map[string]any{}
		if *logDays > 0 {
			body["log_retention_days"] = *logDays
		}
		if *metricDays > 0 {
			body["metric_retention_days"] = *metricDays
		}
		if *autoPrune != "" {
			switch *autoPrune {
			case "true", "1", "yes":
				body["auto_prune_enabled"] = true
			case "false", "0", "no":
				body["auto_prune_enabled"] = false
			default:
				return fmt.Errorf("invalid --auto-prune value %q (expected true or false)", *autoPrune)
			}
		}
		if *interval > 0 {
			body["prune_interval_minutes"] = *interval
		}
		if err := call(context.Background(), http.MethodPut, cfg.APIURL, path, cfg.Token, body, &res); err != nil {
			return err
		}
	} else {
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, path, cfg.Token, nil, &res); err != nil {
			return err
		}
	}

	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	lastPruned := "never"
	if res.Policy.LastPrunedAt != nil && *res.Policy.LastPrunedAt != "" {
		lastPruned = shortTime(*res.Policy.LastPrunedAt)
	}
	fmt.Fprintf(env.Stdout, "Org:             %s\n", res.Policy.OrgID)
	fmt.Fprintf(env.Stdout, "Log Retention:   %d days\n", res.Policy.LogRetentionDays)
	fmt.Fprintf(env.Stdout, "Metric Rollups:  %d days\n", res.Policy.MetricRetentionDays)
	fmt.Fprintf(env.Stdout, "Auto-Prune:      %v (every %d min)\n", res.Policy.AutoPruneEnabled, res.Policy.PruneIntervalMinutes)
	fmt.Fprintf(env.Stdout, "Last Pruned:     %s\n", lastPruned)
	return nil
}

// cmdObservabilityPrune handles:
//
//	popdeploy observability prune --org <orgId> [--log-days N] [--metric-days N] [--json]
func cmdObservabilityPrune(args []string, env Env, configPath string) error {
	fs := newFlagSet("observability prune", env)
	orgID := fs.String("org", "org_acme_01", "organization ID")
	logDays := fs.Int("log-days", 0, "optional override for log retention days")
	metricDays := fs.Int("metric-days", 0, "optional override for metric retention days")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	body := map[string]any{}
	if *logDays > 0 {
		body["log_retention_days"] = *logDays
	}
	if *metricDays > 0 {
		body["metric_retention_days"] = *metricDays
	}
	path := fmt.Sprintf("/api/v1/orgs/%s/observability/prune", *orgID)
	var res struct {
		OrgID               string `json:"org_id"`
		PrunedLogs          int64  `json:"pruned_logs"`
		PrunedMetrics       int64  `json:"pruned_metrics"`
		LogRetentionDays    int    `json:"log_retention_days"`
		MetricRetentionDays int    `json:"metric_retention_days"`
		PrunedAt            string `json:"pruned_at"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, path, cfg.Token, body, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Pruned org %s: %d logs (>%dd), %d metric rollups (>%dd) at %s\n",
		res.OrgID, res.PrunedLogs, res.LogRetentionDays, res.PrunedMetrics, res.MetricRetentionDays, shortTime(res.PrunedAt))
	return nil
}

// cmdDBRestoreDryRun handles:
//
//	popdeploy db restore-dry-run --project <projectId> --db <dbId> --backup <backupId> [--json]
func cmdDBRestoreDryRun(args []string, env Env, configPath string) error {
	fs := newFlagSet("db restore-dry-run", env)
	projectID := fs.String("project", "", "project ID")
	dbID := fs.String("db", "", "database ID")
	backupID := fs.String("backup", "", "backup ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *projectID == "" || *dbID == "" || *backupID == "" {
		return errors.New("usage: popdeploy db restore-dry-run --project <projectId> --db <dbId> --backup <backupId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/api/v1/projects/%s/databases/%s/backups/%s/restore-dry-run", *projectID, *dbID, *backupID)
	var res map[string]any
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, path, cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Restore dry-run for backup %s: restorable=%v status=%v\n",
		*backupID, res["restorable"], res["status"])
	return nil
}
