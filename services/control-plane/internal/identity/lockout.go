package identity

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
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

// ClientIPFromRequest extracts the caller IP, honoring X-Forwarded-For's first hop when behind Railway/Cloudflare.
func ClientIPFromRequest(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			xff = first
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

// Check returns (true, retryAfter) if the (email, ip) pair is currently locked out.
func (l *LoginLockout) Check(email, ip string) (bool, time.Duration) {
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
func (l *LoginLockout) RecordFailure(email, ip string) (bool, time.Duration) {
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
func (l *LoginLockout) Reset(email, ip string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.entries, lockoutKey(email, ip))
	l.mu.Unlock()
}
