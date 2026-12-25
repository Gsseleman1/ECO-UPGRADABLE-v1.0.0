package integration

import (
	"bufio"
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
	"sync/atomic"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade14_PostgresLiveLogsSSEAndUptimeAlertsEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration tests")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer st.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner, _ := st.FindOrCreateUser(ctx, "u14-owner-"+suffix+"@popdeploy.dev", "U14 Owner")
	viewer, _ := st.FindOrCreateUser(ctx, "u14-viewer-"+suffix+"@popdeploy.dev", "U14 Viewer")
	org, err := st.CreateOrg(ctx, domain.Organization{Name: "U14 Obs " + suffix, Slug: "u14-obs-" + suffix, Plan: "pro"}, owner.ID)
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	defer func() { _ = st.DeleteOrg(context.Background(), org.ID) }()
	if _, err := st.UpsertOrgMember(ctx, org.ID, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatalf("add viewer: %v", err)
	}
	project, err := st.CreateProject(ctx, domain.Project{
		OrgID: org.ID, Name: "U14 App", Slug: "u14-app-" + suffix, Region: "global",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	signer := identity.NewTokenSigner("u14-secret", 2*time.Hour)
	ownerJWT, _ := signer.Sign(owner.ID, owner.Email, owner.Name)
	viewerJWT, _ := signer.Sign(viewer.ID, viewer.Email, viewer.Name)

	// 1. Strict SSRF server (AllowPrivateNetworkProbes = false) must block 169.254.169.254
	strictCfg := config.Config{JWTSecret: "u14-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, AllowPrivateNetworkProbes: false}
	strictSrv := httptest.NewServer(server.New(strictCfg, st, logger, server.Deps{}))
	defer strictSrv.Close()

	stCode, body := u10JSONRequest(t, http.MethodPost, strictSrv.URL+"/api/v1/projects/"+project.ID+"/monitors", ownerJWT, map[string]any{
		"name":       "Blocked Metadata",
		"target_url": "http://169.254.169.254/latest/meta-data/",
	})
	if stCode != http.StatusBadRequest || !strings.Contains(body, "ssrf_blocked") {
		t.Fatalf("expected 400 ssrf_blocked, got %d %s", stCode, body)
	}

	// 2. Live SSE + Uptime Monitor + Webhook Alert server (AllowPrivateNetworkProbes = true for httptest.Server targets)
	obs := observability.NewHub()
	liveCfg := config.Config{JWTSecret: "u14-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, AllowPrivateNetworkProbes: true}
	ts := httptest.NewServer(server.New(liveCfg, st, logger, server.Deps{Obs: obs}))
	defer ts.Close()

	// Connect SSE stream using ?token=<viewerJWT>
	sseCtx, sseCancel := context.WithTimeout(ctx, 10*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/v1/projects/"+project.ID+"/logs/stream?token="+viewerJWT, nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK || !strings.Contains(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected 200 text/event-stream, got %d %q", sseResp.StatusCode, sseResp.Header.Get("Content-Type"))
	}

	sseLines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			sseLines <- sc.Text()
		}
		close(sseLines)
	}()

	waitForSSE := func(substr string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case line, ok := <-sseLines:
				if !ok {
					t.Fatalf("SSE stream closed before seeing %q", substr)
				}
				if strings.Contains(line, substr) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for SSE line containing %q", substr)
			}
		}
	}

	waitForSSE("event: connected")

	// Trigger a live worker probe and verify it arrives on SSE!
	pCode, pBody := u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/projects/"+project.ID+"/workers/logs/probe", ownerJWT, map[string]any{"path": "/u14-sse-ping"})
	if pCode != http.StatusCreated {
		t.Fatalf("probe failed: %d %s", pCode, pBody)
	}
	waitForSSE("/u14-sse-ping")

	// 3. Real 5xx target + real alert webhook receiver
	var targetStatus atomic.Int32
	targetStatus.Store(http.StatusInternalServerError)
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(targetStatus.Load()))
		_, _ = w.Write([]byte("pong"))
	}))
	defer targetSrv.Close()

	var whMu sync.Mutex
	var whEvents []map[string]any
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		whMu.Lock()
		whEvents = append(whEvents, payload)
		whMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	// Viewer cannot create a monitor (403)
	vCode, _ := u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/projects/"+project.ID+"/monitors", viewerJWT, map[string]any{
		"name": "Viewer Blocked", "target_url": targetSrv.URL,
	})
	if vCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer monitor create, got %d", vCode)
	}

	// Owner creates monitor
	cCode, cBody := u10JSONRequest(t, http.MethodPost, ts.URL+"/api/v1/projects/"+project.ID+"/monitors", ownerJWT, map[string]any{
		"name":                           "Edge API 5xx Guard",
		"target_url":                     targetSrv.URL + "/healthz",
		"check_interval_sec":             60,
		"timeout_ms":                     3000,
		"expected_status":                200,
		"alert_email":                    "alerts@popdeploy.dev",
		"alert_webhook_url":              whSrv.URL,
		"consecutive_failures_threshold": 2,
	})
	if cCode != http.StatusCreated {
		t.Fatalf("create monitor: %d %s", cCode, cBody)
	}
	var created domain.UptimeMonitor
	_ = json.Unmarshal([]byte(cBody), &created)
	if created.ID == "" {
		t.Fatalf("missing monitor id: %s", cBody)
	}

	checkURL := ts.URL + "/api/v1/projects/" + project.ID + "/monitors/" + created.ID + "/check"

	// Check 1: 500 -> consecutive_failures=1, no incident yet
	ch1Code, ch1Body := u10JSONRequest(t, http.MethodPost, checkURL, ownerJWT, nil)
	if ch1Code != http.StatusOK || !strings.Contains(ch1Body, "5xx_error") {
		t.Fatalf("check 1 unexpected: %d %s", ch1Code, ch1Body)
	}

	// Check 2: 500 -> consecutive_failures=2 -> opens incident + delivers webhook + streams SSE log
	ch2Code, ch2Body := u10JSONRequest(t, http.MethodPost, checkURL, ownerJWT, nil)
	if ch2Code != http.StatusOK || !strings.Contains(ch2Body, `"alert_delivered_webhook":true`) {
		t.Fatalf("check 2 expected open incident + webhook delivered, got %d %s", ch2Code, ch2Body)
	}
	waitForSSE("Incident opened (5xx_error)")

	// Check 3: 200 -> resolves incident automatically!
	targetStatus.Store(http.StatusOK)
	ch3Code, ch3Body := u10JSONRequest(t, http.MethodPost, checkURL, ownerJWT, nil)
	if ch3Code != http.StatusOK || !strings.Contains(ch3Body, `"status":"resolved"`) {
		t.Fatalf("check 3 expected resolved incident, got %d %s", ch3Code, ch3Body)
	}

	// Verify GET /monitors/incidents returns the resolved incident
	incCode, incBody := u10JSONRequest(t, http.MethodGet, ts.URL+"/api/v1/projects/"+project.ID+"/monitors/incidents", viewerJWT, nil)
	if incCode != http.StatusOK || !strings.Contains(incBody, `"status":"resolved"`) || !strings.Contains(incBody, `"open_count":0`) {
		t.Fatalf("list incidents unexpected: %d %s", incCode, incBody)
	}

	whMu.Lock()
	whCount := len(whEvents)
	whMu.Unlock()
	if whCount < 2 {
		t.Fatalf("expected >=2 webhook deliveries (open + resolve), got %d", whCount)
	}
}
