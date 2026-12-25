package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
	"github.com/eco-upgradable/control-plane/internal/webhooks"
)

func TestBatch4WebhooksAndDBLifecycleInPostgres(t *testing.T) {
	requireIntegration(t)
	st, dsn := setupPostgres(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bus, err := jobs.ConnectNATS(ctx, natsURL())
	if err != nil {
		t.Fatalf("connect nats: %v", err)
	}
	defer bus.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	stepDelay := 20 * time.Millisecond
	obs := observability.NewHub()
	eng := upgrades.NewEngine(st, stepDelay)
	mgr := jobs.NewManager(bus, st, eng, stepDelay, logger)
	disp := webhooks.NewDispatcher(st, obs, "stub", logger)
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, JobStepDelayMs: 20, AllowPrivateNetworkProbes: true}
	newSrv := func(s store.Store, m *jobs.Manager) *httptest.Server {
		return httptest.NewServer(server.New(cfg, s, logger, server.Deps{R2: storage.NewStubR2Client("https://it.r2.cloudflarestorage.com", "", "", ""), Jobs: m, Obs: obs, Webhooks: disp}))
	}
	srv := newSrv(st, mgr)
	d := httpDoer{t, srv}
	_, login := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	owner := login["token"].(string)
	_, vlogin := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "auditor@acmecloud.dev"})
	viewer := vlogin["token"].(string)

	waitDB := func(dd httpDoer, id, want string) {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if _, got := dd.do(http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+id, owner, nil); got["status"] == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("database %s did not reach %s", id, want)
	}

	// webhooks persisted
	code, wh := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", owner, map[string]any{"url": "https://hooks.example.com/it", "secret": "it-secret", "events": []string{"deployment.*", "upgrade.*"}})
	if code != 201 {
		t.Fatalf("create webhook: %d %v", code, wh)
	}
	whID := wh["id"].(string)
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM webhooks WHERE id=$1 AND secret='it-secret' AND enabled AND events ? 'deployment.*'", whID); n != 1 {
		t.Fatalf("webhook row not persisted")
	}
	if code, _ := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", viewer, map[string]any{"url": "https://hooks.example.com/viewer"}); code != 403 {
		t.Fatalf("viewer create webhook should be 403, got %d", code)
	}

	code, _ = d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", owner, map[string]string{"branch": "webhooks"})
	if code != 202 {
		t.Fatalf("deploy: %d", code)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if pgCount(t, dsn, "SELECT COUNT(DISTINCT event_type) FROM webhook_deliveries WHERE webhook_id=$1 AND event_type IN ('deployment.queued','deployment.ready') AND status='stubbed' AND signature LIKE 'sha256=%'", whID) == 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	disp.Wait()
	if n := pgCount(t, dsn, "SELECT COUNT(DISTINCT event_type) FROM webhook_deliveries WHERE webhook_id=$1 AND event_type IN ('deployment.queued','deployment.ready') AND status='stubbed' AND response_code=200", whID); n != 2 {
		t.Fatalf("expected queued+ready stubbed deliveries persisted, got %d distinct", n)
	}
	code, ping := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks/"+whID+"/test", owner, nil)
	if code != 200 || ping["event_type"] != "webhook.test" {
		t.Fatalf("test ping: %d %v", code, ping)
	}
	code, upd := d.do(http.MethodPatch, "/api/v1/projects/prj_edge_01/webhooks/"+whID, owner, map[string]any{"description": "it hook"})
	if code != 200 || upd["description"] != "it hook" {
		t.Fatalf("patch webhook: %d %v", code, upd)
	}

	// upgrade events
	code, run := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/apply", owner, map[string]any{"target_version": "2.5.0", "strategy": "blue-green"})
	if code != 202 {
		t.Fatalf("apply upgrade: %d %v", code, run)
	}
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if pgCount(t, dsn, "SELECT COUNT(*) FROM webhook_deliveries WHERE webhook_id=$1 AND event_type='upgrade.completed'", whID) >= 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	disp.Wait()
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM webhook_deliveries WHERE webhook_id=$1 AND event_type='upgrade.started'", whID); n < 1 {
		t.Errorf("upgrade.started delivery not persisted")
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM webhook_deliveries WHERE webhook_id=$1 AND event_type='upgrade.completed'", whID); n < 1 {
		t.Errorf("upgrade.completed delivery not persisted")
	}

	// database lifecycle persisted
	code, db := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/databases", owner, map[string]any{"name": "it-lifecycle", "tier": "small"})
	if code != 202 {
		t.Fatalf("create db: %d %v", code, db)
	}
	dbID := db["id"].(string)
	base := "/api/v1/projects/prj_edge_01/databases/" + dbID
	waitDB(d, dbID, "running")
	code, pausing := d.do(http.MethodPost, base+"/pause", owner, nil)
	if code != 202 || pausing["status"] != "pausing" {
		t.Fatalf("pause: %d %v", code, pausing)
	}
	if code, _ := d.do(http.MethodPost, base+"/pause", owner, nil); code != 409 {
		t.Fatalf("double pause should be 409, got %d", code)
	}
	waitDB(d, dbID, "paused")
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM database_instances WHERE id=$1 AND status='paused' AND paused_at IS NOT NULL AND wal_lsn <> ''", dbID); n != 1 {
		t.Fatalf("paused_at/wal_lsn not persisted")
	}
	code, resuming := d.do(http.MethodPost, base+"/resume", owner, nil)
	if code != 202 || resuming["status"] != "resuming" {
		t.Fatalf("resume: %d %v", code, resuming)
	}
	waitDB(d, dbID, "running")
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM database_instances WHERE id=$1 AND status='running' AND resumed_at IS NOT NULL", dbID); n != 1 {
		t.Fatalf("resumed_at not persisted")
	}
	code, br := d.do(http.MethodPost, base+"/branch", owner, map[string]any{"branch_name": "it-lifecycle-feature", "point_in_time": time.Now().UTC().Format(time.RFC3339Nano)})
	if code != 202 || br["parent_id"] != dbID {
		t.Fatalf("branch: %d %v", code, br)
	}
	brID := br["id"].(string)
	waitDB(d, brID, "running")
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM database_instances WHERE id=$1 AND parent_id=$2 AND parent_db_id=$2 AND branch_name='it-lifecycle-feature' AND branch_point_lsn LIKE '%/%' AND branch_point_in_time IS NOT NULL AND tier='small'", brID, dbID); n != 1 {
		t.Fatalf("branch lineage columns not persisted")
	}

	// settings persisted
	if code, p := d.do(http.MethodPatch, "/api/v1/projects/prj_edge_01", owner, map[string]any{"slug": "edge-it", "metadata": map[string]any{"team": "platform"}}); code != 200 || p["slug"] != "edge-it" {
		t.Fatalf("project settings: %d %v", code, p)
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM projects WHERE id='prj_edge_01' AND slug='edge-it' AND metadata->>'team'='platform'"); n != 1 {
		t.Fatalf("project slug/metadata not persisted")
	}
	if code, o := d.do(http.MethodPatch, "/api/v1/orgs/org_acme_01", owner, map[string]any{"slug": "acme-it"}); code != 200 || o["slug"] != "acme-it" {
		t.Fatalf("org slug: %d %v", code, o)
	}

	srv.Close()

	// restart: new store + server on same database
	st2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	bus2 := jobs.NewInMemoryJobBus()
	mgr2 := jobs.NewManager(bus2, st2, upgrades.NewEngine(st2, stepDelay), stepDelay, logger)
	srv2 := newSrv(st2, mgr2)
	defer srv2.Close()
	d = httpDoer{t, srv2}
	code, list := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks", viewer, nil)
	if code != 200 || len(list["webhooks"].([]any)) != 1 {
		t.Fatalf("webhooks after restart: %d %v", code, list)
	}
	code, del := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+whID+"/deliveries", viewer, nil)
	if code != 200 || len(del["deliveries"].([]any)) < 4 {
		t.Fatalf("deliveries after restart: %d %v", code, del)
	}
	_, child := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+brID, viewer, nil)
	if child["parent_id"] != dbID || child["branch_name"] != "it-lifecycle-feature" || !strings.Contains(child["branch_point_lsn"].(string), "/") {
		t.Fatalf("branch lineage after restart: %v", child)
	}
	_, parent := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+dbID, viewer, nil)
	if parent["resumed_at"] == nil || parent["paused_at"] == nil {
		t.Fatalf("pause/resume timestamps after restart: %v", parent)
	}

	// observability endpoints
	code, logs := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/logs?limit=20", viewer, nil)
	if code != 200 || len(logs["logs"].([]any)) == 0 {
		t.Fatalf("project logs: %d %v", code, logs)
	}
	if code, m := d.do(http.MethodGet, "/api/v1/observability/metrics", viewer, nil); code != 200 || m["http"] == nil {
		t.Fatalf("metrics: %d", code)
	}
	resp, err := http.Get(srv2.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain; version=0.0.4") || !strings.Contains(string(body), "eco_webhook_deliveries_total") {
		t.Fatalf("prometheus endpoint: %d %s", resp.StatusCode, string(body))
	}

	if code, _ := d.do(http.MethodDelete, "/api/v1/projects/prj_edge_01/webhooks/"+whID, owner, nil); code != 200 {
		t.Fatalf("delete webhook: %d", code)
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM webhook_deliveries WHERE webhook_id=$1", whID); n != 0 {
		t.Fatalf("deliveries not cascaded on webhook delete")
	}
	t.Logf("batch4 persistence verified in %s", dsn)
}
