package jobs

import (
	"sync/atomic"
	"testing"
	"time"
)

type progressDelivery struct {
	env   Envelope
	beats atomic.Int32
}

func (d *progressDelivery) Envelope() Envelope            { return d.env }
func (d *progressDelivery) Ack() error                    { return nil }
func (d *progressDelivery) Nak(delay time.Duration) error { return nil }
func (d *progressDelivery) Term() error                   { return nil }
func (d *progressDelivery) InProgress() error             { d.beats.Add(1); return nil }

func TestUpgrade37_AckHeartbeatTicksUntilCompletion(t *testing.T) {
	d := &progressDelivery{}
	stop := StartAckHeartbeat(d, 10*time.Millisecond)
	time.Sleep(75 * time.Millisecond) // simulated long build
	stop()
	got := d.beats.Load()
	if got < 3 {
		t.Fatalf("expected heartbeat to tick InProgress during build, got %d", got)
	}
	stop() // idempotent
	time.Sleep(40 * time.Millisecond)
	if after := d.beats.Load(); after != got {
		t.Fatalf("heartbeat continued after stop: %d -> %d", got, after)
	}

	mem := &memDelivery{env: Envelope{}, acked: make(chan struct{})}
	stopMem := StartAckHeartbeat(mem, time.Millisecond)
	stopMem()
}
