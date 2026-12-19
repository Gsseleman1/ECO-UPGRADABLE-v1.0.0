package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/cli"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

func startServer(t *testing.T) *httptest.Server {
	t.Helper()
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := jobs.NewInMemoryJobBus()
	delay := 5 * time.Millisecond
	mgr := jobs.NewManager(bus, st, upgrades.NewEngine(st, delay), delay, logger)
	ctx, cancel := context.WithCancel(context.Background())
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server.New(config.Config{JWTSecret: "cli-test-secret"}, st, logger, server.Deps{Jobs: mgr}))
	t.Cleanup(func() { srv.Close(); cancel(); _ = bus.Close() })
	return srv
}

func run(t *testing.T, cfgPath string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	env := cli.Env{Stdout: &out, Stderr: &errb, Getenv: func(k string) string {
		if k == "ECO_CONFIG_PATH" {
			return cfgPath
		}
		return ""
	}}
	code := cli.Run(args, env)
	return code, out.String(), errb.String()
}

func TestCLILoginWhoamiOrgsProjectsDeploy(t *testing.T) {
	srv := startServer(t)
	cfgPath := filepath.Join(t.TempDir(), "nested", "config.json")

	if code, _, errb := run(t, cfgPath, "whoami"); code == 0 || !strings.Contains(errb, "not logged in") {
		t.Fatalf("whoami before login should fail: code=%d err=%s", code, errb)
	}

	code, out, errb := run(t, cfgPath, "login", "--email", "gidion@acmecloud.dev", "--api", srv.URL)
	if code != 0 {
		t.Fatalf("login failed: %d %s %s", code, out, errb)
	}
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config perms = %o, want 600", info.Mode().Perm())
	}
	var cfg cli.Config
	b, _ := os.ReadFile(cfgPath)
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.Token == "" || cfg.UserEmail != "gidion@acmecloud.dev" || cfg.APIURL != srv.URL || cfg.UserID == "" {
		t.Fatalf("bad config: %s (%v)", b, err)
	}

	code, out, errb = run(t, cfgPath, "whoami")
	if code != 0 || !strings.Contains(out, "gidion@acmecloud.dev") || !strings.Contains(out, "owner") {
		t.Fatalf("whoami: %d %s %s", code, out, errb)
	}

	code, out, errb = run(t, cfgPath, "orgs", "list")
	if code != 0 || !strings.Contains(out, "org_acme_01") || !strings.Contains(out, "ROLE") {
		t.Fatalf("orgs list: %d %s %s", code, out, errb)
	}
	code, out, _ = run(t, cfgPath, "orgs", "list", "--json")
	var orgs []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &orgs) != nil || len(orgs) != 1 {
		t.Fatalf("orgs list --json: %d %s", code, out)
	}

	code, out, errb = run(t, cfgPath, "projects", "list", "--org", "org_acme_01")
	if code != 0 || !strings.Contains(out, "prj_edge_01") || !strings.Contains(out, "VERSION") {
		t.Fatalf("projects list: %d %s %s", code, out, errb)
	}
	if code, _, _ := run(t, cfgPath, "projects", "list"); code == 0 {
		t.Fatal("projects list without --org should fail")
	}

	code, out, errb = run(t, cfgPath, "deploy", "--project", "prj_edge_01", "--branch", "cli", "--target", "pages", "--env", "preview", "--wait")
	if code != 0 || !strings.Contains(out, "Deployment:") || !strings.Contains(out, "job_") || !strings.Contains(out, "completed") || !strings.Contains(out, "pages.dev") {
		t.Fatalf("deploy --wait: %d %s %s", code, out, errb)
	}

	if code, _, _ := run(t, cfgPath, "deploy"); code == 0 {
		t.Fatal("deploy without --project should fail")
	}
	if code, _, _ := run(t, cfgPath, "bogus"); code != 2 {
		t.Fatalf("unknown command exit = %d, want 2", code)
	}

	// --config flag overrides ECO_CONFIG_PATH
	other := filepath.Join(t.TempDir(), "other.json")
	code, _, errb = run(t, cfgPath, "--config", other, "whoami")
	if code == 0 {
		t.Fatalf("--config should point at missing file, got success: %s", errb)
	}
}
