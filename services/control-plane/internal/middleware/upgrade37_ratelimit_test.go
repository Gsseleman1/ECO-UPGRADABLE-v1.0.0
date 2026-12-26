package middleware

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func reqFrom(remote, xff string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/platform/status", nil)
	r.RemoteAddr = remote
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	return r
}

func TestUpgrade37_TrustedProxyClientIP(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "")
	SetTrustedProxies("")

	// Direct public peer: spoofed forwarding headers are ignored.
	if got := ResolveClientIP(reqFrom("198.51.100.10:4444", "1.2.3.4")); got != "198.51.100.10" {
		t.Fatalf("untrusted peer spoofed XFF: got %q", got)
	}
	r := reqFrom("198.51.100.10:4444", "")
	r.Header.Set("X-Real-IP", "9.9.9.9")
	r.Header.Set("CF-Connecting-IP", "8.8.8.8")
	if got := ResolveClientIP(r); got != "198.51.100.10" {
		t.Fatalf("untrusted peer spoofed X-Real-IP/CF-Connecting-IP: got %q", got)
	}

	// Private edge peer (Railway/Cloudflare sidecar): right-most untrusted hop wins.
	if got := ResolveClientIP(reqFrom("10.0.0.5:5555", "6.6.6.6, 203.0.113.7")); got != "203.0.113.7" {
		t.Fatalf("trusted peer right-most untrusted hop: got %q", got)
	}
	if got := ResolveClientIP(reqFrom("100.64.0.3:5555", "203.0.113.8")); got != "203.0.113.8" {
		t.Fatalf("CGNAT peer should be trusted: got %q", got)
	}
	// Trusted proxy chain on the right is skipped.
	if got := ResolveClientIP(reqFrom("10.0.0.5:5555", "203.0.113.9, 10.0.0.9")); got != "203.0.113.9" {
		t.Fatalf("trusted chain skip: got %q", got)
	}

	// Explicit list.
	t.Setenv("TRUSTED_PROXIES", "192.0.2.0/24")
	if got := ResolveClientIP(reqFrom("192.0.2.10:1234", "203.0.113.20")); got != "203.0.113.20" {
		t.Fatalf("configured trusted CIDR: got %q", got)
	}
	if got := ResolveClientIP(reqFrom("10.0.0.5:1234", "203.0.113.20")); got != "10.0.0.5" {
		t.Fatalf("private peer not in explicit list must be untrusted: got %q", got)
	}
	t.Setenv("TRUSTED_PROXIES", "none")
	if got := ResolveClientIP(reqFrom("10.0.0.5:1234", "203.0.113.20")); got != "10.0.0.5" {
		t.Fatalf("TRUSTED_PROXIES=none: got %q", got)
	}
	t.Setenv("TRUSTED_PROXIES", "")
	SetTrustedProxies("")
}

func TestUpgrade37_SpoofedXFFCannotBypassRouteRateLimit(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "")
	SetTrustedProxies("")
	rl := NewRouteRateLimiter(RouteLimits{Enabled: true, AuthPerMin: 3, APIPerMin: 3, WebhookPerMin: 3, Window: time.Minute})
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	codes := []int{}
	for i := 0; i < 6; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "198.51.100.77:4000"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		codes = append(codes, rec.Code)
		if rec.Header().Get("X-RateLimit-Limit") != "3" || rec.Header().Get("X-RateLimit-Backend") != "memory" {
			t.Fatalf("missing rate limit headers: %v", rec.Header())
		}
	}
	for i := 0; i < 3; i++ {
		if codes[i] != http.StatusOK {
			t.Fatalf("request %d: want 200, got %d", i, codes[i])
		}
	}
	for i := 3; i < 6; i++ {
		if codes[i] != http.StatusTooManyRequests {
			t.Fatalf("spoofed XFF bypassed limit at request %d: codes=%v", i, codes)
		}
	}
}

// fakeRedis is a minimal RESP server supporting AUTH, INCR and EXPIRE [NX].
type fakeRedis struct {
	ln       net.Listener
	mu       sync.Mutex
	counts   map[string]int
	conns    atomic.Int32
	failNext atomic.Bool
}

func startFakeRedis(t *testing.T) *fakeRedis {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRedis{ln: ln, counts: map[string]int{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.conns.Add(1)
			go f.serve(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func readRESP(br *bufio.Reader) ([]string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if _, err := br.ReadString('\n'); err != nil {
			return nil, err
		}
		arg, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		out = append(out, strings.TrimSpace(arg))
	}
	return out, nil
}

func (f *fakeRedis) serve(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	for {
		args, err := readRESP(br)
		if err != nil {
			return
		}
		if f.failNext.Load() {
			return // drop connection to simulate a transient error
		}
		switch strings.ToUpper(args[0]) {
		case "INCR":
			f.mu.Lock()
			f.counts[args[1]]++
			v := f.counts[args[1]]
			f.mu.Unlock()
			fmt.Fprintf(c, ":%d\r\n", v)
		case "EXPIRE":
			fmt.Fprintf(c, ":1\r\n")
		default:
			fmt.Fprintf(c, "+OK\r\n")
		}
	}
}

func TestUpgrade37_RedisPooledConcurrentCountingAndHeaders(t *testing.T) {
	f := startFakeRedis(t)
	rl := NewRouteRateLimiter(RouteLimits{Enabled: true, APIPerMin: 100, AuthPerMin: 100, WebhookPerMin: 100, Window: time.Minute, RedisURL: "redis://" + f.ln.Addr().String()})
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))

	const n = 150
	var wg sync.WaitGroup
	var limited atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
			req.RemoteAddr = "198.51.100.5:1000"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Header().Get("X-RateLimit-Backend") != "redis" {
				t.Errorf("expected redis backend, got %q", rec.Header().Get("X-RateLimit-Backend"))
			}
			if rec.Code == http.StatusTooManyRequests {
				limited.Add(1)
				if rec.Header().Get("Retry-After") == "" {
					t.Errorf("429 missing Retry-After")
				}
			}
		}()
	}
	wg.Wait()
	if limited.Load() != n-100 {
		t.Fatalf("expected %d limited responses, got %d", n-100, limited.Load())
	}
	f.mu.Lock()
	total := 0
	for _, v := range f.counts {
		total += v
	}
	f.mu.Unlock()
	if total != n {
		t.Fatalf("redis counted %d of %d requests", total, n)
	}
	// Sequential follow-up requests must reuse pooled connections instead of dialing per request.
	before := f.conns.Load()
	for i := 0; i < 20; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
		req.RemoteAddr = "198.51.100.5:1000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("X-RateLimit-Backend") != "redis" || rec.Header().Get("X-RateLimit-Remaining") != "0" {
			t.Fatalf("sequential redis request %d: headers=%v", i, rec.Header())
		}
	}
	if c := f.conns.Load() - before; c > 1 {
		t.Fatalf("expected pooled connection reuse, server accepted %d new connections for 20 sequential requests", c)
	}

	// Transient failure: server drops connections; limiter falls back to memory with correct headers.
	f.failNext.Store(true)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.RemoteAddr = "198.51.100.6:1000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("X-RateLimit-Backend") != "memory" || rec.Header().Get("X-RateLimit-Limit") != "100" {
		t.Fatalf("transient redis error fallback: code=%d headers=%v", rec.Code, rec.Header())
	}
}
