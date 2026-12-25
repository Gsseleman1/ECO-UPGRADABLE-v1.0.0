package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/httputil"
)

func TestUpgrade28_PublicSDKCORSPreflight(t *testing.T) {
	handler := CORS([]string{"https://popdeploy.dev"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	publicPaths := []string{
		"/api/v1/baas/prj_1/auth/login",
		"/api/v1/flags/prj_1/manifest.json",
		"/api/v1/flags/prj_1/evaluate",
		"/api/v1/waf/prj_1/manifest.json",
		"/api/v1/waf/prj_1/evaluate",
		"/api/v1/ai/prj_1/v1/chat/completions",
		"/api/v1/messaging/prj_1/queues/jobs/enqueue",
		"/api/v1/storage/prj_1/signed-urls",
		"/api/v1/img/prj_1/assets/logo.png",
		"/api/v1/projects/prj_1/analytics/collect",
	}

	for _, p := range publicPaths {
		req := httptest.NewRequest(http.MethodOptions, p, nil)
		req.Header.Set("Origin", "https://customer-app.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "X-PopDeploy-Key, CF-IPCountry")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s: expected 204, got %d", p, rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("%s: expected Access-Control-Allow-Origin=*, got %q", p, got)
		}
		acah := rec.Header().Get("Access-Control-Allow-Headers")
		if !strings.Contains(acah, "X-PopDeploy-Key") || !strings.Contains(acah, "CF-IPCountry") {
			t.Fatalf("%s: expected SDK headers in Access-Control-Allow-Headers, got %q", p, acah)
		}
	}

	// Non-public console routes must still enforce strict origin allowlist.
	reqEvil := httptest.NewRequest(http.MethodOptions, "/api/v1/auth/config", nil)
	reqEvil.Header.Set("Origin", "https://evil.example.com")
	recEvil := httptest.NewRecorder()
	handler.ServeHTTP(recEvil, reqEvil)
	if got := recEvil.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty ACAO for disallowed origin on console route, got %q", got)
	}

	reqAllowed := httptest.NewRequest(http.MethodOptions, "/api/v1/auth/config", nil)
	reqAllowed.Header.Set("Origin", "https://popdeploy.dev")
	recAllowed := httptest.NewRecorder()
	handler.ServeHTTP(recAllowed, reqAllowed)
	if got := recAllowed.Header().Get("Access-Control-Allow-Origin"); got != "https://popdeploy.dev" {
		t.Fatalf("expected allowed origin echoed, got %q", got)
	}
}

func TestUpgrade28_ChunkedOversizedBodyReturns413(t *testing.T) {
	const limit int64 = 1024 // 1 KB cap for fast test
	handler := MaxBodySize(limit, limit*2)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := httputil.DecodeJSON(r, &body); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))

	oversized := []byte(`{"data":"` + strings.Repeat("A", 4096) + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(oversized))
	req.ContentLength = -1 // simulate chunked transfer encoding without Content-Length
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Payload Too Large for chunked oversized body, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "payload_too_large") {
		t.Fatalf("expected payload_too_large error code, got %s", rec.Body.String())
	}
}
