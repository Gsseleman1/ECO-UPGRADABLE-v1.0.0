package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// cmdGit handles: popdeploy git status --project <projectId> [--json]
func cmdGit(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "status" {
		return errors.New("usage: popdeploy git status --project <projectId> [--json]")
	}
	fs := newFlagSet("git status", env)
	project := fs.String("project", "", "project ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("git status requires --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Connected  bool   `json:"connected"`
		WebhookURL string `json:"webhook_url"`
		Connection *struct {
			ID                  string  `json:"id"`
			Provider            string  `json:"provider"`
			RepoOwner           string  `json:"repo_owner"`
			RepoName            string  `json:"repo_name"`
			DefaultBranch       string  `json:"default_branch"`
			AutoDeploy          bool    `json:"auto_deploy"`
			PRPreviews          bool    `json:"pr_previews"`
			WebhookSecretPrefix string  `json:"webhook_secret_prefix"`
			LastSyncAt          *string `json:"last_sync_at"`
		} `json:"connection"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+*project+"/git", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	if !res.Connected || res.Connection == nil {
		fmt.Fprintf(env.Stdout, "Git Status:  not connected\nWebhook URL: %s\n", res.WebhookURL)
		return nil
	}
	c := res.Connection
	syncStr := "-"
	if c.LastSyncAt != nil {
		syncStr = *c.LastSyncAt
	}
	fmt.Fprintf(env.Stdout, "Git Status:     connected (%s)\nRepository:     %s/%s\nDefault Branch: %s\nAuto-Deploy:    %v\nPR Previews:    %v\nWebhook URL:    %s\nSecret Prefix:  %s\nLast Sync:      %s\n",
		c.Provider, c.RepoOwner, c.RepoName, c.DefaultBranch, c.AutoDeploy, c.PRPreviews, res.WebhookURL, orDash(c.WebhookSecretPrefix), syncStr)
	return nil
}

// cmdDBBackups handles: popdeploy db backups --project <projectId> --db <dbId> [--json]
func cmdDBBackups(args []string, env Env, configPath string) error {
	fs := newFlagSet("db backups", env)
	project := fs.String("project", "", "project ID")
	dbID := fs.String("db", "", "database ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" || *dbID == "" {
		return errors.New("db backups requires --project <projectId> and --db <dbId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		DatabaseID   string  `json:"database_id"`
		LastBackupAt *string `json:"last_backup_at"`
		Count        int     `json:"count"`
		Backups      []struct {
			ID             string  `json:"id"`
			Label          string  `json:"label"`
			Status         string  `json:"status"`
			BackupType     string  `json:"backup_type"`
			SizeMB         float64 `json:"size_mb"`
			WALLSN         string  `json:"wal_lsn"`
			WALStartLSN    string  `json:"wal_start_lsn"`
			WALEndLSN      string  `json:"wal_end_lsn"`
			StorageMode    string  `json:"storage_mode"`
			ChecksumSHA256 string  `json:"checksum_sha256"`
			VerifiedAt     *string `json:"verified_at"`
			CreatedAt      string  `json:"created_at"`
		} `json:"backups"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+*project+"/databases/"+*dbID+"/backups", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	if len(res.Backups) == 0 {
		fmt.Fprintln(env.Stdout, "No backups found for database "+*dbID+".")
		return nil
	}
	rows := make([][]string, 0, len(res.Backups))
	for _, b := range res.Backups {
		walRange := orDash(b.WALLSN)
		if b.WALStartLSN != "" && b.WALEndLSN != "" {
			walRange = b.WALStartLSN + ".." + b.WALEndLSN
		}
		verified := "no"
		if b.VerifiedAt != nil && *b.VerifiedAt != "" {
			verified = "yes"
		}
		mode := b.StorageMode
		if mode == "" {
			mode = "stub"
		}
		rows = append(rows, []string{b.ID, b.Label, b.BackupType, b.Status, fmt.Sprintf("%.2f", b.SizeMB), walRange, mode, verified, shortTime(b.CreatedAt)})
	}
	printTable(env.Stdout, []string{"ID", "LABEL", "TYPE", "STATUS", "SIZE_MB", "WAL_RANGE", "STORAGE", "VERIFIED", "CREATED"}, rows)
	return nil
}

// cmdTokens handles: popdeploy tokens list [--json]
func cmdTokens(args []string, env Env, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: popdeploy tokens <list|create> [--json]")
	}
	switch args[0] {
	case "list":
		// handled below
	case "create":
		return cmdTokensCreate(args[1:], env, configPath)
	default:
		return fmt.Errorf("unknown tokens subcommand %q (expected list or create)", args[0])
	}
	fs := newFlagSet("tokens list", env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Count  int `json:"count"`
		Tokens []struct {
			ID          string  `json:"id"`
			Name        string  `json:"name"`
			TokenPrefix string  `json:"token_prefix"`
			LastUsedAt  *string `json:"last_used_at"`
			RevokedAt   *string `json:"revoked_at"`
			ExpiresAt   *string `json:"expires_at"`
			CreatedAt   string  `json:"created_at"`
		} `json:"tokens"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/auth/tokens", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	if len(res.Tokens) == 0 {
		fmt.Fprintln(env.Stdout, "No personal access tokens found.")
		return nil
	}
	rows := make([][]string, 0, len(res.Tokens))
	for _, t := range res.Tokens {
		st := "active"
		if t.RevokedAt != nil {
			st = "revoked"
		}
		lastUsed := "-"
		if t.LastUsedAt != nil {
			lastUsed = shortTime(*t.LastUsedAt)
		}
		rows = append(rows, []string{t.ID, t.Name, t.TokenPrefix, st, lastUsed, shortTime(t.CreatedAt)})
	}
	printTable(env.Stdout, []string{"ID", "NAME", "PREFIX", "STATUS", "LAST_USED", "CREATED"}, rows)
	return nil
}
