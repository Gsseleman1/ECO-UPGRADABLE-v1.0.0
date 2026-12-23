// Package cli implements the popdeploy command-line client for the PopDeploy control plane.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultAPI = "http://localhost:8080"

// Config is persisted to ~/.eco/config.json (0700 directory, 0600 file).
type Config struct {
	APIURL    string `json:"api_url"`
	Token     string `json:"token"`
	UserEmail string `json:"user_email"`
	UserID    string `json:"user_id"`
}

// Env abstracts process IO so the CLI is testable.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
}

func DefaultEnv() Env {
	return Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv}
}

// Run executes the CLI and returns a process exit code.
func Run(args []string, env Env) int {
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	configPath := ""
	noColorFlag = false
	// Extract global flags before the subcommand.
	rest := []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--config" || a == "-config" {
			if i+1 >= len(args) {
				fmt.Fprintln(env.Stderr, "error: --config requires a path")
				return 2
			}
			configPath = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(a, "--config=") {
			configPath = strings.TrimPrefix(a, "--config=")
			continue
		}
		if a == "--no-color" {
			noColorFlag = true
			continue
		}
		rest = append(rest, a)
	}
	configPath = ResolveConfigPath(configPath, env.Getenv)
	colorEnabled = detectColor(env)
	return runWithConfig(rest, env, configPath, false)
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--help" || a == "-h" || a == "help" {
			return true
		}
	}
	return false
}

func runWithConfig(rest []string, env Env, configPath string, inShell bool) int {
	if len(rest) == 0 {
		if inShell {
			return 0
		}
		fmt.Fprint(env.Stdout, rootHelp)
		return 0
	}
	cmd := rest[0]
	if cmd == "help" || cmd == "--help" || cmd == "-h" {
		if len(rest) > 1 {
			if h, ok := commandHelp[rest[1]]; ok {
				fmt.Fprint(env.Stdout, h)
				return 0
			}
		}
		fmt.Fprint(env.Stdout, rootHelp)
		return 0
	}
	if len(rest) > 1 && wantsHelp(rest[1:]) {
		if h, ok := commandHelp[cmd]; ok {
			fmt.Fprint(env.Stdout, h)
			return 0
		}
	}
	var err error
	switch cmd {
	case "version", "--version", "-v":
		fmt.Fprintln(env.Stdout, "PopDeploy CLI (popdeploy) v"+Version)
		return 0
	case "login":
		err = cmdLogin(rest[1:], env, configPath)
	case "logout":
		err = cmdLogout(env, configPath)
	case "whoami":
		err = cmdWhoami(rest[1:], env, configPath)
	case "orgs":
		err = cmdOrgs(rest[1:], env, configPath)
	case "projects":
		err = cmdProjects(rest[1:], env, configPath)
	case "deploy":
		err = cmdDeploy(rest[1:], env, configPath)
	case "db":
		if len(rest) > 1 && rest[1] == "list" {
			err = cmdDBList(rest[2:], env, configPath)
		} else if len(rest) > 1 && rest[1] == "backups" {
			err = cmdDBBackups(rest[2:], env, configPath)
		} else if len(rest) > 1 && rest[1] == "backup-verify" {
			err = cmdDBBackupVerify(rest[2:], env, configPath)
		} else if len(rest) > 1 && rest[1] == "restore-dry-run" {
			err = cmdDBRestoreDryRun(rest[2:], env, configPath)
		} else {
			err = cmdDB(rest[1:], env, configPath)
		}
	case "storage":
		err = cmdStorage(rest[1:], env, configPath)
	case "upgrade", "upgrades":
		if len(rest) > 1 && rest[1] == "releases" {
			err = cmdReleases(rest[2:], env, configPath)
		} else {
			err = cmdUpgrade(rest[1:], env, configPath)
		}
	case "env":
		err = cmdEnv(rest[1:], env, configPath)
	case "audit", "audit-logs":
		err = cmdAudit(rest[1:], env, configPath)
	case "logs":
		err = cmdLogs(rest[1:], env, configPath)
	case "observability", "obs":
		err = cmdObservability(rest[1:], env, configPath)
	case "webhooks", "webhook":
		err = cmdWebhooks(rest[1:], env, configPath)
	case "jobs", "job":
		err = cmdJobs(rest[1:], env, configPath)
	case "git":
		err = cmdGit(rest[1:], env, configPath)
	case "tokens", "token":
		err = cmdTokens(rest[1:], env, configPath)
	case "billing":
		err = cmdBilling(rest[1:], env, configPath)
	case "mfa":
		err = cmdMFA(rest[1:], env, configPath)
	case "regions", "region":
		err = cmdRegions(rest[1:], env, configPath)
	case "placement":
		err = cmdPlacement(rest[1:], env, configPath)
	case "init":
		err = cmdInit(rest[1:], env)
	case "cloudflare", "cf":
		err = cmdCloudflare(rest[1:], env, configPath)
	case "interactive", "shell":
		if inShell {
			fmt.Fprintln(env.Stdout, "already in the interactive shell")
			return 0
		}
		return runInteractive(env, configPath)
	default:
		fmt.Fprintf(env.Stderr, "error: unknown command %q\n\nRun 'popdeploy --help' for usage.\n", cmd)
		return 2
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(env.Stderr, "error: "+err.Error())
		var ee *exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		return 1
	}
	return 0
}

func loadConfig(path string) (Config, error) {
	var cfg Config
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, errors.New("not logged in; run 'popdeploy login --email <email>' first")
		}
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("invalid config %s: %w", path, err)
	}
	if cfg.Token == "" {
		return cfg, errors.New("not logged in; run 'popdeploy login --email <email>' first")
	}
	if cfg.APIURL == "" {
		cfg.APIURL = DefaultAPI
	}
	return cfg, nil
}

func saveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s (HTTP %d, %s)", e.Message, e.Status, e.Code)
}

func call(ctx context.Context, method, base, path, token string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach control plane at %s: %w", base, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &env)
		msg := env.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return &apiError{Status: resp.StatusCode, Code: env.Error.Code, Message: msg}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func printJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func newFlagSet(name string, env Env) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	return fs
}

type membership struct {
	OrgID   string `json:"org_id"`
	OrgName string `json:"org_name"`
	OrgSlug string `json:"org_slug"`
	Role    string `json:"role"`
}

type user struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func cmdLogin(args []string, env Env, configPath string) error {
	fs := newFlagSet("login", env)
	email := fs.String("email", "", "account email")
	name := fs.String("name", "", "display name for new accounts")
	defaultAPI := DefaultAPI
	if v := strings.TrimSpace(env.Getenv("ECO_API_URL")); v != "" {
		defaultAPI = v
	}
	api := fs.String("api", defaultAPI, "control plane base URL (default $ECO_API_URL)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" {
		return errors.New("login requires --email <email>")
	}
	var res struct {
		Token       string       `json:"token"`
		User        user         `json:"user"`
		Memberships []membership `json:"memberships"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := call(ctx, http.MethodPost, *api, "/api/v1/auth/login", "", map[string]string{"email": *email, "name": *name}, &res); err != nil {
		return err
	}
	cfg := Config{APIURL: strings.TrimRight(*api, "/"), Token: res.Token, UserEmail: res.User.Email, UserID: res.User.ID}
	if err := saveConfig(configPath, cfg); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Logged in as %s (%s)\nAPI: %s\nConfig saved to %s\n", res.User.Email, res.User.ID, cfg.APIURL, configPath)
	return nil
}

func cmdWhoami(args []string, env Env, configPath string) error {
	fs := newFlagSet("whoami", env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		User        user         `json:"user"`
		Memberships []membership `json:"memberships"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/auth/me", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res)
		return nil
	}
	fmt.Fprintf(env.Stdout, "User:  %s <%s>\nID:    %s\nAPI:   %s\n", res.User.Name, res.User.Email, res.User.ID, cfg.APIURL)
	rows := [][]string{}
	for _, m := range res.Memberships {
		rows = append(rows, []string{m.OrgID, m.OrgName, m.Role})
	}
	printTable(env.Stdout, []string{"ORG ID", "ORG", "ROLE"}, rows)
	return nil
}

func cmdOrgs(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "list" {
		return errors.New("usage: popdeploy orgs list [--json]")
	}
	fs := newFlagSet("orgs list", env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Organizations []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Slug string `json:"slug"`
			Role string `json:"role"`
		} `json:"organizations"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/orgs", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Organizations)
		return nil
	}
	rows := [][]string{}
	for _, o := range res.Organizations {
		rows = append(rows, []string{o.ID, o.Name, o.Slug, o.Role})
	}
	printTable(env.Stdout, []string{"ID", "NAME", "SLUG", "ROLE"}, rows)
	return nil
}

func cmdProjects(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "list" {
		return errors.New("usage: popdeploy projects list --org <orgId> [--json]")
	}
	fs := newFlagSet("projects list", env)
	org := fs.String("org", "", "organization ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *org == "" {
		return errors.New("projects list requires --org <orgId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Projects []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Slug    string `json:"slug"`
			Version string `json:"platform_version"`
		} `json:"projects"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/orgs/"+*org+"/projects", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Projects)
		return nil
	}
	rows := [][]string{}
	for _, p := range res.Projects {
		rows = append(rows, []string{p.ID, p.Name, p.Slug, p.Version})
	}
	printTable(env.Stdout, []string{"ID", "NAME", "SLUG", "VERSION"}, rows)
	return nil
}

func cmdDeploy(args []string, env Env, configPath string) error {
	fs := newFlagSet("deploy", env)
	project := fs.String("project", "", "project ID")
	branch := fs.String("branch", "main", "git branch")
	commit := fs.String("commit", "", "commit SHA")
	environment := fs.String("env", "production", "production|preview")
	target := fs.String("target", "workers", "workers|pages")
	bundle := fs.String("bundle", "", "directory or .tar.gz/.zip/eco.json bundle to upload")
	wait := fs.Bool("wait", false, "poll the background job until it completes or fails")
	timeout := fs.Duration("timeout", 2*time.Minute, "maximum time to wait with --wait")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("deploy requires --project <projectId>")
	}
	if strings.TrimSpace(*bundle) != "" {
		return deployBundle(*project, *bundle, *environment, *branch, *commit, *wait, *timeout, *asJSON, env, configPath)
	}
	targetMap := map[string]string{"workers": "cloudflare-workers", "pages": "cloudflare-pages", "cloudflare-workers": "cloudflare-workers", "cloudflare-pages": "cloudflare-pages"}
	t, ok := targetMap[*target]
	if !ok {
		return errors.New("--target must be workers or pages")
	}
	if *environment != "production" && *environment != "preview" {
		return errors.New("--env must be production or preview")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	body := map[string]string{"target": t, "environment": *environment, "branch": *branch}
	if *commit != "" {
		body["commit_sha"] = *commit
	}
	var dep struct {
		ID         string `json:"id"`
		JobID      string `json:"job_id"`
		Status     string `json:"status"`
		PreviewURL string `json:"preview_url"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/projects/"+*project+"/deployments", cfg.Token, body, &dep); err != nil {
		return err
	}
	if !*asJSON {
		fmt.Fprintf(env.Stdout, "Deployment:  %s\nJob:         %s\nStatus:      %s\nPreview URL: %s\n", dep.ID, orDash(dep.JobID), dep.Status, dep.PreviewURL)
	}
	finalStatus := dep.Status
	if *wait && dep.JobID != "" {
		deadline := time.Now().Add(*timeout)
		last := ""
		for {
			var job struct {
				Status   string `json:"status"`
				Attempts int    `json:"attempts"`
			}
			if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/jobs/"+dep.JobID, cfg.Token, nil, &job); err != nil {
				return err
			}
			if job.Status != last && !*asJSON {
				fmt.Fprintf(env.Stdout, "  job %s: %s (attempt %d)\n", dep.JobID, job.Status, job.Attempts)
				last = job.Status
			}
			if job.Status == "completed" || job.Status == "failed" {
				finalStatus = job.Status
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("timed out waiting for job %s (last status %s)", dep.JobID, job.Status)
			}
			time.Sleep(500 * time.Millisecond)
		}
		var deps struct {
			Deployments []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"deployments"`
		}
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+*project+"/deployments", cfg.Token, nil, &deps); err == nil {
			for _, d := range deps.Deployments {
				if d.ID == dep.ID && !*asJSON {
					fmt.Fprintf(env.Stdout, "Deployment status: %s\n", d.Status)
				}
			}
		}
	}
	if *asJSON {
		printJSON(env.Stdout, map[string]any{"deployment_id": dep.ID, "job_id": dep.JobID, "status": finalStatus, "preview_url": dep.PreviewURL})
	}
	if finalStatus == "failed" {
		return errors.New("deployment job failed")
	}
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
