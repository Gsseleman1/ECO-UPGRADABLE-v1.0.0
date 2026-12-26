package baas_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func setupBaaSTestServer(t *testing.T) (*httptest.Server, string, string, string) {
	t.Helper()
	st := store.NewMemoryStore()
	cfg := config.Config{
		JWTSecret:             "baas-unit-secret",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{
		BaaSBroker: baas.NewRealtimeBroker(),
	}))
	t.Cleanup(srv.Close)

	signupBody, _ := json.Marshal(map[string]any{
		"email": "dev@popdeploy.dev", "password": "StrongPassword123!", "name": "Dev",
	})
	resp, err := http.Post(srv.URL+"/api/v1/auth/signup", "application/json", bytes.NewReader(signupBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("dev signup failed: err=%v status=%v", err, resp)
	}
	var auth struct {
		Token string `json:"token"`
		Org   struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&auth)
	resp.Body.Close()

	projBody, _ := json.Marshal(map[string]any{"name": "Shop App", "slug": "shop-app"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/orgs/"+auth.Org.ID+"/projects", bytes.NewReader(projBody))
	req.Header.Set("Authorization", "Bearer "+auth.Token)
	req.Header.Set("Content-Type", "application/json")
	pResp, err := http.DefaultClient.Do(req)
	if err != nil || pResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project failed: err=%v status=%v", err, pResp)
	}
	var proj struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(pResp.Body).Decode(&proj)
	pResp.Body.Close()
	if proj.ID == "" {
		t.Fatalf("empty project id")
	}
	return srv, auth.Token, auth.Org.ID, proj.ID
}

func doJSON(t *testing.T, method, url string, headers map[string]string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do %s %s: %v", method, url, err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	return resp, out
}

func TestBaaS_Auth_REST_RLS_Realtime(t *testing.T) {
	srv, devTok, orgID, projID := setupBaaSTestServer(t)
	devHdr := map[string]string{"Authorization": "Bearer " + devTok}
	mgmtBase := srv.URL + "/api/v1/orgs/" + orgID + "/projects/" + projID + "/baas"
	pubBase := srv.URL + "/api/v1/baas/" + projID

	// 1. Create anon and service_role API keys
	r1, k1 := doJSON(t, http.MethodPost, mgmtBase+"/keys", devHdr, map[string]any{"name": "Public Key", "role": "anon"})
	if r1.StatusCode != http.StatusCreated {
		t.Fatalf("create anon key: %d %v", r1.StatusCode, k1)
	}
	anonKey, _ := k1["raw_key"].(string)
	if !strings.HasPrefix(anonKey, "pk_live_") {
		t.Fatalf("expected pk_live_ prefix, got %q", anonKey)
	}

	r2, k2 := doJSON(t, http.MethodPost, mgmtBase+"/keys", devHdr, map[string]any{"name": "Admin Key", "role": "service_role"})
	if r2.StatusCode != http.StatusCreated {
		t.Fatalf("create service key: %d %v", r2.StatusCode, k2)
	}
	svcKey, _ := k2["raw_key"].(string)
	if !strings.HasPrefix(svcKey, "sk_live_") {
		t.Fatalf("expected sk_live_ prefix, got %q", svcKey)
	}

	// 2. End-User Auth: signup -> me -> ban blocks login
	r3, su := doJSON(t, http.MethodPost, pubBase+"/auth/signup", map[string]string{"apikey": anonKey}, map[string]any{
		"email": "alice@shop.tz", "password": "secret123", "name": "Alice",
	})
	if r3.StatusCode != http.StatusCreated {
		t.Fatalf("end-user signup: %d %v", r3.StatusCode, su)
	}
	euTok, _ := su["access_token"].(string)
	euUser, _ := su["user"].(map[string]any)
	euID, _ := euUser["id"].(string)

	r4, me := doJSON(t, http.MethodGet, pubBase+"/auth/user", map[string]string{
		"apikey": anonKey, "Authorization": "Bearer " + euTok,
	}, nil)
	if r4.StatusCode != http.StatusOK || me["user"] == nil {
		t.Fatalf("end-user me: %d %v", r4.StatusCode, me)
	}

	// 3. Blocked internal tables & invalid table identifier
	rBlk, _ := doJSON(t, http.MethodGet, pubBase+"/rest/project_api_keys", map[string]string{"apikey": anonKey}, nil)
	if rBlk.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for internal table with anon key, got %d", rBlk.StatusCode)
	}
	rBad, _ := doJSON(t, http.MethodGet, pubBase+"/rest/bad-table!", map[string]string{"apikey": anonKey}, nil)
	if rBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid table identifier, got %d", rBad.StatusCode)
	}

	// 4. Visual RLS Policy: only authenticated owners can SELECT/INSERT orders
	rPol, polOut := doJSON(t, http.MethodPost, mgmtBase+"/rls", devHdr, map[string]any{
		"table_name": "orders", "policy_name": "owner_all", "command": "ALL",
		"using_expr": "auth.uid() = user_id", "check_expr": "auth.uid() = user_id",
		"roles": []string{"authenticated"},
	})
	if rPol.StatusCode != http.StatusCreated {
		t.Fatalf("create rls policy: %d %v", rPol.StatusCode, polOut)
	}

	// Unauthenticated anon INSERT must be denied by RLS
	rDeny, _ := doJSON(t, http.MethodPost, pubBase+"/rest/orders", map[string]string{"apikey": anonKey}, map[string]any{
		"user_id": euID, "total": 5000, "status": "paid",
	})
	if rDeny.StatusCode != http.StatusForbidden {
		t.Fatalf("expected RLS 403 for unauthenticated insert, got %d", rDeny.StatusCode)
	}

	// 5. Subscribe to Realtime SSE before inserting
	sseResp, err := http.Get(pubBase + "/realtime/stream?table=orders&apikey=" + anonKey + "&token=" + euTok)
	if err != nil || sseResp.StatusCode != http.StatusOK {
		t.Fatalf("realtime SSE connect failed: err=%v resp=%v", err, sseResp)
	}
	defer sseResp.Body.Close()

	evCh := make(chan string, 4)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event: postgres_changes") {
				evCh <- line
			}
		}
	}()

	// Authenticated owner INSERT succeeds & emits realtime event
	rIns, ins := doJSON(t, http.MethodPost, pubBase+"/rest/orders", map[string]string{
		"apikey": anonKey, "Authorization": "Bearer " + euTok,
	}, map[string]any{"user_id": euID, "total": 12500, "status": "paid"})
	if rIns.StatusCode != http.StatusCreated {
		t.Fatalf("owner insert failed: %d %v", rIns.StatusCode, ins)
	}

	select {
	case ev := <-evCh:
		if !strings.Contains(ev, "postgres_changes") {
			t.Fatalf("unexpected sse event: %q", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for postgres_changes SSE event")
	}

	// Service role bypasses RLS and can PATCH + DELETE
	rUpd, upd := doJSON(t, http.MethodPatch, pubBase+"/rest/orders?status=eq.paid", map[string]string{"apikey": svcKey}, map[string]any{"status": "shipped"})
	if rUpd.StatusCode != http.StatusOK || upd["count"].(float64) != 1 {
		t.Fatalf("service_role patch failed: %d %v", rUpd.StatusCode, upd)
	}
	rDel, del := doJSON(t, http.MethodDelete, pubBase+"/rest/orders?status=eq.shipped", map[string]string{"apikey": svcKey}, nil)
	if rDel.StatusCode != http.StatusOK || del["count"].(float64) != 1 {
		t.Fatalf("service_role delete failed: %d %v", rDel.StatusCode, del)
	}

	// 6. Ban end-user -> login now returns 403
	rBan, _ := doJSON(t, http.MethodPatch, mgmtBase+"/users/"+euID+"/ban", devHdr, map[string]any{"banned": true})
	if rBan.StatusCode != http.StatusOK {
		t.Fatalf("ban user failed: %d", rBan.StatusCode)
	}
	rLog, _ := doJSON(t, http.MethodPost, pubBase+"/auth/login", map[string]string{"apikey": anonKey}, map[string]any{
		"email": "alice@shop.tz", "password": "secret123",
	})
	if rLog.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for banned user login, got %d", rLog.StatusCode)
	}
}
