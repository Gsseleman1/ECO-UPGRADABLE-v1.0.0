package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domains"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// ---------- Milestone 4: custom domains ----------

type mockDNS struct {
	mu    sync.Mutex
	txt   map[string][]string
	cname map[string]string
}

func newMockDNS() *mockDNS {
	return &mockDNS{txt: map[string][]string{}, cname: map[string]string{}}
}

func nxdomain(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (m *mockDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.txt[name]; ok {
		return append([]string(nil), v...), nil
	}
	return nil, nxdomain(name)
}

func (m *mockDNS) LookupCNAME(_ context.Context, host string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.cname[host]; ok {
		return v + ".", nil
	}
	return host + ".", nil // Go returns the host itself when no CNAME exists
}

func (m *mockDNS) set(host, txt, cname string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if txt != "" {
		m.txt["_popdeploy-verify."+host] = []string{txt}
	}
	if cname != "" {
		m.cname[host] = cname
	}
}

type fakeCFHostnames struct {
	mu       sync.Mutex
	hosts    map[string]map[string]any
	sslState string
	created  int
	deleted  []string
	authSeen string
}

func startFakeCFHostnames(t *testing.T) (*fakeCFHostnames, *httptest.Server) {
	f := &fakeCFHostnames{hosts: map[string]map[string]any{}, sslState: "pending_validation"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.authSeen = r.Header.Get("Authorization")
		if f.authSeen != "Bearer cf-token" {
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`))
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 3 || parts[0] != "zones" || parts[1] != "zone-123" || parts[2] != "custom_hostnames" {
			w.WriteHeader(404)
			return
		}
		write := func(status int, result any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": result})
		}
		switch {
		case r.Method == http.MethodPost && len(parts) == 3:
			var body struct {
				Hostname string `json:"hostname"`
				SSL      struct {
					Method string `json:"method"`
				} `json:"ssl"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.SSL.Method != "http" {
				t.Errorf("expected ssl.method=http, got %q", body.SSL.Method)
			}
			f.created++
			id := fmt.Sprintf("ch-%d", f.created)
			rec := map[string]any{"id": id, "hostname": body.Hostname, "status": "pending", "ssl": map[string]any{"status": "initializing"}}
			f.hosts[id] = rec
			write(201, rec)
		case r.Method == http.MethodGet && len(parts) == 3:
			out := []any{}
			for _, rec := range f.hosts {
				if r.URL.Query().Get("hostname") == "" || rec["hostname"] == r.URL.Query().Get("hostname") {
					out = append(out, rec)
				}
			}
			write(200, out)
		case r.Method == http.MethodGet && len(parts) == 4:
			rec, ok := f.hosts[parts[3]]
			if !ok {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1436,"message":"not found"}]}`))
				return
			}
			rec["ssl"] = map[string]any{"status": f.sslState}
			write(200, rec)
		case r.Method == http.MethodDelete && len(parts) == 4:
			if _, ok := f.hosts[parts[3]]; !ok {
				w.WriteHeader(404)
				return
			}
			delete(f.hosts, parts[3])
			f.deleted = append(f.deleted, parts[3])
			write(200, map[string]any{"id": parts[3]})
		default:
			w.WriteHeader(405)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func domainTestServer(t *testing.T, cfg config.Config, dns domains.DNSResolver, cfBase string) (http.Handler, *domains.Handler) {
	t.Helper()
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dh := domains.NewHandler(st, domains.Options{
		Mode: cfg.CustomDomainMode, AppDomain: cfg.PopDeployAppDomain, WorkersSubdomain: cfg.CloudflareWorkersSubdomain,
		ZoneID: cfg.CloudflareZoneID, APIToken: cfg.CFAPIToken, APIBase: cfBase,
	}, logger)
	dh.SetResolver(dns)
	cfg.JWTSecret = "test-secret-key"
	cfg.CORSAllowedOrigins = []string{"http://localhost:3000"}
	return server.New(cfg, st, logger, server.Deps{CustomDomains: dh}), dh
}

func TestCustomDomainHostnameValidation(t *testing.T) {
	bad := []string{"", "https://app.example.com", "http://example.com", "app.example.com/path", "app example.com", "app.example.com:443",
		"192.168.0.1", "127.0.0.1", "::1", "localhost", "foo.localhost", "nodots", "-bad.example.com", "bad-.example.com",
		"*.example.com", "under_score.example.com", "example.c", "user@example.com", "example.com?x=1"}
	for _, h := range bad {
		if err := domains.ValidateHostname(domains.NormalizeHostname(h)); err == nil {
			t.Errorf("expected %q to be rejected", h)
		}
	}
	good := map[string]string{"app.example.com": "app.example.com", " Shop.Example.CO.TZ ": "shop.example.co.tz", "api.popdeploy.dev.": "api.popdeploy.dev", "a-b.xn--p1ai": "a-b.xn--p1ai"}
	for in, want := range good {
		n := domains.NormalizeHostname(in)
		if err := domains.ValidateHostname(n); err != nil {
			t.Errorf("expected %q to be valid: %v", in, err)
		}
		if n != want {
			t.Errorf("normalize %q = %q, want %q", in, n, want)
		}
	}

	h, _ := domainTestServer(t, config.Config{}, newMockDNS(), "")
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	for _, badHost := range []string{"https://app.example.com", "localhost", "10.0.0.1", "app.example.com/x"} {
		rec, body := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": badHost})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST %q: status %d, want 400 (%v)", badHost, rec.Code, body)
		}
	}
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": "app.example.com", "target_type": "database"})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid target_type: status %d, want 400", rec.Code)
	}
}

func TestCustomDomainStubLifecycleAndVerification(t *testing.T) {
	dns := newMockDNS()
	h, dh := domainTestServer(t, config.Config{CloudflareWorkersSubdomain: "popdeployhq"}, dns, "")
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	dev := loginAs(t, h, "dev@acmecloud.dev")
	viewer := loginAs(t, h, "auditor@acmecloud.dev")

	rec, list := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/domains", viewer, nil)
	if rec.Code != 200 || list["custom_domain_mode"] != "stub" {
		t.Fatalf("list: %d %v", rec.Code, list)
	}
	if ds, ok := list["domains"].([]any); !ok || len(ds) != 0 {
		t.Fatalf("expected empty domains array, got %v", list["domains"])
	}

	// RBAC: viewer cannot add.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", viewer, map[string]any{"hostname": "shop.example.com"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create: %d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", "", map[string]any{"hostname": "shop.example.com"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous create: %d, want 401", rec.Code)
	}

	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", dev, map[string]any{"hostname": "Shop.Example.com", "target_type": "worker"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %v", rec.Code, created)
	}
	dom := created["domain"].(map[string]any)
	id := dom["id"].(string)
	if dom["hostname"] != "shop.example.com" || dom["dns_verified"] != false || dom["ssl_status"] != "pending" {
		t.Fatalf("unexpected domain: %v", dom)
	}
	if dom["cname_target"] != "edge-commerce-api.popdeployhq.workers.dev" {
		t.Fatalf("cname_target = %v", dom["cname_target"])
	}
	txt := created["txt_record"].(map[string]any)
	cn := created["cname_record"].(map[string]any)
	token := dom["verification_token"].(string)
	if txt["name"] != "_popdeploy-verify.shop.example.com" || txt["value"] != token || !strings.HasPrefix(token, "popdeploy-verify=") {
		t.Fatalf("txt record: %v token %s", txt, token)
	}
	if cn["type"] != "CNAME" || cn["name"] != "shop.example.com" || cn["value"] != dom["cname_target"] {
		t.Fatalf("cname record: %v", cn)
	}

	// Duplicate (case-insensitive, even from another project) -> 409.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": "SHOP.example.com"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate same project: %d, want 409", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_pay_02/domains", owner, map[string]any{"hostname": "shop.example.com"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate other project: %d, want 409", rec.Code)
	}

	verifyPath := "/api/v1/projects/prj_edge_01/domains/" + id + "/verify"
	// Nothing published yet -> pending.
	rec, v := doJSON(t, h, http.MethodPost, verifyPath, dev, nil)
	if rec.Code != 200 || v["verified"] != false || v["txt_matched"] != false || v["cname_matched"] != false || v["ssl_status"] != "pending" {
		t.Fatalf("verify before DNS: %d %v", rec.Code, v)
	}
	// Wrong TXT + right CNAME -> still pending.
	dns.set("shop.example.com", "popdeploy-verify=wrong", "edge-commerce-api.popdeployhq.workers.dev")
	_, v = doJSON(t, h, http.MethodPost, verifyPath, dev, nil)
	if v["verified"] != false || v["txt_matched"] != false || v["cname_matched"] != true {
		t.Fatalf("verify wrong txt: %v", v)
	}
	if obs, _ := v["observed_txt"].([]any); len(obs) != 1 || obs[0] != "popdeploy-verify=wrong" {
		t.Fatalf("observed_txt: %v", v["observed_txt"])
	}
	// Viewer cannot verify.
	rec, _ = doJSON(t, h, http.MethodPost, verifyPath, viewer, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer verify: %d, want 403", rec.Code)
	}
	// Correct records -> verified, stub SSL active.
	dns.set("shop.example.com", token, "")
	rec, v = doJSON(t, h, http.MethodPost, verifyPath, dev, nil)
	if rec.Code != 200 || v["verified"] != true || v["txt_matched"] != true || v["cname_matched"] != true || v["ssl_status"] != "active" {
		t.Fatalf("verify ok: %d %v", rec.Code, v)
	}
	if v["observed_cname"] != "edge-commerce-api.popdeployhq.workers.dev" {
		t.Fatalf("observed_cname = %v", v["observed_cname"])
	}
	if d := v["domain"].(map[string]any); d["dns_verified"] != true || d["last_checked_at"] == nil {
		t.Fatalf("domain after verify: %v", d)
	}

	// Viewer can read.
	rec, list = doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/domains", viewer, nil)
	if rec.Code != 200 || len(list["domains"].([]any)) != 1 {
		t.Fatalf("viewer list: %d %v", rec.Code, list)
	}
	// Cross-project access by id -> 404.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_pay_02/domains/"+id, owner, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-project delete: %d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/domains/"+id, viewer, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer delete: %d, want 403", rec.Code)
	}
	rec, del := doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/domains/"+id, dev, nil)
	if rec.Code != 200 || del["deleted"] != true {
		t.Fatalf("delete: %d %v", rec.Code, del)
	}
	_, list = doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/domains", owner, nil)
	if len(list["domains"].([]any)) != 0 {
		t.Fatalf("expected no domains after delete: %v", list)
	}
	if dh.Mode() != "stub" {
		t.Fatalf("mode = %s", dh.Mode())
	}
}

func TestCustomDomainCNAMETargetFallbacks(t *testing.T) {
	cases := []struct {
		cfg  config.Config
		want string
		app  string
	}{
		{config.Config{PopDeployAppDomain: "https://PopDeploy.dev/", CloudflareWorkersSubdomain: "popdeployhq"}, "edge.popdeploy.dev", "popdeploy.dev"},
		{config.Config{CloudflareWorkersSubdomain: "popdeployhq"}, "edge-commerce-api.popdeployhq.workers.dev", ""},
		{config.Config{}, "edge.popdeploy.dev", ""},
	}
	for i, c := range cases {
		h, _ := domainTestServer(t, c.cfg, newMockDNS(), "")
		owner := loginAs(t, h, "gidion@acmecloud.dev")
		project := "prj_edge_01"
		want := c.want
		_, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+project+"/domains", owner, map[string]any{"hostname": fmt.Sprintf("c%d.example.com", i)})
		dom, _ := created["domain"].(map[string]any)
		if dom == nil || dom["cname_target"] != want {
			t.Errorf("case %d: cname_target = %v, want %s", i, created, want)
		}
		_, list := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+project+"/domains", owner, nil)
		if list["app_domain"] != c.app {
			t.Errorf("case %d: app_domain = %v, want %q", i, list["app_domain"], c.app)
		}
	}
}

func TestCustomDomainLiveCloudflareHostnames(t *testing.T) {
	cf, cfSrv := startFakeCFHostnames(t)
	dns := newMockDNS()
	cfg := config.Config{CustomDomainMode: "live", CloudflareZoneID: "zone-123", CFAPIToken: "cf-token", PopDeployAppDomain: "popdeploy.dev"}
	h, dh := domainTestServer(t, cfg, dns, cfSrv.URL)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	if dh.Mode() != "live" {
		t.Fatalf("mode = %s, want live", dh.Mode())
	}

	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": "api.brand.co.tz", "target_type": "r2"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %v", rec.Code, created)
	}
	dom := created["domain"].(map[string]any)
	if dom["cloudflare_hostname_id"] != "ch-1" || dom["target_type"] != "r2" || dom["cname_target"] != "edge.popdeploy.dev" {
		t.Fatalf("live create: %v", dom)
	}
	id := dom["id"].(string)

	// DNS verified but SSL still pending at Cloudflare.
	dns.set("api.brand.co.tz", dom["verification_token"].(string), "edge.popdeploy.dev")
	_, v := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+id+"/verify", owner, nil)
	if v["verified"] != true || v["ssl_status"] != "pending" {
		t.Fatalf("verify pending ssl: %v", v)
	}
	cf.mu.Lock()
	cf.sslState = "active"
	cf.mu.Unlock()
	_, v = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+id+"/verify", owner, nil)
	if v["ssl_status"] != "active" {
		t.Fatalf("verify active ssl: %v", v)
	}
	cf.mu.Lock()
	cf.sslState = "validation_timed_out"
	cf.mu.Unlock()
	_, v = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+id+"/verify", owner, nil)
	if v["ssl_status"] != "failed" {
		t.Fatalf("verify failed ssl: %v", v)
	}

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/domains/"+id, owner, nil)
	if rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	cf.mu.Lock()
	defer cf.mu.Unlock()
	if len(cf.deleted) != 1 || cf.deleted[0] != "ch-1" || len(cf.hosts) != 0 {
		t.Fatalf("cloudflare delete not propagated: deleted=%v hosts=%v", cf.deleted, cf.hosts)
	}
}

func TestCustomDomainLiveFallsBackToStubWithoutZone(t *testing.T) {
	h, dh := domainTestServer(t, config.Config{CustomDomainMode: "live", CFAPIToken: "cf-token"}, newMockDNS(), "http://127.0.0.1:1")
	if dh.Mode() != "stub" {
		t.Fatalf("mode = %s, want stub fallback", dh.Mode())
	}
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": "fallback.example.com"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %v", rec.Code, created)
	}
	_, list := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/domains", owner, nil)
	if list["custom_domain_mode"] != "stub" {
		t.Fatalf("custom_domain_mode = %v", list["custom_domain_mode"])
	}
}
