package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/builds"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade15_PostgresGitBuildPipelineEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	cfg := config.Config{
		JWTSecret:                  "upgrade15-test-secret",
		CloudflareWorkersSubdomain: "popdeployhq",
		RateLimitEnabled:           false,
		RateLimitEnabledSet:        true,
		AllowPrivateNetworkProbes:  true,
		AllowLocalRepoFixtures:     true,
		AuthAllowDemoLogin:         true,
		AuthAllowDemoLoginSet:      true,
	}
	obs := observability.NewHub()
	adapter := deployments.NewDeployAdapterWithSubdomain("stub", "", "", "popdeployhq")
	buildRunner := &builds.Runner{
		Store:                     pg,
		Broker:                    builds.NewBuildLogBroker(),
		Obs:                       obs,
		Adapter:                   adapter,
		WorkersSubdomain:          "popdeployhq",
		AllowPrivateNetworkProbes: true,
		AllowLocalRepoFixtures:    true,
		BuildTimeout:              30 * time.Second,
	}
	buildRunner.Start(ctx)
	defer buildRunner.Stop()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{
		Obs:           obs,
		DeployAdapter: adapter,
		BuildRunner:   buildRunner,
	}))
	defer srv.Close()

	// Create fresh user, org, and project in Postgres
	email := "upg15-" + store.NewID("u") + "@popdeploy.dev"
	signupBody, _ := json.Marshal(map[string]any{
		"email":    email,
		"password": "StrongPassword123!",
		"name":     "Upgrade15 Tester",
	})
	resp, err := http.Post(srv.URL+"/api/v1/auth/signup", "application/json", bytes.NewReader(signupBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("signup failed: err=%v status=%v", err, resp)
	}
	var authRes struct {
		Token string `json:"token"`
		Org   struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()
	token := authRes.Token
	orgID := authRes.Org.ID
	if token == "" || orgID == "" {
		t.Fatalf("missing token or orgID from signup: %+v", authRes)
	}

	authedReq := func(method, path string, body any) *http.Response {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		return res
	}

	// Create project
	projRes := authedReq(http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", map[string]any{
		"name":   "Upg15 Pipeline App",
		"slug":   "upg15-" + store.NewID("p")[2:],
		"region": "us-east",
	})
	var projOut struct {
		ID      string `json:"id"`
		Slug    string `json:"slug"`
		Project struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"project"`
	}
	_ = json.NewDecoder(projRes.Body).Decode(&projOut)
	projRes.Body.Close()
	projectID := projOut.ID
	if projectID == "" {
		projectID = projOut.Project.ID
	}
	if projectID == "" {
		t.Fatalf("failed to create project, status=%d", projRes.StatusCode)
	}

	// 1. Path traversal in build-config must return 400
	badCfgRes := authedReq(http.MethodPut, "/api/v1/projects/"+projectID+"/build-config", map[string]any{
		"framework":      "vite",
		"root_directory": "../etc",
	})
	badCfgRes.Body.Close()
	if badCfgRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for ../etc root_directory, got %d", badCfgRes.StatusCode)
	}

	// 2. Save valid build-config to Postgres and read back
	putCfgRes := authedReq(http.MethodPut, "/api/v1/projects/"+projectID+"/build-config", map[string]any{
		"framework":           "auto",
		"root_directory":      "",
		"install_command":     "",
		"build_command":       "mkdir -p dist && echo '<h1>PG Build OK</h1>' > dist/index.html && echo PG_BUILD_LINE_OK",
		"output_directory":    "dist",
		"auto_detect":         false,
		"pr_comments_enabled": true,
	})
	putCfgRes.Body.Close()
	if putCfgRes.StatusCode != http.StatusOK {
		t.Fatalf("PUT build-config status=%d", putCfgRes.StatusCode)
	}
	getCfgRes := authedReq(http.MethodGet, "/api/v1/projects/"+projectID+"/build-config", nil)
	var cfgPayload struct {
		Config struct {
			BuildCommand string `json:"build_command"`
		} `json:"config"`
	}
	_ = json.NewDecoder(getCfgRes.Body).Decode(&cfgPayload)
	getCfgRes.Body.Close()
	if !strings.Contains(cfgPayload.Config.BuildCommand, "PG_BUILD_LINE_OK") {
		t.Fatalf("persisted build_command mismatch: %q", cfgPayload.Config.BuildCommand)
	}

	// 3. Create real local git repo fixture
	repoDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(repoDir, "index.html"), []byte("<h1>Hello PG</h1>"), 0o644)
	for _, args := range [][]string{
		{"init", "-b", "pr-branch"},
		{"add", "."},
		{"commit", "-m", "pg fixture"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=t@popdeploy.dev",
			"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=t@popdeploy.dev",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	// 4. Trigger build via POST /builds
	trigRes := authedReq(http.MethodPost, "/api/v1/projects/"+projectID+"/builds", map[string]any{
		"repo_url":       "file://" + repoDir,
		"branch":         "pr-branch",
		"pr_number":      77,
		"trigger_source": "manual",
	})
	var trigOut struct {
		Build struct {
			ID string `json:"id"`
		} `json:"build"`
	}
	_ = json.NewDecoder(trigRes.Body).Decode(&trigOut)
	trigRes.Body.Close()
	if trigRes.StatusCode != http.StatusCreated || trigOut.Build.ID == "" {
		t.Fatalf("POST /builds failed: status=%d out=%+v", trigRes.StatusCode, trigOut)
	}
	buildID := trigOut.Build.ID

	// 5. Connect to live SSE stream via ?token= and read until event: done
	sseCtx, sseCancel := context.WithTimeout(ctx, 20*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/projects/"+projectID+"/builds/"+buildID+"/logs/stream?token="+token, nil)
	sseRes, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE stream request failed: %v", err)
	}
	defer sseRes.Body.Close()
	if sseRes.StatusCode != http.StatusOK {
		t.Fatalf("SSE stream status=%d", sseRes.StatusCode)
	}

	gotConnected := false
	gotBuildLine := false
	gotDone := false
	sc := bufio.NewScanner(sseRes.Body)
	for sc.Scan() {
		line := sc.Text()
		if line == "event: connected" {
			gotConnected = true
		}
		if strings.Contains(line, "PG_BUILD_LINE_OK") {
			gotBuildLine = true
		}
		if line == "event: done" {
			gotDone = true
			break
		}
	}
	if !gotConnected || !gotBuildLine || !gotDone {
		t.Fatalf("SSE incomplete: connected=%v buildLine=%v done=%v", gotConnected, gotBuildLine, gotDone)
	}

	// 6. Verify Postgres persistence for build_run, build_run_logs, and linked deployment
	getRes := authedReq(http.MethodGet, "/api/v1/projects/"+projectID+"/builds/"+buildID, nil)
	var getOut struct {
		Build struct {
			Status       string `json:"status"`
			DeploymentID string `json:"deployment_id"`
			PreviewURL   string `json:"preview_url"`
		} `json:"build"`
		Logs []struct {
			Seq  int    `json:"seq"`
			Step string `json:"step"`
			Line string `json:"line"`
		} `json:"logs"`
	}
	_ = json.NewDecoder(getRes.Body).Decode(&getOut)
	getRes.Body.Close()
	if getOut.Build.Status != "succeeded" {
		t.Fatalf("persisted build status = %q", getOut.Build.Status)
	}
	if !strings.Contains(getOut.Build.PreviewURL, "-pr-77.") {
		t.Fatalf("expected PR #77 preview URL, got %q", getOut.Build.PreviewURL)
	}
	if getOut.Build.DeploymentID == "" || len(getOut.Logs) < 3 {
		t.Fatalf("expected linked deployment & >=3 logs, got dep=%q logs=%d", getOut.Build.DeploymentID, len(getOut.Logs))
	}

	// Confirm linked deployment exists in Postgres
	deps, err := pg.ListDeployments(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	foundDep := false
	for _, d := range deps {
		if d.ID == getOut.Build.DeploymentID && d.PreviewURL == getOut.Build.PreviewURL {
			foundDep = true
		}
	}
	if !foundDep {
		t.Fatalf("linked deployment %s not found in Postgres deployments table", getOut.Build.DeploymentID)
	}
}
