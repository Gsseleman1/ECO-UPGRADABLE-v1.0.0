package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type panicOnReadBody struct {
	readCalled bool
}

func (p *panicOnReadBody) Read(_ []byte) (int, error) {
	p.readCalled = true
	return 0, errors.New("body must not be read when Content-Length exceeds limit")
}

func (p *panicOnReadBody) Close() error { return nil }

func TestUpgrade35_FastContentLength413DoesNotReadBody(t *testing.T) {
	const limit int64 = DefaultMaxBodyBytes // 2 MiB
	nextCalled := false
	handler := MaxBodySize(limit, UploadMaxBodyBytes)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	body1 := &panicOnReadBody{}
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", body1)
	req1.ContentLength = limit + 1024
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	if rec1.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec1.Code, rec1.Body.String())
	}
	if body1.readCalled || nextCalled {
		t.Fatalf("expected fast 413 before reading body or calling next (readCalled=%v, nextCalled=%v)", body1.readCalled, nextCalled)
	}
	if !strings.Contains(rec1.Body.String(), "payload_too_large") || !strings.Contains(rec1.Body.String(), "max_bytes") {
		t.Fatalf("expected payload_too_large + max_bytes envelope, got %s", rec1.Body.String())
	}

	body2 := &panicOnReadBody{}
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", body2)
	req2.ContentLength = -1
	req2.Header.Set("Content-Length", "3145728")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for explicit Content-Length header, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if body2.readCalled || nextCalled {
		t.Fatalf("expected fast 413 for explicit header before reading body (readCalled=%v, nextCalled=%v)", body2.readCalled, nextCalled)
	}
}

func TestUpgrade35_RateLimiterBackendHeaderAndParseRedisURL(t *testing.T) {
	addr, user, pass, useTLS := parseRedisURL("rediss://default:secret123@us1-test.upstash.io:6379")
	if addr != "us1-test.upstash.io:6379" || user != "default" || pass != "secret123" || !useTLS {
		t.Fatalf("unexpected parseRedisURL result: addr=%q user=%q pass=%q tls=%v", addr, user, pass, useTLS)
	}

	rl := NewRouteRateLimiter(RouteLimits{
		Enabled:       true,
		AuthPerMin:    30,
		APIPerMin:     5,
		WebhookPerMin: 120,
		Window:        time.Minute,
	})
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/platform/status", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("X-RateLimit-Backend"); got != "memory" {
		t.Fatalf("expected X-RateLimit-Backend=memory when REDIS_URL unset, got %q", got)
	}
}
