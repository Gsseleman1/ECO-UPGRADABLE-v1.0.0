package baas

import (
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// Upgrade 38: Realtime SSE connection caps + bounded per-project replay ring buffer.

func sseEnvInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// sseConnLimiter tracks active SSE connections per project and per client IP.
type sseConnLimiter struct {
	mu         sync.Mutex
	perProject map[string]int
	perIP      map[string]int
}

func newSSEConnLimiter() *sseConnLimiter {
	return &sseConnLimiter{perProject: map[string]int{}, perIP: map[string]int{}}
}

// acquire reserves a slot. Returns ("", true) on success or (scope, false) when a cap is hit.
func (l *sseConnLimiter) acquire(projectID, ip string, maxProject, maxIP int) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if maxProject > 0 && l.perProject[projectID] >= maxProject {
		return "project", false
	}
	if maxIP > 0 && l.perIP[ip] >= maxIP {
		return "ip", false
	}
	l.perProject[projectID]++
	l.perIP[ip]++
	return "", true
}

func (l *sseConnLimiter) release(projectID, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := l.perProject[projectID] - 1; n <= 0 {
		delete(l.perProject, projectID)
	} else {
		l.perProject[projectID] = n
	}
	if n := l.perIP[ip] - 1; n <= 0 {
		delete(l.perIP, ip)
	} else {
		l.perIP[ip] = n
	}
}

func (l *sseConnLimiter) counts(projectID, ip string) (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.perProject[projectID], l.perIP[ip]
}

func (h *Handler) sseLimiter() *sseConnLimiter {
	h.sseOnce.Do(func() {
		if h.sseConns == nil {
			h.sseConns = newSSEConnLimiter()
		}
	})
	return h.sseConns
}

const defaultReplayRingSize = 256

// recordReplay appends ev to the bounded per-project ring buffer.
func (b *RealtimeBroker) recordReplay(projectID string, ev domain.ProjectRealtimeEvent) {
	if b == nil || projectID == "" || ev.ID <= 0 {
		return
	}
	size := sseEnvInt("SSE_REPLAY_BUFFER_SIZE", defaultReplayRingSize)
	b.replayMu.Lock()
	defer b.replayMu.Unlock()
	if b.replay == nil {
		b.replay = map[string][]domain.ProjectRealtimeEvent{}
	}
	ring := append(b.replay[projectID], ev)
	if len(ring) > size {
		ring = append([]domain.ProjectRealtimeEvent(nil), ring[len(ring)-size:]...)
	}
	b.replay[projectID] = ring
}

// ReplaySince returns buffered events for projectID with ID > afterID (ascending), optionally
// filtered by table.
func (b *RealtimeBroker) ReplaySince(projectID string, afterID int64, table string) []domain.ProjectRealtimeEvent {
	if b == nil {
		return nil
	}
	b.replayMu.Lock()
	defer b.replayMu.Unlock()
	var out []domain.ProjectRealtimeEvent
	for _, ev := range b.replay[projectID] {
		if ev.ID <= afterID {
			continue
		}
		if table != "" && table != "*" && ev.TableName != table {
			continue
		}
		out = append(out, ev)
	}
	return out
}
