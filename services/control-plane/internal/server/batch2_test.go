package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

func newAsyncServer(t *testing.T, stepDelay time.Duration) (http.Handler, *jobs.Manager) {
	t.Helper()
	cfg := config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}, R2Endpoint: "https://test-acct.r2.cloudflarestorage.com"}
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := jobs.NewInMemoryJobBus()
	mgr := jobs.NewManager(bus, st, upgrades.NewEngine(st, stepDelay), stepDelay, logger)
	ctx, cancel := context.WithCancel(context.Background())
	if err := mgr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = bus.Close() })
	return server.New(cfg, st, logger, server.Deps{R2: storage.NewStubR2Client(cfg.R2Endpoint, "", "", ""), Jobs: mgr}), mgr
}

func waitJob(t *testing.T, mgr *jobs.Manager, jobID string) jobs.Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := mgr.Registry.Get(jobID)
		if err == nil && (j.Status == "completed" || j.Status == "failed") {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", jobID)
	return jobs.Job{}
}

func TestR2CORSUsageAndPresignGet(t *testing.T) {
	h := newTestServer(t)
	viewer := loginAs(t, h, "auditor@acmecloud.dev")
	dev := loginAs(t, h, "dev@acmecloud.dev")
	admin := loginAs(t, h, "amara@acmecloud.dev")

	rec, usage := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/usage", viewer, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body.String())
	}
	u := usage["usage"].(map[string]any)
	if u["object_count"].(float64) != 2 || u["payload_bytes"].(float64) != 3145728 {
		t.Fatalf("unexpected usage: %v", u)
	}

	rules := map[string]any{"rules": []map[string]any{{
		"allowed_origins": []string{"https://acmecloud.dev"}, "allowed_methods": []string{"get", "PUT"}, "allowed_headers": []string{"*"}, "max_age_seconds": 3600,
	}}}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/cors", dev, rules)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("developer should not update CORS, got %d", rec.Code)
	}
	rec, cors := doJSON(t, h, http.MethodPut, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/cors", admin, rules)
	if rec.Code != http.StatusOK || len(cors["rules"].([]any)) != 1 {
		t.Fatalf("put cors: %d %s", rec.Code, rec.Body.String())
	}
	rec, cors = doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/cors", viewer, nil)
	if rec.Code != http.StatusOK || len(cors["rules"].([]any)) != 1 {
		t.Fatalf("get cors: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/cors", admin, map[string]any{"rules": []map[string]any{{"allowed_origins": []string{"*"}}}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid cors should be 400, got %d", rec.Code)
	}

	rec, get := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/presign-get", viewer, map[string]any{"object_key": "hero/banner-2026.webp"})
	if rec.Code != http.StatusOK {
		t.Fatalf("presign-get: %d %s", rec.Code, rec.Body.String())
	}
	dl := get["download_url"].(string)
	for _, p := range []string{"X-Amz-Algorithm=AWS4-HMAC-SHA256", "X-Amz-Credential=", "X-Amz-Date=", "X-Amz-Expires=", "X-Amz-SignedHeaders=host", "X-Amz-Signature="} {
		if !strings.Contains(dl, p) {
			t.Errorf("download url missing %s: %s", p, dl)
		}
	}
	rec, put := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/presign", dev, map[string]any{"object_key": "uploads/new.json"})
	if rec.Code != http.StatusCreated || !strings.Contains(put["upload_url"].(string), "X-Amz-Credential=") {
		t.Fatalf("presign put should be SigV4: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/presign-get", viewer, map[string]any{"object_key": "missing.txt"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing object should be 404, got %d", rec.Code)
	}
}

func TestBackgroundJobsForDeploymentsAndDatabases(t *testing.T) {
	h, mgr := newAsyncServer(t, 5*time.Millisecond)
	dev := loginAs(t, h, "dev@acmecloud.dev")
	admin := loginAs(t, h, "amara@acmecloud.dev")

	rec, dep := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", dev, map[string]string{"branch": "feat/async"})
	if rec.Code != http.StatusAccepted || dep["status"] != "queued" || dep["job_id"] == nil {
		t.Fatalf("expected queued async deployment: %d %s", rec.Code, rec.Body.String())
	}
	if j := waitJob(t, mgr, dep["job_id"].(string)); j.Status != "completed" || j.Subject != jobs.SubjectDeployments {
		t.Fatalf("deployment job: %+v", j)
	}
	_, list := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/deployments", dev, nil)
	for _, d := range list["deployments"].([]any) {
		m := d.(map[string]any)
		if m["id"] == dep["id"] && m["status"] != "ready" {
			t.Fatalf("deployment should become ready, got %v", m["status"])
		}
	}

	rec, db := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", admin, map[string]any{"name": "async-db", "tier": "nano"})
	if rec.Code != http.StatusAccepted || db["status"] != "provisioning" {
		t.Fatalf("expected provisioning db: %d %s", rec.Code, rec.Body.String())
	}
	waitJob(t, mgr, db["job_id"].(string))
	_, got := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+db["id"].(string), dev, nil)
	if got["status"] != "running" {
		t.Fatalf("db should become running, got %v", got["status"])
	}

	rec, jobsList := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/jobs", dev, nil)
	if rec.Code != http.StatusOK || len(jobsList["jobs"].([]any)) != 2 || jobsList["bus"] != "memory" {
		t.Fatalf("jobs list: %d %s", rec.Code, rec.Body.String())
	}
	rec, one := doJSON(t, h, http.MethodGet, "/api/v1/jobs/"+dep["job_id"].(string), dev, nil)
	if rec.Code != http.StatusOK || one["status"] != "completed" || len(one["logs"].([]any)) < 3 {
		t.Fatalf("job detail: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/jobs/job_missing", dev, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing job should 404, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/jobs", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("jobs list requires auth, got %d", rec.Code)
	}
}

func TestStagedUpgradeHTTPFlow(t *testing.T) {
	h, mgr := newAsyncServer(t, 15*time.Millisecond)
	admin := loginAs(t, h, "amara@acmecloud.dev")
	dev := loginAs(t, h, "dev@acmecloud.dev")

	rec, run := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/apply", admin, map[string]any{
		"target_version": "2.5.0", "strategy": "canary", "auto_advance": false,
	})
	if rec.Code != http.StatusAccepted || run["job_id"] == nil {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	runID := run["id"].(string)
	base := "/api/v1/projects/prj_edge_01/upgrades/" + runID

	waitRun := func(want string) map[string]any {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			_, r := doJSON(t, h, http.MethodGet, base, dev, nil)
			if r["status"] == want {
				return r
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("run did not reach %s", want)
		return nil
	}

	paused := waitRun("paused")
	if paused["traffic_percent"].(float64) != 10 {
		t.Fatalf("expected 10%% canary, got %v", paused["traffic_percent"])
	}
	rec, _ = doJSON(t, h, http.MethodPost, base+"/advance", dev, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("developer should not advance, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, base+"/advance", admin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("advance: %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, r := doJSON(t, h, http.MethodGet, base, dev, nil)
		if r["status"] == "paused" && r["traffic_percent"].(float64) == 50 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not reach 50%% gate: %v", r)
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec, _ = doJSON(t, h, http.MethodPost, base+"/advance", admin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("advance 2: %d", rec.Code)
	}
	done := waitRun("completed")
	if done["traffic_percent"].(float64) != 100 {
		t.Fatalf("expected 100%%, got %v", done["traffic_percent"])
	}
	waitJob(t, mgr, run["job_id"].(string))
	rec, _ = doJSON(t, h, http.MethodPost, base+"/pause", admin, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("pausing completed run should 409, got %d", rec.Code)
	}
	rec, rb := doJSON(t, h, http.MethodPost, base+"/rollback", admin, nil)
	if rec.Code != http.StatusOK || rb["status"] != "rolled_back" {
		t.Fatalf("rollback: %d %s", rec.Code, rec.Body.String())
	}
	_, proj := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01", admin, nil)
	if proj["platform_version"] != "2.4.0" {
		t.Fatalf("expected revert to 2.4.0, got %v", proj["platform_version"])
	}
}
