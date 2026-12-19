package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestBatch7GitBackupsTokensCLI(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.APIRateLimit = 0
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	defer ts.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(append([]string{"--config", cfgPath, "--no-color"}, args...), Env{
			Stdin:  strings.NewReader(""),
			Stdout: &out,
			Stderr: &errBuf,
			Getenv: func(string) string { return "" },
		})
		return code, out.String(), errBuf.String()
	}

	if code, _, errOut := run("login", "--email", "gidion@acmecloud.dev", "--api", ts.URL); code != 0 {
		t.Fatalf("login failed: %d %s", code, errOut)
	}

	// 1. git status before connect
	code, out, errOut := run("git", "status", "--project", "prj_edge_01")
	if code != 0 || !strings.Contains(out, "not connected") {
		t.Fatalf("git status before connect: code=%d out=%q err=%q", code, out, errOut)
	}

	// Connect git repo via API using saved token
	savedCfg, _ := loadConfig(cfgPath)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/projects/prj_edge_01/git", strings.NewReader(`{"provider":"github","repo_owner":"acme","repo_name":"edge-api","default_branch":"main","auto_deploy":true,"pr_previews":true}`))
	req.Header.Set("Authorization", "Bearer "+savedCfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("connect git failed: %v %v", err, resp)
	}
	resp.Body.Close()

	code, out, errOut = run("git", "status", "--project", "prj_edge_01", "--json")
	if code != 0 {
		t.Fatalf("git status --json: code=%d err=%q", code, errOut)
	}
	var gitResp struct {
		Connected bool `json:"connected"`
	}
	if err := json.Unmarshal([]byte(out), &gitResp); err != nil || !gitResp.Connected {
		t.Fatalf("unexpected git status json: %q err=%v", out, err)
	}

	// 2. Create a DB backup via API and list via eco-cli db backups
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/databases/db_primary_01/backups", strings.NewReader(`{"label":"cli-snap"}`))
	req2.Header.Set("Authorization", "Bearer "+savedCfg.Token)
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != 201 {
		t.Fatalf("create backup failed: %v %v", err, resp2)
	}
	resp2.Body.Close()

	code, out, errOut = run("db", "backups", "--project", "prj_edge_01", "--db", "db_primary_01")
	if code != 0 || !strings.Contains(out, "cli-snap") {
		t.Fatalf("db backups: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. Create a PAT via API and list via eco-cli tokens list
	req3, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/tokens", strings.NewReader(`{"name":"ci-deploy-bot"}`))
	req3.Header.Set("Authorization", "Bearer "+savedCfg.Token)
	req3.Header.Set("Content-Type", "application/json")
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil || resp3.StatusCode != 201 {
		t.Fatalf("create token failed: %v %v", err, resp3)
	}
	resp3.Body.Close()

	code, out, errOut = run("tokens", "list")
	if code != 0 || !strings.Contains(out, "ci-deploy-bot") {
		t.Fatalf("tokens list: code=%d out=%q err=%q", code, out, errOut)
	}
}
