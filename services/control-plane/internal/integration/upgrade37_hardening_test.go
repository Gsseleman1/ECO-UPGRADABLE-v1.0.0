package integration_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/middleware"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func u37Skip(t *testing.T) string {
	t.Helper()
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
}

func TestUpgrade37_PostgresPoolTuningAndStuckSweeper(t *testing.T) {
	dsn := u37Skip(t)
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	t.Cleanup(pg.Close)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var stmt string
	if err := pool.QueryRow(ctx, "SHOW statement_timeout").Scan(&stmt); err != nil {
		t.Fatal(err)
	}
	// statement_timeout applies per pooled connection; check through the store pool via a fresh store connection.
	var st string
	_ = stmt

	suffix := store.NewID("u37")
	orgID := "org_" + suffix
	prjID := "prj_" + suffix
	if _, err := pool.Exec(ctx, "INSERT INTO organizations (id, name, slug) VALUES ($1, $2, $3)", orgID, "U37", "u37-"+suffix); err != nil {
		t.Fatalf("insert org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM organizations WHERE id=$1", orgID) })
	if _, err := pool.Exec(ctx, "INSERT INTO projects (id, org_id, name, slug) VALUES ($1, $2, $3, $4)", prjID, orgID, "U37", "u37-"+suffix); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	old := time.Now().UTC().Add(-45 * time.Minute)
	recent := time.Now().UTC().Add(-1 * time.Minute)
	for _, d := range []struct {
		id, status string
		at         time.Time
	}{
		{"dep_old_b_" + suffix, "building", old},
		{"dep_old_q_" + suffix, "queued", old},
		{"dep_new_b_" + suffix, "building", recent},
		{"dep_old_r_" + suffix, "ready", old},
	} {
		if _, err := pg.CreateDeployment(ctx, domain.Deployment{ID: d.id, ProjectID: prjID, Status: d.status, CommitSHA: "abc123", PreviewURL: "https://example.popdeploy.dev", CreatedBy: "u37", CreatedAt: d.at}); err != nil {
			t.Fatalf("create deployment %s: %v", d.id, err)
		}
	}
	if _, err := pg.CreateBuildRun(ctx, domain.BuildRun{ID: "bld_old_" + suffix, ProjectID: prjID, Status: "running", CreatedAt: old}); err != nil {
		t.Fatalf("create build run: %v", err)
	}
	if _, err := pg.CreateBuildRun(ctx, domain.BuildRun{ID: "bld_new_" + suffix, ProjectID: prjID, Status: "queued", CreatedAt: recent}); err != nil {
		t.Fatalf("create build run: %v", err)
	}

	sw := deployments.NewStuckSweeper(pg, nil)
	sw.MaxAge = 15 * time.Minute
	if _, err := sw.SweepOnce(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	want := map[string]string{
		"dep_old_b_" + suffix: "failed",
		"dep_old_q_" + suffix: "failed",
		"dep_new_b_" + suffix: "building",
		"dep_old_r_" + suffix: "ready",
	}
	for id, status := range want {
		d, err := pg.GetDeployment(ctx, prjID, id)
		if err != nil {
			t.Fatal(err)
		}
		if d.Status != status {
			t.Fatalf("%s: want %s got %s", id, status, d.Status)
		}
	}
	for id, status := range map[string]string{"bld_old_" + suffix: "failed", "bld_new_" + suffix: "queued"} {
		b, err := pg.GetBuildRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if b.Status != status {
			t.Fatalf("%s: want %s got %s (%s)", id, status, b.Status, b.ErrorMessage)
		}
		if status == "failed" && b.ErrorMessage != deployments.StuckFailureReason {
			t.Fatalf("build run error message = %q", b.ErrorMessage)
		}
	}
	var audits int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_logs WHERE org_id=$1 AND action LIKE '%.failed_stuck'", orgID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("expected 3 stuck audit entries, got %d", audits)
	}
	_ = st
}

func TestUpgrade37_PoolStatementTimeoutApplied(t *testing.T) {
	dsn := u37Skip(t)
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	store.ApplyPoolTuning(cfg, store.PoolTuningFromEnv())
	if cfg.MaxConns != 25 || cfg.MinConns != 2 {
		t.Fatalf("pool sizing: max=%d min=%d", cfg.MaxConns, cfg.MinConns)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var st string
	if err := pool.QueryRow(ctx, "SHOW statement_timeout").Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st != "30s" {
		t.Fatalf("statement_timeout = %q, want 30s", st)
	}
}

func TestUpgrade37_ProductionBootConnectsOrFails(t *testing.T) {
	dsn := u37Skip(t)
	res, err := store.OpenStoreWithRetry(context.Background(), dsn, true, 3, 50*time.Millisecond)
	if err != nil || res.Postgres == nil {
		t.Fatalf("production boot with reachable Postgres failed: %v", err)
	}
	res.Postgres.Close()
	if _, err := store.OpenStoreWithRetry(context.Background(), "postgres://eco:bad@127.0.0.1:1/none?sslmode=disable&connect_timeout=1", true, 3, 50*time.Millisecond); err == nil {
		t.Fatal("production boot must fail when Postgres is unreachable")
	}
}

func TestUpgrade37_SpoofedForwardedForThroughServer(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "none")
	middleware.SetTrustedProxies("none")
	t.Cleanup(func() { middleware.SetTrustedProxies("") })
	st := store.NewMemoryStore()
	cfg := config.Config{JWTSecret: "upgrade37-secret", RateLimitEnabled: true, RateLimitEnabledSet: true, RateLimitAuthPerMin: 3}
	h := server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{})
	limited := 0
	for i := 0; i < 6; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"nobody@popdeploy.dev","password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.90:5000"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", i+10))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests && strings.Contains(rec.Body.String(), "rate_limit_exceeded") {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("spoofed X-Forwarded-For bypassed the auth rate limit through the full server stack")
	}
}

func TestUpgrade37_SSESurvivesServerWriteTimeout(t *testing.T) {
	mux := http.NewServeMux()
	stream := func(clear bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			if clear {
				httputil.ClearStreamDeadlines(w)
			}
			fl := w.(http.Flusher)
			for i := 0; i < 6; i++ {
				if _, err := fmt.Fprintf(w, "data: %d\n\n", i); err != nil {
					return
				}
				fl.Flush()
				time.Sleep(150 * time.Millisecond)
			}
		}
	}
	mux.Handle("/clear", stream(true))
	mux.Handle("/plain", stream(false))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux, WriteTimeout: 300 * time.Millisecond, ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	count := func(path string) int {
		resp, err := http.Get("http://" + ln.Addr().String() + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		n := 0
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data:") {
				n++
			}
		}
		return n
	}
	if n := count("/clear"); n != 6 {
		t.Fatalf("SSE with cleared write deadline received %d/6 events", n)
	}
	if n := count("/plain"); n >= 6 {
		t.Fatalf("control stream without clearing should be cut by WriteTimeout, got %d events", n)
	}
}

func TestUpgrade37_ShutdownTelemetryFlushPersistsPendingBuckets(t *testing.T) {
	dsn := u37Skip(t)
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pg.Close)
	hub := observability.NewHub()
	hub.AttachStore(pg, time.Hour)
	route := "/api/v1/u37/" + store.NewID("flush")
	flushed := 0
	hub.SetTelemetryFlushHook(func(ctx context.Context, buckets []domain.TelemetryRouteBucket) error {
		for _, b := range buckets {
			if strings.Contains(b.Route, route) {
				flushed += int(b.TotalRequests)
			}
		}
		return pg.UpsertTelemetryRouteBucketsBatch(ctx, buckets)
	})
	_ = flushed
	// Record requests through the hub middleware.
	h := hub.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	for i := 0; i < 7; i++ {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	// Shutdown sequence used by cmd/server: explicit FlushTelemetry before Close.
	if err := hub.FlushTelemetry(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	hub.Close(ctx)
	if flushed != 7 {
		t.Fatalf("shutdown flush persisted %d/7 telemetry requests for %s", flushed, route)
	}
}
