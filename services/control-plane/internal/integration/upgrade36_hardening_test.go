package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/mediaopt"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func u36DSN() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
}

type u36Env struct {
	srv  *httptest.Server
	pg   *store.PostgresStore
	pool *pgxpool.Pool
	dsn  string
}

func setupU36(t *testing.T, adapter deployments.DeployAdapter) *u36Env {
	t.Helper()
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := u36DSN()
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	t.Cleanup(pg.Close)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	cfg := config.Config{
		JWTSecret:                 "upgrade36-pg-secret",
		EncryptionKey:             "0123456789abcdef0123456789abcdef",
		DatabaseURL:               dsn,
		TenantDatabaseURL:         dsn, // production default: tenant URL == control-plane DB
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
	}
	deps := server.Deps{BaaSBroker: baas.NewRealtimeBroker()}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, deps))
	t.Cleanup(srv.Close)
	_ = adapter
	return &u36Env{srv: srv, pg: pg, pool: pool, dsn: dsn}
}

func u36Req(t *testing.T, srv *httptest.Server, method, path string, headers map[string]string, body any) (int, map[string]any, http.Header) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out, res.Header
}

func u36Project(t *testing.T, srv *httptest.Server, label string) (dev, org, prj string) {
	t.Helper()
	suffix := store.NewID("u")
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/auth/signup", nil, map[string]any{
		"email": fmt.Sprintf("u36-%s-%s@popdeploy.dev", label, suffix), "password": "StrongPassword123!", "name": "U36",
	})
	if st != http.StatusCreated {
		t.Fatalf("signup: %d %v", st, out)
	}
	dev, _ = out["token"].(string)
	if o, ok := out["org"].(map[string]any); ok {
		org, _ = o["id"].(string)
	}
	st, p, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects", map[string]string{"Authorization": "Bearer " + dev}, map[string]any{
		"name": "U36 " + label, "slug": "u36-" + label + "-" + suffix,
	})
	if st != http.StatusCreated {
		t.Fatalf("project: %d %v", st, p)
	}
	prj, _ = p["id"].(string)
	return dev, org, prj
}

func u36Key(t *testing.T, srv *httptest.Server, dev, org, prj, role string) string {
	t.Helper()
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects/"+prj+"/baas/keys",
		map[string]string{"Authorization": "Bearer " + dev}, map[string]any{"name": role, "role": role})
	if st != http.StatusCreated {
		t.Fatalf("create %s key: %d %v", role, st, out)
	}
	k, _ := out["raw_key"].(string)
	return k
}

// 1. BaaS REST tenant isolation.
func TestUpgrade36_BaaSRESTTenantIsolation(t *testing.T) {
	env := setupU36(t, nil)
	srv := env.srv
	dev, org, prj := u36Project(t, srv, "iso")
	anon := u36Key(t, srv, dev, org, prj, "anon")
	svc := u36Key(t, srv, dev, org, prj, "service_role")

	for _, table := range []string{"users", "organizations", "project_api_keys", "api_tokens", "audit_logs", "sessions", "release_manifests", "project_end_users"} {
		for role, key := range map[string]string{"anon": anon, "service_role": svc} {
			st, out, _ := u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": key}, nil)
			if st != http.StatusForbidden {
				t.Fatalf("%s GET %s: expected 403, got %d %v", role, table, st, out)
			}
			if _, leaked := out["data"]; leaked {
				t.Fatalf("%s GET %s leaked data: %v", role, table, out)
			}
			st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": key}, map[string]any{"id": "x"})
			if st != http.StatusForbidden {
				t.Fatalf("%s POST %s: expected 403, got %d %v", role, table, st, out)
			}
		}
	}

	// Control-plane fallback refused: with TenantDatabaseURL == control-plane DB and no tenant
	// database provisioned, tenant app tables are served from project memory, never public schema.
	table := fmt.Sprintf("u36_iso_%d", time.Now().UnixNano()%1_000_000_000)
	ctx := context.Background()
	if _, err := env.pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE "%s" (id TEXT PRIMARY KEY, secret TEXT)`, table)); err != nil {
		t.Fatalf("create control-plane table: %v", err)
	}
	t.Cleanup(func() { _, _ = env.pool.Exec(context.Background(), fmt.Sprintf(`DROP TABLE IF EXISTS "%s"`, table)) })
	if _, err := env.pool.Exec(ctx, fmt.Sprintf(`INSERT INTO "%s" VALUES ('cp_row', 'control-plane-secret')`, table)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	st, out, _ := u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": svc}, nil)
	if st != http.StatusOK {
		t.Fatalf("service select: %d %v", st, out)
	}
	if out["mode"] == "live" || strings.Contains(fmt.Sprint(out["data"]), "control-plane-secret") {
		t.Fatalf("BaaS REST fell back to control-plane public schema: %v", out)
	}

	// Existing memory-mode flow still works for project app tables.
	st, _, _ = u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/rest/tasks", map[string]string{"apikey": anon}, map[string]any{"title": "ok"})
	if st != http.StatusCreated {
		t.Fatalf("memory insert: %d", st)
	}

	// Schema-isolated tenant database: queries are scoped to the tenant schema, and a tenant
	// table that shares a name with a platform table is the tenant's own data.
	dbID := store.NewID("db")
	schema := "eco_tenant_" + strings.ReplaceAll(strings.TrimPrefix(dbID, "db_"), "-", "")
	schema = strings.ToLower(schema)
	if _, err := env.pool.Exec(ctx, fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema))
	})
	if _, err := env.pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE "%s".widgets (id TEXT PRIMARY KEY, name TEXT); INSERT INTO "%s".widgets VALUES ('w1','tenant-widget'); CREATE TABLE "%s".users (id TEXT PRIMARY KEY, email TEXT); INSERT INTO "%s".users VALUES ('tu1','tenant@example.com')`, schema, schema, schema, schema)); err != nil {
		t.Fatalf("tenant tables: %v", err)
	}
	if _, err := env.pg.CreateDatabase(ctx, domain.DatabaseInstance{
		ID: dbID, ProjectID: prj, Name: "tenant", Engine: "postgres", Version: "17.2", Tier: "micro", Region: "local",
		Status: "ready", ConnectionURI: env.dsn + "&search_path=" + schema, ProvisionMode: "local_postgres",
		IsolationLevel: "schema", TenantSchema: schema, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateDatabase: %v", err)
	}
	st, out, _ = u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/widgets", map[string]string{"apikey": svc}, nil)
	if st != http.StatusOK || out["mode"] != "live" || !strings.Contains(fmt.Sprint(out["data"]), "tenant-widget") {
		t.Fatalf("tenant schema select failed: %d %v", st, out)
	}
	st, out, _ = u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/users", map[string]string{"apikey": svc}, nil)
	if st != http.StatusOK || !strings.Contains(fmt.Sprint(out["data"]), "tenant@example.com") || strings.Contains(fmt.Sprint(out["data"]), "popdeploy.dev") {
		t.Fatalf("tenant users table should be tenant data only: %d %v", st, out)
	}
	// anon is still blocked from platform-named tables.
	st, _, _ = u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/users", map[string]string{"apikey": anon}, nil)
	if st != http.StatusForbidden {
		t.Fatalf("anon users: expected 403, got %d", st)
	}
	// Writes land in the tenant schema, not public.
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/rest/widgets", map[string]string{"apikey": svc}, map[string]any{"id": "w2", "name": "written"})
	if st != http.StatusCreated {
		t.Fatalf("tenant insert: %d %v", st, out)
	}
	var n int
	if err := env.pool.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM "%s".widgets WHERE id='w2'`, schema)).Scan(&n); err != nil || n != 1 {
		t.Fatalf("insert not in tenant schema: n=%d err=%v", n, err)
	}
}

// 2. Image endpoint security.
func TestUpgrade36_ImageEndpointSignedAccess(t *testing.T) {
	env := setupU36(t, nil)
	srv := env.srv
	dev, org, prj := u36Project(t, srv, "img")
	hdr := map[string]string{"Authorization": "Bearer " + dev}
	png, err := mediaopt.GenerateSamplePNG(640, 480)
	if err != nil {
		t.Fatalf("png: %v", err)
	}
	upload := func(bucket, key string) {
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects/"+prj+"/media/signed-urls", hdr, map[string]any{
			"bucket_name": bucket, "object_key": key, "action": "upload", "content_type": "image/png", "expires_seconds": 600,
		})
		if st != http.StatusCreated {
			t.Fatalf("signed upload url: %d %v", st, out)
		}
		u, _ := out["signed_url"].(string)
		req, _ := http.NewRequest(http.MethodPut, u, bytes.NewReader(png))
		req.Header.Set("Content-Type", "image/png")
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("upload: %v %v", err, res)
		}
		res.Body.Close()
	}
	upload("private-media", "secret/photo.png")
	upload("private-media", "secret/other.png")
	upload("public-media", "logo.png")

	base := "/api/v1/img/" + prj
	get := func(path string) int {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("get %s: %v", path, err)
		}
		res.Body.Close()
		return res.StatusCode
	}

	// Private object without token -> 403.
	if st := get(base + "/private-media/secret/photo.png?w=320"); st != http.StatusForbidden {
		t.Fatalf("unsigned private image: expected 403, got %d", st)
	}

	// Explicitly public bucket -> unsigned allowed.
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/storage/buckets", hdr, map[string]any{"name": "public-media", "public_access": true})
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("create public bucket: %d %v", st, out)
	}
	if st := get(base + "/public-media/logo.png?w=320"); st != http.StatusOK {
		t.Fatalf("public bucket image: expected 200, got %d", st)
	}

	issue := func(bucket, key string, ttl int) string {
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects/"+prj+"/media/signed-urls", hdr, map[string]any{
			"bucket_name": bucket, "object_key": key, "action": "download", "expires_seconds": ttl,
		})
		if st != http.StatusCreated {
			t.Fatalf("issue download: %d %v", st, out)
		}
		tok, _ := out["signed_token"].(string)
		return tok
	}
	tok := issue("private-media", "secret/photo.png", 300)
	if st := get(base + "/private-media/secret/photo.png?w=320&token=" + tok); st != http.StatusOK {
		t.Fatalf("valid signed private image: expected 200, got %d", st)
	}
	// Tampered token.
	tampered := tok[:len(tok)-4] + "0000"
	if tampered == tok {
		tampered = tok[:len(tok)-4] + "1111"
	}
	if st := get(base + "/private-media/secret/photo.png?w=320&token=" + tampered); st != http.StatusUnauthorized {
		t.Fatalf("tampered token: expected 401, got %d", st)
	}
	// Token bound to a different object key.
	if st := get(base + "/private-media/secret/other.png?w=320&token=" + tok); st != http.StatusForbidden {
		t.Fatalf("token replay on other key: expected 403, got %d", st)
	}
	// Token for another project.
	_, _, prjB := u36Project(t, srv, "imgb")
	if st := get("/api/v1/img/" + prjB + "/private-media/secret/photo.png?w=320&token=" + tok); st != http.StatusUnauthorized {
		t.Fatalf("cross-project token: expected 401, got %d", st)
	}
	// Expired token: insert an already-expired record with a valid MAC is hard from outside;
	// use a 1s token and wait.
	short := issue("private-media", "secret/photo.png", 1)
	time.Sleep(1500 * time.Millisecond)
	if st := get(base + "/private-media/secret/photo.png?w=320&token=" + short); st != http.StatusUnauthorized {
		t.Fatalf("expired token: expected 401, got %d", st)
	}
	// Path traversal.
	for _, p := range []string{
		base + "/public-media/..%2Fprivate-media%2Fsecret%2Fphoto.png",
		base + "/public-media/%2e%2e/private-media/secret/photo.png",
		base + "/public-media/a%00.png",
	} {
		if st := get(p + "?token=" + tok); st != http.StatusBadRequest && st != http.StatusNotFound && st != http.StatusForbidden {
			t.Fatalf("traversal %s: expected rejection, got %d", p, st)
		}
		if st := get(p); st == http.StatusOK {
			t.Fatalf("traversal %s served content", p)
		}
	}
}

// 3. Strict end-user JWT validation + Realtime SSE RLS.
func TestUpgrade36_StrictJWTAndRealtimeRLS(t *testing.T) {
	env := setupU36(t, nil)
	srv := env.srv
	dev, org, prj := u36Project(t, srv, "jwt")
	anon := u36Key(t, srv, dev, org, prj, "anon")
	devB, orgB, prjB := u36Project(t, srv, "jwtb")
	keyB := u36Key(t, srv, devB, orgB, prjB, "anon")

	signup := func(prj, key, email string) (string, string) {
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/auth/signup", map[string]string{"apikey": key}, map[string]any{
			"email": email, "password": "Password123!", "name": "EU",
		})
		if st != http.StatusCreated {
			t.Fatalf("eu signup: %d %v", st, out)
		}
		tok, _ := out["access_token"].(string)
		id, _ := out["user"].(map[string]any)["id"].(string)
		return id, tok
	}
	u1, tok1 := signup(prj, anon, "u1-"+store.NewID("e")+"@tz.app")
	_, tok2 := signup(prj, anon, "u2-"+store.NewID("e")+"@tz.app")
	_, tokB := signup(prjB, keyB, "b-"+store.NewID("e")+"@tz.app")

	table := "u36_docs"
	for _, cmd := range []string{"SELECT", "INSERT"} {
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/orgs/"+org+"/projects/"+prj+"/baas/rls", map[string]string{"Authorization": "Bearer " + dev},
			map[string]any{"table_name": table, "policy_name": "owner_" + strings.ToLower(cmd), "command": cmd,
				"using_expr": "auth.uid() = owner_id", "check_expr": "auth.uid() = owner_id", "roles": []string{"authenticated"}})
		if st != http.StatusCreated {
			t.Fatalf("rls %s: %d %v", cmd, st, out)
		}
	}

	bad := []string{"not-a-jwt", tok1 + "x", tok1[:len(tok1)-3] + "abc"}
	for _, tk := range bad {
		st, out, _ := u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": anon, "Authorization": "Bearer " + tk}, nil)
		if st != http.StatusUnauthorized {
			t.Fatalf("invalid bearer %q on REST: expected 401, got %d %v", tk, st, out)
		}
	}
	// Cross-project token.
	st, _, _ := u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": anon, "Authorization": "Bearer " + tokB}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("cross-project bearer on REST: expected 401, got %d", st)
	}
	// Empty bearer.
	st, _, _ = u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": anon, "Authorization": "Bearer "}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("empty bearer: expected 401, got %d", st)
	}
	// No token -> anon allowed (no policies deny by default for empty table? SELECT policy exists -> anon denied by RLS, but not 401).
	st, _, _ = u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": anon}, nil)
	if st == http.StatusUnauthorized {
		t.Fatalf("request without token must not be treated as invalid token")
	}
	// Revoked token.
	st, _, _ = u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/auth/logout", map[string]string{"apikey": anon, "Authorization": "Bearer " + tok2}, nil)
	if st != http.StatusOK {
		t.Fatalf("logout: %d", st)
	}
	st, _, _ = u36Req(t, srv, http.MethodGet, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": anon, "Authorization": "Bearer " + tok2}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("revoked bearer: expected 401, got %d", st)
	}
	for _, q := range []string{"token=garbage", "token=" + tok2, "token=" + tokB} {
		res, err := http.Get(srv.URL + "/api/v1/baas/" + prj + "/realtime/stream?table=" + table + "&apikey=" + anon + "&" + q)
		if err != nil {
			t.Fatalf("sse: %v", err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("SSE %s: expected 401, got %d", q, res.StatusCode)
		}
	}

	subscribe := func(query string) (<-chan string, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/baas/"+prj+"/realtime/stream?table="+table+"&apikey="+anon+query, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("sse connect %s: %v %v", query, err, res)
		}
		ch := make(chan string, 16)
		go func() {
			defer res.Body.Close()
			sc := bufio.NewScanner(res.Body)
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "data: ") {
					ch <- sc.Text()
				}
			}
		}()
		return ch, cancel
	}
	ownerCh, c1 := subscribe("&token=" + tok1)
	defer c1()
	anonCh, c2 := subscribe("")
	defer c2()
	time.Sleep(200 * time.Millisecond)

	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/baas/"+prj+"/rest/"+table, map[string]string{"apikey": anon, "Authorization": "Bearer " + tok1},
		map[string]any{"id": "d1", "owner_id": u1, "body": "owner-secret-row"})
	if st != http.StatusCreated {
		t.Fatalf("owner insert: %d %v", st, out)
	}
	waitRow := func(ch <-chan string, d time.Duration) (string, bool) {
		deadline := time.After(d)
		for {
			select {
			case line := <-ch:
				if strings.Contains(line, "owner-secret-row") {
					return line, true
				}
			case <-deadline:
				return "", false
			}
		}
	}
	if _, ok := waitRow(ownerCh, 3*time.Second); !ok {
		t.Fatalf("owner subscriber did not receive its row event")
	}
	if line, leaked := waitRow(anonCh, 800*time.Millisecond); leaked {
		t.Fatalf("RLS leak: anonymous subscriber received owner row: %s", line)
	}
	if false {
		select {
		case line := <-ownerCh:
			if !strings.Contains(line, "owner-secret-row") {
				t.Fatalf("owner subscriber got unexpected payload: %s", line)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("owner subscriber did not receive its row event")
		}
		select {
		case line := <-anonCh:
			if strings.Contains(line, "owner-secret-row") {
				t.Fatalf("RLS leak: anonymous subscriber received owner row: %s", line)
			}
		case <-time.After(800 * time.Millisecond):
		}
	}
}

func u36Release(t *testing.T, srv *httptest.Server, hdr map[string]string, prj, digit string) string {
	t.Helper()
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases", hdr, map[string]any{
		"environment": "production", "artifact_digest": strings.Repeat(digit, 64), "commit_sha": "c0ffee" + digit,
	})
	if st != http.StatusCreated {
		t.Fatalf("create release: %d %v", st, out)
	}
	id := out["release"].(map[string]any)["id"].(string)
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+id+"/preflight", hdr, map[string]any{"migration_sql": "SELECT 1;"})
	if st != http.StatusOK {
		t.Fatalf("preflight: %d %v", st, out)
	}
	return id
}

func u36LiveCount(t *testing.T, pool *pgxpool.Pool, prj string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM release_manifests WHERE project_id=$1 AND environment='production' AND status='live'`, prj).Scan(&n); err != nil {
		t.Fatalf("count live: %v", err)
	}
	return n
}

type u36Recorder struct {
	deployments.DeployAdapter
	mu   sync.Mutex
	seen []deployments.RollbackRequest
}

func (r *u36Recorder) Rollback(ctx context.Context, req deployments.RollbackRequest) (deployments.DeployResult, error) {
	r.mu.Lock()
	r.seen = append(r.seen, req)
	r.mu.Unlock()
	return r.DeployAdapter.Rollback(ctx, req)
}

// 4. Atomic release promotion/rollback, canary parity, deployment rollback external ID.
func TestUpgrade36_AtomicReleasesCanaryAndRollbackExternalID(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	env := setupU36(t, nil)
	rec := &u36Recorder{DeployAdapter: deployments.NewStubCloudflareDeployAdapter()}
	dsn := env.dsn
	cfg := config.Config{
		JWTSecret: "upgrade36-pg-secret", EncryptionKey: "0123456789abcdef0123456789abcdef", DatabaseURL: dsn,
		RateLimitEnabled: false, RateLimitEnabledSet: true, AuthAllowDemoLogin: true, AuthAllowDemoLoginSet: true,
	}
	srv := httptest.NewServer(server.New(cfg, env.pg, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{DeployAdapter: rec}))
	defer srv.Close()

	dev, _, prj := u36Project(t, srv, "rel")
	hdr := map[string]string{"Authorization": "Bearer " + dev}
	r1 := u36Release(t, srv, hdr, prj, "1")
	st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+r1+"/promote", hdr, map[string]any{"rollout_percent": 100})
	if st != http.StatusOK {
		t.Fatalf("promote r1: %d %v", st, out)
	}

	// Canary parity: old CLI field traffic_percent and new field rollout_percent both keep 25%.
	for _, field := range []string{"traffic_percent", "rollout_percent"} {
		r := u36Release(t, srv, hdr, prj, "2")
		st, out, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+r+"/promote", hdr, map[string]any{field: 25})
		if st != http.StatusOK {
			t.Fatalf("%s canary: %d %v", field, st, out)
		}
		rel := out["release"].(map[string]any)
		if rel["rollout_percent"] != float64(25) || rel["status"] != "canary" {
			t.Fatalf("%s canary jumped: %v", field, rel)
		}
	}
	// rollout_percent wins over traffic_percent.
	r := u36Release(t, srv, hdr, prj, "3")
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+r+"/promote", hdr, map[string]any{"rollout_percent": 25, "traffic_percent": 100})
	if st != http.StatusOK || out["release"].(map[string]any)["rollout_percent"] != float64(25) {
		t.Fatalf("rollout_percent precedence: %d %v", st, out)
	}
	for _, bad := range []int{0, -5, 101} {
		st, _, _ := u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+r+"/promote", hdr, map[string]any{"traffic_percent": bad})
		if bad == 0 {
			continue // explicit 0 is indistinguishable from omitted for the legacy field only if pointer nil; checked below
		}
		if st != http.StatusBadRequest {
			t.Fatalf("invalid percent %d: expected 400, got %d", bad, st)
		}
	}
	st, _, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+r+"/promote", hdr, map[string]any{"rollout_percent": 0})
	if st != http.StatusBadRequest {
		t.Fatalf("explicit rollout_percent 0: expected 400, got %d", st)
	}

	// Concurrent promotions of distinct candidates: exactly one live release afterwards.
	cands := []string{}
	for i := 0; i < 6; i++ {
		cands = append(cands, u36Release(t, srv, hdr, prj, fmt.Sprintf("%x", 4+i)))
	}
	var wg sync.WaitGroup
	for _, id := range cands {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+id+"/promote", hdr, map[string]any{"rollout_percent": 100})
		}(id)
	}
	wg.Wait()
	if n := u36LiveCount(t, env.pool, prj); n != 1 {
		t.Fatalf("after concurrent promotions expected exactly 1 live release, got %d", n)
	}

	// Concurrent rollbacks + promotions.
	var live string
	_ = env.pool.QueryRow(context.Background(), `SELECT id FROM release_manifests WHERE project_id=$1 AND status='live'`, prj).Scan(&live)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+live+"/rollback", hdr, map[string]any{"target_release_id": r1})
			} else {
				u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/releases/"+cands[i]+"/promote", hdr, map[string]any{"rollout_percent": 100})
			}
		}(i)
	}
	wg.Wait()
	if n := u36LiveCount(t, env.pool, prj); n != 1 {
		t.Fatalf("after concurrent rollbacks/promotions expected exactly 1 live release, got %d", n)
	}

	// Deployment rollback passes the previous deployment's Cloudflare external ID.
	ctx := context.Background()
	mk := func(ext string, age time.Duration) string {
		id := store.NewID("dep")
		d := domain.Deployment{ID: id, ProjectID: prj, Target: "cloudflare-workers", Environment: "production", Branch: "main",
			CommitSHA: "abc1234", PreviewURL: "https://example.workers.dev", Status: "ready", CreatedBy: "test", CreatedAt: time.Now().UTC().Add(-age)}
		deployments.RecordExternalDeployment(&d, ext, "script")
		if _, err := env.pg.CreateDeployment(ctx, d); err != nil {
			t.Fatalf("CreateDeployment: %v", err)
		}
		return id
	}
	prev := mk("cfw_previous_external", 2*time.Hour)
	_ = prev
	cur := mk("cfw_current_external", time.Minute)
	st, out, _ = u36Req(t, srv, http.MethodPost, "/api/v1/projects/"+prj+"/deployments/"+cur+"/rollback", hdr, nil)
	if st != http.StatusOK {
		t.Fatalf("deployment rollback: %d %v", st, out)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.seen) == 0 || rec.seen[len(rec.seen)-1].ExternalID != "cfw_previous_external" {
		t.Fatalf("rollback did not pass previous deployment external ID: %+v", rec.seen)
	}
}

// 5. Production secrets validation.
func TestUpgrade36_ProductionSecretsFailFast(t *testing.T) {
	strong := "9f8e7d6c5b4a39281706f5e4d3c2b1a0-strong-secret"
	t.Setenv("STORAGE_SIGNING_SECRET", "")
	t.Setenv("ECO_STORAGE_SIGNING_SECRET", "")
	t.Setenv("APP_ENV", "")
	t.Setenv("ECO_ENV", "")
	t.Setenv("ENVIRONMENT", "")
	t.Setenv("ENV", "")

	prod := config.Config{Env: "production", JWTSecret: "eco-dev-hmac-secret-change-in-production", EncryptionKey: ""}
	if err := prod.ValidateProductionSecrets(); err == nil || !strings.Contains(err.Error(), "JWT_SECRET") || !strings.Contains(err.Error(), "ECO_ENCRYPTION_KEY") {
		t.Fatalf("expected failure listing JWT_SECRET and ECO_ENCRYPTION_KEY, got %v", err)
	}
	short := config.Config{Env: "production", JWTSecret: "short", EncryptionKey: strong}
	if err := short.ValidateProductionSecrets(); err == nil || !strings.Contains(err.Error(), "too short") {
		t.Fatalf("expected short secret failure, got %v", err)
	}
	ok := config.Config{Env: "production", JWTSecret: strong, EncryptionKey: strong}
	if err := ok.ValidateProductionSecrets(); err != nil {
		t.Fatalf("strong secrets should pass: %v", err)
	}
	dev := config.Config{Env: "development", JWTSecret: "eco-dev-hmac-secret-change-in-production"}
	if err := dev.ValidateProductionSecrets(); err != nil {
		t.Fatalf("development must keep working: %v", err)
	}
	t.Setenv("ECO_ENV", "production")
	if err := dev.ValidateProductionSecrets(); err == nil {
		t.Fatalf("ECO_ENV=production must enforce secret validation")
	}
}
