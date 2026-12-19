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

func TestBatch8BillingAndRegionsCLI(t *testing.T) {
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

	// 1. billing status (table + json)
	code, out, errOut := run("billing", "status", "--org", "org_acme_01")
	if code != 0 || !strings.Contains(out, "Enterprise") || !strings.Contains(out, "METER") {
		t.Fatalf("billing status failed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = run("billing", "status", "--org", "org_acme_01", "--json")
	if code != 0 {
		t.Fatalf("billing status --json failed: %d %s", code, errOut)
	}
	var subJSON map[string]any
	if err := json.Unmarshal([]byte(out), &subJSON); err != nil || subJSON["subscription"] == nil {
		t.Fatalf("invalid billing status json: %v %s", err, out)
	}

	// Generate an invoice via API so billing invoices lists it
	savedCfg, _ := loadConfig(cfgPath)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/orgs/org_acme_01/billing/invoices/generate", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+savedCfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("generate invoice failed: %v %v", err, resp)
	}
	resp.Body.Close()

	// 2. billing invoices
	code, out, errOut = run("billing", "invoices", "--org", "org_acme_01")
	if code != 0 || !strings.Contains(out, "INV-") || !strings.Contains(out, "issued") {
		t.Fatalf("billing invoices failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. regions list (table + filter + json)
	code, out, errOut = run("regions", "list")
	if code != 0 || !strings.Contains(out, "global-edge") || !strings.Contains(out, "af-south") {
		t.Fatalf("regions list failed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = run("regions", "list", "--jurisdiction", "EU", "--json")
	if code != 0 || !strings.Contains(out, "eu-west") || strings.Contains(out, "us-east") {
		t.Fatalf("regions list --jurisdiction EU failed: code=%d out=%q err=%q", code, out, errOut)
	}
}
