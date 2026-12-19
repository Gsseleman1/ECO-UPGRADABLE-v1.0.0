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
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestPhase2Batch3_CLI_TokensCheckoutMFA(t *testing.T) {
	cfg := config.Load()
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(server.NewHandler(cfg, st, logger))
	defer ts.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := cli.Run(append([]string{"--config", cfgPath}, args...), cli.Env{
			Stdout: &out, Stderr: &errBuf,
		})
		return code, out.String(), errBuf.String()
	}

	// Version check
	if code, out, _ := run("version"); code != 0 || !strings.Contains(out, cli.Version) {
		t.Fatalf("expected version %s, got code=%d out=%q", cli.Version, code, out)
	}

	// Login
	if code, _, errOut := run("login", "--api", ts.URL, "--email", "gidion@acmecloud.dev"); code != 0 {
		t.Fatalf("login failed: %s", errOut)
	}

	// 1. tokens create with scopes
	code, out, errOut := run("tokens", "create", "--name", "cli-scoped", "--scopes", "read:projects,write:deployments", "--json")
	if code != 0 {
		t.Fatalf("tokens create failed: %s", errOut)
	}
	var tokRes struct {
		PlaintextToken string `json:"plaintext_token"`
		Token          struct {
			Scopes []string `json:"scopes"`
		} `json:"token"`
	}
	if err := json.Unmarshal([]byte(out), &tokRes); err != nil {
		t.Fatalf("unmarshal tokens create: %v (%s)", err, out)
	}
	if !strings.HasPrefix(tokRes.PlaintextToken, "eco_pat_") || len(tokRes.Token.Scopes) != 2 {
		t.Fatalf("unexpected tokens create result: %+v", tokRes)
	}

	// 2. mfa status
	code, out, errOut = run("mfa", "status", "--json")
	if code != 0 || !strings.Contains(out, `"enabled": false`) {
		t.Fatalf("mfa status failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. billing checkout --complete-stub (first generate invoice via API)
	code, invOut, errOut := run("billing", "invoices", "--org", "org_acme_01", "--json")
	if code != 0 {
		t.Fatalf("billing invoices failed: %s", errOut)
	}
	_ = invOut
	// Generate invoice directly in store so we have an issued invoice
	inv, err := st.CreateInvoice(t.Context(), domain.Invoice{OrgID: "org_acme_01", InvoiceNumber: "INV-202612-CLI1", Status: "issued", TotalCents: 2900, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	code, chkOut, errOut := run("billing", "checkout", "--org", "org_acme_01", "--invoice", inv.ID, "--complete-stub", "--json")
	if code != 0 || !strings.Contains(chkOut, `"paid"`) {
		t.Fatalf("billing checkout failed: code=%d out=%q err=%q", code, chkOut, errOut)
	}
}
