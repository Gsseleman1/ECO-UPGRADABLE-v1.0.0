package aigateway

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type CachedCompletion struct {
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	Content          string  `json:"content"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
	ExpiresAt        int64   `json:"expires_at"`
}

// SemanticCache provides deterministic SHA-256 prompt/model/temperature caching
// backed by optional Redis (RESP over TCP) with an in-memory TTL fallback,
// plus a per-project sliding-window RPM limiter.
type SemanticCache struct {
	mu        sync.Mutex
	entries   map[string]CachedCompletion
	rpmHits   map[string][]time.Time
	redisAddr string
	redisPass string
}

func NewSemanticCache(redisURL string) *SemanticCache {
	addr, pass := parseRedisURL(redisURL)
	return &SemanticCache{
		entries:   make(map[string]CachedCompletion),
		rpmHits:   make(map[string][]time.Time),
		redisAddr: addr,
		redisPass: pass,
	}
}

func ComputePromptHash(projectID, provider, model string, temperature float64, messages []ChatMessage) string {
	payload := struct {
		ProjectID   string        `json:"p"`
		Provider    string        `json:"pr"`
		Model       string        `json:"m"`
		Temperature string        `json:"t"`
		Messages    []ChatMessage `json:"msgs"`
	}{
		ProjectID:   projectID,
		Provider:    strings.ToLower(strings.TrimSpace(provider)),
		Model:       strings.TrimSpace(model),
		Temperature: fmt.Sprintf("%.3f", temperature),
		Messages:    messages,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (c *SemanticCache) Get(projectID, promptHash string) (CachedCompletion, bool) {
	key := "popdeploy:ai:cache:" + projectID + ":" + promptHash
	if c.redisAddr != "" {
		if raw, ok := c.redisGet(key); ok && raw != "" {
			var entry CachedCompletion
			if json.Unmarshal([]byte(raw), &entry) == nil {
				return entry, true
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return CachedCompletion{}, false
	}
	if time.Now().Unix() > entry.ExpiresAt {
		delete(c.entries, key)
		return CachedCompletion{}, false
	}
	return entry, true
}

func (c *SemanticCache) Set(projectID, promptHash string, entry CachedCompletion, ttlSeconds int) {
	if ttlSeconds <= 0 {
		ttlSeconds = 3600
	}
	key := "popdeploy:ai:cache:" + projectID + ":" + promptHash
	entry.ExpiresAt = time.Now().Add(time.Duration(ttlSeconds) * time.Second).Unix()
	c.mu.Lock()
	c.entries[key] = entry
	if len(c.entries) > 2000 {
		now := time.Now().Unix()
		for k, v := range c.entries {
			if now > v.ExpiresAt {
				delete(c.entries, k)
			}
		}
	}
	c.mu.Unlock()

	if c.redisAddr != "" {
		if b, err := json.Marshal(entry); err == nil {
			c.redisSetEx(key, string(b), ttlSeconds)
		}
	}
}

// AllowRPM enforces per-project requests-per-minute limits.
func (c *SemanticCache) AllowRPM(projectID string, limit int) bool {
	if limit <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)
	c.mu.Lock()
	defer c.mu.Unlock()
	hits := c.rpmHits[projectID]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		c.rpmHits[projectID] = kept
		return false
	}
	c.rpmHits[projectID] = append(kept, now)
	return true
}

func parseRedisURL(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if !strings.Contains(raw, "://") {
		return raw, ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", ""
	}
	pass, _ := u.User.Password()
	return u.Host, pass
}

func (c *SemanticCache) redisGet(key string) (string, bool) {
	conn, err := net.DialTimeout("tcp", c.redisAddr, 150*time.Millisecond)
	if err != nil {
		return "", false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	if c.redisPass != "" {
		fmt.Fprintf(rw, "*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(c.redisPass), c.redisPass)
		_ = rw.Flush()
		if _, err := rw.ReadString('\n'); err != nil {
			return "", false
		}
	}
	fmt.Fprintf(rw, "*2\r\n$3\r\nGET\r\n$%d\r\n%s\r\n", len(key), key)
	if err := rw.Flush(); err != nil {
		return "", false
	}
	hdr, err := rw.ReadString('\n')
	if err != nil || !strings.HasPrefix(hdr, "$") {
		return "", false
	}
	n, err := strconv.Atoi(strings.TrimSpace(hdr[1:]))
	if err != nil || n < 0 {
		return "", false
	}
	buf := make([]byte, n+2)
	if _, err := io.ReadFull(rw, buf); err != nil {
		return "", false
	}
	return string(buf[:n]), true
}

func (c *SemanticCache) redisSetEx(key, val string, ttlSec int) {
	conn, err := net.DialTimeout("tcp", c.redisAddr, 150*time.Millisecond)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	if c.redisPass != "" {
		fmt.Fprintf(rw, "*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(c.redisPass), c.redisPass)
		_ = rw.Flush()
		_, _ = rw.ReadString('\n')
	}
	ttlStr := strconv.Itoa(ttlSec)
	fmt.Fprintf(rw, "*4\r\n$5\r\nSETEX\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n",
		len(key), key, len(ttlStr), ttlStr, len(val), val)
	_ = rw.Flush()
	_, _ = rw.ReadString('\n')
}
