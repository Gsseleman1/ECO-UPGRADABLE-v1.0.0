package middleware

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/httputil"
)

// APIRateLimiter enforces per-actor/per-IP fixed-window API rate limits.
// Uses Redis INCR/EXPIRE when redisAddr is reachable and falls back to an in-memory map.
type APIRateLimiter struct {
	limit     int
	window    time.Duration
	redisAddr string
	redisPass string

	mu      sync.Mutex
	buckets map[string]memBucket
}

type memBucket struct {
	windowStart int64
	count       int
}

func NewAPIRateLimiter(limit int, window time.Duration, redisURL string) *APIRateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	addr, pass := parseRedisURL(redisURL)
	return &APIRateLimiter{
		limit:     limit,
		window:    window,
		redisAddr: addr,
		redisPass: pass,
		buckets:   make(map[string]memBucket),
	}
}

func parseRedisURL(raw string) (addr, pass string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", ""
	}
	addr = u.Host
	if !strings.Contains(addr, ":") {
		addr += ":6379"
	}
	if u.User != nil {
		pass, _ = u.User.Password()
	}
	return addr, pass
}

func (rl *APIRateLimiter) Middleware(next http.Handler) http.Handler {
	if rl == nil || rl.limit <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/metrics" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		key := actorOrIPKey(r)
		allowed, remaining, resetSec := rl.allow(key)
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetSec, 10))
		if !allowed {
			retryAfter := max(int(resetSec-time.Now().UTC().Unix()), 1)
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			httputil.WriteError(w, r, http.StatusTooManyRequests, "rate_limit_exceeded",
				fmt.Sprintf("API rate limit exceeded (%d requests per %s)", rl.limit, rl.window),
				map[string]any{"limit": rl.limit, "retry_after_seconds": retryAfter})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func actorOrIPKey(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		sum := sha256.Sum256([]byte(auth))
		return "tok:" + hex.EncodeToString(sum[:8])
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if ip := strings.TrimSpace(strings.Split(xff, ",")[0]); ip != "" {
			return "ip:" + ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return "ip:" + host
	}
	return "ip:" + r.RemoteAddr
}

func (rl *APIRateLimiter) allow(key string) (allowed bool, remaining int, resetUnix int64) {
	now := time.Now().UTC()
	winSec := max(int64(rl.window.Seconds()), 1)
	winBucket := now.Unix() / winSec
	resetUnix = (winBucket + 1) * winSec

	if rl.redisAddr != "" {
		if count, ok := rl.redisIncr(fmt.Sprintf("eco:rl:%s:%d", key, winBucket), int(winSec)+5); ok {
			rem := max(rl.limit-count, 0)
			return count <= rl.limit, rem, resetUnix
		}
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()
	b := rl.buckets[key]
	if b.windowStart != winBucket {
		b = memBucket{windowStart: winBucket, count: 0}
	}
	b.count++
	rl.buckets[key] = b
	rem := max(rl.limit-b.count, 0)
	return b.count <= rl.limit, rem, resetUnix
}

// redisIncr runs a lightweight RESP INCR + EXPIRE over TCP with a short timeout.
func (rl *APIRateLimiter) redisIncr(key string, ttlSec int) (int, bool) {
	conn, err := net.DialTimeout("tcp", rl.redisAddr, 150*time.Millisecond)
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(200 * time.Millisecond))

	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	if rl.redisPass != "" {
		if _, err := fmt.Fprintf(rw, "*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(rl.redisPass), rl.redisPass); err != nil {
			return 0, false
		}
		_ = rw.Flush()
		if line, err := rw.ReadString('\n'); err != nil || !strings.HasPrefix(line, "+") {
			return 0, false
		}
	}
	if _, err := fmt.Fprintf(rw, "*2\r\n$4\r\nINCR\r\n$%d\r\n%s\r\n", len(key), key); err != nil {
		return 0, false
	}
	_ = rw.Flush()
	line, err := rw.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, ":") {
		return 0, false
	}
	count, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil {
		return 0, false
	}
	if count == 1 {
		ttlStr := strconv.Itoa(ttlSec)
		_, _ = fmt.Fprintf(rw, "*3\r\n$6\r\nEXPIRE\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n", len(key), key, len(ttlStr), ttlStr)
		_ = rw.Flush()
		_, _ = rw.ReadString('\n')
	}
	return count, true
}
