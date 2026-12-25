package builds_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/builds"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestDetectFramework(t *testing.T) {
	cases := []struct {
		name      string
		files     map[string]string
		wantFW    string
		wantOut   string
		wantBuild string
	}{
		{
			name: "nextjs",
			files: map[string]string{
				"package.json":    `{"name":"web","dependencies":{"next":"15.0.0"}}`,
				"next.config.mjs": `export default {};`,
			},
			wantFW:    "nextjs",
			wantOut:   ".next",
			wantBuild: "npm run build",
		},
		{
			name: "vite",
			files: map[string]string{
				"package.json":   `{"name":"spa","devDependencies":{"vite":"6.0.0"}}`,
				"vite.config.ts": `export default {};`,
			},
			wantFW:    "vite",
			wantOut:   "dist",
			wantBuild: "npm run build",
		},
		{
			name: "astro",
			files: map[string]string{
				"package.json":     `{"name":"docs","dependencies":{"astro":"5.0.0"}}`,
				"astro.config.mjs": `export default {};`,
			},
			wantFW:    "astro",
			wantOut:   "dist",
			wantBuild: "npm run build",
		},
		{
			name: "hono",
			files: map[string]string{
				"package.json": `{"name":"api","dependencies":{"hono":"4.0.0"},"scripts":{"build":"echo ok"}}`,
				"src/index.js": `export default { fetch() { return new Response("ok"); } };`,
			},
			wantFW:    "hono",
			wantOut:   "dist",
			wantBuild: "npm run build",
		},
		{
			name: "cloudflare-worker",
			files: map[string]string{
				"wrangler.toml": `name = "my-worker"
main = "src/worker.js"
`,
				"src/worker.js": `export default { fetch() { return new Response("hi"); } };`,
			},
			wantFW:    "cloudflare-worker",
			wantOut:   "dist",
			wantBuild: "",
		},
		{
			name: "static",
			files: map[string]string{
				"index.html": `<!doctype html><h1>Hello Static</h1>`,
			},
			wantFW:    "static",
			wantOut:   ".",
			wantBuild: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, body := range tc.files {
				full := filepath.Join(dir, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := builds.DetectFramework(dir)
			if got.Framework != tc.wantFW {
				t.Fatalf("framework = %q, want %q (reason=%s)", got.Framework, tc.wantFW, got.Reason)
			}
			if got.OutputDirectory != tc.wantOut {
				t.Fatalf("output_directory = %q, want %q", got.OutputDirectory, tc.wantOut)
			}
			if got.BuildCommand != tc.wantBuild {
				t.Fatalf("build_command = %q, want %q", got.BuildCommand, tc.wantBuild)
			}
		})
	}
}

func initLocalGitRepo(t *testing.T, branch string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=PopDeploy Test",
			"GIT_AUTHOR_EMAIL=test@popdeploy.dev",
			"GIT_COMMITTER_NAME=PopDeploy Test",
			"GIT_COMMITTER_EMAIL=test@popdeploy.dev",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", branch)
	runGit("add", ".")
	runGit("commit", "-m", "initial fixture commit")
	return "file://" + dir
}

func waitForBuildDone(t *testing.T, st store.Store, buildID string) domain.BuildRun {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		run, err := st.GetBuildRun(context.Background(), buildID)
		if err == nil && (run.Status == "succeeded" || run.Status == "failed" || run.Status == "cancelled") {
			return run
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for build %s to finish", buildID)
	return domain.BuildRun{}
}

func TestRunner_GitFixtureBuildDeployAndPRComment(t *testing.T) {
	var gotCommentPath string
	var gotCommentBody string
	ghServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCommentPath = r.URL.Path
		var payload struct {
			Body string `json:"body"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		gotCommentBody = payload.Body
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"html_url":"https://github.com/popdeploy/demo/pull/42#issuecomment-999"}`))
	}))
	defer ghServer.Close()

	st := store.NewMemoryStore()
	proj, err := st.GetProject(context.Background(), "prj_edge_01")
	if err != nil {
		t.Fatal(err)
	}
	// Connect a GitHub repo so PR commenter knows owner/repo even when cloning a local fixture
	_, _ = st.UpsertGitConnection(context.Background(), domain.GitConnection{
		ProjectID: proj.ID, OrgID: proj.OrgID, Provider: "github",
		RepoOwner: "popdeploy", RepoName: "demo", DefaultBranch: "main", ProductionBranch: "main",
	})
	_, _ = st.UpsertBuildConfig(context.Background(), domain.ProjectBuildConfig{
		ProjectID:         proj.ID,
		Framework:         "auto",
		InstallCommand:    "",
		BuildCommand:      "mkdir -p dist && echo '<h1>Built PR 42</h1>' > dist/index.html && echo BUILD_OK_MARKER",
		OutputDirectory:   "dist",
		AutoDetect:        false,
		PRCommentsEnabled: true,
	})

	repoURL := initLocalGitRepo(t, "feat-pr-42", map[string]string{
		"index.html": `<h1>Source</h1>`,
	})

	runner := &builds.Runner{
		Store:                     st,
		Broker:                    builds.NewBuildLogBroker(),
		Obs:                       observability.NewHub(),
		Adapter:                   deployments.NewDeployAdapterWithSubdomain("stub", "", "", "popdeployhq"),
		WorkersSubdomain:          "popdeployhq",
		GitHubToken:               "ghp_test_token",
		GitHubAPIBaseURL:          ghServer.URL,
		AllowPrivateNetworkProbes: true,
		AllowLocalRepoFixtures:    true,
		BuildTimeout:              30 * time.Second,
	}
	runner.Start(context.Background())
	defer runner.Stop()

	run, err := runner.Trigger(context.Background(), builds.TriggerRequest{
		Project:       proj,
		ActorID:       "usr_dev_03",
		ActorEmail:    "dev@acmecloud.dev",
		RepoURL:       repoURL,
		Branch:        "feat-pr-42",
		PRNumber:      42,
		TriggerSource: "github_pr",
	})
	if err != nil {
		t.Fatalf("Trigger failed: %v", err)
	}

	done := waitForBuildDone(t, st, run.ID)
	if done.Status != "succeeded" {
		logs, _ := st.ListBuildLogs(context.Background(), run.ID, 200)
		t.Fatalf("build status = %q (err=%q), logs=%+v", done.Status, done.ErrorMessage, logs)
	}
	if !strings.Contains(done.PreviewURL, "-pr-42.") || !strings.Contains(done.PreviewURL, "workers.dev") {
		t.Fatalf("unexpected PR preview_url: %q", done.PreviewURL)
	}
	if done.DeploymentID == "" {
		t.Fatalf("expected linked deployment_id")
	}
	if gotCommentPath != "/repos/popdeploy/demo/issues/42/comments" {
		t.Fatalf("PR comment path = %q", gotCommentPath)
	}
	if !strings.Contains(gotCommentBody, done.PreviewURL) {
		t.Fatalf("PR comment body missing preview URL: %q", gotCommentBody)
	}
	if done.PRCommentURL != "https://github.com/popdeploy/demo/pull/42#issuecomment-999" {
		t.Fatalf("unexpected pr_comment_url: %q", done.PRCommentURL)
	}
	logs, err := st.ListBuildLogs(context.Background(), run.ID, 200)
	if err != nil || len(logs) == 0 {
		t.Fatalf("expected persisted build logs, got err=%v count=%d", err, len(logs))
	}
	foundMarker := false
	for _, l := range logs {
		if strings.Contains(l.Line, "BUILD_OK_MARKER") {
			foundMarker = true
		}
	}
	if !foundMarker {
		t.Fatalf("expected BUILD_OK_MARKER in streamed build logs")
	}
}

func TestRunner_ScrubbedEnvironment(t *testing.T) {
	t.Setenv("JWT_SECRET", "super-secret-jwt-999")
	t.Setenv("DATABASE_URL", "postgres://secret:pass@db/prod")
	t.Setenv("CLOUDFLARE_API_TOKEN", "cf-secret-token-777")
	t.Setenv("ECO_ENCRYPTION_KEY", "enc-secret-key-888")

	st := store.NewMemoryStore()
	proj, _ := st.GetProject(context.Background(), "prj_edge_01")
	_, _ = st.UpsertBuildConfig(context.Background(), domain.ProjectBuildConfig{
		ProjectID:       proj.ID,
		Framework:       "static",
		InstallCommand:  "",
		BuildCommand:    "env",
		OutputDirectory: ".",
		AutoDetect:      false,
	})

	runner := &builds.Runner{
		Store:        st,
		Broker:       builds.NewBuildLogBroker(),
		BuildTimeout: 15 * time.Second,
	}
	runner.Start(context.Background())
	defer runner.Stop()

	run, err := runner.Trigger(context.Background(), builds.TriggerRequest{
		Project: proj,
		ActorID: "usr_dev_03",
		Branch:  "main",
	})
	if err != nil {
		t.Fatal(err)
	}
	done := waitForBuildDone(t, st, run.ID)
	if done.Status != "succeeded" {
		t.Fatalf("expected succeeded, got %q (%s)", done.Status, done.ErrorMessage)
	}
	logs, _ := st.ListBuildLogs(context.Background(), run.ID, 500)
	var all strings.Builder
	for _, l := range logs {
		all.WriteString(l.Line)
		all.WriteByte('\n')
	}
	dump := all.String()
	for _, secret := range []string{"JWT_SECRET", "super-secret-jwt-999", "DATABASE_URL", "postgres://secret", "CLOUDFLARE_API_TOKEN", "cf-secret-token-777", "ECO_ENCRYPTION_KEY", "enc-secret-key-888"} {
		if strings.Contains(dump, secret) {
			t.Fatalf("control-plane secret %q leaked into build environment!", secret)
		}
	}
	if !strings.Contains(dump, "CI=true") {
		t.Fatalf("expected CI=true in scrubbed build env")
	}
}

func TestRunner_RejectsPathTraversalAndUnsafeInputs(t *testing.T) {
	if _, err := builds.ValidateRootDirectory("../etc"); !errors.Is(err, builds.ErrInvalidBuildInput) {
		t.Fatalf("expected ErrInvalidBuildInput for ../etc, got %v", err)
	}
	if _, err := builds.ValidateRootDirectory("/etc/passwd"); !errors.Is(err, builds.ErrInvalidBuildInput) {
		t.Fatalf("expected ErrInvalidBuildInput for /etc/passwd, got %v", err)
	}
	if _, err := builds.ValidateBranch("--upload-pack=evil"); !errors.Is(err, builds.ErrInvalidBuildInput) {
		t.Fatalf("expected ErrInvalidBuildInput for flag injection branch, got %v", err)
	}
	if _, err := builds.ValidateBranch("main; rm -rf /"); !errors.Is(err, builds.ErrInvalidBuildInput) {
		t.Fatalf("expected ErrInvalidBuildInput for shell metacharacters in branch, got %v", err)
	}

	st := store.NewMemoryStore()
	proj, _ := st.GetProject(context.Background(), "prj_edge_01")
	runner := &builds.Runner{
		Store:                  st,
		AllowLocalRepoFixtures: false,
	}
	if _, err := runner.Trigger(context.Background(), builds.TriggerRequest{
		Project: proj,
		RepoURL: "file:///tmp/some-repo",
		Branch:  "main",
	}); !errors.Is(err, builds.ErrInvalidBuildInput) {
		t.Fatalf("expected file:// repo to be rejected when AllowLocalRepoFixtures=false, got %v", err)
	}
}

// captureDeployAdapter records the Worker bundle bytes uploaded by the build runner.
type captureDeployAdapter struct {
	inner   deployments.DeployAdapter
	mu      sync.Mutex
	bundles [][]byte
}

func (c *captureDeployAdapter) Mode() string { return c.inner.Mode() }
func (c *captureDeployAdapter) Deploy(ctx context.Context, req deployments.DeployRequest) (deployments.DeployResult, error) {
	c.mu.Lock()
	c.bundles = append(c.bundles, append([]byte(nil), req.BundleBytes...))
	c.mu.Unlock()
	return c.inner.Deploy(ctx, req)
}
func (c *captureDeployAdapter) GetDeploymentStatus(ctx context.Context, externalID string) (deployments.DeployStatus, error) {
	return c.inner.GetDeploymentStatus(ctx, externalID)
}
func (c *captureDeployAdapter) Rollback(ctx context.Context, req deployments.RollbackRequest) (deployments.DeployResult, error) {
	return c.inner.Rollback(ctx, req)
}

// TestUpgrade27_RunnerPropagatesAPIPublicURLIntoEdgeRouter verifies builds embed the configured
// API_PUBLIC_URL as the Edge Router Worker's FLAGS_API_BASE (instead of hard-coding api.popdeploy.dev).
func TestUpgrade27_RunnerPropagatesAPIPublicURLIntoEdgeRouter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		apiURL  string
		wantURL string
	}{
		{"custom staging URL", "https://api.staging.example.test/", "https://api.staging.example.test"},
		{"default production URL", "", "https://api.popdeploy.dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := store.NewMemoryStore()
			proj, err := st.GetProject(context.Background(), "prj_edge_01")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = st.UpsertBuildConfig(context.Background(), domain.ProjectBuildConfig{
				ProjectID:       proj.ID,
				Framework:       "auto",
				BuildCommand:    "mkdir -p dist && echo '<h1>Upgrade 27</h1>' > dist/index.html",
				OutputDirectory: "dist",
				AutoDetect:      false,
			})
			repoURL := initLocalGitRepo(t, "main", map[string]string{"index.html": "<h1>Source</h1>"})
			cap := &captureDeployAdapter{inner: deployments.NewDeployAdapterWithSubdomain("stub", "", "", "popdeployhq")}
			runner := &builds.Runner{
				Store:                     st,
				Broker:                    builds.NewBuildLogBroker(),
				Obs:                       observability.NewHub(),
				Adapter:                   cap,
				WorkersSubdomain:          "popdeployhq",
				APIPublicURL:              tc.apiURL,
				AllowPrivateNetworkProbes: true,
				AllowLocalRepoFixtures:    true,
				BuildTimeout:              30 * time.Second,
			}
			runner.Start(context.Background())
			defer runner.Stop()
			run, err := runner.Trigger(context.Background(), builds.TriggerRequest{
				Project: proj, ActorID: "usr_dev_03", ActorEmail: "dev@acmecloud.dev",
				RepoURL: repoURL, Branch: "main", TriggerSource: "manual",
			})
			if err != nil {
				t.Fatalf("Trigger failed: %v", err)
			}
			done := waitForBuildDone(t, st, run.ID)
			if done.Status != "succeeded" {
				logs, _ := st.ListBuildLogs(context.Background(), run.ID, 200)
				t.Fatalf("build status = %q (err=%q), logs=%+v", done.Status, done.ErrorMessage, logs)
			}
			cap.mu.Lock()
			defer cap.mu.Unlock()
			if len(cap.bundles) == 0 {
				t.Fatalf("no deployment captured")
			}
			script := string(cap.bundles[len(cap.bundles)-1])
			want := `const FLAGS_API_BASE = "` + tc.wantURL + `";`
			if !strings.Contains(script, want) {
				t.Fatalf("generated worker missing %s", want)
			}
			if tc.apiURL != "" && strings.Contains(script, `const FLAGS_API_BASE = "https://api.popdeploy.dev"`) {
				t.Fatalf("custom APIPublicURL build still points at api.popdeploy.dev")
			}
			if !strings.Contains(script, "Edge Asset CDN Router Worker") {
				t.Fatalf("expected Edge Asset CDN router bundle, got %d bytes", len(script))
			}
		})
	}
}
