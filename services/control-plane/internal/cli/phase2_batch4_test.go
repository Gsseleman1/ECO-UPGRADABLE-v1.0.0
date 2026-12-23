package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cli"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestPhase2Batch4CLIDurableObservability(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	defer ts.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := cli.Run(append([]string{"--config", cfgPath}, args...), cli.Env{
			Stdout: &out, Stderr: &errBuf,
		})
		return code, out.String(), errBuf.String()
	}

	if code, out, _ := run("version"); code != 0 || strings.TrimSpace(out) != "PopDeploy CLI (popdeploy) v"+cli.Version {
		t.Fatalf("expected eco-cli 0.10.0, got code=%d out=%q", code, out)
	}

	if code, _, errOut := run("login", "--api", ts.URL, "--email", "gidion@acmecloud.dev"); code != 0 {
		t.Fatalf("login failed: %s", errOut)
	}

	// Trigger a project request so project logs exist in durable store.
	if code, _, errOut := run("db", "list", "--project", "prj_edge_01"); code != 0 {
		t.Fatalf("db list failed: %s", errOut)
	}

	// Durable logs via --history
	code, out, errOut := run("logs", "--project", "prj_edge_01", "--history", "--limit", "10", "--json")
	if code != 0 {
		t.Fatalf("logs --history failed: %s", errOut)
	}
	var logRows []map[string]any
	if err := json.Unmarshal([]byte(out), &logRows); err != nil || len(logRows) == 0 {
		t.Fatalf("expected non-empty durable logs JSON, err=%v out=%s", err, out)
	}

	// Snapshot metrics
	code, out, errOut = run("observability", "snapshot", "--json")
	if code != 0 {
		t.Fatalf("observability snapshot failed: %s", errOut)
	}
	if !strings.Contains(out, "bucket_start") {
		t.Fatalf("expected rollup in snapshot output, got %s", out)
	}

	// Live metrics
	code, out, errOut = run("observability", "metrics")
	if code != 0 || !strings.Contains(out, "HTTP Requests:") {
		t.Fatalf("observability metrics failed: code=%d err=%s out=%s", code, errOut, out)
	}

	// Durable metrics history
	code, out, errOut = run("observability", "metrics", "--history", "--json")
	if code != 0 {
		t.Fatalf("observability metrics --history failed: %s", errOut)
	}
	var hist struct {
		Rollups []map[string]any `json:"rollups"`
		Count   int              `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &hist); err != nil || hist.Count == 0 {
		t.Fatalf("expected durable rollups, err=%v out=%s", err, out)
	}
}
