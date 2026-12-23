package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

func init() {
	commandHelp["placement"] = "popdeploy placement - Regional workload placement advisor\n\nUSAGE\n  popdeploy placement recommend --project <projectId> --workload <postgres|r2|workers> [--region <code>] [--json]\n"
}

// cmdPlacement handles: popdeploy placement recommend --project <id> --workload <postgres|r2|workers> [--region <code>] [--json]
func cmdPlacement(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "recommend" {
		return errors.New("usage: popdeploy placement recommend --project <projectId> --workload <postgres|r2|workers> [--region <code>] [--json]")
	}
	fs := newFlagSet("placement recommend", env)
	project := fs.String("project", "", "project ID")
	workload := fs.String("workload", "postgres", "workload type (postgres|r2|workers)")
	region := fs.String("region", "", "optional preferred region code")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("placement recommend requires --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	reqBody := map[string]any{
		"workload_type": strings.TrimSpace(*workload),
	}
	if strings.TrimSpace(*region) != "" {
		reqBody["preferred_region"] = strings.TrimSpace(*region)
	}
	var res struct {
		ProjectID      string `json:"project_id"`
		WorkloadType   string `json:"workload_type"`
		DataResidency  string `json:"data_residency"`
		PrimaryRegion  string `json:"primary_region"`
		SelectedRegion string `json:"selected_region"`
		FailoverRegion string `json:"failover_region"`
		Score          int    `json:"score"`
		Reason         string `json:"reason"`
		Candidates     []struct {
			RegionCode   string `json:"region_code"`
			DisplayName  string `json:"display_name"`
			Jurisdiction string `json:"jurisdiction"`
			Status       string `json:"status"`
			LatencyTier  string `json:"latency_tier"`
			Score        int    `json:"score"`
			Eligible     bool   `json:"eligible"`
			Reason       string `json:"reason"`
		} `json:"candidates"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/projects/"+*project+"/placement/recommend", cfg.Token, reqBody, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	fmt.Fprintf(env.Stdout, "Workload:        %s\nData Residency:  %s\nSelected Region: %s (score %d/100)\nFailover Region: %s\nReason:          %s\n\n",
		res.WorkloadType, res.DataResidency, res.SelectedRegion, res.Score, orDash(res.FailoverRegion), res.Reason)
	rows := make([][]string, 0, len(res.Candidates))
	for _, c := range res.Candidates {
		elig := "no"
		if c.Eligible {
			elig = "yes"
		}
		rows = append(rows, []string{c.RegionCode, c.Jurisdiction, c.Status, c.LatencyTier, elig, fmt.Sprintf("%d", c.Score), c.Reason})
	}
	printTable(env.Stdout, []string{"REGION", "JURISDICTION", "STATUS", "LATENCY", "ELIGIBLE", "SCORE", "REASON"}, rows)
	return nil
}

// cmdDBBackupVerify handles: popdeploy db backup-verify --project <id> --db <dbId> --backup <backupId> [--json]
func cmdDBBackupVerify(args []string, env Env, configPath string) error {
	fs := newFlagSet("db backup-verify", env)
	project := fs.String("project", "", "project ID")
	dbID := fs.String("db", "", "database ID")
	backupID := fs.String("backup", "", "backup ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" || *dbID == "" || *backupID == "" {
		return errors.New("db backup-verify requires --project <projectId>, --db <dbId>, and --backup <backupId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Verified      bool   `json:"verified"`
		ChecksumMatch bool   `json:"checksum_match"`
		Details       string `json:"details"`
		Backup        struct {
			ID             string  `json:"id"`
			Label          string  `json:"label"`
			StorageMode    string  `json:"storage_mode"`
			WALStartLSN    string  `json:"wal_start_lsn"`
			WALEndLSN      string  `json:"wal_end_lsn"`
			ChecksumSHA256 string  `json:"checksum_sha256"`
			VerifiedAt     *string `json:"verified_at"`
		} `json:"backup"`
	}
	path := "/api/v1/projects/" + *project + "/databases/" + *dbID + "/backups/" + *backupID + "/verify"
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, path, cfg.Token, map[string]any{}, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	vAt := "-"
	if res.Backup.VerifiedAt != nil && *res.Backup.VerifiedAt != "" {
		vAt = shortTime(*res.Backup.VerifiedAt)
	}
	fmt.Fprintf(env.Stdout, "Backup:         %s (%s)\nVerified:       %v\nChecksum Match: %v\nStorage Mode:   %s\nWAL Range:      %s..%s\nSHA-256:        %s\nVerified At:    %s\nDetails:        %s\n",
		res.Backup.ID, res.Backup.Label, res.Verified, res.ChecksumMatch, orDash(res.Backup.StorageMode),
		orDash(res.Backup.WALStartLSN), orDash(res.Backup.WALEndLSN), orDash(res.Backup.ChecksumSHA256), vAt, res.Details)
	return nil
}
