package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/automation"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade19_PostgresCronAndDBWebhooksEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	cfg := config.Config{
		JWTSecret:                 "upgrade19-test-secret",
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
	}
	obs := observability.NewHub()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	autoSvc := &automation.Service{
		Store:                     pg,
		Obs:                       obs,
		Logger:                    logger,
		AllowPrivateNetworkProbes: true,
	}
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{
		Obs:               obs,
		AutomationService: autoSvc,
	}))
	defer srv.Close()

	// Target receiver for both cron invocations and DB event webhooks
	type capturedReq struct {
		Event string
		Sig   string
		Body  []byte
	}
	var capMu sync.Mutex
	captured := make([]capturedReq, 0)
	insertCh := make(chan capturedReq, 2)

	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		item := capturedReq{
			Event: r.Header.Get("X-PopDeploy-Event"),
			Sig:   r.Header.Get("X-PopDeploy-Signature"),
			Body:  body,
		}
		capMu.Lock()
		captured = append(captured, item)
		capMu.Unlock()
		if item.Event == "db.insert" {
			insertCh <- item
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"received":true}`))
	}))
	defer receiver.Close()

	// 1. Register user + org + project
	email := fmt.Sprintf("u19-%d@popdeploy.dev", time.Now().UnixNano())
	token, orgID := doAuthSignup(t, srv.URL, email, "StrongPass!19", "U19 Tester")
	projectID := doCreateProject(t, srv.URL, token, orgID, "Automation App", fmt.Sprintf("auto-app-%d", time.Now().UnixNano()))

	doReq := func(method, path string, body any, extraHeaders map[string]string) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		if token != "" && extraHeaders["Authorization"] == "" && extraHeaders["apikey"] == "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	// 2. Create Cron Job
	resp, raw := doReq(http.MethodPost, "/api/v1/projects/"+projectID+"/crons", map[string]any{
		"name":          "Daily Cleanup Worker",
		"schedule_cron": "0 0 * * *",
		"target_url":    receiver.URL + "/cron",
		"http_method":   "POST",
		"payload_json":  `{"job":"cleanup"}`,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create cron failed: %d %s", resp.StatusCode, string(raw))
	}
	var cronCreated struct {
		Cron struct {
			ID            string `json:"id"`
			SigningSecret string `json:"signing_secret"`
			NextRunAt     string `json:"next_run_at"`
		} `json:"cron"`
	}
	_ = json.Unmarshal(raw, &cronCreated)
	if cronCreated.Cron.ID == "" || cronCreated.Cron.SigningSecret == "" || cronCreated.Cron.NextRunAt == "" {
		t.Fatalf("expected cron id, signing_secret, next_run_at; got %+v", cronCreated.Cron)
	}

	// 3. Trigger POST /run and verify persisted cron_job_runs in Postgres
	resp, raw = doReq(http.MethodPost, "/api/v1/projects/"+projectID+"/crons/"+cronCreated.Cron.ID+"/run", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("run cron failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/v1/projects/"+projectID+"/crons/"+cronCreated.Cron.ID+"/runs", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list cron runs failed: %d %s", resp.StatusCode, string(raw))
	}
	var runsOut struct {
		Runs []struct {
			Status     string `json:"status"`
			HTTPStatus int    `json:"http_status"`
		} `json:"runs"`
	}
	_ = json.Unmarshal(raw, &runsOut)
	if len(runsOut.Runs) != 1 || runsOut.Runs[0].Status != "succeeded" || runsOut.Runs[0].HTTPStatus != 200 {
		t.Fatalf("unexpected persisted cron runs: %+v", runsOut.Runs)
	}

	// 4. Create DB Event Webhook on table u19_orders
	resp, raw = doReq(http.MethodPost, "/api/v1/projects/"+projectID+"/db-webhooks", map[string]any{
		"name":       "Order Fulfiller",
		"table_name": "u19_orders",
		"events":     []string{"INSERT", "UPDATE"},
		"target_url": receiver.URL + "/db-hook",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create db webhook failed: %d %s", resp.StatusCode, string(raw))
	}
	var whCreated struct {
		Webhook struct {
			ID            string `json:"id"`
			SigningSecret string `json:"signing_secret"`
		} `json:"webhook"`
	}
	_ = json.Unmarshal(raw, &whCreated)

	// 5. Test DB Event Webhook
	resp, raw = doReq(http.MethodPost, "/api/v1/projects/"+projectID+"/db-webhooks/"+whCreated.Webhook.ID+"/test", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("test db webhook failed: %d %s", resp.StatusCode, string(raw))
	}

	// 6. Create BaaS service_role key & trigger Auto-REST INSERT -> verify signed db.insert webhook!
	resp, raw = doReq(http.MethodPost, "/api/v1/orgs/"+orgID+"/projects/"+projectID+"/baas/keys", map[string]any{
		"name": "Service Role",
		"role": "service_role",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create baas key failed: %d %s", resp.StatusCode, string(raw))
	}
	var keyOut struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.Unmarshal(raw, &keyOut)
	if keyOut.RawKey == "" {
		t.Fatalf("expected raw_key, got %s", string(raw))
	}

	resp, raw = doReq(http.MethodPost, "/api/v1/baas/"+projectID+"/rest/u19_orders", map[string]any{
		"customer": "Amina",
		"total":    45000,
	}, map[string]string{"apikey": keyOut.RawKey})
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("Auto-REST insert failed: %d %s", resp.StatusCode, string(raw))
	}
	autoSvc.Wait()

	select {
	case ev := <-insertCh:
		if ev.Sig != automation.SignPayload(whCreated.Webhook.SigningSecret, ev.Body) {
			t.Fatalf("Auto-REST DB webhook HMAC signature mismatch")
		}
		var parsed map[string]any
		_ = json.Unmarshal(ev.Body, &parsed)
		if parsed["table"] != "u19_orders" || parsed["event"] != "INSERT" {
			t.Fatalf("unexpected Auto-REST DB webhook payload: %+v", parsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for real Auto-REST INSERT webhook delivery")
	}

	// Verify total_deliveries == 2 (1 test + 1 Auto-REST INSERT) in Postgres
	resp, raw = doReq(http.MethodGet, "/api/v1/projects/"+projectID+"/db-webhooks", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list db webhooks failed: %d %s", resp.StatusCode, string(raw))
	}
	var whList struct {
		Webhooks []struct {
			ID              string `json:"id"`
			TotalDeliveries int    `json:"total_deliveries"`
			LastStatus      string `json:"last_status"`
		} `json:"webhooks"`
	}
	_ = json.Unmarshal(raw, &whList)
	if len(whList.Webhooks) != 1 || whList.Webhooks[0].TotalDeliveries != 2 || whList.Webhooks[0].LastStatus != "delivered" {
		t.Fatalf("unexpected Postgres webhook delivery stats: %+v", whList.Webhooks)
	}
}
