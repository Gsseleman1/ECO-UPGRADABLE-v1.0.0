package domains

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateHostnameUnit(t *testing.T) {
	for _, h := range []string{"https://a.example.com", "a.example.com/b", "a b.com", "8.8.8.8", "localhost", "single", "*.example.com", "a.example.com:80"} {
		if err := ValidateHostname(NormalizeHostname(h)); err == nil {
			t.Errorf("%q should be invalid", h)
		}
	}
	for _, h := range []string{"example.com", "app.example.co.tz", "xn--fsq.example"} {
		if err := ValidateHostname(h); err != nil {
			t.Errorf("%q should be valid: %v", h, err)
		}
	}
	if TXTRecordName("app.example.com") != "_popdeploy-verify.app.example.com" {
		t.Fatal("unexpected txt record name")
	}
}

func TestMapSSLStatus(t *testing.T) {
	cases := map[string]string{"active": "active", "pending_validation": "pending", "initializing": "pending", "pending_issuance": "pending", "validation_timed_out": "failed", "expired": "failed", "": "pending"}
	for in, want := range cases {
		if got := MapSSLStatus(in); got != want {
			t.Errorf("MapSSLStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCloudflareHostnamesClientCRUD(t *testing.T) {
	hosts := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == http.MethodPost:
			hosts["ch-1"] = map[string]any{"id": "ch-1", "hostname": "shop.example.com", "status": "pending", "ssl": map[string]any{"status": "pending_validation"}}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": hosts["ch-1"]})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/custom_hostnames/ch-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "ch-1", "hostname": "shop.example.com", "ssl": map[string]any{"status": "active"}}})
		case r.Method == http.MethodDelete:
			delete(hosts, "ch-1")
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "ch-1"}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := NewCloudflareHostnamesClient("z1", "tok")
	c.APIBase = srv.URL
	ctx := context.Background()
	ch, err := c.Create(ctx, "shop.example.com")
	if err != nil || ch.ID != "ch-1" || MapSSLStatus(ch.SSLStatus) != "pending" {
		t.Fatalf("create: %+v %v", ch, err)
	}
	ch, err = c.Get(ctx, "ch-1")
	if err != nil || MapSSLStatus(ch.SSLStatus) != "active" {
		t.Fatalf("get: %+v %v", ch, err)
	}
	if err := c.Delete(ctx, "ch-1"); err != nil || len(hosts) != 0 {
		t.Fatalf("delete: %v hosts=%v", err, hosts)
	}
	if err := c.Delete(ctx, "missing"); err != nil {
		t.Fatalf("delete missing should be tolerated, got %v", err)
	}
	if _, err := c.Get(ctx, "missing"); err == nil {
		t.Fatal("get missing should fail")
	}
}

func TestNewHandlerStubFallback(t *testing.T) {
	h := NewHandler(nil, Options{Mode: "live"}, nil)
	if h.Mode() != "stub" {
		t.Fatalf("live without zone/token should fall back to stub, got %s", h.Mode())
	}
	if NewHandler(nil, Options{}, nil).Mode() != "stub" {
		t.Fatal("default mode should be stub")
	}
	if NewHandler(nil, Options{Mode: "live", ZoneID: "z", APIToken: "t"}, nil).Mode() != "live" {
		t.Fatal("live with zone and token should be live")
	}
}
