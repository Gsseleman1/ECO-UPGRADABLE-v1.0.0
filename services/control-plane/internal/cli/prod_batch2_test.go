package cli_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cli"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestProdBatch2CLIObservabilityRetentionAndPrune(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.APIRateLimit = 0
	obs := observability.NewHub()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(cfg, st, logger, server.Deps{Obs: obs}))
	defer ts.Close()

	cfgFile := filepath.Join(t.TempDir(), "config.json")
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		env := cli.Env{
			Stdout: &out,
			Stderr: &errBuf,
			Getenv: func(string) string { return "" },
		}
		full := append([]string{"--config", cfgFile, "--no-color"}, args...)
		code := cli.Run(full, env)
		return code, out.String(), errBuf.String()
	}

	// Version must be 1.0.0
	if code, out, _ := run("version"); code != 0 || strings.TrimSpace(out) != "PopDeploy CLI (popdeploy) v1.0.0" {
		t.Fatalf("expected eco-cli 1.0.0, got code=%d out=%q", code, out)
	}

	if code, _, errOut := run("login", "--api", ts.URL, "--email", "gidion@acmecloud.dev"); code != 0 {
		t.Fatalf("login failed: %s", errOut)
	}

	if code, out, errOut := run("observability", "retention", "--org", "org_acme_01"); code != 0 || !strings.Contains(out, "30 days") {
		t.Fatalf("observability retention get failed: code=%d out=%q err=%q", code, out, errOut)
	}

	if code, out, errOut := run("observability", "retention", "--org", "org_acme_01", "--set", "--log-days", "21", "--metric-days", "60", "--auto-prune", "true", "--interval", "45"); code != 0 || !strings.Contains(out, "21 days") || !strings.Contains(out, "60 days") {
		t.Fatalf("observability retention set failed: code=%d out=%q err=%q", code, out, errOut)
	}

	if code, out, errOut := run("observability", "prune", "--org", "org_acme_01"); code != 0 || !strings.Contains(out, "Pruned org org_acme_01") {
		t.Fatalf("observability prune failed: code=%d out=%q err=%q", code, out, errOut)
	}
}
