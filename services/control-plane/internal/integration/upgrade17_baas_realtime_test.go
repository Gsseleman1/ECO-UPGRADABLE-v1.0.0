package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade17_PostgresBaaSRealtimeEndToEnd(t *testing.T) {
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
		JWTSecret:                 "upgrade17-pg-secret",
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{
		BaaSBroker: baas.NewRealtimeBroker(),
	}))
	defer srv.Close()

	email := "upg17-" + store.NewID("u") + "@popdeploy.dev"
	sb, _ := json.Marshal(map[string]any{"email": email, "password": "StrongPassword123!", "name": "U17 Dev"})
	resp, err := http.Post(srv.URL+"/api/v1/auth/signup", "application/json", bytes.NewReader(sb))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("dev signup failed: err=%v resp=%v", err, resp)
	}
	var auth struct {
		Token string `json:"token"`
		Org   struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&auth)
	resp.Body.Close()

	reqJSON := func(method, url string, hdr map[string]string, body any) (*http.Response, map[string]any) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, url, rd)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, url, err)
		}
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		res.Body.Close()
		return res, out
	}

	devHdr := map[string]string{"Authorization": "Bearer " + auth.Token}
	pResp, pOut := reqJSON(http.MethodPost, srv.URL+"/api/v1/orgs/"+auth.Org.ID+"/projects", devHdr, map[string]any{
		"name": "BaaS Live Project", "slug": "baas-" + store.NewID("p"),
	})
	if pResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project: %d %v", pResp.StatusCode, pOut)
	}
	projID, _ := pOut["id"].(string)
	mgmt := srv.URL + "/api/v1/orgs/" + auth.Org.ID + "/projects/" + projID + "/baas"
	pub := srv.URL + "/api/v1/baas/" + projID

	kResp, kOut := reqJSON(http.MethodPost, mgmt+"/keys", devHdr, map[string]any{"name": "Web Anon", "role": "anon"})
	if kResp.StatusCode != http.StatusCreated {
		t.Fatalf("create key: %d %v", kResp.StatusCode, kOut)
	}
	anonKey, _ := kOut["raw_key"].(string)

	euResp, euOut := reqJSON(http.MethodPost, pub+"/auth/signup", map[string]string{"apikey": anonKey}, map[string]any{
		"email": "customer@tz.app", "password": "Password123!", "name": "Juma",
	})
	if euResp.StatusCode != http.StatusCreated {
		t.Fatalf("end-user signup: %d %v", euResp.StatusCode, euOut)
	}
	euTok, _ := euOut["access_token"].(string)

	lResp, lOut := reqJSON(http.MethodGet, mgmt+"/users", devHdr, nil)
	if lResp.StatusCode != http.StatusOK || len(lOut["users"].([]any)) != 1 {
		t.Fatalf("list end users: %d %v", lResp.StatusCode, lOut)
	}

	polResp, _ := reqJSON(http.MethodPost, mgmt+"/rls", devHdr, map[string]any{
		"table_name": "tasks", "policy_name": "auth_can_read_write", "command": "ALL",
		"using_expr": "auth.uid() IS NOT NULL", "check_expr": "auth.uid() IS NOT NULL",
		"roles": []string{"authenticated"},
	})
	if polResp.StatusCode != http.StatusCreated {
		t.Fatalf("create rls policy: %d", polResp.StatusCode)
	}

	sseResp, err := http.Get(pub + "/realtime/stream?table=tasks&apikey=" + anonKey + "&token=" + euTok)
	if err != nil || sseResp.StatusCode != http.StatusOK {
		t.Fatalf("sse connect failed: %v %v", err, sseResp)
	}
	defer sseResp.Body.Close()

	gotEvent := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			if strings.Contains(sc.Text(), "postgres_changes") {
				gotEvent <- true
				return
			}
		}
	}()

	insResp, _ := reqJSON(http.MethodPost, pub+"/rest/tasks", map[string]string{
		"apikey": anonKey, "Authorization": "Bearer " + euTok,
	}, map[string]any{"title": "Ship PopDeploy BaaS", "done": false})
	if insResp.StatusCode != http.StatusCreated {
		t.Fatalf("rest insert failed: %d", insResp.StatusCode)
	}

	select {
	case <-gotEvent:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for realtime event")
	}

	evResp, evOut := reqJSON(http.MethodGet, mgmt+"/realtime/events?table=tasks", devHdr, nil)
	if evResp.StatusCode != http.StatusOK || len(evOut["events"].([]any)) < 1 {
		t.Fatalf("expected persisted realtime event in Postgres: %d %v", evResp.StatusCode, evOut)
	}
}
