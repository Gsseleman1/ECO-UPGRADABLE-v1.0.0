package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	commandHelp["cloudflare"] = "popdeploy cloudflare - Inspect and verify Cloudflare adapter readiness\n\nUSAGE\n  popdeploy cloudflare status [--json]   Show credential-safe R2 & Workers/Pages adapter status\n  popdeploy cloudflare verify [--json]   Run safe adapter & token verification (admin+)\n"
}

func packDirectoryToTarGz(dir string) ([]byte, string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	if _, err := os.Stat(filepath.Join(absDir, "eco.json")); err != nil {
		return nil, "", fmt.Errorf("directory %s does not contain eco.json", dir)
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	skipDirs := map[string]bool{".git": true, "node_modules": true, ".next": true, "dist": true, ".turbo": true}
	err = filepath.WalkDir(absDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != absDir && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absDir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Name:    filepath.ToSlash(rel),
			Mode:    0o644,
			Size:    int64(len(data)),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		_ = tw.Close()
		_ = gw.Close()
		return nil, "", err
	}
	if err := tw.Close(); err != nil {
		return nil, "", err
	}
	if err := gw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), filepath.Base(absDir) + ".tar.gz", nil
}

func deployBundle(project, bundlePath, environment, branch, commit string, wait bool, timeout time.Duration, asJSON bool, env Env, configPath string) error {
	if environment != "production" && environment != "preview" {
		return errors.New("--env must be production or preview")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	info, err := os.Stat(bundlePath)
	if err != nil {
		return fmt.Errorf("cannot read bundle path %q: %w", bundlePath, err)
	}
	var payload []byte
	var filename string
	if info.IsDir() {
		payload, filename, err = packDirectoryToTarGz(bundlePath)
		if err != nil {
			return err
		}
	} else {
		payload, err = os.ReadFile(bundlePath)
		if err != nil {
			return err
		}
		filename = filepath.Base(bundlePath)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("bundle", filename)
	if err != nil {
		return err
	}
	if _, err := fw.Write(payload); err != nil {
		return err
	}
	_ = mw.WriteField("environment", environment)
	_ = mw.WriteField("git_branch", branch)
	if commit != "" {
		_ = mw.WriteField("git_sha", commit)
	}
	if err := mw.Close(); err != nil {
		return err
	}

	reqURL := strings.TrimRight(cfg.APIURL, "/") + "/api/v1/projects/" + project + "/deployments/bundle"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, reqURL, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var apiErr struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(respBytes, &apiErr) == nil && apiErr.Error.Message != "" {
			return fmt.Errorf("%s (%d): %s", apiErr.Error.Code, resp.StatusCode, apiErr.Error.Message)
		}
		return fmt.Errorf("bundle deploy failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var out struct {
		ID           string         `json:"id"`
		JobID        string         `json:"job_id"`
		Status       string         `json:"status"`
		Target       string         `json:"target"`
		PreviewURL   string         `json:"preview_url"`
		BundleID     string         `json:"bundle_id"`
		BundleSHA256 string         `json:"bundle_sha256"`
		ManifestJSON map[string]any `json:"manifest_json"`
		Warnings     []string       `json:"warnings"`
		Bundle       struct {
			Filename  string `json:"filename"`
			SizeBytes int64  `json:"size_bytes"`
		} `json:"bundle"`
	}
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return err
	}

	if !asJSON {
		name, _ := out.ManifestJSON["name"].(string)
		entry, _ := out.ManifestJSON["entry"].(string)
		region, _ := out.ManifestJSON["region"].(string)
		fmt.Fprintf(env.Stdout, "Deployment:  %s\n", out.ID)
		fmt.Fprintf(env.Stdout, "Bundle:      %s (%s, %d bytes)\n", out.BundleID, out.Bundle.Filename, out.Bundle.SizeBytes)
		fmt.Fprintf(env.Stdout, "SHA-256:     %s\n", out.BundleSHA256)
		fmt.Fprintf(env.Stdout, "Manifest:    name=%s target=%s entry=%s region=%s\n", orDash(name), out.Target, orDash(entry), orDash(region))
		fmt.Fprintf(env.Stdout, "Job:         %s\nStatus:      %s\nPreview URL: %s\n", orDash(out.JobID), out.Status, out.PreviewURL)
		for _, w := range out.Warnings {
			fmt.Fprintf(env.Stdout, "  warning: %s\n", w)
		}
	}

	finalStatus := out.Status
	if wait && out.JobID != "" {
		deadline := time.Now().Add(timeout)
		last := ""
		for {
			var job struct {
				Status   string `json:"status"`
				Attempts int    `json:"attempts"`
			}
			if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/jobs/"+out.JobID, cfg.Token, nil, &job); err != nil {
				return err
			}
			if job.Status != last && !asJSON {
				fmt.Fprintf(env.Stdout, "  job %s: %s (attempt %d)\n", out.JobID, job.Status, job.Attempts)
				last = job.Status
			}
			if job.Status == "completed" || job.Status == "failed" {
				finalStatus = job.Status
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("timed out waiting for job %s (last status: %s)", out.JobID, job.Status)
			}
			time.Sleep(250 * time.Millisecond)
		}
	}

	if asJSON {
		printJSON(env.Stdout, map[string]any{
			"id": out.ID, "job_id": out.JobID, "status": finalStatus, "target": out.Target,
			"preview_url": out.PreviewURL, "bundle_id": out.BundleID, "bundle_sha256": out.BundleSHA256,
			"manifest_json": out.ManifestJSON, "warnings": out.Warnings,
		})
		return nil
	}
	if finalStatus == "failed" {
		return fmt.Errorf("bundle deployment job %s failed", out.JobID)
	}
	return nil
}

func cmdCloudflare(args []string, env Env, configPath string) error {
	if len(args) == 0 {
		fmt.Fprint(env.Stdout, commandHelp["cloudflare"])
		return nil
	}
	sub := args[0]
	fs := newFlagSet("cloudflare "+sub, env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}

	switch sub {
	case "status":
		var rep struct {
			Status             string   `json:"status"`
			R2Mode             string   `json:"r2_mode"`
			DeployMode         string   `json:"deploy_mode"`
			Configured         bool     `json:"configured"`
			AccountIDMasked    string   `json:"account_id_masked"`
			APITokenConfigured bool     `json:"api_token_configured"`
			R2S3KeysConfigured bool     `json:"r2_s3_keys_configured"`
			MissingEnvVars     []string `json:"missing_env_vars"`
			Checks             []struct {
				Name    string `json:"name"`
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"checks"`
		}
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/system/cloudflare/status", cfg.Token, nil, &rep); err != nil {
			return err
		}
		if *asJSON {
			printJSON(env.Stdout, rep)
			return nil
		}
		fmt.Fprintf(env.Stdout, "Status:         %s\nR2 Mode:        %s\nDeploy Mode:    %s\nAccount ID:     %s\nConfigured:     %v\n",
			rep.Status, rep.R2Mode, rep.DeployMode, orDash(rep.AccountIDMasked), rep.Configured)
		if len(rep.MissingEnvVars) > 0 {
			fmt.Fprintf(env.Stdout, "Missing Env:    %s\n", strings.Join(rep.MissingEnvVars, ", "))
		}
		for _, c := range rep.Checks {
			fmt.Fprintf(env.Stdout, "  [%s] %s: %s\n", strings.ToUpper(c.Status), c.Name, c.Message)
		}
		return nil

	case "verify":
		var rep struct {
			Status         string   `json:"status"`
			R2Mode         string   `json:"r2_mode"`
			DeployMode     string   `json:"deploy_mode"`
			Verified       bool     `json:"verified"`
			TokenStatus    string   `json:"token_status"`
			TokenID        string   `json:"token_id"`
			ErrorCode      string   `json:"error_code"`
			MissingEnvVars []string `json:"missing_env_vars"`
			Checks         []struct {
				Name    string `json:"name"`
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"checks"`
		}
		if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/system/cloudflare/verify", cfg.Token, nil, &rep); err != nil {
			return err
		}
		if *asJSON {
			printJSON(env.Stdout, rep)
			return nil
		}
		fmt.Fprintf(env.Stdout, "Verified:       %v\nStatus:         %s\nToken Status:   %s\nR2 Mode:        %s\nDeploy Mode:    %s\n",
			rep.Verified, rep.Status, rep.TokenStatus, rep.R2Mode, rep.DeployMode)
		if rep.TokenID != "" {
			fmt.Fprintf(env.Stdout, "Token ID:       %s\n", rep.TokenID)
		}
		for _, c := range rep.Checks {
			fmt.Fprintf(env.Stdout, "  [%s] %s: %s\n", strings.ToUpper(c.Status), c.Name, c.Message)
		}
		if !rep.Verified {
			return fmt.Errorf("cloudflare verification failed (%s)", orDash(rep.ErrorCode))
		}
		return nil

	default:
		return fmt.Errorf("unknown cloudflare subcommand %q (use status or verify)", sub)
	}
}
