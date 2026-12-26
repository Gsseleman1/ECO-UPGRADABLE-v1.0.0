package jobs

import (
	"sync"
	"time"
)

// ProgressReporter is implemented by deliveries that can extend their ack deadline
// (NATS JetStream msg.InProgress()).
type ProgressReporter interface {
	InProgress() error
}

// DefaultAckHeartbeat is well under the 60s JetStream AckWait.
const DefaultAckHeartbeat = 20 * time.Second

// StartAckHeartbeat periodically signals in-progress on a delivery until the returned stop
// function is called (or stop calls itself via defer). Deliveries without progress support
// (in-memory bus) get a no-op. The returned stop is idempotent and waits for the ticker goroutine.
func StartAckHeartbeat(d Delivery, interval time.Duration) (stop func()) {
	pr, ok := d.(ProgressReporter)
	if !ok || pr == nil {
		return func() {}
	}
	if interval <= 0 {
		interval = DefaultAckHeartbeat
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer func() { _ = recover() }()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_ = pr.InProgress()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(done) })
		<-finished
	}
}
