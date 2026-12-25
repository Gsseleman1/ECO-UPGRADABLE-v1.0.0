package builds

import (
	"sync"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// BuildEvent is an SSE event published for a specific BuildRun.
type BuildEvent struct {
	Type    string              `json:"type"` // log | status | done
	BuildID string              `json:"build_id"`
	Log     *domain.BuildRunLog `json:"log,omitempty"`
	Build   *domain.BuildRun    `json:"build,omitempty"`
}

// BuildLogBroker is a thread-safe in-process pub/sub broker for live build log SSE streams.
type BuildLogBroker struct {
	mu     sync.RWMutex
	subs   map[string]map[uint64]chan BuildEvent
	nextID uint64
}

func NewBuildLogBroker() *BuildLogBroker {
	return &BuildLogBroker{
		subs: make(map[string]map[uint64]chan BuildEvent),
	}
}

// Subscribe registers a buffered channel for buildID and returns an unsubscribe function.
func (b *BuildLogBroker) Subscribe(buildID string) (<-chan BuildEvent, func()) {
	ch := make(chan BuildEvent, 256)
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.subs[buildID] == nil {
		b.subs[buildID] = make(map[uint64]chan BuildEvent)
	}
	b.subs[buildID][id] = ch
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		if m, ok := b.subs[buildID]; ok {
			delete(m, id)
			if len(m) == 0 {
				delete(b.subs, buildID)
			}
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *BuildLogBroker) publish(buildID string, ev BuildEvent) {
	if b == nil || buildID == "" {
		return
	}
	b.mu.RLock()
	targets := make([]chan BuildEvent, 0, len(b.subs[buildID]))
	for _, ch := range b.subs[buildID] {
		targets = append(targets, ch)
	}
	b.mu.RUnlock()

	for _, ch := range targets {
		select {
		case ch <- ev:
		default:
			// Drop oldest if subscriber is slow so builds never block.
		}
	}
}

func (b *BuildLogBroker) PublishLog(entry domain.BuildRunLog) {
	e := entry
	b.publish(entry.BuildID, BuildEvent{
		Type:    "log",
		BuildID: entry.BuildID,
		Log:     &e,
	})
}

func (b *BuildLogBroker) PublishStatus(run domain.BuildRun) {
	r := run
	b.publish(run.ID, BuildEvent{
		Type:    "status",
		BuildID: run.ID,
		Build:   &r,
	})
}

func (b *BuildLogBroker) PublishDone(run domain.BuildRun) {
	r := run
	b.publish(run.ID, BuildEvent{
		Type:    "done",
		BuildID: run.ID,
		Build:   &r,
	})
}
