package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// exitError carries a specific process exit code.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// cmdDB handles: popdeploy db create ...
func cmdDB(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("usage: popdeploy db create --project <projectId> --name <name> [--region <region>] [--tier nano|micro|small|medium] [--pooling=true] [--wait] [--json]")
	}
	fs := newFlagSet("db create", env)
	project := fs.String("project", "", "project ID")
	name := fs.String("name", "", "database name")
	region := fs.String("region", "", "region (default iad-us-east)")
	tier := fs.String("tier", "micro", "nano|micro|small|medium")
	pooling := fs.Bool("pooling", true, "enable connection pooling")
	wait := fs.Bool("wait", false, "poll the provisioning job until it completes or fails")
	timeout := fs.Duration("timeout", 2*time.Minute, "maximum time to wait with --wait")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *project == "" || *name == "" {
		return errors.New("db create requires --project <projectId> and --name <name>")
	}
	switch *tier {
	case "nano", "micro", "small", "medium":
	default:
		return errors.New("--tier must be nano, micro, small, or medium")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	body := map[string]any{"name": *name, "tier": *tier, "pooling_enabled": *pooling}
	if *region != "" {
		body["region"] = *region
	}
	var db struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		Tier      string `json:"tier"`
		Region    string `json:"region"`
		Version   string `json:"version"`
		JobID     string `json:"job_id"`
		MaskedURI string `json:"masked_uri"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/projects/"+*project+"/databases", cfg.Token, body, &db); err != nil {
		return err
	}
	if !*asJSON {
		fmt.Fprintf(env.Stdout, "Database:  %s (%s)\nStatus:    %s\nTier:      %s\nRegion:    %s\nJob:       %s\n", db.ID, db.Name, db.Status, db.Tier, db.Region, orDash(db.JobID))
	}
	final := db.Status
	if *wait && db.JobID != "" {
		jobStatus, err := waitForJob(cfg, db.JobID, *timeout, env, *asJSON)
		if err != nil {
			return err
		}
		var cur struct {
			Status string `json:"status"`
		}
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+*project+"/databases/"+db.ID, cfg.Token, nil, &cur); err == nil {
			final = cur.Status
			if !*asJSON {
				fmt.Fprintf(env.Stdout, "Database status: %s\n", cur.Status)
			}
		}
		if jobStatus == "failed" {
			if *asJSON {
				printJSON(env.Stdout, map[string]any{"database_id": db.ID, "name": db.Name, "status": final, "job_id": db.JobID, "job_status": jobStatus})
			}
			return errors.New("database provisioning job failed")
		}
	}
	if *asJSON {
		printJSON(env.Stdout, map[string]any{"database_id": db.ID, "name": db.Name, "status": final, "tier": db.Tier, "region": db.Region, "job_id": db.JobID, "masked_uri": db.MaskedURI})
	}
	return nil
}

func waitForJob(cfg Config, jobID string, timeout time.Duration, env Env, quiet bool) (string, error) {
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		var job struct {
			Status   string `json:"status"`
			Attempts int    `json:"attempts"`
		}
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/jobs/"+jobID, cfg.Token, nil, &job); err != nil {
			return "", err
		}
		if job.Status != last && !quiet {
			fmt.Fprintf(env.Stdout, "  job %s: %s (attempt %d)\n", jobID, job.Status, job.Attempts)
			last = job.Status
		}
		if job.Status == "completed" || job.Status == "failed" {
			return job.Status, nil
		}
		if time.Now().After(deadline) {
			return job.Status, fmt.Errorf("timed out waiting for job %s (last status %s)", jobID, job.Status)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// cmdStorage handles: popdeploy storage bucket create ...
func cmdStorage(args []string, env Env, configPath string) error {
	if len(args) < 2 || args[0] != "bucket" || args[1] != "create" {
		return errors.New("usage: popdeploy storage bucket create --project <projectId> --name <name> [--jurisdiction auto|eu|fedramp] [--public=false] [--json]")
	}
	fs := newFlagSet("storage bucket create", env)
	project := fs.String("project", "", "project ID")
	name := fs.String("name", "", "bucket name")
	jurisdiction := fs.String("jurisdiction", "auto", "auto|eu|fedramp")
	public := fs.Bool("public", false, "enable public (r2.dev) access")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if *project == "" || *name == "" {
		return errors.New("storage bucket create requires --project <projectId> and --name <name>")
	}
	switch *jurisdiction {
	case "auto", "eu", "fedramp":
	default:
		return errors.New("--jurisdiction must be auto, eu, or fedramp")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var b struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Jurisdiction string `json:"jurisdiction"`
		PublicAccess bool   `json:"public_access"`
	}
	body := map[string]any{"name": *name, "jurisdiction": *jurisdiction, "public_access": *public}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/projects/"+*project+"/storage/buckets", cfg.Token, body, &b); err != nil {
		return err
	}
	endpoint := "https://" + b.Name + ".r2.cloudflarestorage.com"
	if b.Jurisdiction != "" && b.Jurisdiction != "auto" {
		endpoint = "https://" + b.Name + "." + b.Jurisdiction + ".r2.cloudflarestorage.com"
	}
	if *asJSON {
		printJSON(env.Stdout, map[string]any{"bucket_id": b.ID, "name": b.Name, "jurisdiction": b.Jurisdiction, "public_access": b.PublicAccess, "endpoint": endpoint})
		return nil
	}
	fmt.Fprintf(env.Stdout, "Bucket:       %s\nName:         %s\nJurisdiction: %s\nPublic:       %t\nEndpoint:     %s\n", b.ID, b.Name, b.Jurisdiction, b.PublicAccess, endpoint)
	return nil
}

type preflightCheck struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Severity    string `json:"severity"`
	Detail      string `json:"detail"`
	DurationMs  int64  `json:"duration_ms"`
	Remediation string `json:"remediation"`
}

// cmdUpgrade handles: popdeploy upgrade preflight ...
func cmdUpgrade(args []string, env Env, configPath string) error {
	if len(args) == 0 || args[0] != "preflight" {
		return errors.New("usage: popdeploy upgrade preflight --project <projectId> --target <version> [--json]")
	}
	fs := newFlagSet("upgrade preflight", env)
	project := fs.String("project", "", "project ID")
	target := fs.String("target", "", "target platform version")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *project == "" || *target == "" {
		return errors.New("upgrade preflight requires --project <projectId> and --target <version>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		ProjectID      string           `json:"project_id"`
		CurrentVersion string           `json:"current_version"`
		TargetVersion  string           `json:"target_version"`
		Compatible     bool             `json:"compatible"`
		Checks         []preflightCheck `json:"checks"`
	}
	if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/projects/"+*project+"/upgrades/preflight", cfg.Token, map[string]string{"target_version": *target}, &res); err != nil {
		return err
	}
	blockers := 0
	warnings := 0
	for _, c := range res.Checks {
		if c.Status == "failed" && c.Severity == "blocker" || c.Status == "failed" && c.Severity == "" {
			blockers++
		} else if c.Status == "failed" || c.Status == "warning" {
			warnings++
		}
	}
	if *asJSON {
		printJSON(env.Stdout, res)
	} else {
		fmt.Fprintf(env.Stdout, "Upgrade preflight for %s: %s -> %s\n\n", res.ProjectID, res.CurrentVersion, res.TargetVersion)
		for _, c := range res.Checks {
			tag := "[PASS]"
			switch c.Status {
			case "warning":
				tag = "[WARN]"
			case "failed":
				tag = "[FAIL]"
			}
			fmt.Fprintf(env.Stdout, "%s %-32s severity=%-8s %5dms  %s\n", tag, c.Name, c.Severity, c.DurationMs, c.Detail)
			if c.Remediation != "" && c.Status != "passed" {
				fmt.Fprintf(env.Stdout, "       remediation: %s\n", c.Remediation)
			}
		}
		verdict := "COMPATIBLE"
		if !res.Compatible {
			verdict = "BLOCKED"
		}
		fmt.Fprintf(env.Stdout, "\nResult: %s (%d checks, %d blocking, %d warnings)\n", verdict, len(res.Checks), blockers, warnings)
	}
	if !res.Compatible || blockers > 0 {
		return &exitError{code: 3, msg: "preflight failed: upgrade to " + strings.TrimSpace(*target) + " is blocked"}
	}
	return nil
}
