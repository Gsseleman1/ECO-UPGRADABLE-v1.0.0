package middleware

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Upgrade 38: shared pooled Redis command client (reusing the Upgrade 37 pool implementation)
// for distributed login lockout. Falls back cleanly (ok=false) when Redis is unavailable.

// RedisCommands is a small pooled RESP client.
type RedisCommands struct {
	addr string
	user string
	pass string
	tls  bool

	poolOnce sync.Once
	pool     *redisPool
}

// NewRedisCommands builds a client from a redis:// or rediss:// URL. Returns nil when raw is empty.
func NewRedisCommands(raw string) *RedisCommands {
	addr, user, pass, useTLS := parseRedisURL(raw)
	if addr == "" {
		return nil
	}
	return &RedisCommands{addr: addr, user: user, pass: pass, tls: useTLS}
}

func (c *RedisCommands) dialer() *APIRateLimiter {
	return &APIRateLimiter{redisAddr: c.addr, redisUser: c.user, redisPass: c.pass, redisTLS: c.tls}
}

func (c *RedisCommands) p() *redisPool {
	c.poolOnce.Do(func() {
		if c.pool == nil {
			c.pool = &redisPool{}
		}
	})
	return c.pool
}

func writeRESPCommand(rw *bufio.ReadWriter, args ...string) error {
	if _, err := fmt.Fprintf(rw, "*%d\r\n", len(args)); err != nil {
		return err
	}
	for _, a := range args {
		if _, err := fmt.Fprintf(rw, "$%d\r\n%s\r\n", len(a), a); err != nil {
			return err
		}
	}
	return nil
}

// readRESPReply reads a simple reply: returns (int, string, isNil, err).
func readRESPReply(rw *bufio.ReadWriter) (int64, string, bool, error) {
	line, err := rw.ReadString('\n')
	if err != nil {
		return 0, "", false, err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return 0, "", false, fmt.Errorf("empty redis reply")
	}
	switch line[0] {
	case '+':
		return 0, line[1:], false, nil
	case ':':
		n, err := strconv.ParseInt(line[1:], 10, 64)
		return n, "", false, err
	case '-':
		return 0, "", false, fmt.Errorf("redis error: %s", line[1:])
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return 0, "", false, err
		}
		if n < 0 {
			return 0, "", true, nil
		}
		buf := make([]byte, n+2)
		if _, err := readFull(rw, buf); err != nil {
			return 0, "", false, err
		}
		return 0, string(buf[:n]), false, nil
	}
	return 0, "", false, fmt.Errorf("unexpected redis reply: %q", line)
}

func readFull(rw *bufio.ReadWriter, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := rw.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// Do runs one command on a pooled connection, retrying once on a stale pooled connection.
func (c *RedisCommands) Do(args ...string) (int64, string, bool, error) {
	if c == nil {
		return 0, "", false, fmt.Errorf("redis not configured")
	}
	p := c.p()
	if p.circuitOpen(time.Now()) {
		return 0, "", false, fmt.Errorf("redis circuit open")
	}
	for attempt := 0; attempt < 2; attempt++ {
		rc := p.get()
		fresh := false
		if rc == nil || attempt == 1 {
			if rc != nil {
				_ = rc.c.Close()
			}
			var err error
			rc, err = c.dialer().dialRedis()
			if err != nil {
				p.trip(time.Now())
				return 0, "", false, err
			}
			fresh = true
		}
		_ = rc.c.SetDeadline(time.Now().Add(redisOpTimeout))
		err := writeRESPCommand(rc.rw, args...)
		if err == nil {
			err = rc.rw.Flush()
		}
		var (
			n     int64
			s     string
			isNil bool
		)
		if err == nil {
			n, s, isNil, err = readRESPReply(rc.rw)
		}
		if err == nil {
			p.put(rc)
			return n, s, isNil, nil
		}
		_ = rc.c.Close()
		// Redis error replies (e.g. WRONGTYPE) are not connection failures.
		if strings.HasPrefix(err.Error(), "redis error:") {
			return 0, "", false, err
		}
		if fresh {
			p.trip(time.Now())
			return 0, "", false, err
		}
	}
	return 0, "", false, fmt.Errorf("redis unavailable")
}
