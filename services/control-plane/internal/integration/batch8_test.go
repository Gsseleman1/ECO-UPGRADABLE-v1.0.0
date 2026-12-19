package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestBatch8BillingAndRegionsPersistAcrossRestart verifies migration 012 tables and columns:
// billing plan switch, generated & paid invoice, and project region/residency policy
// persist across a full control-plane server restart against Postgres 17.
func TestBatch8BillingAndRegionsPersistAcrossRestart(t *testing.T) {
	requireIntegration(t)
	st1, dsn := setupPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Load()
	cfg.APIRateLimit = 0

	startSrv := func(st store.Store) *httptest.Server {
		return httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	}

	reqJSON := func(method, url, token string, body any) (*http.Response, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, url, r)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// ---- Boot #1 ----
	srv1 := startSrv(st1)
	resp, body := reqJSON(http.MethodPost, srv1.URL+"/api/v1/auth/login", "", map[string]string{
		"email": "gidion@acmecloud.dev",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d %s", resp.StatusCode, string(body))
	}
	var loginRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(body, &loginRes)
	tok := loginRes.Token

	// Switch org_acme_01 plan to pro
	resp, body = reqJSON(http.MethodPut, srv1.URL+"/api/v1/orgs/org_acme_01/billing/subscription", tok, map[string]string{
		"plan_id":       "pro",
		"billing_email": "billing-int@acmecloud.dev",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("switch plan failed: %d %s", resp.StatusCode, string(body))
	}

	// Generate invoice and mark paid
	resp, body = reqJSON(http.MethodPost, srv1.URL+"/api/v1/orgs/org_acme_01/billing/invoices/generate", tok, map[string]any{})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("generate invoice failed: %d %s", resp.StatusCode, string(body))
	}
	var inv domain.Invoice
	_ = json.Unmarshal(body, &inv)

	resp, body = reqJSON(http.MethodPost, srv1.URL+"/api/v1/orgs/org_acme_01/billing/invoices/"+inv.ID+"/mark-paid", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mark paid failed: %d %s", resp.StatusCode, string(body))
	}

	// Update prj_edge_01 region policy to eu-west / eu
	resp, body = reqJSON(http.MethodPut, srv1.URL+"/api/v1/projects/prj_edge_01/region-policy", tok, map[string]string{
		"primary_region": "eu-west",
		"data_residency": "eu",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update region policy failed: %d %s", resp.StatusCode, string(body))
	}

	// Shut down Boot #1 completely
	srv1.Close()
	st1.Close()

	// ---- Boot #2 (fresh PostgresStore + Server) ----
	st2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres: %v", err)
	}
	defer st2.Close()
	srv2 := startSrv(st2)
	defer srv2.Close()

	// Verify subscription persisted
	resp, body = reqJSON(http.MethodGet, srv2.URL+"/api/v1/orgs/org_acme_01/billing/subscription", tok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"plan_id":"pro"`) || !strings.Contains(string(body), "billing-int@acmecloud.dev") {
		t.Fatalf("subscription did not persist across restart: %d %s", resp.StatusCode, string(body))
	}

	// Verify paid invoice persisted
	resp, body = reqJSON(http.MethodGet, srv2.URL+"/api/v1/orgs/org_acme_01/billing/invoices", tok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), inv.InvoiceNumber) || !strings.Contains(string(body), `"status":"paid"`) {
		t.Fatalf("invoice did not persist across restart: %d %s", resp.StatusCode, string(body))
	}

	// Verify project region policy persisted and residency violation is still enforced
	resp, body = reqJSON(http.MethodGet, srv2.URL+"/api/v1/projects/prj_edge_01/region-policy", tok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"primary_region":"eu-west"`) || !strings.Contains(string(body), `"data_residency":"eu"`) {
		t.Fatalf("region policy did not persist across restart: %d %s", resp.StatusCode, string(body))
	}

	resp, body = reqJSON(http.MethodPost, srv2.URL+"/api/v1/projects/prj_edge_01/databases", tok, map[string]any{
		"name":   "post-restart-us-db",
		"region": "us-east",
	})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "residency_violation") {
		t.Fatalf("expected residency_violation after restart, got %d %s", resp.StatusCode, string(body))
	}
}
