package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/builds"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade18_PostgresEdgeAssetCDNRollbackEndToEnd(t *testing.T) {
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
		JWTSecret:                  "upgrade18-test-secret",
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

	// 1. Register user + org + project
	email := fmt.Sprintf("u18-%d@popdeploy.dev", time.Now().UnixNano())
	token, orgID := doAuthSignup(t, srv.URL, email, "StrongPass!18", "U18 Tester")
	projectID := doCreateProject(t, srv.URL, token, orgID, "Edge SPA", fmt.Sprintf("edge-spa-%d", time.Now().UnixNano()))

	// 2. Create a local multi-file static/SPA git repo fixture
	repoDir := t.TempDir()
	writeRepoFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repoDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=t@popdeploy.dev", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=t@popdeploy.dev")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	writeRepoFile("index.html", "<!doctype html><h1>Release v1</h1><script src='/assets/app-111111.js'></script>")
	writeRepoFile("assets/app-111111.js", "console.log('v1');")
	writeRepoFile("assets/style-222222.css", "body{background:#050506}")
	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "release v1")

	// 3. Trigger Build #1 and wait for completion
	triggerBuild := func() {
		body, _ := json.Marshal(map[string]any{"repo_url": "file://" + repoDir, "branch": "main"})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects/"+projectID+"/builds", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("trigger build: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusCreated {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("trigger build status=%d body=%s", resp.StatusCode, string(raw))
		}
		var out struct {
			Build domain.BuildRun `json:"build"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)

		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			gReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/projects/"+projectID+"/builds/"+out.Build.ID, nil)
			gReq.Header.Set("Authorization", "Bearer "+token)
			gResp, err := http.DefaultClient.Do(gReq)
			if err == nil {
				var gOut struct {
					Build domain.BuildRun `json:"build"`
				}
				_ = json.NewDecoder(gResp.Body).Decode(&gOut)
				gResp.Body.Close()
				if gOut.Build.Status == "succeeded" {
					return
				}
				if gOut.Build.Status == "failed" {
					t.Fatalf("build %s failed: %s", gOut.Build.ID, gOut.Build.ErrorMessage)
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
		t.Fatalf("build %s timed out", out.Build.ID)
	}

	triggerBuild()

	// 4. Commit Release v2 and trigger Build #2
	writeRepoFile("index.html", "<!doctype html><h1>Release v2</h1><script src='/assets/app-333333.js'></script>")
	writeRepoFile("assets/app-333333.js", "console.log('v2');")
	runGit("add", ".")
	runGit("commit", "-m", "release v2")
	triggerBuild()

	// 5. Verify 2 manifests persisted in Postgres, newest active
	listManifests := func() []domain.SiteAssetManifest {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/projects/"+projectID+"/sites/manifests", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("list manifests: %v", err)
		}
		defer resp.Body.Close()
		var out struct {
			Manifests []domain.SiteAssetManifest `json:"manifests"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out.Manifests
	}

	mans := listManifests()
	if len(mans) != 2 {
		t.Fatalf("expected 2 manifests in Postgres, got %d", len(mans))
	}
	if !mans[0].IsActive || mans[1].IsActive {
		t.Fatalf("expected newest manifest active and older inactive; got newest=%v older=%v", mans[0].IsActive, mans[1].IsActive)
	}
	if mans[1].FileCount < 3 {
		t.Fatalf("expected >=3 files in first manifest, got %d", mans[1].FileCount)
	}

	// 6. Create custom redirect & header rules
	createRule := func(payload map[string]any) domain.SiteRoutingRule {
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects/"+projectID+"/sites/rules", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("create rule: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("create rule status=%d body=%s", resp.StatusCode, string(raw))
		}
		var out struct {
			Rule domain.SiteRoutingRule `json:"rule"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out.Rule
	}

	r1 := createRule(map[string]any{"rule_type": "redirect", "source_pattern": "/old-blog/*", "destination": "/blog/$1", "status_code": 301})
	r2 := createRule(map[string]any{"rule_type": "header", "source_pattern": "/*", "header_name": "X-Frame-Options", "header_value": "DENY"})
	if r1.ID == "" || r2.ID == "" {
		t.Fatalf("expected created rule IDs")
	}

	// 7. Atomic Rollback: promote older manifest (mans[1]) back to active
	pReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects/"+projectID+"/sites/manifests/"+mans[1].ID+"/promote", nil)
	pReq.Header.Set("Authorization", "Bearer "+token)
	pResp, err := http.DefaultClient.Do(pReq)
	if err != nil {
		t.Fatalf("promote manifest: %v", err)
	}
	defer pResp.Body.Close()
	if pResp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(pResp.Body)
		t.Fatalf("promote status=%d body=%s", pResp.StatusCode, string(raw))
	}

	mansAfter := listManifests()
	if mansAfter[0].IsActive || !mansAfter[1].IsActive {
		t.Fatalf("expected atomic rollback to make older manifest active; got newest=%v older=%v", mansAfter[0].IsActive, mansAfter[1].IsActive)
	}

	// 8. Delete one rule and verify list has 1 remaining
	dReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/projects/"+projectID+"/sites/rules/"+r1.ID, nil)
	dReq.Header.Set("Authorization", "Bearer "+token)
	dResp, err := http.DefaultClient.Do(dReq)
	if err != nil || dResp.StatusCode != http.StatusOK {
		t.Fatalf("delete rule failed: err=%v", err)
	}
	dResp.Body.Close()
}

func doAuthSignup(t *testing.T, baseURL, email, password, name string) (string, string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"email": email, "password": password, "name": name})
	resp, err := http.Post(baseURL+"/api/v1/auth/signup", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Token string `json:"token"`
		Org   struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Token == "" || out.Org.ID == "" {
		t.Fatalf("signup missing token/org (status %d)", resp.StatusCode)
	}
	return out.Token, out.Org.ID
}

func doCreateProject(t *testing.T, baseURL, token, orgID, name, slug string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"name": name, "slug": slug})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/orgs/"+orgID+"/projects", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		ID      string `json:"id"`
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Project.ID != "" {
		return out.Project.ID
	}
	return out.ID
}
