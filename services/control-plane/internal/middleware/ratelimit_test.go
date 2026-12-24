package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orgs", nil)
	h.ServeHTTP(rec, req)

	want := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
		"Permissions-Policy":     "camera=(), microphone=(), geolocation=()",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("header %s = %q, want %q", k, got, v)
		}
	}
}

func TestRouteRateLimiterPerClassAndClockReset(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 10, 0, time.UTC)
	rl := NewRouteRateLimiter(RouteLimits{
		Enabled:       true,
		AuthPerMin:    2,
		APIPerMin:     4,
		WebhookPerMin: 2,
		Window:        time.Minute,
		Now:           func() time.Time { return now },
	})
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1. /healthz, /readyz, and OPTIONS are exempt
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/healthz"},
		{http.MethodGet, "/readyz"},
		{http.MethodOptions, "/api/v1/auth/login"},
	} {
		for range 5 {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.RemoteAddr = "198.51.100.10:12345"
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s: expected 200, got %d", tc.method, tc.path, rec.Code)
			}
			if rec.Header().Get("X-RateLimit-Limit") != "" {
				t.Fatalf("%s %s should be exempt from rate limit headers", tc.method, tc.path)
			}
		}
	}

	// 2. Auth class allows 2 requests, 3rd returns 429 rate_limit_exceeded with Retry-After
	for i := 1; i <= 3; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "198.51.100.10:5555"
		h.ServeHTTP(rec, req)
		if i <= 2 {
			if rec.Code != http.StatusOK {
				t.Fatalf("auth req %d: want 200, got %d", i, rec.Code)
			}
			if rec.Header().Get("X-RateLimit-Limit") != "2" {
				t.Fatalf("auth req %d: want X-RateLimit-Limit=2, got %q", i, rec.Header().Get("X-RateLimit-Limit"))
			}
			if rec.Header().Get("X-RateLimit-Reset") == "" {
				t.Fatalf("auth req %d: missing X-RateLimit-Reset", i)
			}
		} else {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("auth req 3: want 429, got %d", rec.Code)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Fatalf("auth req 3: missing Retry-After")
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Error.Code != "rate_limit_exceeded" {
				t.Fatalf("auth req 3: want code rate_limit_exceeded, got %q", body.Error.Code)
			}
		}
	}

	// 3. Same IP can still hit API class (separate route-class bucket)
	recAPI := httptest.NewRecorder()
	reqAPI := httptest.NewRequest(http.MethodGet, "/api/v1/orgs", nil)
	reqAPI.RemoteAddr = "198.51.100.10:5555"
	h.ServeHTTP(recAPI, reqAPI)
	if recAPI.Code != http.StatusOK || recAPI.Header().Get("X-RateLimit-Limit") != "4" {
		t.Fatalf("api class should be independent: code=%d limit=%q", recAPI.Code, recAPI.Header().Get("X-RateLimit-Limit"))
	}

	// 4. Advancing clock past the minute window resets the auth bucket
	now = now.Add(time.Minute)
	recReset := httptest.NewRecorder()
	reqReset := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	reqReset.RemoteAddr = "198.51.100.10:5555"
	h.ServeHTTP(recReset, reqReset)
	if recReset.Code != http.StatusOK {
		t.Fatalf("after window reset: want 200, got %d", recReset.Code)
	}
}
