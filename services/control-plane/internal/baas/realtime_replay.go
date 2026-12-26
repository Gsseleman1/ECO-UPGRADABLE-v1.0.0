package baas

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// parseLastEventID reads Last-Event-ID header or ?last_event_id= query parameter.
func parseLastEventID(r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if raw == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		return 0, false
	}
	return id, true
}

// replayEventsSince merges the broker ring buffer with durable stored events (covers restarts and
// events that aged out of the ring) and returns events with ID > afterID in ascending order.
func (h *Handler) replayEventsSince(ctx context.Context, projectID string, afterID int64, table string) []domain.ProjectRealtimeEvent {
	byID := map[int64]domain.ProjectRealtimeEvent{}
	for _, ev := range h.broker().ReplaySince(projectID, afterID, table) {
		byID[ev.ID] = ev
	}
	if h.Store != nil {
		filter := table
		if filter == "*" {
			filter = ""
		}
		if stored, err := h.Store.ListProjectRealtimeEvents(ctx, projectID, filter, 200); err == nil {
			for _, ev := range stored {
				if ev.ID > afterID {
					if _, ok := byID[ev.ID]; !ok {
						byID[ev.ID] = ev
					}
				}
			}
		}
	}
	out := make([]domain.ProjectRealtimeEvent, 0, len(byID))
	for _, ev := range byID {
		if ev.ProjectID != "" && ev.ProjectID != projectID {
			continue
		}
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if max := sseEnvInt("SSE_REPLAY_BUFFER_SIZE", defaultReplayRingSize); len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}
