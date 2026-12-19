package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestPhase2Batch4DurableObservabilityPersistsAcrossRestart(t *testing.T) {
	requireIntegration(t)
	pg1, dsn := setupPostgres(t)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Load()
	cfg.APIRateLimit = 0

	doJSON := func(baseURL, method, path, tok string, body any) (int, map[string]any, string) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, baseURL+path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out, string(raw)
	}

	// First control-plane instance: emit durable logs and flush a metrics snapshot, then shut down.
	obs1 := observability.NewHub()
	h1 := server.New(cfg, pg1, logger, server.Deps{Obs: obs1})
	ts1 := httptest.NewServer(h1)

	code, loginResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	if code != 200 {
		t.Fatalf("login expected 200, got %d: %s", code, raw)
	}
	adminTok := loginResp["token"].(string)

	obs1.Log("warn", "deploy", "prj_edge_01", "req_restart_1", "phase2-batch4-restart-marker", map[string]any{"org_id": "org_acme_01"})

	if code, _, raw := doJSON(ts1.URL, http.MethodGet, "/api/v1/projects/prj_edge_01/databases", adminTok, nil); code != 200 {
		t.Fatalf("expected 200 on databases, got %d: %s", code, raw)
	}

	if code, _, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/observability/metrics/snapshot", adminTok, nil); code != 200 {
		t.Fatalf("expected 200 on metrics/snapshot, got %d: %s", code, raw)
	}

	// Simulate full server shutdown & restart.
	obs1.Close(context.Background())
	ts1.Close()
	pg1.Close()

	// Second control-plane instance with fresh PostgresStore and empty in-memory Hub.
	pg2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres: %v", err)
	}
	defer pg2.Close()

	obs2 := observability.NewHub()
	defer obs2.Close(context.Background())
	h2 := server.New(cfg, pg2, logger, server.Deps{Obs: obs2})
	ts2 := httptest.NewServer(h2)
	defer ts2.Close()

	// Durable logs history must still contain the marker emitted before restart.
	code, logsResp, raw := doJSON(ts2.URL, http.MethodGet, "/api/v1/observability/logs/history?project_id=prj_edge_01&component=deploy&q=phase2-batch4-restart-marker", adminTok, nil)
	if code != 200 {
		t.Fatalf("logs/history after restart expected 200, got %d: %s", code, raw)
	}
	logsList, _ := logsResp["logs"].([]any)
	if len(logsList) == 0 {
		t.Fatalf("expected durable log to persist across restart, got 0: %s", raw)
	}

	// Durable metrics history must still contain the rollup snapshot from before restart.
	code, histResp, raw := doJSON(ts2.URL, http.MethodGet, "/api/v1/observability/metrics/history?limit=10", adminTok, nil)
	if code != 200 {
		t.Fatalf("metrics/history after restart expected 200, got %d: %s", code, raw)
	}
	rollups, _ := histResp["rollups"].([]any)
	if len(rollups) == 0 {
		t.Fatalf("expected durable metric rollup to persist across restart, got 0: %s", raw)
	}

	// Insert an aged log and verify prune works against Postgres.
	if err := pg2.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        store.NewID("olog"),
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "info",
		Component: "retention",
		Message:   "aged-postgres-log",
		CreatedAt: time.Now().UTC().Add(-60 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("insert aged log: %v", err)
	}

	code, pruneResp, raw := doJSON(ts2.URL, http.MethodPost, "/api/v1/observability/logs/prune", adminTok, map[string]any{"retention_days": 30})
	if code != 200 {
		t.Fatalf("logs/prune expected 200, got %d: %s", code, raw)
	}
	if pruneResp["deleted_count"].(float64) < 1 {
		t.Fatalf("expected deleted_count >= 1, got %v", pruneResp["deleted_count"])
	}
}
