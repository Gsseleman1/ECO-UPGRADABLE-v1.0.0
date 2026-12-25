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
	"sync/atomic"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade24_PostgresQueuesAndEmailStudioEndToEnd(t *testing.T) {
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
		JWTSecret:                 "upgrade24-pg-secret",
		EncryptionKey:             "0123456789abcdef0123456789abcdef",
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
		AllowPrivateNetworkProbes: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{}))
	defer srv.Close()

	suffix := time.Now().UnixNano()
	regBody, _ := json.Marshal(map[string]string{
		"email":    fmt.Sprintf("u24-%d@popdeploy.dev", suffix),
		"password": "Password123!",
		"name":     "U24 Tester",
	})
	regResp, err := http.Post(srv.URL+"/api/v1/auth/register", "application/json", bytes.NewReader(regBody))
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed: err=%v status=%d", err, regResp.StatusCode)
	}
	var regParsed struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regParsed)
	regResp.Body.Close()
	jwt := regParsed.Token

	doJSON := func(method, path string, body any) (int, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	code, orgRes := doJSON(http.MethodPost, "/api/v1/orgs", map[string]any{
		"name": fmt.Sprintf("U24 Org %d", suffix),
		"slug": fmt.Sprintf("u24-org-%d", suffix),
	})
	if code != http.StatusCreated {
		t.Fatalf("create org: %d %v", code, orgRes)
	}
	orgID, _ := orgRes["id"].(string)
	if orgID == "" { if o, ok := orgRes["org"].(map[string]any); ok { orgID, _ = o["id"].(string) } }
	if orgID == "" { t.Fatalf("missing org id: %v", orgRes) }

	code, projRes := doJSON(http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", map[string]any{
		"name":   "U24 App",
		"slug":   fmt.Sprintf("u24-app-%d", suffix),
		"region": "us-east",
	})
	if code != http.StatusCreated {
		t.Fatalf("create project: %d %v", code, projRes)
	}
	projID, _ := projRes["id"].(string)
	if projID == "" { if p, ok := projRes["project"].(map[string]any); ok { projID, _ = p["id"].(string) } }
	if projID == "" { t.Fatalf("missing proj id: %v", projRes) }

	// 1. Target HTTP server that fails once (into DLQ since max_retries=1) then succeeds on replay
	var failOnce atomic.Bool
	failOnce.Store(true)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failOnce.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	code, qRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/queues", map[string]any{
		"name":                 "orders-pg",
		"target_url":           target.URL,
		"max_retries":          1,
		"backoff_base_seconds": 2,
	})
	if code != http.StatusCreated {
		t.Fatalf("CreateQueue: %d %v", code, qRes)
	}
	qID := qRes["queue"].(map[string]any)["id"].(string)

	code, mRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/queues/"+qID+"/messages", map[string]any{
		"payload": map[string]any{"order_id": "ord_pg_1"},
	})
	if code != http.StatusCreated {
		t.Fatalf("EnqueueMessage: %d %v", code, mRes)
	}
	msgID := mRes["message"].(map[string]any)["id"].(string)

	code, dRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/queues/"+qID+"/dispatch", nil)
	if code != http.StatusOK || int(dRes["dispatched"].(float64)) != 1 {
		t.Fatalf("DispatchNow: %d %v", code, dRes)
	}
	dlqList := dRes["messages"].([]any)
	if dlqList[0].(map[string]any)["status"].(string) != "dead_letter" {
		t.Fatalf("expected dead_letter, got %v", dlqList[0])
	}

	failOnce.Store(false)
	code, rRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/queues/"+qID+"/messages/"+msgID+"/replay", map[string]any{
		"dispatch_now": true,
	})
	if code != http.StatusOK || rRes["message"].(map[string]any)["status"].(string) != "succeeded" {
		t.Fatalf("ReplayMessage: %d %v", code, rRes)
	}

	// 2. Email Studio: Create template + Send + List deliveries
	code, tRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/email-templates", map[string]any{
		"slug":             "order-receipt",
		"name":             "Order Receipt",
		"subject_template": "Receipt for {{customer}}",
		"html_template":    "<p>Thanks {{customer}} for order #{{order_id}}</p>",
	})
	if code != http.StatusCreated {
		t.Fatalf("CreateEmailTemplate: %d %v", code, tRes)
	}
	code, sRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/emails/send", map[string]any{
		"to":            "buyer@example.com",
		"template_slug": "order-receipt",
		"variables":     map[string]string{"customer": "Neema", "order_id": "ord_pg_1"},
	})
	if code != http.StatusCreated || sRes["delivery"].(map[string]any)["status"].(string) != "sandbox_logged" {
		t.Fatalf("SendEmail: %d %v", code, sRes)
	}
	code, listRes := doJSON(http.MethodGet, "/api/v1/projects/"+projID+"/emails/deliveries", nil)
	if code != http.StatusOK || len(listRes["deliveries"].([]any)) != 1 {
		t.Fatalf("ListEmailDeliveries: %d %v", code, listRes)
	}
}
