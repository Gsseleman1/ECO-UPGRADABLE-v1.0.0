package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateRepoURLAndPaths(t *testing.T) {
	valid := []string{
		"https://github.com/popdeployhq-sudo/POPDEPLOY.git",
		"https://github.com/popdeployhq-sudo/POPDEPLOY",
		"http://localhost:3000/org/repo.git",
	}
	for _, u := range valid {
		if _, err := ValidateRepoURL(u, false); err != nil {
			t.Errorf("expected valid URL %q, got error: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"   ",
		"--upload-pack=evil",
		"file:///etc/passwd",
		"ssh://git@github.com/org/repo.git",
		"git://github.com/org/repo.git",
		"http://example.com/org/repo.git",
		"https://github.com/org/repo.git --config=core.sshCommand=evil",
	}
	for _, u := range invalid {
		if _, err := ValidateRepoURL(u, false); !errors.Is(err, ErrInvalidRepoURL) {
			t.Errorf("expected ErrInvalidRepoURL for %q, got: %v", u, err)
		}
	}

	if _, err := ValidateRepoURL("file:///tmp/repo.git", true); err != nil {
		t.Errorf("expected file:// allowed when allowLocal=true, got: %v", err)
	}

	badPaths := []string{"../secret", "/etc/passwd", "a/../../b", "-flag", "foo\\bar"}
	for _, p := range badPaths {
		if _, err := SanitizeRelPath(p); !errors.Is(err, ErrInvalidRepoURL) {
			t.Errorf("expected ErrInvalidRepoURL for path %q, got: %v", p, err)
		}
	}
	if got, err := SanitizeRelPath("examples/hello-eco-worker/"); err != nil || got != filepath.Join("examples", "hello-eco-worker") {
		t.Errorf("unexpected sanitized path: %q %v", got, err)
	}
}

func TestWorkerScriptNameSanitization(t *testing.T) {
	if got := WorkerScriptName(DeployRequest{ProjectSlug: "My_Cool App!!", Environment: "production"}); got != "my-cool-app" {
		t.Fatalf("prod name = %q", got)
	}
	if got := WorkerScriptName(DeployRequest{ProjectSlug: "edge-api", Environment: "preview", Branch: "feat/new-ui", CommitSHA: "abc1234"}); got != "edge-api-feat-new-ui" {
		t.Fatalf("preview name = %q", got)
	}
	longSlug := strings.Repeat("a", 80)
	if got := WorkerScriptName(DeployRequest{ProjectSlug: longSlug, Environment: "production"}); len(got) != 63 {
		t.Fatalf("expected 63 chars, got %d (%q)", len(got), got)
	}
}

// initTestBareRepo creates a local bare git repo populated with the given relative files on branch "main".
func initTestBareRepo(t *testing.T, files map[string]string, commitMsg string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	base := t.TempDir()
	bare := filepath.Join(base, "origin.git")
	work := filepath.Join(base, "work")
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=PopDeploy Test",
			"GIT_AUTHOR_EMAIL=test@popdeploy.dev",
			"GIT_COMMITTER_NAME=PopDeploy Test",
			"GIT_COMMITTER_EMAIL=test@popdeploy.dev",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	run(bare, "init", "--bare", "-b", "main")
	run(work, "init", "-b", "main")
	for rel, content := range files {
		full := filepath.Join(work, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(work, "add", ".")
	run(work, "commit", "-m", commitMsg)
	run(work, "remote", "add", "origin", bare)
	run(work, "push", "-u", "origin", "main")
	return "file://" + bare
}

func TestBuildWorkerFromGitMonorepoAndEntrypoints(t *testing.T) {
	// Case 1: wrangler.toml inside root_dir subdirectory + plain JS worker
	repoURL := initTestBareRepo(t, map[string]string{
		"examples/hello-eco-worker/wrangler.toml": "# main = \"ignored.js\"\nname = \"hello\"\nmain = \"src/custom.js\"\n",
		"examples/hello-eco-worker/src/custom.js": "export default { async fetch() { return new Response('hello from monorepo'); } };\n",
	}, "feat: add monorepo worker")

	out, err := BuildWorkerFromGit(context.Background(), BuildInput{
		RepoURL:        repoURL,
		Branch:         "main",
		RootDir:        "examples/hello-eco-worker",
		AllowLocalRepo: true,
	})
	if err != nil {
		t.Fatalf("BuildWorkerFromGit failed: %v", err)
	}
	if out.Entrypoint != filepath.Join("src", "custom.js") {
		t.Fatalf("entrypoint = %q", out.Entrypoint)
	}
	if out.CommitSHA == "" || out.CommitMessage != "feat: add monorepo worker" {
		t.Fatalf("unexpected git meta: sha=%q msg=%q", out.CommitSHA, out.CommitMessage)
	}
	if !strings.Contains(string(out.ScriptBytes), "hello from monorepo") {
		t.Fatalf("unexpected bundle bytes: %s", string(out.ScriptBytes))
	}
	if len(out.Logs) < 2 {
		t.Fatalf("expected clone + bundle logs, got %v", out.Logs)
	}

	// Case 2: wrangler.jsonc auto-detection
	repoJSONC := initTestBareRepo(t, map[string]string{
		"wrangler.jsonc": "// comment\n{\n  \"name\": \"w\",\n  \"main\": \"src/worker.js\"\n}\n",
		"src/worker.js":  "export default { fetch() { return new Response('jsonc ok'); } };\n",
	}, "chore: jsonc worker")
	out2, err := BuildWorkerFromGit(context.Background(), BuildInput{
		RepoURL:        repoJSONC,
		Branch:         "main",
		AllowLocalRepo: true,
	})
	if err != nil || out2.Entrypoint != filepath.Join("src", "worker.js") {
		t.Fatalf("jsonc build: %+v %v", out2, err)
	}

	// Case 3: fake esbuild binary verifying exact flags + TS bundling
	fakeEsbuild := filepath.Join(t.TempDir(), "esbuild")
	script := "#!/bin/sh\nOUT=\"\"\nfor arg in \"$@\"; do\n  case \"$arg\" in\n    --outfile=*) OUT=\"${arg#--outfile=}\" ;;\n  esac\ndone\nprintf 'export default { fetch() { return new Response(\"bundled-by-esbuild\"); } };\\n' > \"$OUT\"\n"
	if err := os.WriteFile(fakeEsbuild, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	repoTS := initTestBareRepo(t, map[string]string{
		"src/index.ts": "export default { fetch(_req: Request): Response { return new Response('ts'); } };\n",
	}, "feat: ts worker")
	out3, err := BuildWorkerFromGit(context.Background(), BuildInput{
		RepoURL:        repoTS,
		Branch:         "main",
		EsbuildPath:    fakeEsbuild,
		AllowLocalRepo: true,
	})
	if err != nil {
		t.Fatalf("esbuild run failed: %v", err)
	}
	if out3.BundledWith != "esbuild" || !strings.Contains(string(out3.ScriptBytes), "bundled-by-esbuild") {
		t.Fatalf("unexpected esbuild output: %+v", out3)
	}
}

func TestLiveCloudflareDeployAdapterEndToEnd(t *testing.T) {
	repoURL := initTestBareRepo(t, map[string]string{
		"src/index.js": "export default { async fetch(req, env) { return new Response(env.API_GREETING || 'ok'); } };\n",
	}, "release: edge worker v1")

	var (
		putCount       atomic.Int32
		subdomainPosts atomic.Int32
		subdomainGets  atomic.Int32
		gotMetadata    map[string]any
		gotWorkerCode  string
		gotScriptPath  string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-live-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/client/v4/accounts/acct_999/workers/scripts/"):
			putCount.Add(1)
			gotScriptPath = r.URL.Path
			mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
				http.Error(w, "expected multipart", http.StatusBadRequest)
				return
			}
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				p, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				body, _ := io.ReadAll(p)
				if p.FormName() == "metadata" {
					_ = json.Unmarshal(body, &gotMetadata)
				} else if p.FormName() == "worker.mjs" {
					gotWorkerCode = string(body)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"edge-api","etag":"abc123"}}`))

		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/subdomain"):
			subdomainPosts.Add(1)
			var body map[string]bool
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !body["enabled"] {
				http.Error(w, "enabled must be true", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"result":{"enabled":true}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acct_999/workers/subdomain":
			subdomainGets.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"result":{"subdomain":"popdeploy"}}`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	adapter := NewLiveCloudflareDeployAdapter("acct_999", "cf-live-token")
	adapter.APIBase = srv.URL + "/client/v4"
	adapter.AllowLocalRepo = true

	res, err := adapter.Deploy(context.Background(), DeployRequest{
		ProjectID:   "prj_1",
		ProjectSlug: "edge-api",
		Target:      "cloudflare-workers",
		Environment: "production",
		Branch:      "main",
		RepoURL:     repoURL,
		EnvBindings: []WorkerBinding{
			{Name: "API_GREETING", Value: "Habari PopDeploy!", IsSecret: false},
			{Name: "STRIPE_SECRET", Value: "sk_live_123", IsSecret: true},
		},
	})
	if err != nil {
		t.Fatalf("live deploy failed: %v", err)
	}
	if res.URL != "https://edge-api.popdeploy.workers.dev" {
		t.Fatalf("live URL = %q, want https://edge-api.popdeploy.workers.dev", res.URL)
	}
	if gotScriptPath != "/client/v4/accounts/acct_999/workers/scripts/edge-api" {
		t.Fatalf("script path = %q", gotScriptPath)
	}
	if !strings.Contains(gotWorkerCode, "API_GREETING") {
		t.Fatalf("worker code missing expected body: %q", gotWorkerCode)
	}
	if gotMetadata["main_module"] != "worker.mjs" {
		t.Fatalf("metadata main_module = %v", gotMetadata["main_module"])
	}
	bindings, _ := gotMetadata["bindings"].([]any)
	if len(bindings) != 2 {
		t.Fatalf("expected 2 bindings in metadata, got %v", gotMetadata["bindings"])
	}
	b0, _ := bindings[0].(map[string]any)
	b1, _ := bindings[1].(map[string]any)
	if b0["type"] != "plain_text" || b0["name"] != "API_GREETING" || b1["type"] != "secret_text" || b1["name"] != "STRIPE_SECRET" {
		t.Fatalf("unexpected bindings: %+v", bindings)
	}
	if res.CommitMessage != "release: edge worker v1" || res.CommitSHA == "" {
		t.Fatalf("expected cloned commit metadata, got sha=%q msg=%q", res.CommitSHA, res.CommitMessage)
	}
	if len(res.Logs) < 5 {
		t.Fatalf("expected step-by-step logs, got %v", res.Logs)
	}

	// Second deploy without repo_url should deploy default starter Worker and use cached subdomain!
	res2, err := adapter.Deploy(context.Background(), DeployRequest{
		ProjectID:   "prj_1",
		ProjectSlug: "edge-api",
		Target:      "cloudflare-workers",
		Environment: "preview",
		Branch:      "feat/starter",
		CommitSHA:   "1234567",
	})
	if err != nil {
		t.Fatalf("starter deploy failed: %v", err)
	}
	if res2.URL != "https://edge-api-feat-starter.popdeploy.workers.dev" {
		t.Fatalf("starter preview URL = %q", res2.URL)
	}
	if putCount.Load() != 2 || subdomainPosts.Load() != 2 || subdomainGets.Load() != 1 {
		t.Fatalf("unexpected call counts: puts=%d subPosts=%d subGets=%d", putCount.Load(), subdomainPosts.Load(), subdomainGets.Load())
	}
}

func TestLiveCloudflareWorkersSubdomainOverride(t *testing.T) {
	for _, override := range []string{"popdeployhq", "popdeployhq.workers.dev", " POPDEPLOYHQ.workers.dev "} {
		t.Run(override, func(t *testing.T) {
			var subdomainGets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/client/v4/accounts/acct_999/workers/scripts/"):
					_, _ = w.Write([]byte(`{"success":true,"result":{"id":"edge-api"}}`))
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/subdomain"):
					_, _ = w.Write([]byte(`{"success":true,"result":{"enabled":true}}`))
				case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acct_999/workers/subdomain":
					subdomainGets.Add(1)
					// Simulate a token that cannot read the account subdomain.
					http.Error(w, `{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`, http.StatusForbidden)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			adapter, ok := NewDeployAdapterWithSubdomain("live", "acct_999", "cf-live-token", override).(*LiveCloudflareDeployAdapter)
			if !ok {
				t.Fatalf("expected live adapter")
			}
			adapter.APIBase = srv.URL + "/client/v4"

			res, err := adapter.Deploy(context.Background(), DeployRequest{
				ProjectID: "prj_1", ProjectSlug: "edge-commerce-api", Target: "cloudflare-workers",
				Environment: "production", Branch: "main",
			})
			if err != nil {
				t.Fatalf("deploy failed: %v", err)
			}
			if res.URL != "https://edge-commerce-api.popdeployhq.workers.dev" {
				t.Fatalf("override %q: URL = %q, want https://edge-commerce-api.popdeployhq.workers.dev", override, res.URL)
			}
			if subdomainGets.Load() != 0 {
				t.Fatalf("override %q: /workers/subdomain was queried %d times", override, subdomainGets.Load())
			}
			for _, l := range res.Logs {
				if strings.Contains(l, "subdomain lookup failed") {
					t.Fatalf("unexpected lookup warning: %q", l)
				}
			}
			if AdapterWorkersSubdomain(adapter) != "popdeployhq" {
				t.Fatalf("AdapterWorkersSubdomain = %q", AdapterWorkersSubdomain(adapter))
			}
		})
	}
}

func TestLiveCloudflareWorkersSubdomainLookupFailureWarns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/client/v4/accounts/acct_999/workers/scripts/"):
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"edge-api"}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/subdomain"):
			_, _ = w.Write([]byte(`{"success":true,"result":{"enabled":true}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acct_999/workers/subdomain":
			http.Error(w, `{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	adapter := NewLiveCloudflareDeployAdapter("acct_999", "cf-live-token")
	adapter.APIBase = srv.URL + "/client/v4"
	res, err := adapter.Deploy(context.Background(), DeployRequest{
		ProjectID: "prj_1", ProjectSlug: "edge-commerce-api", Target: "cloudflare-workers",
		Environment: "production", Branch: "main",
	})
	if err != nil {
		t.Fatalf("deploy failed: %v", err)
	}
	found := false
	for _, l := range res.Logs {
		if strings.HasPrefix(l, "[cloudflare] subdomain lookup failed (set CLOUDFLARE_WORKERS_SUBDOMAIN): ") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected subdomain lookup warning in logs, got %v", res.Logs)
	}
	if AdapterWorkersSubdomain(adapter) != "" || AdapterWorkersSubdomain(NewStubCloudflareDeployAdapter()) != "" {
		t.Fatalf("unexpected configured subdomain")
	}
}
