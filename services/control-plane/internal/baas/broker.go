package baas

import (
	"sync"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

type realtimeSub struct {
	table string
	ch    chan domain.ProjectRealtimeEvent
}

// RealtimeBroker is a thread-safe in-process pub/sub broker for project database change streams.
type RealtimeBroker struct {
	mu     sync.RWMutex
	subs   map[string]map[uint64]realtimeSub
	nextID uint64

	// Upgrade 38: bounded per-project replay ring buffer for Last-Event-ID resumption.
	replayMu sync.Mutex
	replay   map[string][]domain.ProjectRealtimeEvent
}

func NewRealtimeBroker() *RealtimeBroker {
	return &RealtimeBroker{
		subs: make(map[string]map[uint64]realtimeSub),
	}
}

// Subscribe registers a buffered channel for projectID (optionally filtered by table) and returns an unsubscribe func.
func (b *RealtimeBroker) Subscribe(projectID, table string) (<-chan domain.ProjectRealtimeEvent, func()) {
	ch := make(chan domain.ProjectRealtimeEvent, 128)
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.subs[projectID] == nil {
		b.subs[projectID] = make(map[uint64]realtimeSub)
	}
	b.subs[projectID][id] = realtimeSub{table: table, ch: ch}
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

// Publish fans out ev to all matching subscribers of projectID without blocking slow consumers.
func (b *RealtimeBroker) Publish(projectID string, ev domain.ProjectRealtimeEvent) {
	if b == nil || projectID == "" {
		return
	}
	b.recordReplay(projectID, ev)
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, sub := range b.subs[projectID] {
		if sub.table != "" && sub.table != "*" && sub.table != ev.TableName {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- ev:
			default:
			}
		}
	}
}

// SubscriberCount reports the current number of active SSE subscribers for projectID.
func (b *RealtimeBroker) SubscriberCount(projectID string) int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[projectID])
}
