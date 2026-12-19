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

func TestObservabilityRetentionPolicyAndPrunePersistsAcrossRestart(t *testing.T) {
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

	// Instance 1: configure custom retention policy, insert expired + fresh logs & metric rollups, then restart.
	obs1 := observability.NewHub()
	ts1 := httptest.NewServer(server.New(cfg, pg1, logger, server.Deps{Obs: obs1}))

	code, loginResp, raw := doJSON(ts1.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	if code != 200 {
		t.Fatalf("login expected 200, got %d: %s", code, raw)
	}
	adminTok := loginResp["token"].(string)

	code, updResp, raw := doJSON(ts1.URL, http.MethodPut, "/api/v1/orgs/org_acme_01/observability/retention", adminTok, map[string]any{
		"log_retention_days":     10,
		"metric_retention_days":  30,
		"auto_prune_enabled":     true,
		"prune_interval_minutes": 45,
	})
	if code != 200 {
		t.Fatalf("PUT retention expected 200, got %d: %s", code, raw)
	}
	if int(updResp["policy"].(map[string]any)["log_retention_days"].(float64)) != 10 {
		t.Fatalf("expected log_retention_days=10, got %+v", updResp)
	}

	now := time.Now().UTC()
	if err := pg1.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        "olog_int_expired",
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "info",
		Component: "deploy",
		Message:   "integration-expired-log",
		CreatedAt: now.Add(-20 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("insert expired log: %v", err)
	}
	if err := pg1.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        "olog_int_fresh",
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "info",
		Component: "deploy",
		Message:   "integration-fresh-log",
		CreatedAt: now.Add(-2 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("insert fresh log: %v", err)
	}
	if _, err := pg1.UpsertObservabilityMetricRollup(context.Background(), domain.ObservabilityMetricRollup{
		BucketStart:   now.Add(-45 * 24 * time.Hour).Truncate(time.Hour),
		WindowMinutes: 60,
		TotalRequests: 500,
	}); err != nil {
		t.Fatalf("insert expired rollup: %v", err)
	}
	if _, err := pg1.UpsertObservabilityMetricRollup(context.Background(), domain.ObservabilityMetricRollup{
		BucketStart:   now.Add(-2 * 24 * time.Hour).Truncate(time.Hour),
		WindowMinutes: 60,
		TotalRequests: 750,
	}); err != nil {
		t.Fatalf("insert fresh rollup: %v", err)
	}

	obs1.Close(context.Background())
	ts1.Close()
	pg1.Close()

	// Instance 2: reconnect fresh PostgresStore & verify policy survived restart, then prune.
	pg2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres: %v", err)
	}
	defer pg2.Close()

	obs2 := observability.NewHub()
	defer obs2.Close(context.Background())
	ts2 := httptest.NewServer(server.New(cfg, pg2, logger, server.Deps{Obs: obs2}))
	defer ts2.Close()

	code, getResp, raw := doJSON(ts2.URL, http.MethodGet, "/api/v1/orgs/org_acme_01/observability/retention", adminTok, nil)
	if code != 200 {
		t.Fatalf("GET retention after restart expected 200, got %d: %s", code, raw)
	}
	pol := getResp["policy"].(map[string]any)
	if int(pol["log_retention_days"].(float64)) != 10 || int(pol["metric_retention_days"].(float64)) != 30 {
		t.Fatalf("retention policy did not persist across restart: %+v", pol)
	}

	code, pruneResp, raw := doJSON(ts2.URL, http.MethodPost, "/api/v1/orgs/org_acme_01/observability/prune", adminTok, nil)
	if code != 200 {
		t.Fatalf("POST prune expected 200, got %d: %s", code, raw)
	}
	if int64(pruneResp["pruned_logs"].(float64)) < 1 || int64(pruneResp["pruned_metrics"].(float64)) < 1 {
		t.Fatalf("expected pruned_logs>=1 and pruned_metrics>=1, got %+v", pruneResp)
	}

	// Verify last_pruned_at persisted and fresh records remain.
	code, afterResp, _ := doJSON(ts2.URL, http.MethodGet, "/api/v1/orgs/org_acme_01/observability/retention", adminTok, nil)
	if code != 200 || afterResp["policy"].(map[string]any)["last_pruned_at"] == nil {
		t.Fatalf("expected last_pruned_at to be persisted after prune, got %+v", afterResp)
	}
	freshLogs, _ := pg2.QueryObservabilityLogs(context.Background(), domain.ObservabilityLogFilter{
		OrgID: "org_acme_01",
		Query: "integration-fresh-log",
	})
	if len(freshLogs) != 1 {
		t.Fatalf("expected integration-fresh-log to remain, got %d", len(freshLogs))
	}
	expiredLogs, _ := pg2.QueryObservabilityLogs(context.Background(), domain.ObservabilityLogFilter{
		OrgID: "org_acme_01",
		Query: "integration-expired-log",
	})
	if len(expiredLogs) != 0 {
		t.Fatalf("expected integration-expired-log to be pruned, got %d", len(expiredLogs))
	}
}
