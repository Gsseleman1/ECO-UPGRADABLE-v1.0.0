package identity

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/middleware"
)

const (
	DefaultLoginLockoutThreshold = 8
	DefaultLoginLockoutWindow    = 15 * time.Minute
	maxLockoutEntries            = 10000
)

type lockoutEntry struct {
	failures    int
	firstFailed time.Time
	lockedUntil time.Time
}

// LoginLockout tracks failed login attempts per (email + client IP) pair
// to defend against brute-force and credential-stuffing attacks.
type LoginLockout struct {
	mu        sync.Mutex
	threshold int
	window    time.Duration
	entries   map[string]*lockoutEntry
	now       func() time.Time

	// Upgrade 38: optional shared Redis backend (distributed lockout across replicas).
	redis *middleware.RedisCommands
}

// NewLoginLockout creates a bounded in-memory login lockout tracker.
func NewLoginLockout(threshold int, window time.Duration) *LoginLockout {
	if threshold <= 0 {
		threshold = DefaultLoginLockoutThreshold
	}
	if window <= 0 {
		window = DefaultLoginLockoutWindow
	}
	return &LoginLockout{
		threshold: threshold,
		window:    window,
		entries:   make(map[string]*lockoutEntry),
		now:       func() time.Time { return time.Now().UTC() },
	}
}

func lockoutKey(email, ip string) string {
	return strings.ToLower(strings.TrimSpace(email)) + "|" + strings.TrimSpace(ip)
}

// ClientIPFromRequest extracts the caller IP using Upgrade 37's trusted-proxy aware resolution:
// forwarding headers (X-Forwarded-For, CF-Connecting-IP, X-Real-IP) are honored only when the
// immediate peer is a trusted proxy, and the right-most untrusted hop is used, so clients can no
// longer evade lockout by spoofing X-Forwarded-For.
func ClientIPFromRequest(r *http.Request) string {
	return middleware.ResolveClientIP(r)
}

// Check returns (true, retryAfter) if the (email, ip) pair is currently locked out.
func (l *LoginLockout) checkMemory(email, ip string) (bool, time.Duration) {
	if l == nil {
		return false, 0
	}
	now := l.now()
	key := lockoutKey(email, ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		return false, 0
	}
	if !e.lockedUntil.IsZero() && now.Before(e.lockedUntil) {
		return true, e.lockedUntil.Sub(now)
	}
	if now.Sub(e.firstFailed) > l.window {
		delete(l.entries, key)
	}
	return false, 0
}

// RecordFailure increments the failure count for (email, ip).
// Returns (lockedNow, retryAfter) where lockedNow is true when this failure triggers or sustains lockout.
func (l *LoginLockout) recordFailureMemory(email, ip string) (bool, time.Duration) {
	if l == nil {
		return false, 0
	}
	now := l.now()
	key := lockoutKey(email, ip)
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) >= maxLockoutEntries {
		for k, v := range l.entries {
			if now.Sub(v.firstFailed) > l.window && (v.lockedUntil.IsZero() || now.After(v.lockedUntil)) {
				delete(l.entries, k)
			}
		}
		// If still full, clear oldest-style arbitrary eviction to stay bounded.
		if len(l.entries) >= maxLockoutEntries {
			for k := range l.entries {
				delete(l.entries, k)
				break
			}
		}
	}

	e, ok := l.entries[key]
	if !ok || now.Sub(e.firstFailed) > l.window {
		e = &lockoutEntry{firstFailed: now}
		l.entries[key] = e
	}
	e.failures++
	if e.failures >= l.threshold {
		e.lockedUntil = now.Add(l.window)
		return true, l.window
	}
	return false, 0
}

// Reset clears any failure tracking for (email, ip) upon a successful login.
func (l *LoginLockout) resetMemory(email, ip string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.entries, lockoutKey(email, ip))
	l.mu.Unlock()
}

// UseRedis enables shared Redis-backed lockout counters (distributed across replicas).
// When Redis errors, operations fall back to the in-memory tracker.
func (l *LoginLockout) UseRedis(redisURL string) bool {
	if l == nil {
		return false
	}
	c := middleware.NewRedisCommands(redisURL)
	l.mu.Lock()
	l.redis = c
	l.mu.Unlock()
	return c != nil
}

// RedisEnabled reports whether a shared Redis backend is configured.
func (l *LoginLockout) RedisEnabled() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.redis != nil
}

func (l *LoginLockout) redisClient() *middleware.RedisCommands {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.redis
}

func redisLockoutKey(email, ip string) string {
	return "popdeploy:lockout:" + lockoutKey(email, ip)
}

// Check returns (true, retryAfter) if the (email, ip) pair is currently locked out.
func (l *LoginLockout) Check(email, ip string) (bool, time.Duration) {
	if l == nil {
		return false, 0
	}
	if rc := l.redisClient(); rc != nil {
		key := redisLockoutKey(email, ip)
		if _, s, isNil, err := rc.Do("GET", key); err == nil {
			if isNil {
				return false, 0
			}
			n, _ := strconv.Atoi(strings.TrimSpace(s))
			if n >= l.threshold {
				retry := l.window
				if ttl, _, _, terr := rc.Do("TTL", key); terr == nil && ttl > 0 {
					retry = time.Duration(ttl) * time.Second
				}
				return true, retry
			}
			return false, 0
		}
	}
	return l.checkMemory(email, ip)
}

// RecordFailure increments the failure count for (email, ip).
func (l *LoginLockout) RecordFailure(email, ip string) (bool, time.Duration) {
	if l == nil {
		return false, 0
	}
	if rc := l.redisClient(); rc != nil {
		key := redisLockoutKey(email, ip)
		ttl := strconv.Itoa(max(int(l.window.Seconds()), 1))
		if n, _, _, err := rc.Do("INCR", key); err == nil {
			if n == 1 {
				_, _, _, _ = rc.Do("EXPIRE", key, ttl)
			} else if t, _, _, terr := rc.Do("TTL", key); terr == nil && t == -1 {
				_, _, _, _ = rc.Do("EXPIRE", key, ttl)
			}
			if int(n) >= l.threshold {
				// Lock for a full window starting from the threshold failure.
				if int(n) == l.threshold {
					_, _, _, _ = rc.Do("EXPIRE", key, ttl)
				}
				return true, l.window
			}
			return false, 0
		}
	}
	return l.recordFailureMemory(email, ip)
}

// Reset clears any failure tracking for (email, ip) upon a successful login.
func (l *LoginLockout) Reset(email, ip string) {
	if l == nil {
		return
	}
	if rc := l.redisClient(); rc != nil {
		_, _, _, _ = rc.Do("DEL", redisLockoutKey(email, ip))
	}
	l.resetMemory(email, ip)
}
