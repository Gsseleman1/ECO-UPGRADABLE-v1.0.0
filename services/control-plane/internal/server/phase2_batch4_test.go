package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestPhase2Batch4DurableObservability(t *testing.T) {
	st := store.NewMemoryStore()
	obs := observability.NewHub()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(config.Config{JWTSecret: "p2b4-secret"}, st, logger, server.Deps{Obs: obs})
	t.Cleanup(func() { obs.Close(context.Background()) })

	e := &b4env{h: h, st: st}
	admin := e.login(t, "gidion@acmecloud.dev")
	viewer := e.login(t, "dev@acmecloud.dev")

	// Emit a project-scoped warning log and make an HTTP call.
	obs.Log("warn", "deploy", "prj_edge_01", "req_test_01", "durable warning marker", map[string]any{"org_id": "org_acme_01"})
	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/databases", admin, nil); code != 200 {
		t.Fatalf("expected 200 on databases, got %d", code)
	}

	// Query durable log history (viewer+ allowed).
	code, body, raw := e.do(t, http.MethodGet, "/api/v1/observability/logs/history?project_id=prj_edge_01&level=warn&component=deploy&q=durable", viewer, nil)
	if code != 200 {
		t.Fatalf("logs/history expected 200, got %d: %s", code, raw)
	}
	if body["source"] != "durable" {
		t.Fatalf("expected source=durable, got %v", body["source"])
	}
	logs, _ := body["logs"].([]any)
	if len(logs) == 0 {
		t.Fatalf("expected durable warn log in history, got 0: %s", raw)
	}

	// Foreign org should be 403.
	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/observability/logs/history?org_id=org_other", viewer, nil); code != 403 {
		t.Fatalf("expected 403 for foreign org, got %d", code)
	}

	// Snapshot metrics: viewer -> 403, admin -> 200.
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/observability/metrics/snapshot", viewer, nil); code != 403 {
		t.Fatalf("expected viewer 403 on metrics/snapshot, got %d", code)
	}
	code, snapBody, raw := e.do(t, http.MethodPost, "/api/v1/observability/metrics/snapshot", admin, nil)
	if code != 200 {
		t.Fatalf("metrics/snapshot expected 200, got %d: %s", code, raw)
	}
	rollup, _ := snapBody["rollup"].(map[string]any)
	if rollup["total_requests"].(float64) < 1 {
		t.Fatalf("expected total_requests >= 1 in rollup, got %v", rollup["total_requests"])
	}

	// Metrics history (viewer+ allowed).
	code, histBody, raw := e.do(t, http.MethodGet, "/api/v1/observability/metrics/history?limit=12", viewer, nil)
	if code != 200 {
		t.Fatalf("metrics/history expected 200, got %d: %s", code, raw)
	}
	rollups, _ := histBody["rollups"].([]any)
	if len(rollups) != 1 {
		t.Fatalf("expected 1 rollup in history, got %d: %s", len(rollups), raw)
	}

	// Insert an old log directly and prune logs older than 30 days.
	_ = st.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        store.NewID("olog"),
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "info",
		Component: "retention",
		Message:   "old log to prune",
		CreatedAt: time.Now().UTC().Add(-45 * 24 * time.Hour),
	})

	// Viewer cannot prune -> 403.
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/observability/logs/prune", viewer, map[string]any{"retention_days": 30}); code != 403 {
		t.Fatalf("expected viewer 403 on logs/prune, got %d", code)
	}
	// Admin prunes -> deletes at least 1 old log.
	code, pruneBody, raw := e.do(t, http.MethodPost, "/api/v1/observability/logs/prune", admin, map[string]any{"retention_days": 30})
	if code != 200 {
		t.Fatalf("logs/prune expected 200, got %d: %s", code, raw)
	}
	if pruneBody["deleted_count"].(float64) < 1 {
		t.Fatalf("expected deleted_count >= 1, got %v", pruneBody["deleted_count"])
	}
}
