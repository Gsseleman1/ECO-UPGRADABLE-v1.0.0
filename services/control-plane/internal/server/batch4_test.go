package server_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
	"github.com/eco-upgradable/control-plane/internal/webhooks"
)

type b4env struct {
	h    http.Handler
	st   store.Store
	disp *webhooks.Dispatcher
	mgr  *jobs.Manager
}

func newB4(t *testing.T, mode string) *b4env {
	t.Helper()
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := jobs.NewInMemoryJobBus()
	delay := 5 * time.Millisecond
	mgr := jobs.NewManager(bus, st, upgrades.NewEngine(st, delay), delay, logger)
	ctx, cancel := context.WithCancel(context.Background())
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	obs := observability.NewHub()
	disp := webhooks.NewDispatcher(st, obs, mode, logger)
	h := server.New(config.Config{JWTSecret: "b4-secret", AllowPrivateNetworkProbes: true}, st, logger, server.Deps{Jobs: mgr, Obs: obs, Webhooks: disp})
	t.Cleanup(func() { cancel(); _ = bus.Close() })
	return &b4env{h: h, st: st, disp: disp, mgr: mgr}
}

func (e *b4env) do(t *testing.T, method, path, token string, body any) (int, map[string]any, string) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func (e *b4env) login(t *testing.T, email string) string {
	_, body, _ := e.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email})
	return body["token"].(string)
}

func (e *b4env) waitDB(t *testing.T, token, dbID, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var got map[string]any
	for time.Now().Before(deadline) {
		_, got, _ = e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+dbID, token, nil)
		if got["status"] == want {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("database %s did not reach %s: %v", dbID, want, got["status"])
	return got
}

func TestDatabaseLifecycleStateMachineAndBranchLineage(t *testing.T) {
	e := newB4(t, "stub")
	admin := e.login(t, "gidion@acmecloud.dev")
	dev := e.login(t, "dev@acmecloud.dev")

	code, db, raw := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", admin, map[string]any{"name": "lifecycle-db", "tier": "small"})
	if code != 202 || db["status"] != "provisioning" {
		t.Fatalf("create: %d %s", code, raw)
	}
	id := db["id"].(string)
	base := "/api/v1/projects/prj_edge_01/databases/" + id

	// cannot pause or branch while provisioning
	if code, body, _ := e.do(t, http.MethodPost, base+"/pause", admin, nil); code != 409 || body["error"].(map[string]any)["code"] != "invalid_database_state" {
		t.Fatalf("pause provisioning should be 409, got %d %v", code, body)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/branch", dev, map[string]string{"branch_name": "too-early"}); code != 409 {
		t.Fatalf("branch provisioning should be 409, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/resume", admin, nil); code != 409 {
		t.Fatalf("resume provisioning should be 409, got %d", code)
	}
	e.waitDB(t, admin, id, "running")

	if code, _, _ := e.do(t, http.MethodPost, base+"/resume", admin, nil); code != 409 {
		t.Fatalf("resume running should be 409, got %d", code)
	}
	code, pausing, raw := e.do(t, http.MethodPost, base+"/pause", admin, nil)
	if code != 202 || pausing["status"] != "pausing" || pausing["job_id"] == "" {
		t.Fatalf("pause: %d %s", code, raw)
	}
	// double pause while pausing or paused -> 409
	if code, _, _ := e.do(t, http.MethodPost, base+"/pause", admin, nil); code != 409 {
		t.Fatalf("double pause should be 409, got %d", code)
	}
	paused := e.waitDB(t, admin, id, "paused")
	if paused["paused_at"] == nil || paused["wal_lsn"] == "" {
		t.Fatalf("paused db missing paused_at/wal_lsn: %v", paused)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/pause", admin, nil); code != 409 {
		t.Fatalf("pause paused should be 409, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/branch", dev, map[string]string{"branch_name": "from-paused"}); code != 409 {
		t.Fatalf("branch from paused should be 409, got %d", code)
	}
	code, resuming, _ := e.do(t, http.MethodPost, base+"/resume", admin, nil)
	if code != 202 || resuming["status"] != "resuming" || resuming["job_id"] == "" {
		t.Fatalf("resume: %d %v", code, resuming)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/resume", admin, nil); code != 409 {
		t.Fatalf("double resume should be 409, got %d", code)
	}
	resumed := e.waitDB(t, admin, id, "running")
	if resumed["resumed_at"] == nil {
		t.Fatalf("resumed db missing resumed_at: %v", resumed)
	}

	// branch lineage
	code, br, raw := e.do(t, http.MethodPost, base+"/branch", dev, map[string]string{"branch_name": "lifecycle-feature"})
	if code != 202 || br["status"] != "provisioning" || br["parent_id"] != id || br["branch_name"] != "lifecycle-feature" || br["job_id"] == "" {
		t.Fatalf("branch: %d %s", code, raw)
	}
	lsn, _ := br["branch_point_lsn"].(string)
	if !strings.Contains(lsn, "/") || br["region"] != db["region"] || br["tier"] != "small" || br["version"] != "17.2" {
		t.Fatalf("branch metadata: %v", br)
	}
	brid := br["id"].(string)
	child := e.waitDB(t, admin, brid, "running")
	if child["parent_db_id"] != id {
		t.Fatalf("child parent: %v", child)
	}
	// nested branch
	code, nested, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+brid+"/branch", dev, map[string]string{"name": "lifecycle-nested"})
	if code != 202 || nested["parent_id"] != brid {
		t.Fatalf("nested branch: %d %v", code, nested)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/branch", dev, map[string]string{"branch_name": "lifecycle-feature"}); code != 409 {
		t.Fatalf("duplicate branch name should be 409, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPost, base+"/branch", dev, map[string]string{"branch_name": "future", "point_in_time": time.Now().Add(48 * time.Hour).Format(time.RFC3339)}); code != 400 {
		t.Fatalf("future PIT should be 400, got %d", code)
	}
}

type receiver struct {
	mu    sync.Mutex
	calls []receivedCall
	srv   *httptest.Server
}

type receivedCall struct {
	headers http.Header
	body    []byte
}

func newReceiver() *receiver {
	rc := &receiver{}
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rc.mu.Lock()
		rc.calls = append(rc.calls, receivedCall{headers: r.Header.Clone(), body: b})
		rc.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	return rc
}

func TestWebhookSigningDeliveryAndEvents(t *testing.T) {
	e := newB4(t, "stub")
	admin := e.login(t, "gidion@acmecloud.dev")
	viewer := e.login(t, "auditor@acmecloud.dev")

	rc := newReceiver()
	defer rc.srv.Close()

	// RBAC
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", viewer, map[string]any{"url": "https://example.com/hook"}); code != 403 {
		t.Fatalf("viewer create webhook should be 403, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", admin, map[string]any{"url": "not a url"}); code != 400 {
		t.Fatalf("invalid url should be 400, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", admin, map[string]any{"url": "https://example.com/hook", "events": []string{"billing.*"}}); code != 400 {
		t.Fatalf("invalid event should be 400, got %d", code)
	}

	code, stubHook, raw := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", admin, map[string]any{"url": "https://hooks.example.com/eco", "secret": "topsecret", "events": []string{"deployment.*"}})
	if code != 201 || stubHook["secret_hint"] == "" {
		t.Fatalf("create stub webhook: %d %s", code, raw)
	}
	if _, leaked := stubHook["secret"]; leaked {
		t.Fatal("provided secret must not be echoed back")
	}
	stubID := stubHook["id"].(string)

	code, localHook, raw := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks", admin, map[string]any{"url": rc.srv.URL + "/eco", "events": []string{"deployment.*", "upgrade.*"}})
	if code != 201 || localHook["secret"] == "" {
		t.Fatalf("create local webhook: %d %s", code, raw)
	}
	localSecret := localHook["secret"].(string)
	localID := localHook["id"].(string)

	code, list, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks", viewer, nil)
	if code != 200 || len(list["webhooks"].([]any)) != 2 || list["delivery_mode"] != "stub" {
		t.Fatalf("list webhooks: %d %v", code, list)
	}

	// trigger deployment -> queued + ready events
	code, dep, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", admin, map[string]string{"branch": "hooks"})
	if code != 202 {
		t.Fatalf("deploy: %d", code)
	}
	depID := dep["id"].(string)
	deadline := time.Now().Add(5 * time.Second)
	var stubDeliv []any
	for time.Now().Before(deadline) {
		_, d, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/deliveries", viewer, nil)
		stubDeliv, _ = d["deliveries"].([]any)
		if len(stubDeliv) >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.disp.Wait()
	_, d, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/deliveries", viewer, nil)
	stubDeliv = d["deliveries"].([]any)
	events := map[string]bool{}
	for _, x := range stubDeliv {
		m := x.(map[string]any)
		events[m["event_type"].(string)] = true
		if m["status"] != "stubbed" || m["response_code"].(float64) != 200 || !strings.HasPrefix(m["signature"].(string), "sha256=") {
			t.Fatalf("stub delivery: %v", m)
		}
		payload := m["payload"].(map[string]any)
		if payload["data"].(map[string]any)["deployment_id"] != depID {
			t.Fatalf("payload data: %v", payload)
		}
	}
	if !events["deployment.queued"] || !events["deployment.ready"] {
		t.Fatalf("expected queued+ready deliveries, got %v", events)
	}

	// local receiver got real signed POSTs even in stub mode
	rc.mu.Lock()
	calls := append([]receivedCall{}, rc.calls...)
	rc.mu.Unlock()
	if len(calls) < 2 {
		t.Fatalf("local receiver calls = %d", len(calls))
	}
	for _, c := range calls {
		sig := c.headers.Get("X-Eco-Signature")
		mac := hmac.New(sha256.New, []byte(localSecret))
		mac.Write(c.body)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if sig != want || !webhooks.Verify(localSecret, c.body, sig) {
			t.Fatalf("signature mismatch: %s vs %s", sig, want)
		}
		if c.headers.Get("X-Eco-Event") == "" || !strings.HasPrefix(c.headers.Get("X-Eco-Delivery-Id"), "whd_") {
			t.Fatalf("missing event headers: %v", c.headers)
		}
	}

	// rollback event
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments/"+depID+"/rollback", admin, nil); code != 200 {
		t.Fatalf("rollback: %d", code)
	}
	e.disp.Wait()
	_, d, _ = e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/deliveries", viewer, nil)
	found := false
	for _, x := range d["deliveries"].([]any) {
		if x.(map[string]any)["event_type"] == "deployment.rolled_back" {
			found = true
		}
	}
	if !found {
		t.Fatalf("deployment.rolled_back not delivered: %v", d)
	}

	// test ping
	code, ping, raw := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/test", admin, nil)
	if code != 200 || ping["event_type"] != "webhook.test" || ping["status"] != "stubbed" {
		t.Fatalf("test ping: %d %s", code, raw)
	}
	if code, _, _ := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/test", viewer, nil); code != 403 {
		t.Fatalf("viewer test should be 403, got %d", code)
	}

	// disable -> no more deliveries
	code, upd, _ := e.do(t, http.MethodPatch, "/api/v1/projects/prj_edge_01/webhooks/"+stubID, admin, map[string]any{"enabled": false})
	if code != 200 || upd["enabled"] != false {
		t.Fatalf("disable: %d %v", code, upd)
	}
	_, before, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/deliveries", viewer, nil)
	nBefore := len(before["deliveries"].([]any))
	e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", admin, map[string]string{"branch": "disabled"})
	time.Sleep(300 * time.Millisecond)
	e.disp.Wait()
	_, after, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/deliveries", viewer, nil)
	if len(after["deliveries"].([]any)) != nBefore {
		t.Fatalf("disabled webhook still received deliveries")
	}

	// upgrade events on local hook
	code, run, raw := e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/apply", admin, map[string]any{"target_version": "2.5.0", "strategy": "canary"})
	if code != 202 {
		t.Fatalf("apply: %d %s", code, raw)
	}
	runID := run["id"].(string)
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		_, rr, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/upgrades/"+runID, admin, nil)
		if rr["status"] == "completed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.disp.Wait()
	_, d, _ = e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+localID+"/deliveries", viewer, nil)
	got := map[string]bool{}
	for _, x := range d["deliveries"].([]any) {
		m := x.(map[string]any)
		got[m["event_type"].(string)] = true
		if m["status"] != "delivered" {
			t.Fatalf("local delivery should be delivered: %v", m)
		}
	}
	if !got["upgrade.started"] || !got["upgrade.completed"] {
		t.Fatalf("upgrade events missing: %v", got)
	}

	if code, _, _ := e.do(t, http.MethodDelete, "/api/v1/projects/prj_edge_01/webhooks/"+stubID, admin, nil); code != 200 {
		t.Fatalf("delete webhook: %d", code)
	}
	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/webhooks/"+stubID+"/deliveries", viewer, nil); code != 404 {
		t.Fatalf("deliveries of deleted webhook should be 404, got %d", code)
	}
}

func TestObservabilityLogsAndMetrics(t *testing.T) {
	e := newB4(t, "stub")
	admin := e.login(t, "gidion@acmecloud.dev")
	e.do(t, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", admin, map[string]string{"branch": "obs"})
	e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/nope", admin, nil)
	time.Sleep(300 * time.Millisecond)

	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs", "", nil); code != 401 {
		t.Fatalf("logs without auth should be 401, got %d", code)
	}
	code, logs, raw := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?limit=50", admin, nil)
	if code != 200 || len(logs["logs"].([]any)) == 0 {
		t.Fatalf("project logs: %d %s", code, raw)
	}
	first := logs["logs"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "timestamp", "level", "component", "message"} {
		if _, ok := first[k]; !ok {
			t.Fatalf("log entry missing %s: %v", k, first)
		}
	}
	_, jobsLogs, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?component=jobs", admin, nil)
	if len(jobsLogs["logs"].([]any)) == 0 {
		t.Fatalf("expected jobs component logs")
	}
	for _, x := range jobsLogs["logs"].([]any) {
		if x.(map[string]any)["component"] != "jobs" {
			t.Fatalf("component filter failed: %v", x)
		}
	}
	_, q, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?q=deployment", admin, nil)
	if len(q["logs"].([]any)) == 0 {
		t.Fatalf("substring search failed")
	}
	_, lim, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?limit=1", admin, nil)
	if len(lim["logs"].([]any)) != 1 {
		t.Fatalf("limit failed")
	}
	_, warn, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?level=warn", admin, nil)
	if len(warn["logs"].([]any)) == 0 {
		t.Fatalf("expected warn logs for 404")
	}
	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?since=nonsense", admin, nil); code != 400 {
		t.Fatalf("bad since should be 400, got %d", code)
	}
	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01/logs?since=10m", admin, nil); code != 200 {
		t.Fatalf("duration since should be 200, got %d", code)
	}
	if code, g, _ := e.do(t, http.MethodGet, "/api/v1/observability/logs?org_id=org_acme_01", admin, nil); code != 200 || len(g["logs"].([]any)) == 0 {
		t.Fatalf("global logs: %d %v", code, g)
	}
	if code, _, _ := e.do(t, http.MethodGet, "/api/v1/observability/logs?org_id=org_other", admin, nil); code != 403 {
		t.Fatalf("foreign org logs should be 403, got %d", code)
	}

	code, m, raw := e.do(t, http.MethodGet, "/api/v1/observability/metrics", admin, nil)
	if code != 200 || m["http"].(map[string]any)["total"].(float64) < 3 || m["runtime"].(map[string]any)["goroutines"].(float64) < 1 {
		t.Fatalf("metrics json: %d %s", code, raw)
	}
	if len(m["jobs_by_type"].(map[string]any)) == 0 {
		t.Fatalf("expected job metrics: %s", raw)
	}

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	ct := rec.Header().Get("Content-Type")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.HasPrefix(ct, "text/plain; version=0.0.4") || !strings.Contains(body, "# TYPE eco_http_requests_total counter") ||
		!strings.Contains(body, "eco_http_request_duration_ms{quantile=\"0.95\"}") || !strings.Contains(body, "eco_runtime_goroutines") || !strings.Contains(body, "eco_jobs{type=\"deployment.build\"") {
		t.Fatalf("prometheus: %d %s\n%s", rec.Code, ct, body)
	}
}

func TestSettingsSlugAndMetadataUpdates(t *testing.T) {
	e := newB4(t, "stub")
	admin := e.login(t, "gidion@acmecloud.dev")
	viewer := e.login(t, "auditor@acmecloud.dev")
	code, org, raw := e.do(t, http.MethodPatch, "/api/v1/orgs/org_acme_01", admin, map[string]any{"name": "Acme Cloud Ltd", "slug": "Acme Cloud"})
	if code != 200 || org["name"] != "Acme Cloud Ltd" || org["slug"] != "acme-cloud" {
		t.Fatalf("org update: %d %s", code, raw)
	}
	if code, _, _ := e.do(t, http.MethodPatch, "/api/v1/orgs/org_acme_01", viewer, map[string]any{"name": "x"}); code != 403 {
		t.Fatalf("viewer org update should be 403, got %d", code)
	}
	code, p, raw := e.do(t, http.MethodPatch, "/api/v1/projects/prj_edge_01", admin, map[string]any{"name": "Edge Commerce", "slug": "edge-commerce", "metadata": map[string]any{"team": "payments", "tier": "gold"}})
	if code != 200 || p["slug"] != "edge-commerce" || p["metadata"].(map[string]any)["team"] != "payments" {
		t.Fatalf("project update: %d %s", code, raw)
	}
	_, p2, _ := e.do(t, http.MethodGet, "/api/v1/projects/prj_edge_01", admin, nil)
	if p2["metadata"].(map[string]any)["tier"] != "gold" || p2["name"] != "Edge Commerce" {
		t.Fatalf("project metadata not persisted: %v", p2)
	}
}
