// Package integration exercises the control plane against the local Docker Compose stack
// (Postgres 17, Redis 7, NATS 2 JetStream) or equivalent native services.
//
// Every test skips unless ECO_INTEGRATION=1, so a plain `go test ./...` stays green without Docker.
// Environment overrides: DATABASE_URL, NATS_URL, REDIS_URL, ECO_REPO_ROOT.
package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func requireIntegration(t *testing.T) {
	t.Helper()
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run against the local Docker Compose stack")
	}
}

func databaseURL() string {
	return envOr("DATABASE_URL", "postgres://eco:eco_dev_password@localhost:5432/eco_upgradable?sslmode=disable")
}
func natsURL() string  { return envOr("NATS_URL", "nats://localhost:4222") }
func redisURL() string { return envOr("REDIS_URL", "redis://localhost:6379") }

func repoRoot(t *testing.T) string {
	t.Helper()
	if r := os.Getenv("ECO_REPO_ROOT"); r != "" {
		return r
	}
	wd, _ := os.Getwd()
	for dir := wd; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "migrations")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "seeds")); err == nil {
				return dir
			}
		}
		if filepath.Dir(dir) == dir {
			t.Fatal("could not locate repo root containing migrations/ and seeds/; set ECO_REPO_ROOT")
		}
	}
}

// setupPostgres creates a fresh database, applies all migrations (001-012) and the demo seed (twice, to prove idempotency).
func setupPostgres(t *testing.T) (*store.PostgresStore, string) {
	t.Helper()
	ctx := context.Background()
	base := databaseURL()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect postgres (%s): %v", base, err)
	}
	dbName := fmt.Sprintf("eco_it_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		admin.Close(ctx)
		t.Fatalf("create database: %v", err)
	}
	admin.Close(ctx)

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + dbName
	dsn := u.String()

	t.Cleanup(func() {
		a, err := pgx.Connect(context.Background(), base)
		if err == nil {
			_, _ = a.Exec(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			a.Close(context.Background())
		}
	})

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect %s: %v", dbName, err)
	}
	defer conn.Close(ctx)

	root := repoRoot(t)
	files, err := filepath.Glob(filepath.Join(root, "migrations", "*.sql"))
	if err != nil || len(files) < 8 {
		t.Fatalf("expected migrations 001-012, found %v (%v)", files, err)
	}
	sort.Strings(files)
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(f), err)
		}
		t.Logf("applied %s", filepath.Base(f))
	}
	seed, err := os.ReadFile(filepath.Join(root, "seeds", "demo_seed.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := conn.Exec(ctx, string(seed)); err != nil {
			t.Fatalf("seed pass %d: %v", i+1, err)
		}
	}
	var version string
	_ = conn.QueryRow(ctx, "SHOW server_version").Scan(&version)
	t.Logf("postgres server_version=%s database=%s", version, dbName)

	st, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, dsn
}

func TestPostgresMigrationsSeedAndCRUD(t *testing.T) {
	requireIntegration(t)
	st, _ := setupPostgres(t)
	ctx := context.Background()

	// orgs / members
	orgs, err := st.ListOrgsForUser(ctx, "usr_owner_01")
	if err != nil || len(orgs) != 1 || orgs[0].ID != "org_acme_01" {
		t.Fatalf("seeded orgs: %v %v", orgs, err)
	}
	members, err := st.ListOrgMembers(ctx, "org_acme_01")
	if err != nil || len(members) != 4 {
		t.Fatalf("seeded members: %d %v", len(members), err)
	}
	user, err := st.FindOrCreateUser(ctx, "it-user@example.com", "IT User")
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrg(ctx, domain.Organization{Name: "Integration Org", Slug: "integration-org"}, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertOrgMember(ctx, org.ID, "usr_dev_03", domain.RoleDeveloper); err != nil {
		t.Fatal(err)
	}
	if role, err := st.GetOrgMemberRole(ctx, org.ID, "usr_dev_03"); err != nil || role != domain.RoleDeveloper {
		t.Fatalf("member role: %v %v", role, err)
	}

	// projects
	proj, err := st.CreateProject(ctx, domain.Project{OrgID: org.ID, Name: "IT Project", Slug: "it-project", Region: "auto", PlatformVersion: "2.4.0", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	proj.Name = "IT Project Renamed"
	if p, err := st.UpdateProject(ctx, proj); err != nil || p.Name != "IT Project Renamed" {
		t.Fatalf("update project: %v %v", p, err)
	}
	if list, err := st.ListProjectsByOrg(ctx, org.ID); err != nil || len(list) != 1 {
		t.Fatalf("list projects: %v %v", list, err)
	}

	// R2 buckets
	bkt, err := st.CreateBucket(ctx, domain.R2Bucket{ProjectID: proj.ID, Name: "it-bucket", Jurisdiction: "eu"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertObject(ctx, domain.R2Object{BucketID: bkt.ID, ObjectKey: "a/b.txt", ContentType: "text/plain", SizeBytes: 12, ETag: "abc"}); err != nil {
		t.Fatal(err)
	}
	if objs, err := st.ListObjects(ctx, bkt.ID); err != nil || len(objs) != 1 {
		t.Fatalf("objects: %v %v", objs, err)
	}
	if err := st.DeleteObject(ctx, bkt.ID, "a/b.txt"); err != nil {
		t.Fatal(err)
	}

	// databases
	db, err := st.CreateDatabase(ctx, domain.DatabaseInstance{ProjectID: proj.ID, Name: "it-db", Engine: "postgres", Version: "17", Tier: "nano", Region: "auto", Status: "provisioning", PoolingEnabled: true, StorageGB: 1})
	if err != nil {
		t.Fatal(err)
	}
	db.Status = "paused"
	if d, err := st.UpdateDatabase(ctx, db); err != nil || d.Status != "paused" {
		t.Fatalf("update db: %v %v", d, err)
	}

	// upgrades: paused status + staged fields (migration 006)
	releases, err := st.ListUpgradeReleases(ctx)
	if err != nil || len(releases) == 0 {
		t.Fatalf("releases: %d %v", len(releases), err)
	}
	now := time.Now().UTC()
	run, err := st.CreateUpgradeRun(ctx, domain.UpgradeRun{
		ProjectID: proj.ID, FromVersion: "2.4.0", ToVersion: "2.5.0", Strategy: "canary", Status: "paused",
		Steps: []domain.UpgradeStep{{Name: "canary_10", Status: "paused", TrafficPercent: 10}}, InitiatedBy: user.ID, StartedAt: now,
		AutoAdvance: false, CurrentStage: "canary_10", TrafficPercent: 10, AwaitingAdvance: true, JobID: "job_it",
		Health: &domain.UpgradeHealth{ErrorRatePct: 0.1, P95LatencyMs: 42, Healthy: true}, Logs: []string{"waiting at gate"},
	})
	if err != nil {
		t.Fatalf("create paused run: %v", err)
	}
	got, err := st.GetUpgradeRun(ctx, proj.ID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "paused" || got.AutoAdvance || got.CurrentStage != "canary_10" || got.TrafficPercent != 10 || !got.AwaitingAdvance || got.JobID != "job_it" || got.Health == nil || got.Health.P95LatencyMs != 42 || len(got.Logs) != 1 {
		t.Fatalf("staged fields not persisted: %+v", got)
	}
	got.Status, got.TrafficPercent, got.AwaitingAdvance = "completed", 100, false
	if _, err := st.UpdateUpgradeRun(ctx, got); err != nil {
		t.Fatal(err)
	}
	if runs, err := st.ListUpgradeRuns(ctx, proj.ID); err != nil || len(runs) != 1 || runs[0].TrafficPercent != 100 {
		t.Fatalf("list runs: %+v %v", runs, err)
	}

	// deletes cascade
	if err := st.DeleteBucket(ctx, proj.ID, bkt.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDatabase(ctx, proj.ID, db.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteProject(ctx, proj.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteOrg(ctx, org.ID); err != nil {
		t.Fatal(err)
	}
}

func TestNATSJetStreamBusPublishConsumeAck(t *testing.T) {
	requireIntegration(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	bus, err := jobs.ConnectNATS(ctx, natsURL())
	if err != nil {
		t.Fatalf("connect nats %s: %v", natsURL(), err)
	}
	defer bus.Close()
	name, _, err := bus.StreamInfo(ctx)
	if err != nil || name != jobs.StreamName {
		t.Fatalf("stream: %q %v", name, err)
	}

	// Use a dedicated subject-scoped consumer via the bus Subscribe on eco.jobs.databases.
	received := make(chan jobs.Envelope, 4)
	acked := make(chan error, 4)
	if err := bus.Subscribe(ctx, jobs.SubjectDatabases, func(_ context.Context, d jobs.Delivery) {
		received <- d.Envelope()
		acked <- d.Ack()
	}); err != nil {
		t.Fatal(err)
	}
	id := jobs.NewID("job_it")
	env := jobs.Envelope{JobID: id, ProjectID: "prj_edge_01", Subject: jobs.SubjectDatabases, Type: "database.provision", ResourceID: "db_it", MaxAttempts: 3, EnqueuedAt: time.Now().UTC()}
	if err := bus.Publish(ctx, env); err != nil {
		t.Fatal(err)
	}
	// Duplicate publish with the same Nats-Msg-Id must be deduplicated within the window.
	if err := bus.Publish(ctx, env); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got.JobID != id || got.Type != "database.provision" {
			t.Fatalf("unexpected envelope: %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for consumed job")
	}
	if err := <-acked; err != nil {
		t.Fatalf("ack: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case dup := <-received:
		if dup.JobID == id {
			t.Fatalf("duplicate message delivered despite Nats-Msg-Id: %+v", dup)
		}
	default:
	}
	t.Logf("stream %s: published, consumed and acked %s", name, id)
}

func TestRedisPing(t *testing.T) {
	requireIntegration(t)
	u, err := url.Parse(redisURL())
	if err != nil {
		t.Fatal(err)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":6379"
	}
	conn, err := net.DialTimeout("tcp", host, 3*time.Second)
	if err != nil {
		t.Fatalf("dial redis %s: %v", host, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if u.User != nil {
		pw, _ := u.User.Password()
		if pw != "" {
			fmt.Fprintf(conn, "*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(pw), pw)
		}
	}
	if _, err := conn.Write([]byte("*1\r\n$4\r\nPING\r\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "+PONG" {
		t.Fatalf("redis ping reply %q err %v", line, err)
	}
}

type httpDoer struct {
	t   *testing.T
	srv *httptest.Server
}

func (d httpDoer) do(method, path, token string, body any) (int, map[string]any) {
	d.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, d.srv.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestHTTPEndToEndWithPostgresAndNATS(t *testing.T) {
	requireIntegration(t)
	st, _ := setupPostgres(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bus, err := jobs.ConnectNATS(ctx, natsURL())
	if err != nil {
		t.Fatalf("connect nats: %v", err)
	}
	defer bus.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	stepDelay := 20 * time.Millisecond
	mgr := jobs.NewManager(bus, st, upgrades.NewEngine(st, stepDelay), stepDelay, logger)
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, JobStepDelayMs: 20}
	h := server.New(cfg, st, logger, server.Deps{R2: storage.NewStubR2Client("https://it.r2.cloudflarestorage.com", "", "", ""), Jobs: mgr})
	srv := httptest.NewServer(h)
	defer srv.Close()
	d := httpDoer{t, srv}

	code, health := d.do(http.MethodGet, "/healthz", "", nil)
	if code != 200 || health["backend"] != "postgres" {
		t.Fatalf("healthz: %d %v", code, health)
	}
	code, login := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "amara@acmecloud.dev"})
	if code != 200 {
		t.Fatalf("login: %d %v", code, login)
	}
	admin := login["token"].(string)

	waitJob := func(id string) map[string]any {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			c, j := d.do(http.MethodGet, "/api/v1/jobs/"+id, admin, nil)
			if c == 200 && (j["status"] == "completed" || j["status"] == "failed") {
				return j
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("job %s did not finish", id)
		return nil
	}

	// Async deployment through JetStream
	code, dep := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", admin, map[string]string{"branch": "integration"})
	if code != 202 || dep["job_id"] == nil {
		t.Fatalf("deployment: %d %v", code, dep)
	}
	if j := waitJob(dep["job_id"].(string)); j["status"] != "completed" {
		t.Fatalf("deployment job: %v", j)
	}

	// Async database provisioning
	code, db := d.do(http.MethodPost, "/api/v1/projects/prj_pay_02/databases", admin, map[string]any{"name": "it-async-db", "tier": "nano"})
	if code != 202 {
		t.Fatalf("database: %d %v", code, db)
	}
	waitJob(db["job_id"].(string))
	if _, got := d.do(http.MethodGet, "/api/v1/projects/prj_pay_02/databases/"+db["id"].(string), admin, nil); got["status"] != "running" {
		t.Fatalf("db status: %v", got["status"])
	}

	// R2 CORS / usage / presign-get
	code, _ = d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/usage", admin, nil)
	if code != 200 {
		t.Fatalf("usage: %d", code)
	}
	code, _ = d.do(http.MethodPut, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/cors", admin, map[string]any{"rules": []map[string]any{{"allowed_origins": []string{"https://acmecloud.dev"}, "allowed_methods": []string{"GET"}}}})
	if code != 200 {
		t.Fatalf("cors put: %d", code)
	}

	// Staged upgrade with manual gates, persisted in Postgres
	code, run := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/apply", admin, map[string]any{"target_version": "2.5.0", "strategy": "canary", "auto_advance": false})
	if code != 202 {
		t.Fatalf("apply: %d %v", code, run)
	}
	base := "/api/v1/projects/prj_edge_01/upgrades/" + run["id"].(string)
	waitRun := func(pred func(map[string]any) bool, what string) map[string]any {
		deadline := time.Now().Add(15 * time.Second)
		var r map[string]any
		for time.Now().Before(deadline) {
			_, r = d.do(http.MethodGet, base, admin, nil)
			if pred(r) {
				return r
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("run did not reach %s: %v", what, r)
		return nil
	}
	waitRun(func(r map[string]any) bool { return r["status"] == "paused" }, "10% gate")
	if code, r := d.do(http.MethodPost, base+"/advance", admin, nil); code != 200 {
		t.Fatalf("advance: %d %v", code, r)
	}
	waitRun(func(r map[string]any) bool { return r["status"] == "paused" && r["traffic_percent"] == float64(50) }, "50% gate")
	if code, r := d.do(http.MethodPost, base+"/advance", admin, nil); code != 200 {
		t.Fatalf("advance 2: %d %v", code, r)
	}
	done := waitRun(func(r map[string]any) bool { return r["status"] == "completed" }, "completed")
	if done["traffic_percent"] != float64(100) || done["auto_advance"] != false {
		t.Fatalf("completed run: %v", done)
	}
	if code, r := d.do(http.MethodPost, base+"/rollback", admin, nil); code != 200 || r["status"] != "rolled_back" {
		t.Fatalf("rollback: %d %v", code, r)
	}
	_, proj := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01", admin, nil)
	if proj["platform_version"] != "2.4.0" {
		t.Fatalf("rollback should restore 2.4.0, got %v", proj["platform_version"])
	}
	code, list := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/jobs", admin, nil)
	if code != 200 || list["bus"] != "nats-jetstream" || len(list["jobs"].([]any)) < 2 {
		t.Fatalf("jobs list: %d %v", code, list)
	}
}

// ---------- Batch 3: persistence of jobs, R2 bucket configs, usage events ----------

func pgCount(t *testing.T, dsn, query string, args ...any) int {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var n int
	if err := conn.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestBatch3PersistenceInPostgres(t *testing.T) {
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
	mgr := jobs.NewManager(bus, st, upgrades.NewEngine(st, stepDelay), stepDelay, logger)
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, JobStepDelayMs: 20}
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{R2: storage.NewStubR2Client("https://it.r2.cloudflarestorage.com", "", "", ""), Jobs: mgr}))
	d := httpDoer{t, srv}
	_, login := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "amara@acmecloud.dev"})
	admin := login["token"].(string)

	// jobs persisted
	code, dep := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", admin, map[string]string{"branch": "persist"})
	if code != 202 {
		t.Fatalf("deployment: %d %v", code, dep)
	}
	jobID := dep["job_id"].(string)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if pgCount(t, dsn, "SELECT COUNT(*) FROM jobs WHERE id=$1 AND status='completed'", jobID) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM jobs WHERE id=$1 AND status='completed' AND attempts>=1 AND jsonb_array_length(logs) >= 3 AND finished_at IS NOT NULL", jobID); n != 1 {
		t.Fatalf("job %s not persisted as completed", jobID)
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM jobs WHERE subject='eco.jobs.deployments' AND type='deployment.build'"); n < 1 {
		t.Fatalf("expected persisted deployment job rows, got %d", n)
	}
	stored, err := st.GetJob(ctx, jobID)
	if err != nil || stored.Status != "completed" || stored.Type != "deployment.build" || len(stored.Logs) < 3 {
		t.Fatalf("GetJob from postgres: %+v %v", stored, err)
	}
	srv.Close()

	// "Restart": new server + new store on the same database, no in-memory registry state.
	st2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	bus2 := jobs.NewInMemoryJobBus()
	mgr2 := jobs.NewManager(bus2, st2, upgrades.NewEngine(st2, stepDelay), stepDelay, logger)
	srv2 := httptest.NewServer(server.New(cfg, st2, logger, server.Deps{R2: storage.NewStubR2Client("https://it.r2.cloudflarestorage.com", "", "", ""), Jobs: mgr2}))
	defer srv2.Close()
	d = httpDoer{t, srv2}
	code, job := d.do(http.MethodGet, "/api/v1/jobs/"+jobID, admin, nil)
	if code != 200 || job["status"] != "completed" {
		t.Fatalf("job after restart: %d %v", code, job)
	}
	code, list := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/jobs", admin, nil)
	if code != 200 || len(list["jobs"].([]any)) < 1 {
		t.Fatalf("jobs list after restart: %d %v", code, list)
	}

	// R2 bucket config persistence
	code, bkt := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets", admin, map[string]any{"name": "persist-bucket", "jurisdiction": "eu", "public_access": false})
	if code != 201 {
		t.Fatalf("create bucket: %d %v", code, bkt)
	}
	bucketID := bkt["id"].(string)
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM r2_bucket_configs WHERE bucket_id=$1 AND jurisdiction='eu'", bucketID); n != 1 {
		t.Fatalf("bucket config not written on create")
	}
	code, _ = d.do(http.MethodPut, "/api/v1/projects/prj_edge_01/storage/buckets/"+bucketID+"/cors", admin, map[string]any{"rules": []map[string]any{{"allowed_origins": []string{"https://persist.dev"}, "allowed_methods": []string{"GET", "PUT"}, "max_age_seconds": 600}}})
	if code != 200 {
		t.Fatalf("put cors: %d", code)
	}
	code, pub := d.do(http.MethodPatch, "/api/v1/projects/prj_edge_01/storage/buckets/"+bucketID+"/public-access", admin, map[string]any{"public_access": true, "custom_domain": "assets.persist.dev"})
	if code != 200 || pub["public_access"] != true {
		t.Fatalf("patch public access: %d %v", code, pub)
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM r2_bucket_configs WHERE bucket_id=$1 AND public_access AND custom_domain='assets.persist.dev' AND cors_rules->0->'allowed_origins'->>0='https://persist.dev'", bucketID); n != 1 {
		t.Fatalf("cors/public access not persisted in r2_bucket_configs")
	}
	// fresh client instance simulates a restart of the stub R2 state
	srv3 := httptest.NewServer(server.New(cfg, st2, logger, server.Deps{R2: storage.NewStubR2Client("https://it.r2.cloudflarestorage.com", "", "", ""), Jobs: mgr2}))
	defer srv3.Close()
	d = httpDoer{t, srv3}
	code, cors := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/"+bucketID+"/cors", admin, nil)
	if code != 200 || len(cors["rules"].([]any)) != 1 {
		t.Fatalf("cors after restart: %d %v", code, cors)
	}
	code, buckets := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets", admin, nil)
	found := false
	for _, b := range buckets["buckets"].([]any) {
		m := b.(map[string]any)
		if m["id"] == bucketID {
			found = m["public_access"] == true && m["custom_domain"] == "assets.persist.dev" && len(m["cors_rules"].([]any)) == 1
		}
	}
	if code != 200 || !found {
		t.Fatalf("bucket list not hydrated from persisted config: %d %v", code, buckets)
	}
	_, vlogin := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "auditor@acmecloud.dev"})
	viewer := vlogin["token"].(string)
	if code, _ := d.do(http.MethodPatch, "/api/v1/projects/prj_edge_01/storage/buckets/"+bucketID+"/public-access", viewer, map[string]any{"public_access": false}); code != 403 {
		t.Fatalf("viewer patch public access should be 403, got %d", code)
	}
	if code, _ := d.do(http.MethodDelete, "/api/v1/projects/prj_edge_01/storage/buckets/"+bucketID, admin, nil); code != 200 {
		t.Fatalf("delete bucket: %d", code)
	}
	if n := pgCount(t, dsn, "SELECT COUNT(*) FROM r2_bucket_configs WHERE bucket_id=$1", bucketID); n != 0 {
		t.Fatalf("bucket config not cleaned up on delete")
	}

	// usage metering persistence
	d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", admin, map[string]string{"branch": "meter"})
	d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/presign", admin, map[string]any{"object_key": "meter.json"})
	d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/presign-get", admin, map[string]any{"object_key": "meter.json"})
	if code, ev := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/usage/events", admin, map[string]any{"meter": "custom.bandwidth_gb", "quantity": 3, "unit": "gb"}); code != 201 {
		t.Fatalf("custom usage event: %d %v", code, ev)
	}
	if code, _ := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/usage/events", viewer, map[string]any{"meter": "x"}); code != 403 {
		t.Fatalf("viewer custom event should be 403, got %d", code)
	}
	time.Sleep(200 * time.Millisecond)
	for _, m := range []string{"deployment.triggered", "r2.presign_put", "r2.presign_get", "custom.bandwidth_gb"} {
		if n := pgCount(t, dsn, "SELECT COUNT(*) FROM usage_events WHERE project_id='prj_edge_01' AND meter=$1 AND org_id='org_acme_01'", m); n < 1 {
			t.Errorf("usage event %s not persisted", m)
		}
	}
	code, usage := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/usage", viewer, nil)
	if code != 200 || len(usage["recent_events"].([]any)) < 4 || usage["summary"].(map[string]any)["total_events"].(float64) < 4 {
		t.Fatalf("project usage: %d %v", code, usage)
	}
	code, orgUsage := d.do(http.MethodGet, "/api/v1/orgs/org_acme_01/usage", viewer, nil)
	if code != 200 || orgUsage["summary"].(map[string]any)["total_events"].(float64) < 4 {
		t.Fatalf("org usage: %d %v", code, orgUsage)
	}
	t.Logf("batch3 persistence verified in %s", dsn)
}
