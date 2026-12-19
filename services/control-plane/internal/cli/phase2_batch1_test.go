package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cli"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestPhase2Batch1_CLICloudflareAndBundleDeploy(t *testing.T) {
	cfg := config.Load()
	cfg.BundleDir = t.TempDir()
	st := store.NewMemoryStore()
	srv := httptest.NewServer(server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		full := append([]string{"--config", cfgPath, "--no-color"}, args...)
		code := cli.Run(full, cli.Env{Stdout: &out, Stderr: &errBuf})
		return code, out.String(), errBuf.String()
	}

	if code, _, errOut := run("login", "--email", "gidion@acmecloud.dev", "--api", srv.URL); code != 0 {
		t.Fatalf("login failed: %d %s", code, errOut)
	}

	// cloudflare status --json
	code, out, errOut := run("cloudflare", "status", "--json")
	if code != 0 {
		t.Fatalf("cloudflare status failed: %d %s", code, errOut)
	}
	if !strings.Contains(out, `"stub_ready"`) {
		t.Fatalf("expected stub_ready in status output: %s", out)
	}

	// cloudflare verify --json
	code, out, errOut = run("cloudflare", "verify", "--json")
	if code != 0 {
		t.Fatalf("cloudflare verify failed: %d %s", code, errOut)
	}
	if !strings.Contains(out, `"verified": true`) {
		t.Fatalf("expected verified: true in verify output: %s", out)
	}

	// Create a sample directory with eco.json and deploy with --bundle
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "eco.json"), []byte(`{"name":"cli-bundle-worker","target":"workers","region":"global-edge","entry":"src/index.ts"}`), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "src", "index.ts"), []byte("export default { fetch() { return new Response('ok'); } }"), 0o644)

	code, out, errOut = run("deploy", "--project", "prj_edge_01", "--bundle", dir, "--json")
	if code != 0 {
		t.Fatalf("deploy --bundle failed: %d %s %s", code, out, errOut)
	}
	var depResp map[string]any
	if err := json.Unmarshal([]byte(out), &depResp); err != nil {
		t.Fatalf("invalid json output: %v (%s)", err, out)
	}
	if depResp["bundle_id"] == "" || depResp["target"] != "cloudflare-workers" {
		t.Fatalf("unexpected deploy --bundle json: %+v", depResp)
	}
}
