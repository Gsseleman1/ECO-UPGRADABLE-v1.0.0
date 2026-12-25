package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/domains"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/workers"
)

type stubVerifyResolver struct {
	txt   map[string][]string
	cname map[string]string
}

func (r *stubVerifyResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	return r.txt[strings.ToLower(strings.TrimSuffix(name, "."))], nil
}

func (r *stubVerifyResolver) LookupCNAME(_ context.Context, host string) (string, error) {
	return r.cname[strings.ToLower(strings.TrimSuffix(host, "."))], nil
}

func u3DoJSON(t *testing.T, h http.Handler, method, path, tok string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func u3Login(t *testing.T, h http.Handler, email string) string {
	t.Helper()
	rec, body := u3DoJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"email": email})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d %s", email, rec.Code, rec.Body.String())
	}
	return body["token"].(string)
}

func TestUpgrade3_WorkerMetricsLogsProbe_StubAndLive(t *testing.T) {
	// 1. Stub mode
	st := store.NewMemoryStore()
	h := server.NewHandler(config.Config{JWTSecret: "test-secret", DeployMode: "stub"}, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	owner := u3Login(t, h, "gidion@acmecloud.dev")
	viewer := u3Login(t, h, "auditor@acmecloud.dev")

	// Viewer can read metrics
	rec, body := u3DoJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/workers/metrics?window=1h", viewer, nil)
	if rec.Code != http.StatusOK || body["source"] != "stub" || body["window"] != "1h" {
		t.Fatalf("stub metrics: %d %s", rec.Code, rec.Body.String())
	}

	// Viewer cannot probe
	rec, _ = u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/workers/logs/probe", viewer, map[string]any{"path": "/health"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer probe: want 403, got %d", rec.Code)
	}

	// Owner probes in stub mode
	rec, body = u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/workers/logs/probe", owner, map[string]any{"path": "/api/ping"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("stub probe: %d %s", rec.Code, rec.Body.String())
	}
	logEntry := body["log"].(map[string]any)
	if logEntry["status_code"].(float64) != 200 || logEntry["path"] != "/api/ping" || !strings.HasPrefix(logEntry["ray_id"].(string), "stub-") {
		t.Fatalf("unexpected stub probe log: %+v", logEntry)
	}

	// List & filter logs
	rec, body = u3DoJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/workers/logs?level=info&q=ping", viewer, nil)
	if rec.Code != http.StatusOK || len(body["logs"].([]any)) != 1 {
		t.Fatalf("filtered logs: %d %s", rec.Code, rec.Body.String())
	}
	rec, body = u3DoJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/workers/logs?level=error", viewer, nil)
	if rec.Code != http.StatusOK || len(body["logs"].([]any)) != 0 {
		t.Fatalf("error-filtered logs: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Live mode with mocked Cloudflare GraphQL Analytics + mocked Worker endpoint
	cfGraphQL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"viewer":{"accounts":[{"workersInvocationsAdaptive":[{
			"dimensions":{"datetimeHour":"2026-12-24T22:00:00Z","scriptName":"edge-commerce-api"},
			"sum":{"requests":420,"errors":2,"subrequests":88},
			"quantiles":{"cpuTimeP50":900,"cpuTimeP99":3100,"durationP50":11.2,"durationP99":34.8}
		}]}]}}}`))
	}))
	defer cfGraphQL.Close()

	liveWorker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("cf-ray", "8f9a1b2c3d4e-DAR")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer liveWorker.Close()

	stLive := store.NewMemoryStore()
	// Seed a ready production deployment pointing to our mocked live worker URL
	_, _ = stLive.CreateDeployment(context.Background(), domain.Deployment{
		ProjectID:   "prj_edge_01",
		Environment: "production",
		Status:      "ready",
		PreviewURL:  liveWorker.URL,
	})
	wh := workers.NewHandler(stLive, workers.Options{
		DeployMode:                "live",
		AccountID:                 "acct_live_1",
		APIToken:                  "tok_live_1",
		GraphQLURL:                cfGraphQL.URL,
		AllowPrivateNetworkProbes: true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	hLive := server.New(config.Config{JWTSecret: "test-secret", DeployMode: "live"}, stLive, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{Workers: wh})
	ownerLive := u3Login(t, hLive, "gidion@acmecloud.dev")

	rec, body = u3DoJSON(t, hLive, http.MethodGet, "/api/v1/projects/prj_edge_01/workers/metrics?window=24h", ownerLive, nil)
	if rec.Code != http.StatusOK || body["source"] != "cloudflare_live" {
		t.Fatalf("live metrics: %d %s", rec.Code, rec.Body.String())
	}
	totals := body["totals"].(map[string]any)
	if totals["requests"].(float64) != 420 || totals["errors"].(float64) != 2 {
		t.Fatalf("unexpected live totals: %+v", totals)
	}

	rec, body = u3DoJSON(t, hLive, http.MethodPost, "/api/v1/projects/prj_edge_01/workers/logs/probe", ownerLive, map[string]any{"path": "/live-check"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("live probe: %d %s", rec.Code, rec.Body.String())
	}
	liveLog := body["log"].(map[string]any)
	if liveLog["source"] != "cloudflare_edge" || liveLog["ray_id"] != "8f9a1b2c3d4e-DAR" || liveLog["status_code"].(float64) != 200 {
		t.Fatalf("unexpected live probe log: %+v", liveLog)
	}
}

func TestUpgrade3_CustomDomainBindWorker_StubAndLive(t *testing.T) {
	// Mock Cloudflare Workers Domains API + Zone lookup
	var putCount, deleteCount int
	cfAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones"):
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"zone_abc","name":"shop.co.tz"}]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acct_99/workers/domains":
			putCount++
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["hostname"] != "api.shop.co.tz" || req["service"] != "edge-commerce-api" || req["environment"] != "production" || req["zone_id"] != "zone_abc" {
				t.Errorf("unexpected workers/domains PUT payload: %+v", req)
			}
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"cf_wdom_777","hostname":"api.shop.co.tz","service":"edge-commerce-api","environment":"production","zone_id":"zone_abc"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/accounts/acct_99/workers/domains/cf_wdom_777":
			deleteCount++
			_, _ = w.Write([]byte(`{"success":true,"result":{}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cfAPI.Close()

	st := store.NewMemoryStore()
	res := &stubVerifyResolver{txt: map[string][]string{}, cname: map[string]string{}}
	domH := domains.NewHandler(st, domains.Options{
		Mode:       "stub",
		DeployMode: "live",
		AccountID:  "acct_99",
		APIToken:   "cf_tok_99",
		APIBase:    cfAPI.URL,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	domH.SetResolver(res)

	h := server.New(config.Config{JWTSecret: "test-secret"}, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{CustomDomains: domH})
	owner := u3Login(t, h, "gidion@acmecloud.dev")
	viewer := u3Login(t, h, "auditor@acmecloud.dev")

	// Create domain
	rec, body := u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": "api.shop.co.tz", "target_type": "worker"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create domain: %d %s", rec.Code, rec.Body.String())
	}
	domObj := body["domain"].(map[string]any)
	domID := domObj["id"].(string)
	txtRec := body["txt_record"].(map[string]any)
	cnameRec := body["cname_record"].(map[string]any)

	// Cannot bind before DNS verification
	rec, _ = u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+domID+"/bind-worker", owner, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bind before verify: want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Publish DNS & verify
	res.txt[strings.ToLower(txtRec["name"].(string))] = []string{txtRec["value"].(string)}
	res.cname["api.shop.co.tz"] = cnameRec["value"].(string)
	rec, body = u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+domID+"/verify", owner, nil)
	if rec.Code != http.StatusOK || body["verified"] != true {
		t.Fatalf("verify domain: %d %s", rec.Code, rec.Body.String())
	}

	// Viewer cannot bind
	rec, _ = u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+domID+"/bind-worker", viewer, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer bind: want 403, got %d", rec.Code)
	}

	// Owner binds verified domain to Worker
	rec, body = u3DoJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+domID+"/bind-worker", owner, map[string]any{"worker_script_name": "edge-commerce-api"})
	if rec.Code != http.StatusOK {
		t.Fatalf("bind-worker: %d %s", rec.Code, rec.Body.String())
	}
	bound := body["domain"].(map[string]any)
	if bound["worker_route_status"] != "active" || bound["worker_script_name"] != "edge-commerce-api" || bound["worker_domain_id"] != "cf_wdom_777" {
		t.Fatalf("unexpected bound domain: %+v", bound)
	}
	if putCount != 1 {
		t.Fatalf("want 1 PUT to workers/domains, got %d", putCount)
	}

	// Verify routing log entry was created
	logs, err := st.ListWorkerRuntimeLogs(context.Background(), domain.WorkerRuntimeLogFilter{ProjectID: "prj_edge_01"})
	if err != nil || len(logs) == 0 || logs[0].Source != "routing" {
		t.Fatalf("expected routing runtime log, got %+v (err=%v)", logs, err)
	}

	// Verify domain.worker_bound audit event was created
	rec, auditBody := u3DoJSON(t, h, http.MethodGet, "/api/v1/orgs/org_acme_01/audit-logs", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list audit logs: %d %s", rec.Code, rec.Body.String())
	}
	foundAudit := false
	for _, raw := range auditBody["audit_logs"].([]any) {
		a := raw.(map[string]any)
		if a["action"] == "domain.worker_bound" && a["resource_id"] == domID {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected domain.worker_bound audit event in %s", rec.Body.String())
	}

	// Delete domain -> triggers best-effort Cloudflare Workers Domain DELETE
	rec, _ = u3DoJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/domains/"+domID, owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete domain: %d %s", rec.Code, rec.Body.String())
	}
	if deleteCount != 1 {
		t.Fatalf("want 1 DELETE to workers/domains, got %d", deleteCount)
	}
}
