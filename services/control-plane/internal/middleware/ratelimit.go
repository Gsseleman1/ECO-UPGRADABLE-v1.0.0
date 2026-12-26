package middleware

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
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
// Uses Redis INCR/EXPIRE (supporting both redis:// and TLS rediss://) when reachable
// and falls back gracefully to an in-memory fixed-window map.
type APIRateLimiter struct {
	limit     int
	window    time.Duration
	redisAddr string
	redisUser string
	redisPass string
	redisTLS  bool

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
	addr, user, pass, useTLS := parseRedisURL(redisURL)
	return &APIRateLimiter{
		limit:     limit,
		window:    window,
		redisAddr: addr,
		redisUser: user,
		redisPass: pass,
		redisTLS:  useTLS,
		buckets:   make(map[string]memBucket),
	}
}

func parseRedisURL(raw string) (addr, user, pass string, useTLS bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", "", false
	}
	useTLS = strings.EqualFold(u.Scheme, "rediss")
	addr = u.Host
	if !strings.Contains(addr, ":") {
		addr += ":6379"
	}
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	return addr, user, pass, useTLS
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
		allowed, remaining, resetSec, backend := rl.allow(key)
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetSec, 10))
		w.Header().Set("X-RateLimit-Backend", backend)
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

func (rl *APIRateLimiter) allow(key string) (allowed bool, remaining int, resetUnix int64, backend string) {
	now := time.Now().UTC()
	winSec := max(int64(rl.window.Seconds()), 1)
	winBucket := now.Unix() / winSec
	resetUnix = (winBucket + 1) * winSec

	if rl.redisAddr != "" {
		if count, ok := rl.redisIncr(fmt.Sprintf("eco:rl:%s:%d", key, winBucket), int(winSec)+5); ok {
			rem := max(rl.limit-count, 0)
			return count <= rl.limit, rem, resetUnix, "redis"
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
	return b.count <= rl.limit, rem, resetUnix, "memory"
}

// redisIncr runs a lightweight RESP INCR + EXPIRE over TCP or TLS (rediss://) with a short timeout.
func (rl *APIRateLimiter) redisIncr(key string, ttlSec int) (int, bool) {
	var (
		conn net.Conn
		err  error
	)
	dialer := &net.Dialer{Timeout: 150 * time.Millisecond}
	if rl.redisTLS {
		host, _, _ := net.SplitHostPort(rl.redisAddr)
		conn, err = tls.DialWithDialer(dialer, "tcp", rl.redisAddr, &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.Dial("tcp", rl.redisAddr)
	}
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))

	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	if rl.redisPass != "" {
		if rl.redisUser != "" {
			if _, err := fmt.Fprintf(rw, "*3\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n",
				len(rl.redisUser), rl.redisUser, len(rl.redisPass), rl.redisPass); err != nil {
				return 0, false
			}
		} else {
			if _, err := fmt.Fprintf(rw, "*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(rl.redisPass), rl.redisPass); err != nil {
				return 0, false
			}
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

// RouteLimits configures per-route-class rate limits (requests per window, default 1 minute).
type RouteLimits struct {
	Enabled       bool
	AuthPerMin    int
	APIPerMin     int
	WebhookPerMin int
	Window        time.Duration
	RedisURL      string
	Now           func() time.Time
}

// RouteRateLimiter enforces fixed-window per-client-IP + route-class (auth, webhook, api) limits.
type RouteRateLimiter struct {
	enabled      bool
	authLimit    int
	apiLimit     int
	webhookLimit int
	window       time.Duration
	redisAddr    string
	redisUser    string
	redisPass    string
	redisTLS     bool
	nowFn        func() time.Time

	mu          sync.Mutex
	buckets     map[string]memBucket
	lastCleanup int64
}

// NewRouteRateLimiter builds a thread-safe per-route-class rate limiter with periodic cleanup.
func NewRouteRateLimiter(opts RouteLimits) *RouteRateLimiter {
	win := opts.Window
	if win <= 0 {
		win = time.Minute
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	addr, user, pass, useTLS := parseRedisURL(opts.RedisURL)
	return &RouteRateLimiter{
		enabled:      opts.Enabled,
		authLimit:    opts.AuthPerMin,
		apiLimit:     opts.APIPerMin,
		webhookLimit: opts.WebhookPerMin,
		window:       win,
		redisAddr:    addr,
		redisUser:    user,
		redisPass:    pass,
		redisTLS:     useTLS,
		nowFn:        nowFn,
		buckets:      make(map[string]memBucket),
	}
}

// ClassifyRoute maps a request path to its rate-limit class ("exempt", "auth", "webhook", "api").
func ClassifyRoute(method, path string) string {
	if method == http.MethodOptions || path == "/healthz" || path == "/readyz" || path == "/metrics" {
		return "exempt"
	}
	switch path {
	case "/api/v1/auth/login",
		"/api/v1/auth/signup",
		"/api/v1/auth/register",
		"/api/v1/auth/forgot-password",
		"/api/v1/auth/reset-password",
		"/api/v1/auth/verify-email",
		"/api/v1/auth/oauth/exchange":
		return "auth"
	}
	if strings.HasPrefix(path, "/api/v1/auth/oauth/") {
		return "auth"
	}
	if strings.HasPrefix(path, "/api/v1/webhooks/") || strings.HasPrefix(path, "/api/v1/billing/webhooks/") {
		return "webhook"
	}
	return "api"
}

func clientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if ip := strings.TrimSpace(strings.Split(xff, ",")[0]); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func (rl *RouteRateLimiter) limitForClass(class string) int {
	switch class {
	case "auth":
		return rl.authLimit
	case "webhook":
		return rl.webhookLimit
	default:
		return rl.apiLimit
	}
}

func (rl *RouteRateLimiter) Middleware(next http.Handler) http.Handler {
	if rl == nil || !rl.enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		class := ClassifyRoute(r.Method, r.URL.Path)
		if class == "exempt" {
			next.ServeHTTP(w, r)
			return
		}
		limit := rl.limitForClass(class)
		if limit <= 0 {
			next.ServeHTTP(w, r)
			return
		}
		key := class + ":ip:" + clientIP(r)
		allowed, remaining, resetSec, backend := rl.allow(key, limit)
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetSec, 10))
		w.Header().Set("X-RateLimit-Backend", backend)
		if !allowed {
			nowUnix := rl.nowFn().UTC().Unix()
			retryAfter := max(int(resetSec-nowUnix), 1)
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			httputil.WriteError(w, r, http.StatusTooManyRequests, "rate_limit_exceeded",
				fmt.Sprintf("%s rate limit exceeded (%d requests per %s)", class, limit, rl.window),
				map[string]any{"limit": limit, "route_class": class, "retry_after_seconds": retryAfter})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rl *RouteRateLimiter) allow(key string, limit int) (allowed bool, remaining int, resetUnix int64, backend string) {
	now := rl.nowFn().UTC()
	winSec := max(int64(rl.window.Seconds()), 1)
	winBucket := now.Unix() / winSec
	resetUnix = (winBucket + 1) * winSec

	if rl.redisAddr != "" {
		proxy := &APIRateLimiter{
			redisAddr: rl.redisAddr,
			redisUser: rl.redisUser,
			redisPass: rl.redisPass,
			redisTLS:  rl.redisTLS,
		}
		if count, ok := proxy.redisIncr(fmt.Sprintf("eco:rl:%s:%d", key, winBucket), int(winSec)+5); ok {
			rem := max(limit-count, 0)
			return count <= limit, rem, resetUnix, "redis"
		}
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.lastCleanup != winBucket && len(rl.buckets) > 64 {
		for k, b := range rl.buckets {
			if b.windowStart < winBucket {
				delete(rl.buckets, k)
			}
		}
		rl.lastCleanup = winBucket
	}
	b := rl.buckets[key]
	if b.windowStart != winBucket {
		b = memBucket{windowStart: winBucket, count: 0}
	}
	b.count++
	rl.buckets[key] = b
	rem := max(limit-b.count, 0)
	return b.count <= limit, rem, resetUnix, "memory"
}
