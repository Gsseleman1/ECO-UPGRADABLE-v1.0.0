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

func TestProdBatch2ObservabilityRetentionAndPrune(t *testing.T) {
	st := store.NewMemoryStore()
	obs := observability.NewHub()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(config.Config{JWTSecret: "pb2-secret"}, st, logger, server.Deps{Obs: obs})
	t.Cleanup(func() { obs.Close(context.Background()) })

	e := &b4env{h: h, st: st}
	admin := e.login(t, "gidion@acmecloud.dev")
	viewer := e.login(t, "dev@acmecloud.dev")

	// 1. Viewer can GET retention policy; seeded defaults for org_acme_01 are 30/90/true/60.
	code, body, raw := e.do(t, http.MethodGet, "/api/v1/orgs/org_acme_01/observability/retention", viewer, nil)
	if code != 200 {
		t.Fatalf("GET retention as viewer expected 200, got %d: %s", code, raw)
	}
	pol := body["policy"].(map[string]any)
	if int(pol["log_retention_days"].(float64)) != 30 || int(pol["metric_retention_days"].(float64)) != 90 {
		t.Fatalf("unexpected default retention policy: %+v", pol)
	}

	// 2. Viewer cannot PUT retention policy (403).
	if code, _, _ := e.do(t, http.MethodPut, "/api/v1/orgs/org_acme_01/observability/retention", viewer, map[string]any{
		"log_retention_days": 14,
	}); code != 403 {
		t.Fatalf("PUT retention as viewer expected 403, got %d", code)
	}

	// 3. Invalid bounds rejected with 400.
	if code, _, _ := e.do(t, http.MethodPut, "/api/v1/orgs/org_acme_01/observability/retention", admin, map[string]any{
		"log_retention_days": 0,
	}); code != 400 {
		t.Fatalf("expected 400 for log_retention_days=0, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPut, "/api/v1/orgs/org_acme_01/observability/retention", admin, map[string]any{
		"metric_retention_days": 5000,
	}); code != 400 {
		t.Fatalf("expected 400 for metric_retention_days=5000, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPut, "/api/v1/orgs/org_acme_01/observability/retention", admin, map[string]any{
		"prune_interval_minutes": 2,
	}); code != 400 {
		t.Fatalf("expected 400 for prune_interval_minutes=2, got %d", code)
	}

	// 4. Admin updates retention policy and audit log is recorded.
	code, updBody, raw := e.do(t, http.MethodPut, "/api/v1/orgs/org_acme_01/observability/retention", admin, map[string]any{
		"log_retention_days":     14,
		"metric_retention_days":  45,
		"auto_prune_enabled":     true,
		"prune_interval_minutes": 30,
	})
	if code != 200 {
		t.Fatalf("PUT retention expected 200, got %d: %s", code, raw)
	}
	updPol := updBody["policy"].(map[string]any)
	if int(updPol["log_retention_days"].(float64)) != 14 ||
		int(updPol["metric_retention_days"].(float64)) != 45 ||
		int(updPol["prune_interval_minutes"].(float64)) != 30 {
		t.Fatalf("unexpected updated policy: %+v", updPol)
	}

	// Seed old + fresh logs and old + fresh metric rollups.
	now := time.Now().UTC()
	_ = st.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        "olog_old_ret_1",
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "info",
		Component: "deploy",
		Message:   "expired log entry",
		CreatedAt: now.Add(-20 * 24 * time.Hour),
	})
	_ = st.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        "olog_fresh_ret_1",
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "info",
		Component: "deploy",
		Message:   "fresh log entry",
		CreatedAt: now.Add(-2 * 24 * time.Hour),
	})
	_, _ = st.UpsertObservabilityMetricRollup(context.Background(), domain.ObservabilityMetricRollup{
		BucketStart:   now.Add(-60 * 24 * time.Hour).Truncate(time.Hour),
		WindowMinutes: 60,
		TotalRequests: 111,
	})
	_, _ = st.UpsertObservabilityMetricRollup(context.Background(), domain.ObservabilityMetricRollup{
		BucketStart:   now.Add(-3 * 24 * time.Hour).Truncate(time.Hour),
		WindowMinutes: 60,
		TotalRequests: 222,
	})

	// 5. Viewer cannot prune (403).
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/orgs/org_acme_01/observability/prune", viewer, nil); code != 403 {
		t.Fatalf("POST prune as viewer expected 403, got %d", code)
	}

	// 6. Admin runs manual prune; old log & old metric rollup are pruned, fresh ones remain, last_pruned_at set.
	code, pruneBody, raw := e.do(t, http.MethodPost, "/api/v1/orgs/org_acme_01/observability/prune", admin, nil)
	if code != 200 {
		t.Fatalf("POST prune expected 200, got %d: %s", code, raw)
	}
	if int64(pruneBody["pruned_logs"].(float64)) < 1 {
		t.Fatalf("expected pruned_logs >= 1, got %v", pruneBody["pruned_logs"])
	}
	if int64(pruneBody["pruned_metrics"].(float64)) < 1 {
		t.Fatalf("expected pruned_metrics >= 1, got %v", pruneBody["pruned_metrics"])
	}
	if pruneBody["pruned_at"] == nil {
		t.Fatalf("expected pruned_at in response: %+v", pruneBody)
	}

	// Verify fresh records remain.
	remainingLogs, _ := st.QueryObservabilityLogs(context.Background(), domain.ObservabilityLogFilter{
		OrgID: "org_acme_01",
		Query: "fresh log entry",
	})
	if len(remainingLogs) != 1 {
		t.Fatalf("expected 1 fresh log remaining, got %d", len(remainingLogs))
	}
	remainingRollups, _ := st.ListObservabilityMetricRollups(context.Background(), 20)
	if len(remainingRollups) != 1 || remainingRollups[0].TotalRequests != 222 {
		t.Fatalf("expected only fresh rollup (222 reqs) remaining, got %+v", remainingRollups)
	}

	// Verify audit logs contain observability.retention_updated and observability.pruned.
	code, auditBody, raw := e.do(t, http.MethodGet, "/api/v1/orgs/org_acme_01/audit-logs?limit=20", admin, nil)
	if code != 200 {
		t.Fatalf("GET audit-logs expected 200, got %d: %s", code, raw)
	}
	var sawUpdate, sawPrune bool
	for _, item := range auditBody["audit_logs"].([]any) {
		m := item.(map[string]any)
		if m["action"] == "observability.retention_updated" {
			sawUpdate = true
		}
		if m["action"] == "observability.pruned" {
			sawPrune = true
		}
	}
	if !sawUpdate || !sawPrune {
		t.Fatalf("expected audit events observability.retention_updated & observability.pruned, got update=%v prune=%v", sawUpdate, sawPrune)
	}

	// 7. Background StartRetentionPruner prunes expired records automatically and stops cleanly on cancel.
	_ = st.InsertObservabilityLog(context.Background(), domain.ObservabilityLog{
		ID:        "olog_auto_prune_old",
		OrgID:     "org_acme_01",
		ProjectID: "prj_edge_01",
		Level:     "warn",
		Component: "jobs",
		Message:   "auto-prune-target",
		CreatedAt: now.Add(-30 * 24 * time.Hour),
	})
	// Reset last_pruned_at to nil so the scheduler immediately considers org_acme_01 due.
	polRec, _, _ := st.GetObservabilityRetentionPolicy(context.Background(), "org_acme_01")
	polRec.LastPrunedAt = nil
	_, _ = st.UpsertObservabilityRetentionPolicy(context.Background(), polRec)

	prunerCtx, cancelPruner := context.WithCancel(context.Background())
	obs.StartRetentionPruner(prunerCtx, st, 15*time.Millisecond)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		found, _ := st.QueryObservabilityLogs(context.Background(), domain.ObservabilityLogFilter{
			OrgID: "org_acme_01",
			Query: "auto-prune-target",
		})
		if len(found) == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancelPruner()
	left, _ := st.QueryObservabilityLogs(context.Background(), domain.ObservabilityLogFilter{
		OrgID: "org_acme_01",
		Query: "auto-prune-target",
	})
	if len(left) != 0 {
		t.Fatalf("expected background pruner to delete auto-prune-target, still found %d", len(left))
	}
}
