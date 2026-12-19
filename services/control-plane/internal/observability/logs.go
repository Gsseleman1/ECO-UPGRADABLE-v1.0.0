// Package observability provides a structured log ring buffer and a simple metrics collector.
package observability

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultLogCapacity is the bounded size of the structured log ring buffer.
const DefaultLogCapacity = 2000

// LogEntry is one structured platform log record.
type LogEntry struct {
	ID        string         `json:"id"`
	Timestamp time.Time      `json:"timestamp"`
	Level     string         `json:"level"` // debug | info | warn | error
	OrgID     string         `json:"org_id,omitempty"`
	Component string         `json:"component"`
	ProjectID string         `json:"project_id,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
	Message   string         `json:"message"`
	Fields    map[string]any `json:"fields,omitempty"`
}

// LogFilter narrows a log query.
type LogFilter struct {
	ProjectID  string
	ProjectIDs map[string]bool // when non-nil, restrict to these project ids (plus global entries if IncludeGlobal)
	OrgID      string          // matches fields.org_id
	Level      string
	Component  string
	Query      string
	Limit      int
	Since      time.Time
}

// LogBuffer is a bounded, thread-safe ring buffer of log entries.
type LogBuffer struct {
	mu       sync.RWMutex
	entries  []LogEntry
	next     int
	full     bool
	capacity int
	seq      uint64
}

func NewLogBuffer(capacity int) *LogBuffer {
	if capacity <= 0 {
		capacity = DefaultLogCapacity
	}
	return &LogBuffer{entries: make([]LogEntry, capacity), capacity: capacity}
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// NormalizeLevel maps arbitrary levels to debug|info|warn|error.
func NormalizeLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug", "trace":
		return "debug"
	case "warn", "warning":
		return "warn"
	case "error", "err", "fatal":
		return "error"
	default:
		return "info"
	}
}

// Append stores an entry, evicting the oldest when full.
func (b *LogBuffer) Append(e LogEntry) LogEntry {
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	e.Level = NormalizeLevel(e.Level)
	if e.ID == "" {
		e.ID = newID("log")
	}
	b.mu.Lock()
	b.entries[b.next] = e
	b.next = (b.next + 1) % b.capacity
	if b.next == 0 {
		b.full = true
	}
	b.mu.Unlock()
	return e
}

// Log is a convenience helper.
func (b *LogBuffer) Log(level, component, projectID, requestID, message string, fields map[string]any) {
	if b == nil {
		return
	}
	b.Append(LogEntry{Level: level, Component: component, ProjectID: projectID, RequestID: requestID, Message: message, Fields: fields})
}

// Len returns the number of stored entries.
func (b *LogBuffer) Len() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.full {
		return b.capacity
	}
	return b.next
}

// Capacity returns the ring buffer capacity.
func (b *LogBuffer) Capacity() int { return b.capacity }

// snapshot returns entries oldest-first.
func (b *LogBuffer) snapshot() []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if !b.full {
		return append([]LogEntry{}, b.entries[:b.next]...)
	}
	out := make([]LogEntry, 0, b.capacity)
	out = append(out, b.entries[b.next:]...)
	out = append(out, b.entries[:b.next]...)
	return out
}

func levelRank(l string) int {
	switch l {
	case "error":
		return 4
	case "warn":
		return 3
	case "info":
		return 2
	case "debug":
		return 1
	default:
		return 2
	}
}

// Query returns matching entries newest-first.
// Level filter is a minimum severity ("warn" returns warn+error); prefix with "=" for exact match.
func (b *LogBuffer) Query(f LogFilter) []LogEntry {
	all := b.snapshot()
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	level := strings.ToLower(strings.TrimSpace(f.Level))
	exact := strings.HasPrefix(level, "=")
	level = strings.TrimPrefix(level, "=")
	if level != "" {
		level = NormalizeLevel(level)
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	component := strings.ToLower(strings.TrimSpace(f.Component))
	out := make([]LogEntry, 0, limit)
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		e := all[i]
		if f.ProjectID != "" && e.ProjectID != f.ProjectID {
			continue
		}
		if f.ProjectIDs != nil && e.ProjectID != "" && !f.ProjectIDs[e.ProjectID] {
			continue
		}
		if f.OrgID != "" {
			if v, _ := e.Fields["org_id"].(string); v != f.OrgID {
				continue
			}
		}
		if level != "" {
			if exact && e.Level != level {
				continue
			}
			if !exact && levelRank(e.Level) < levelRank(level) {
				continue
			}
		}
		if component != "" && !strings.EqualFold(e.Component, component) {
			continue
		}
		if !f.Since.IsZero() && e.Timestamp.Before(f.Since) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Message), q) && !strings.Contains(strings.ToLower(e.Component), q) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Components returns the distinct component names currently buffered.
func (b *LogBuffer) Components() []string {
	seen := map[string]bool{}
	for _, e := range b.snapshot() {
		seen[e.Component] = true
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}
