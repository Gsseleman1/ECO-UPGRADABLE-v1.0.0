package observability

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
)

// LiveLogEvent is a normalized log record streamed over SSE to connected console clients.
type LiveLogEvent struct {
	ID         string         `json:"id"`
	ProjectID  string         `json:"project_id"`
	Timestamp  time.Time      `json:"timestamp"`
	Level      string         `json:"level"`
	Source     string         `json:"source"`
	Message    string         `json:"message"`
	StatusCode int            `json:"status_code,omitempty"`
	DurationMs float64        `json:"duration_ms,omitempty"`
	Method     string         `json:"method,omitempty"`
	Path       string         `json:"path,omitempty"`
	RequestID  string         `json:"request_id,omitempty"`
	Fields     map[string]any `json:"fields,omitempty"`
}

// LogBroker is a thread-safe in-process pub/sub broker for real-time project log streaming.
type LogBroker struct {
	mu     sync.RWMutex
	subs   map[string]map[uint64]chan LiveLogEvent
	nextID uint64
}

func NewLogBroker() *LogBroker {
	return &LogBroker{
		subs: make(map[string]map[uint64]chan LiveLogEvent),
	}
}

// Subscribe registers a buffered channel for projectID and returns an unsubscribe function.
func (b *LogBroker) Subscribe(projectID string) (<-chan LiveLogEvent, func()) {
	ch := make(chan LiveLogEvent, 128)
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.subs[projectID] == nil {
		b.subs[projectID] = make(map[uint64]chan LiveLogEvent)
	}
	b.subs[projectID][id] = ch
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		if m, ok := b.subs[projectID]; ok {
			delete(m, id)
			if len(m) == 0 {
				delete(b.subs, projectID)
			}
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

// Publish fans out ev to all subscribers of projectID without blocking slow consumers.
func (b *LogBroker) Publish(projectID string, ev LiveLogEvent) {
	if b == nil || projectID == "" {
		return
	}
	if ev.ProjectID == "" {
		ev.ProjectID = projectID
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	if ev.Level == "" {
		ev.Level = "info"
	}
	if ev.Source == "" {
		ev.Source = "platform"
	}
	if ev.ID == "" {
		ev.ID = fmt.Sprintf("live_%d", ev.Timestamp.UnixNano())
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	subs := b.subs[projectID]
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
			// Drop oldest event for a slow consumer so live tail stays fresh and never deadlocks.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// SubscriberCount reports the current number of active SSE subscribers for projectID.
func (b *LogBroker) SubscriberCount(projectID string) int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[projectID])
}

func matchesLiveFilter(ev LiveLogEvent, level, source, search string) bool {
	if level != "" && level != "all" && !strings.EqualFold(ev.Level, level) {
		return false
	}
	if source != "" && source != "all" && !strings.EqualFold(ev.Source, source) {
		return false
	}
	if search != "" {
		needle := strings.ToLower(search)
		if !strings.Contains(strings.ToLower(ev.Message), needle) &&
			!strings.Contains(strings.ToLower(ev.Source), needle) &&
			!strings.Contains(strings.ToLower(ev.Path), needle) &&
			!strings.Contains(strings.ToLower(ev.RequestID), needle) {
			return false
		}
	}
	return true
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, eventName string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, raw); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}
	return nil
}

// StreamProjectLogs handles GET /api/v1/projects/{projectId}/logs/stream (SSE, RoleViewer+).
func (h *Handler) StreamProjectLogs(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	q := r.URL.Query()
	level := strings.ToLower(strings.TrimSpace(q.Get("level")))
	source := strings.TrimSpace(q.Get("source"))
	search := strings.TrimSpace(q.Get("search"))
	if search == "" {
		search = strings.TrimSpace(q.Get("q"))
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	httputil.ClearStreamDeadlines(w)
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}

	// Subscribe BEFORE loading tail so no events are missed between tail and live stream.
	subCh, unsub := h.Hub.Broker.Subscribe(project.ID)
	defer unsub()

	_ = writeSSEEvent(w, flusher, "connected", map[string]any{
		"project_id":   project.ID,
		"connected_at": time.Now().UTC(),
	})

	// Send recent tail merged from in-memory observability buffer and worker runtime logs.
	tail := make([]LiveLogEvent, 0, 40)
	if h.Hub != nil && h.Hub.Logs != nil {
		for _, e := range h.Hub.Logs.Query(LogFilter{ProjectID: project.ID, Limit: 25}) {
			ev := logEntryToLiveEvent(e)
			if matchesLiveFilter(ev, level, source, search) {
				tail = append(tail, ev)
			}
		}
	}
	if h.Store != nil {
		if wlogs, err := h.Store.ListWorkerRuntimeLogs(r.Context(), domain.WorkerRuntimeLogFilter{
			ProjectID: project.ID,
			Level:     level,
			Query:     search,
			Limit:     20,
		}); err == nil {
			for _, wl := range wlogs {
				ev := WorkerLogToLiveEvent(wl)
				if matchesLiveFilter(ev, level, source, search) {
					tail = append(tail, ev)
				}
			}
		}
	}
	sort.Slice(tail, func(i, j int) bool {
		return tail[i].Timestamp.Before(tail[j].Timestamp)
	})
	if len(tail) > 30 {
		tail = tail[len(tail)-30:]
	}
	for _, ev := range tail {
		if err := writeSSEEvent(w, flusher, "log", ev); err != nil {
			return
		}
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-subCh:
			if !matchesLiveFilter(ev, level, source, search) {
				continue
			}
			if err := writeSSEEvent(w, flusher, "log", ev); err != nil {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func logEntryToLiveEvent(e LogEntry) LiveLogEvent {
	ev := LiveLogEvent{
		ID:        e.ID,
		ProjectID: e.ProjectID,
		Timestamp: e.Timestamp,
		Level:     e.Level,
		Source:    e.Component,
		Message:   e.Message,
		RequestID: e.RequestID,
		Fields:    e.Fields,
	}
	if e.Fields != nil {
		if v, ok := e.Fields["status"].(int); ok {
			ev.StatusCode = v
		}
		if v, ok := e.Fields["status_code"].(int); ok && ev.StatusCode == 0 {
			ev.StatusCode = v
		}
		if v, ok := e.Fields["duration_ms"].(float64); ok {
			ev.DurationMs = v
		}
		if v, ok := e.Fields["method"].(string); ok {
			ev.Method = v
		}
		if v, ok := e.Fields["path"].(string); ok {
			ev.Path = v
		}
	}
	return ev
}

// WorkerLogToLiveEvent converts a WorkerRuntimeLog into a LiveLogEvent for SSE streaming.
func WorkerLogToLiveEvent(wl domain.WorkerRuntimeLog) LiveLogEvent {
	src := wl.Source
	if src == "" {
		src = "runtime"
	}
	return LiveLogEvent{
		ID:         wl.ID,
		ProjectID:  wl.ProjectID,
		Timestamp:  wl.CreatedAt,
		Level:      wl.Level,
		Source:     src,
		Message:    wl.Message,
		StatusCode: wl.StatusCode,
		DurationMs: wl.DurationMs,
		Method:     wl.Method,
		Path:       wl.Path,
		RequestID:  wl.RayID,
	}
}
