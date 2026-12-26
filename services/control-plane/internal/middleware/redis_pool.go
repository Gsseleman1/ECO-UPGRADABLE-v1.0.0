package middleware

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Upgrade 37: pooled Redis connections + transient-error retry + short circuit breaker for the
// rate limiter. Previously every request dialed a new TCP/TLS connection, which under high
// concurrency exhausted ephemeral ports and added latency; a single transient error also
// silently dropped that request onto the per-replica memory counter.

const (
	redisPoolMaxIdle   = 16
	redisOpTimeout     = 500 * time.Millisecond
	redisDialTimeout   = 1500 * time.Millisecond
	redisBreakerWindow = 2 * time.Second
)

type redisPool struct {
	mu        sync.Mutex
	idle      []*redisConn
	downUntil time.Time
}

type redisConn struct {
	c  net.Conn
	rw *bufio.ReadWriter
}

func (rl *APIRateLimiter) pool() *redisPool {
	rl.poolOnce.Do(func() {
		if rl.rpool == nil {
			rl.rpool = &redisPool{}
		}
	})
	return rl.rpool
}

func (p *redisPool) get() *redisConn {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(p.idle)
	if n == 0 {
		return nil
	}
	c := p.idle[n-1]
	p.idle[n-1] = nil
	p.idle = p.idle[:n-1]
	return c
}

func (p *redisPool) put(c *redisConn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.idle) >= redisPoolMaxIdle {
		_ = c.c.Close()
		return
	}
	p.idle = append(p.idle, c)
}

func (p *redisPool) circuitOpen(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.downUntil)
}

func (p *redisPool) trip(now time.Time) {
	p.mu.Lock()
	p.downUntil = now.Add(redisBreakerWindow)
	p.mu.Unlock()
}

func (rl *APIRateLimiter) dialRedis() (*redisConn, error) {
	dialer := &net.Dialer{Timeout: redisDialTimeout}
	var (
		conn net.Conn
		err  error
	)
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
		return nil, err
	}
	rc := &redisConn{c: conn, rw: bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))}
	if rl.redisPass != "" {
		_ = conn.SetDeadline(time.Now().Add(redisOpTimeout * 2))
		if rl.redisUser != "" {
			_, err = fmt.Fprintf(rc.rw, "*3\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n",
				len(rl.redisUser), rl.redisUser, len(rl.redisPass), rl.redisPass)
		} else {
			_, err = fmt.Fprintf(rc.rw, "*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(rl.redisPass), rl.redisPass)
		}
		if err == nil {
			err = rc.rw.Flush()
		}
		var line string
		if err == nil {
			line, err = rc.rw.ReadString('\n')
		}
		if err != nil || !strings.HasPrefix(line, "+") {
			_ = conn.Close()
			if err == nil {
				err = fmt.Errorf("redis auth rejected")
			}
			return nil, err
		}
	}
	return rc, nil
}

// incrExpire pipelines INCR + EXPIRE (NX-free, idempotent refresh only on first hit is not
// required: EXPIRE on every hit would turn the fixed window into a sliding one, so EXPIRE is
// applied with the NX flag, which also repairs keys whose first EXPIRE was lost).
func incrExpire(rc *redisConn, key string, ttlSec int) (int, error) {
	_ = rc.c.SetDeadline(time.Now().Add(redisOpTimeout))
	ttlStr := strconv.Itoa(ttlSec)
	_, err := fmt.Fprintf(rc.rw, "*2\r\n$4\r\nINCR\r\n$%d\r\n%s\r\n*4\r\n$6\r\nEXPIRE\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n$2\r\nNX\r\n",
		len(key), key, len(key), key, len(ttlStr), ttlStr)
	if err != nil {
		return 0, err
	}
	if err := rc.rw.Flush(); err != nil {
		return 0, err
	}
	line, err := rc.rw.ReadString('\n')
	if err != nil {
		return 0, err
	}
	if !strings.HasPrefix(line, ":") {
		return 0, fmt.Errorf("redis incr error: %s", strings.TrimSpace(line))
	}
	count, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil {
		return 0, err
	}
	exp, err := rc.rw.ReadString('\n')
	if err != nil {
		return 0, err
	}
	if strings.HasPrefix(exp, "-") && strings.Contains(exp, "syntax") {
		// Redis < 7 does not support EXPIRE NX: fall back to plain EXPIRE when the key is new.
		if count == 1 {
			_, _ = fmt.Fprintf(rc.rw, "*3\r\n$6\r\nEXPIRE\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n", len(key), key, len(ttlStr), ttlStr)
			_ = rc.rw.Flush()
			if _, err := rc.rw.ReadString('\n'); err != nil {
				return 0, err
			}
		}
	}
	return count, nil
}

// redisIncrPooled increments key using a pooled connection, retrying once on a fresh connection
// when a pooled (possibly server-closed idle) connection fails.
func (rl *APIRateLimiter) redisIncrPooled(key string, ttlSec int) (int, bool) {
	p := rl.pool()
	now := time.Now()
	if p.circuitOpen(now) {
		return 0, false
	}
	for attempt := 0; attempt < 2; attempt++ {
		rc := p.get()
		fresh := false
		if rc == nil || attempt == 1 {
			if rc != nil {
				_ = rc.c.Close()
			}
			var err error
			rc, err = rl.dialRedis()
			if err != nil {
				p.trip(time.Now())
				return 0, false
			}
			fresh = true
		}
		count, err := incrExpire(rc, key, ttlSec)
		if err == nil {
			p.put(rc)
			return count, true
		}
		_ = rc.c.Close()
		if fresh {
			p.trip(time.Now())
			return 0, false
		}
	}
	return 0, false
}
