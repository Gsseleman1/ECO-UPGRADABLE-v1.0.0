package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/databases"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/domains"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/mediaopt"
	"github.com/eco-upgradable/control-plane/internal/middleware"
	"github.com/eco-upgradable/control-plane/internal/migrationsafety"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/waf"
	"github.com/jackc/pgx/v5/pgxpool"
)

func u38Skip(t *testing.T) string {
	t.Helper()
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	return u36DSN()
}

func u38Server(t *testing.T, mutate func(*config.Config), deps server.Deps) (*httptest.Server, *store.PostgresStore, *pgxpool.Pool, string) {
	t.Helper()
	dsn := u38Skip(t)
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
	cfg := config.Config{
		JWTSecret:                 "upgrade38-pg-secret-0123456789abcdef",
		EncryptionKey:             "0123456789abcdef0123456789abcdef",
		DatabaseURL:               dsn,
		TenantDatabaseURL:         dsn,
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	if deps.BaaSBroker == nil {
		deps.BaaSBroker = baas.NewRealtimeBroker()
	}
	srv := httptest.NewServer(server.New(cfg, pg, slog.New(slog.NewTextHandler(io.Discard, nil)), deps))
	t.Cleanup(srv.Close)
	return srv, pg, pool, dsn
}

// ---------- 1. Backups: durable dir + real restore ----------

func TestUpgrade38_BackupDurableDirAndRealRestore(t *testing.T) {
	dsn := u38Skip(t)
	ctx := context.Background()

	// Durable default resolution.
	t.Setenv("ECO_BACKUP_DIR", "")
	t.Setenv("BACKUP_DIR", "")
	dir := databases.ResolveBackupDir()
	if strings.HasPrefix(dir, "/tmp") {
		t.Fatalf("backup dir default must not be /tmp, got %s", dir)
	}
	if dir != databases.DefaultDurableBackupDir && dir != databases.FallbackBackupDir {
		t.Fatalf("unexpected default backup dir %s", dir)
	}
	custom := filepath.Join(t.TempDir(), "bk")
	t.Setenv("BACKUP_DIR", custom)
	if got := databases.ResolveBackupDir(); got != custom {
		t.Fatalf("BACKUP_DIR not honored: %s", got)
	}
	t.Setenv("BACKUP_DIR", "")
	if got := databases.ResolveConfiguredBackupDir("/proc/popdeploy-unwritable/backups"); strings.HasPrefix(got, "/proc") {
		t.Fatalf("unwritable configured dir should fall back, got %s", got)
	}

	backupDir := t.TempDir()
	srv, _, pool, _ := u38Server(t, func(c *config.Config) {
		c.DBProvisionMode = "local_postgres"
		c.BackupDir = backupDir
	}, server.Deps{})
	dev, org, prj := u36Project(t, srv, "bk")
	hdr := map[string]string{"Authorization": "Bearer " + dev}
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/databases", hdr, map[string]any{"name": "u38bk", "version": "17"})
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("create db: %d %v (org %s)", st, out, org)
	}
	dbObj, _ := out["database"].(map[string]any)
	if dbObj == nil {
		dbObj = out
	}
	dbID, _ := dbObj["id"].(string)
	schema, _ := dbObj["tenant_schema"].(string)
	if dbID == "" || schema == "" {
		t.Fatalf("missing db id/schema: %v", out)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
	})

	if _, err := pool.Exec(ctx, fmt.Sprintf("CREATE TABLE %s.items (id TEXT PRIMARY KEY, v TEXT); INSERT INTO %s.items VALUES ('a','original'),('b','original')", schema, schema)); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/databases/"+dbID+"/backups", hdr, map[string]any{"label": "before-change"})
	if st != http.StatusCreated {
		t.Fatalf("create backup: %d %v", st, out)
	}
	bk, _ := out["backup"].(map[string]any)
	bkID, _ := bk["id"].(string)
	archive, _ := bk["archive_uri"].(string)
	if !strings.HasPrefix(archive, "file://") || !strings.Contains(archive, backupDir) {
		t.Fatalf("backup archive not in configured dir: %v", bk)
	}

	// Mutate tenant data, then restore.
	if _, err := pool.Exec(ctx, fmt.Sprintf("UPDATE %s.items SET v='corrupted'; INSERT INTO %s.items VALUES ('c','new')", schema, schema)); err != nil {
		t.Fatal(err)
	}
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/databases/"+dbID+"/backups/"+bkID+"/restore", hdr, nil)
	if st != http.StatusOK {
		t.Fatalf("restore: %d %v", st, out)
	}
	res, _ := out["restore"].(map[string]any)
	if res["executed"] != true || res["mode"] != "psql" {
		t.Fatalf("expected real psql restore, got %v", out)
	}
	rows, err := pool.Query(ctx, fmt.Sprintf("SELECT id, v FROM %s.items ORDER BY id", schema))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for rows.Next() {
		var id, v string
		_ = rows.Scan(&id, &v)
		got[id] = v
	}
	rows.Close()
	if len(got) != 2 || got["a"] != "original" || got["b"] != "original" {
		t.Fatalf("restore did not recover snapshot data: %v", got)
	}

	// Tampered archive -> checksum mismatch, restore refused.
	if _, err := pool.Exec(ctx, fmt.Sprintf("UPDATE %s.items SET v='after'", schema)); err != nil {
		t.Fatal(err)
	}
	path := strings.TrimPrefix(archive, "file://")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("tamper"))
	_ = f.Close()
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/databases/"+dbID+"/backups/"+bkID+"/restore", hdr, nil)
	if st != http.StatusConflict || !strings.Contains(fmt.Sprint(out), "backup_checksum_mismatch") {
		t.Fatalf("tampered backup: expected 409 backup_checksum_mismatch, got %d %v", st, out)
	}
	var v string
	_ = pool.QueryRow(ctx, fmt.Sprintf("SELECT v FROM %s.items WHERE id='a'", schema)).Scan(&v)
	if v != "after" {
		t.Fatalf("failed restore must not modify data, got %s", v)
	}
	_ = dsn
}

// ---------- 2. Migration rehearsal dry-run + guarded cutover ----------

func TestUpgrade38_MigrationRehearsalDryRunAndCutover(t *testing.T) {
	dsn := u38Skip(t)
	ctx := context.Background()
	srv, pg, pool, _ := u38Server(t, nil, server.Deps{})
	dev, org, prj := u36Project(t, srv, "mig")
	hdr := map[string]string{"Authorization": "Bearer " + dev}

	schema := "u38_mig_" + strings.ToLower(strings.ReplaceAll(store.NewID("s"), "-", ""))
	schema = strings.ReplaceAll(schema, "s_", "s")
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
	})

	startRun := func() string {
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations", hdr, map[string]any{"source_mode": "supabase"})
		if st != http.StatusCreated {
			t.Fatalf("start run: %d %v", st, out)
		}
		id, _ := out["id"].(string)
		return id
	}
	tableExists := func(name string) bool {
		var ok bool
		_ = pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema=$1 AND table_name=$2)", schema, name).Scan(&ok)
		return ok
	}

	// Bad SQL: rehearsal fails and records the Postgres error.
	bad := startRun()
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations/"+bad+"/rehearse", hdr, map[string]any{
		"sql": "CREATE TABLE u38_bad (id TEXT PRIMARY KEY", "target_schema": schema,
	})
	if st != http.StatusOK {
		t.Fatalf("rehearse bad: %d %v", st, out)
	}
	if out["parity_passed"] != false {
		t.Fatalf("bad SQL rehearsal must fail parity: %v", out)
	}
	dry, _ := out["rehearsal_report"].(map[string]any)["sql_dry_run"].(map[string]any)
	if dry == nil || dry["passed"] != false || dry["error"] == "" || dry["sqlstate"] != "42601" {
		t.Fatalf("expected recorded syntax error, got %v", dry)
	}

	// Transaction control is rejected (would defeat ROLLBACK).
	tc := startRun()
	_, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations/"+tc+"/rehearse", hdr, map[string]any{
		"sql": "CREATE TABLE u38_tc (id TEXT); COMMIT;", "target_schema": schema,
	})
	if out["parity_passed"] != false || tableExists("u38_tc") {
		t.Fatalf("transaction-control SQL must be rejected without mutation: %v", out)
	}

	// Valid SQL: rehearsal passes without mutating schema.
	good := startRun()
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations/"+good+"/rehearse", hdr, map[string]any{
		"sql": "CREATE TABLE u38_good (id TEXT PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()); ALTER TABLE u38_good ENABLE ROW LEVEL SECURITY;", "target_schema": schema,
	})
	if st != http.StatusOK || out["parity_passed"] != true {
		t.Fatalf("valid rehearsal: %d %v", st, out)
	}
	dry, _ = out["rehearsal_report"].(map[string]any)["sql_dry_run"].(map[string]any)
	if dry["executed"] != true || dry["passed"] != true || dry["mode"] != "dry_run_rollback" {
		t.Fatalf("expected executed dry-run rollback, got %v", dry)
	}
	if tableExists("u38_good") {
		t.Fatalf("dry-run must roll back; table u38_good exists")
	}
	st, _, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations/"+good+"/approve-cutover", hdr, nil)
	if st != http.StatusOK {
		t.Fatalf("approve: %d", st)
	}
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations/"+good+"/cutover", hdr, nil)
	if st != http.StatusOK || out["stage"] != "cutover_live" {
		t.Fatalf("cutover: %d %v", st, out)
	}
	if !tableExists("u38_good") {
		t.Fatalf("cutover must execute guarded DDL; u38_good missing")
	}

	// Cutover execution failure is reported, not recorded as success.
	svc := &migrationsafety.Service{Store: pg, TargetDatabaseURL: dsn}
	run, err := svc.StartAndDiscover(ctx, migrationsafety.StartRunInput{OrgID: org, ProjectID: prj, SourceMode: "supabase"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Rehearse(ctx, prj, run.ID, migrationsafety.RehearseInput{SQL: "CREATE TABLE u38_dep (id TEXT REFERENCES u38_missing(id))", TargetSchema: schema}); err != nil {
		t.Fatal(err)
	}
	// Force approval to exercise execution failure path directly.
	r2, _ := pg.GetMigrationSafetyRun(ctx, prj, run.ID)
	now := time.Now().UTC()
	r2.ParityPassed = true
	r2.CutoverApprovedAt = &now
	r2.Stage = "cutover_approved"
	if _, err := pg.UpdateMigrationSafetyRun(ctx, r2); err != nil {
		t.Fatal(err)
	}
	failed, err := svc.ExecuteCutover(ctx, prj, run.ID)
	if err == nil || failed.Stage != "cutover_failed" {
		t.Fatalf("expected cutover execution failure, got stage=%s err=%v", failed.Stage, err)
	}

	// Metadata-only rehearsal (no SQL) keeps previous behaviour.
	meta := startRun()
	_, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/migrations/"+meta+"/rehearse", hdr, nil)
	if out["parity_passed"] != true {
		t.Fatalf("metadata-only rehearsal should pass: %v", out)
	}
}

// ---------- 3. Per-project BaaS tenant pools ----------

func TestUpgrade38_BaaSTenantPoolManager(t *testing.T) {
	dsn := u38Skip(t)
	t.Setenv("BAAS_MAX_TENANT_POOLS", "3")
	t.Setenv("BAAS_TENANT_MAX_CONNS", "2")
	srv, pg, pool, _ := u38Server(t, nil, server.Deps{})
	ctx := context.Background()
	mgr := baas.NewTenantPoolManager()
	defer mgr.Close()

	_, _, prj := u36Project(t, srv, "pool")
	dbID := store.NewID("db")
	schema := strings.ToLower("eco_tenant_" + strings.ReplaceAll(strings.TrimPrefix(dbID, "db_"), "-", ""))
	if _, err := pool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA \"%s\"; CREATE TABLE \"%s\".widgets (id TEXT PRIMARY KEY, name TEXT); INSERT INTO \"%s\".widgets VALUES ('w1','pooled')", schema, schema, schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS \"%s\" CASCADE", schema))
	})
	if _, err := pg.CreateDatabase(ctx, domain.DatabaseInstance{
		ID: dbID, ProjectID: prj, Name: "tenant", Engine: "postgres", Version: "17", Tier: "micro", Region: "local",
		Status: "ready", ConnectionURI: dsn + "&search_path=" + schema, ProvisionMode: "local_postgres",
		IsolationLevel: "schema", TenantSchema: schema,
	}); err != nil {
		t.Fatalf("create db record: %v", err)
	}
	_ = srv

	for i := 0; i < 5; i++ {
		c, err := mgr.AcquireForTest(ctx, prj, dsn)
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		c.Close()
	}
	if mgr.PoolCount() != 1 {
		t.Fatalf("expected pool reuse (1 pool), got %d", mgr.PoolCount())
	}
	for i := 0; i < 5; i++ {
		c, err := mgr.AcquireForTest(ctx, fmt.Sprintf("prj_%d", i), fmt.Sprintf("%s&application_name=t%d", dsn, i))
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if mgr.PoolCount() > 3 {
		t.Fatalf("pool count exceeded BAAS_MAX_TENANT_POOLS=3: %d", mgr.PoolCount())
	}
	mgr.Close()
	if mgr.PoolCount() != 0 {
		t.Fatalf("Close must drop all pools, got %d", mgr.PoolCount())
	}
	if _, err := mgr.AcquireForTest(ctx, prj, dsn); err == nil {
		t.Fatalf("acquire after Close should fail")
	}
}

// ---------- 4. Bounded storage + surfaced R2 errors ----------

type u38FailR2 struct{ storage.R2Client }

func (u38FailR2) Mode() string { return "live" }
func (u38FailR2) PutObject(context.Context, string, storage.PutObjectInput) (storage.ObjectHead, error) {
	return storage.ObjectHead{}, fmt.Errorf("simulated R2 outage")
}
func (u38FailR2) DeleteObject(context.Context, string, string) error {
	return fmt.Errorf("simulated R2 delete outage")
}

func TestUpgrade38_BoundedStorageAndR2Errors(t *testing.T) {
	ctx := context.Background()
	t.Setenv("STORAGE_MAX_OBJECT_BYTES", "1024")
	bs := mediaopt.NewBlobStore(nil)
	if err := bs.Put(ctx, "p", "b", "big.bin", "application/octet-stream", make([]byte, 2048)); err == nil || !strings.Contains(err.Error(), "maximum") {
		t.Fatalf("oversized object must be rejected, err=%v", err)
	}
	if err := bs.Put(ctx, "p", "b", "ok.bin", "application/octet-stream", make([]byte, 512)); err != nil {
		t.Fatalf("small object: %v", err)
	}

	// LRU bound.
	t.Setenv("STORAGE_MEMORY_CACHE_BYTES", "3000")
	lru := mediaopt.NewBlobStore(nil)
	for i := 0; i < 10; i++ {
		if err := lru.Put(ctx, "p", "b", fmt.Sprintf("k%d", i), "application/octet-stream", make([]byte, 1000)); err != nil {
			t.Fatal(err)
		}
	}
	if n, b := lru.CacheStats(); b > 3000 || n > 3 {
		t.Fatalf("cache exceeded budget: entries=%d bytes=%d", n, b)
	}
	if _, err := lru.Get(ctx, "p", "b", "k0"); err == nil {
		t.Fatalf("oldest entry should have been evicted")
	}
	if _, err := lru.Get(ctx, "p", "b", "k9"); err != nil {
		t.Fatalf("newest entry should be cached: %v", err)
	}

	// Live R2 failure is surfaced.
	failing := mediaopt.NewBlobStore(u38FailR2{storage.NewStubR2Client("", "", "", "")})
	if err := failing.Put(ctx, "p", "b", "x.bin", "application/octet-stream", []byte("hello")); err == nil {
		t.Fatalf("R2 upload failure must be surfaced")
	}
	if _, err := failing.Get(ctx, "p", "b", "x.bin"); err == nil {
		t.Fatalf("failed upload must not be cached as success")
	}
	if err := failing.Delete(ctx, "p", "b", "x.bin"); err == nil {
		t.Fatalf("R2 delete failure must be surfaced")
	}

	// HTTP: signed upload above cap -> 413.
	srv, _, _, _ := u38Server(t, nil, server.Deps{})
	dev, org, prj := u36Project(t, srv, "stor")
	hdr := map[string]string{"Authorization": "Bearer " + dev}
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects/"+prj+"/media/signed-urls", hdr, map[string]any{
		"bucket_name": "u38", "object_key": "big.bin", "action": "upload", "content_type": "application/octet-stream", "expires_seconds": 600, "max_bytes": 10 << 20,
	})
	if st != http.StatusCreated {
		t.Fatalf("signed url: %d %v", st, out)
	}
	uploadURL, _ := out["signed_url"].(string)
	if uploadURL == "" {
		uploadURL, _ = out["url"].(string)
	}
	u, _ := url.Parse(uploadURL)
	req, _ := http.NewRequest(http.MethodPut, srv.URL+u.RequestURI(), bytes.NewReader(make([]byte, 4096)))
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized signed upload: expected 413, got %d (url %s)", res.StatusCode, uploadURL)
	}
}

// ---------- 5. SSE caps + Last-Event-ID replay with RLS ----------

func u38ReadSSE(t *testing.T, body io.Reader, want int, timeout time.Duration) []string {
	t.Helper()
	lines := make(chan string, 256)
	go func() {
		sc := bufio.NewScanner(body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var ids []string
	deadline := time.After(timeout)
	for len(ids) < want {
		select {
		case l, ok := <-lines:
			if !ok {
				return ids
			}
			if strings.HasPrefix(l, "id: ") {
				ids = append(ids, strings.TrimPrefix(l, "id: "))
			}
		case <-deadline:
			return ids
		}
	}
	return ids
}

func TestUpgrade38_SSEConnectionCapsAndReplay(t *testing.T) {
	u38Skip(t)
	t.Setenv("SSE_MAX_CONNS_PER_IP", "2")
	t.Setenv("SSE_MAX_CONNS_PER_PROJECT", "3")
	srv, _, _, _ := u38Server(t, nil, server.Deps{})
	dev, org, prj := u36Project(t, srv, "sse")
	svcKey := u36Key(t, srv, dev, org, prj, "service_role")
	anon := u36Key(t, srv, dev, org, prj, "anon")

	open := func(key string) (*http.Response, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/baas/"+prj+"/realtime/stream?apikey="+key, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		return res, cancel
	}
	r1, c1 := open(svcKey)
	r2, c2 := open(svcKey)
	if r1.StatusCode != 200 || r2.StatusCode != 200 {
		t.Fatalf("first two SSE connections should succeed: %d %d", r1.StatusCode, r2.StatusCode)
	}
	r3, c3 := open(svcKey)
	if r3.StatusCode != http.StatusTooManyRequests || r3.Header.Get("Retry-After") == "" {
		t.Fatalf("3rd SSE from same IP: expected 429 + Retry-After, got %d", r3.StatusCode)
	}
	r3.Body.Close()
	c3()
	c1()
	r1.Body.Close()
	// Wait for server to observe disconnect and decrement.
	var r4 *http.Response
	var c4 context.CancelFunc
	for i := 0; i < 40; i++ {
		time.Sleep(50 * time.Millisecond)
		r4, c4 = open(svcKey)
		if r4.StatusCode == 200 {
			break
		}
		r4.Body.Close()
		c4()
	}
	if r4.StatusCode != 200 {
		t.Fatalf("slot not released after disconnect: %d", r4.StatusCode)
	}
	c2()
	r2.Body.Close()
	c4()
	r4.Body.Close()
	time.Sleep(200 * time.Millisecond)

	// Replay with RLS: anon can only see rows allowed by SELECT policy.
	t.Setenv("SSE_MAX_CONNS_PER_IP", "20")
	table := "u38_notes"
	hdr := map[string]string{"Authorization": "Bearer " + dev}
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects/"+prj+"/baas/rls", hdr, map[string]any{
		"table_name": table, "policy_name": "public_only", "command": "SELECT", "using_expr": "is_public = 'true'", "roles": []string{"anon"},
	})
	if st != http.StatusCreated {
		t.Fatalf("rls: %d %v", st, out)
	}
	insert := func(id string, public bool) {
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": svcKey}, map[string]any{"id": id, "is_public": public})
		if st != http.StatusCreated {
			t.Fatalf("insert %s: %d %v", id, st, out)
		}
	}
	insert("n1", true)
	insert("n2", false)
	insert("n3", true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/baas/"+prj+"/realtime/stream?table="+table+"&apikey="+anon+"&last_event_id=0", nil)
	req.Header.Set("Last-Event-ID", "0")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("replay connect: %v %v", err, res)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, res.Body)
		close(done)
	}()
	<-ctx.Done()
	<-done
	body := buf.String()
	if !strings.Contains(body, "\"id\":\"n1\"") && !strings.Contains(body, "n1") {
		t.Fatalf("replay missing visible event n1: %s", body)
	}
	if strings.Contains(body, "\"n2\"") {
		t.Fatalf("replay leaked RLS-hidden row n2 to anon: %s", body)
	}
	if !strings.Contains(body, "id: ") {
		t.Fatalf("replayed events must carry id lines: %s", body)
	}

	// service_role sees all replayed events.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	req2, _ := http.NewRequestWithContext(ctx2, http.MethodGet, srv.URL+"/api/v1/baas/"+prj+"/realtime/stream?table="+table+"&apikey="+svcKey, nil)
	req2.Header.Set("Last-Event-ID", "0")
	res2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	raw2, _ := io.ReadAll(res2.Body)
	if !strings.Contains(string(raw2), "n2") {
		t.Fatalf("service_role replay should include n2: %s", raw2)
	}
}

// ---------- 6. Lockout (trusted proxy, Redis, BaaS) + OAuth PKCE ----------

func TestUpgrade38_LockoutTrustedProxyRedisAndBaaS(t *testing.T) {
	u38Skip(t)
	// Trusted proxy: untrusted peer cannot spoof XFF.
	t.Setenv("TRUSTED_PROXIES", "none")
	middleware.SetTrustedProxies("none")
	defer middleware.SetTrustedProxies("")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "203.0.113.50:4444"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if ip := identity.ClientIPFromRequest(req); ip != "203.0.113.50" {
		t.Fatalf("spoofed XFF trusted from untrusted peer: %s", ip)
	}
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8")
	middleware.SetTrustedProxies("10.0.0.0/8")
	req.RemoteAddr = "10.0.0.9:4444"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7")
	if ip := identity.ClientIPFromRequest(req); ip != "198.51.100.7" {
		t.Fatalf("trusted proxy should use right-most untrusted hop, got %s", ip)
	}

	// Redis-backed distributed lockout shared by two instances.
	a := identity.NewLoginLockout(3, time.Minute)
	b := identity.NewLoginLockout(3, time.Minute)
	if !a.UseRedis("redis://127.0.0.1:6379") || !b.UseRedis("redis://127.0.0.1:6379") {
		t.Skip("redis unavailable")
	}
	email := "redis-" + store.NewID("u") + "@x.test"
	a.Reset(email, "9.9.9.9")
	a.RecordFailure(email, "9.9.9.9")
	a.RecordFailure(email, "9.9.9.9")
	if locked, _ := b.Check(email, "9.9.9.9"); locked {
		t.Fatalf("locked too early")
	}
	b.RecordFailure(email, "9.9.9.9")
	if locked, retry := a.Check(email, "9.9.9.9"); !locked || retry <= 0 {
		t.Fatalf("lockout not shared via Redis: locked=%v retry=%v", locked, retry)
	}
	a.Reset(email, "9.9.9.9")
	if locked, _ := b.Check(email, "9.9.9.9"); locked {
		t.Fatalf("reset not shared via Redis")
	}

	// BaaS end-user login brute force lockout.
	srv, _, _, _ := u38Server(t, nil, server.Deps{})
	dev, org, prj := u36Project(t, srv, "lock")
	anon := u36Key(t, srv, dev, org, prj, "anon")
	email = "eu-" + store.NewID("e") + "@tz.app"
	st, _, _ := u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/auth/signup", map[string]string{"apikey": anon}, map[string]any{"email": email, "password": "Password123!"})
	if st != http.StatusCreated {
		t.Fatalf("signup: %d", st)
	}
	var last int
	var lastHdr http.Header
	for i := 0; i < identity.DefaultLoginLockoutThreshold; i++ {
		last, _, lastHdr = u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/auth/token", map[string]string{"apikey": anon}, map[string]any{"email": email, "password": "wrong"})
	}
	if last != http.StatusTooManyRequests || lastHdr.Get("Retry-After") == "" {
		t.Fatalf("BaaS brute force: expected 429 + Retry-After on threshold, got %d", last)
	}
	st, _, _ = u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/auth/login", map[string]string{"apikey": anon}, map[string]any{"email": email, "password": "Password123!"})
	if st != http.StatusTooManyRequests {
		t.Fatalf("locked BaaS account with correct password: expected 429, got %d", st)
	}
}

func TestUpgrade38_OAuthPKCE(t *testing.T) {
	v, err := identity.GeneratePKCEVerifier()
	if err != nil || len(v) < 43 {
		t.Fatalf("verifier: %v %q", err, v)
	}
	ch := identity.PKCEChallengeS256(v)
	if !identity.VerifyPKCES256(v, ch) || identity.VerifyPKCES256(v+"x", ch) {
		t.Fatalf("S256 verification failed")
	}
	// RFC 7636 appendix B vector.
	if got := identity.PKCEChallengeS256("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("RFC 7636 vector mismatch: %s", got)
	}

	var gotVerifier, gotChallenge string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			gotVerifier = r.Form.Get("code_verifier")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\"access_token\":\"gh-token\",\"token_type\":\"bearer\"}"))
		case "/user":
			_, _ = w.Write([]byte("{\"id\":38001,\"login\":\"pkce\",\"name\":\"PKCE\",\"email\":\"pkce-u38@example.com\"}"))
		case "/emails":
			_, _ = w.Write([]byte("[{\"email\":\"pkce-u38@example.com\",\"primary\":true,\"verified\":true}]"))
		}
	}))
	defer provider.Close()

	st := store.NewMemoryStore()
	h := &identity.Handler{Store: st, Signer: identity.NewTokenSigner("upgrade38-oauth-secret-0123456789abcdef", time.Hour)}
	h.SetOAuthConfig(identity.OAuthConfig{
		GitHubClientID: "cid", GitHubClientSecret: "csecret", APIPublicURL: "https://api.popdeploy.dev",
		GitHubAuthorizeURL: provider.URL + "/authorize", GitHubTokenURL: provider.URL + "/token",
		GitHubUserURL: provider.URL + "/user", GitHubEmailsURL: provider.URL + "/emails",
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/start", h.OAuthStart)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/callback", h.OAuthCallback)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/start", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	state := loc.Query().Get("state")
	gotChallenge = loc.Query().Get("code_challenge")
	if gotChallenge == "" || loc.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("authorize redirect missing S256 PKCE params: %s", loc)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "popdeploy_oauth_state" {
			cookie = c
		}
	}
	cb := func() *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/callback?code=abc&state="+url.QueryEscape(state), nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		mux.ServeHTTP(r, req)
		return r
	}
	first := cb()
	if strings.Contains(first.Header().Get("Location"), "oauth_error") {
		t.Fatalf("callback failed: %s", first.Header().Get("Location"))
	}
	if gotVerifier == "" || !identity.VerifyPKCES256(gotVerifier, gotChallenge) {
		t.Fatalf("token exchange did not send matching code_verifier (verifier=%q challenge=%q)", gotVerifier, gotChallenge)
	}
	second := cb()
	if !strings.Contains(second.Header().Get("Location"), "invalid_state") {
		t.Fatalf("replayed OAuth state must be rejected, got %s", second.Header().Get("Location"))
	}
}

// ---------- 7. Domain re-verification + WAF fail closed ----------

type u38Resolver struct {
	txt   map[string][]string
	cname map[string]string
}

func (r *u38Resolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	return r.txt[name], nil
}
func (r *u38Resolver) LookupCNAME(_ context.Context, host string) (string, error) {
	if c, ok := r.cname[host]; ok {
		return c, nil
	}
	return host + ".", nil
}

func TestUpgrade38_DomainReverificationAndWAFFailClosed(t *testing.T) {
	u38Skip(t)
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, u36DSN())
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	srv, _, _, _ := u38Server(t, nil, server.Deps{})
	_, _, prj := u36Project(t, srv, "dom")

	res := &u38Resolver{txt: map[string][]string{}, cname: map[string]string{}}
	dh := domains.NewHandler(pg, domains.Options{Mode: "stub"}, nil)
	dh.SetResolver(res)
	suffix := strings.ToLower(store.NewID("d"))
	pendingHost := "pending-" + suffix + ".example.com"
	verifiedHost := "verified-" + suffix + ".example.com"
	pending, err := pg.CreateCustomDomain(ctx, domain.CustomDomain{ProjectID: prj, Hostname: pendingHost, TargetType: "console", VerificationToken: "tok-pending", CNAMETarget: "cname.popdeploy.dev"})
	if err != nil {
		t.Fatal(err)
	}
	verified, err := pg.CreateCustomDomain(ctx, domain.CustomDomain{ProjectID: prj, Hostname: verifiedHost, TargetType: "console", VerificationToken: "tok-verified", CNAMETarget: "cname.popdeploy.dev", DNSVerified: true, SSLStatus: "active"})
	if err != nil {
		t.Fatal(err)
	}
	worker := domains.NewReverifyWorker(dh, nil)
	worker.DriftThreshold = 1

	// DNS propagates for pending domain.
	res.txt[domains.TXTRecordName(pendingHost)] = []string{"tok-pending"}
	res.cname[pendingHost] = "cname.popdeploy.dev."
	// Verified domain still healthy.
	res.txt[domains.TXTRecordName(verifiedHost)] = []string{"tok-verified"}
	res.cname[verifiedHost] = "cname.popdeploy.dev."
	stats, err := worker.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := pg.GetCustomDomain(ctx, prj, pending.ID)
	if !got.DNSVerified || stats.AutoVerified < 1 {
		t.Fatalf("pending domain not auto-verified: %+v stats=%+v", got, stats)
	}

	// Verified domain loses its DNS records -> drift flagged.
	delete(res.txt, domains.TXTRecordName(verifiedHost))
	delete(res.cname, verifiedHost)
	stats, err = worker.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = pg.GetCustomDomain(ctx, prj, verified.ID)
	if !strings.HasPrefix(got.LastError, domains.DNSDriftPrefix) || stats.DriftFlagged < 1 {
		t.Fatalf("drift not flagged: last_error=%q stats=%+v", got.LastError, stats)
	}
	// Records restored -> drift cleared.
	res.txt[domains.TXTRecordName(verifiedHost)] = []string{"tok-verified"}
	res.cname[verifiedHost] = "cname.popdeploy.dev."
	_, _ = worker.RunOnce(ctx)
	got, _ = pg.GetCustomDomain(ctx, prj, verified.ID)
	if strings.HasPrefix(got.LastError, domains.DNSDriftPrefix) {
		t.Fatalf("drift not cleared after DNS restored: %q", got.LastError)
	}

	// WAF fail closed.
	t.Setenv("WAF_FAIL_CLOSED", "true")
	if !waf.FailClosed() {
		t.Fatal("WAF_FAIL_CLOSED=true not honored")
	}
	t.Setenv("WAF_FAIL_CLOSED", "false")
	if waf.FailClosed() {
		t.Fatal("WAF_FAIL_CLOSED=false not honored")
	}
	t.Setenv("WAF_FAIL_CLOSED", "true")
	closed := pg.Pool()
	_ = closed
	failSrv, failPG, _, _ := u38Server(t, nil, server.Deps{})
	failPG.Close() // simulate store unavailable
	body := strings.NewReader("{\"path\":\"/\",\"method\":\"GET\"}")
	resp, err := http.Post(failSrv.URL+"/api/v1/waf/"+prj+"/evaluate", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(raw), "waf_rules_unavailable") {
		t.Fatalf("WAF evaluate with store failure: expected 503 waf_rules_unavailable, got %d %s", resp.StatusCode, raw)
	}
	resp, err = http.Get(failSrv.URL + "/api/v1/waf/" + prj + "/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(raw), "waf_rules_unavailable") {
		t.Fatalf("WAF manifest with store failure: expected 503 waf_rules_unavailable, got %d %s", resp.StatusCode, raw)
	}
}
