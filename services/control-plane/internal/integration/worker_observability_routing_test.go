package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestIntegrationWorkerRoutingAndLogsPostgres verifies migration 024_worker_routing_observability.sql
// (idempotent re-apply), custom_domains worker routing columns, and worker_runtime_logs persistence.
func TestIntegrationWorkerRoutingAndLogsPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	mig, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", "024_worker_routing_observability.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(mig)); err != nil {
		t.Fatalf("re-apply 024_worker_routing_observability.sql: %v", err)
	}

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()

	// Create a verified custom domain and test bind-worker over HTTP against real Postgres
	d, err := pg.CreateCustomDomain(ctx, domain.CustomDomain{
		ProjectID:         "prj_edge_01",
		Hostname:          "edge-route.example.co.tz",
		TargetType:        "worker",
		VerificationToken: "popdeploy-verify=u3",
		CNAMETarget:       "edge.popdeploy.dev",
		DNSVerified:       true,
		SSLStatus:         "active",
	})
	if err != nil {
		t.Fatalf("create verified domain: %v", err)
	}
	if d.WorkerRouteStatus != "pending" {
		t.Fatalf("expected default worker_route_status=pending, got %q", d.WorkerRouteStatus)
	}

	h := server.NewHandler(config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}}, pg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	owner := neonLogin(t, h, "gidion@acmecloud.dev")

	// Bind domain to Worker
	rec, body := neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+d.ID+"/bind-worker", owner, map[string]any{"worker_script_name": "edge-commerce-api"})
	if rec.Code != http.StatusOK {
		t.Fatalf("bind-worker: %d %s", rec.Code, rec.Body.String())
	}
	domObj := body["domain"].(map[string]any)
	if domObj["worker_route_status"] != "active" || domObj["worker_script_name"] != "edge-commerce-api" {
		t.Fatalf("unexpected bound domain: %+v", domObj)
	}

	// Probe worker and verify persistence in worker_runtime_logs
	rec, body = neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/workers/logs/probe", owner, map[string]any{"path": "/healthz"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}

	rec, body = neonDo(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/workers/logs?q=healthz", owner, nil)
	if rec.Code != http.StatusOK || len(body["logs"].([]any)) != 1 {
		t.Fatalf("query logs: %d %s", rec.Code, rec.Body.String())
	}

	rec, body = neonDo(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/workers/metrics?window=7d", owner, nil)
	if rec.Code != http.StatusOK || body["window"] != "7d" || body["source"] != "stub" {
		t.Fatalf("metrics: %d %s", rec.Code, rec.Body.String())
	}
}
