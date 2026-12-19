package jobs

import (
	"context"
	"sync"
	"time"
)

type memDelivery struct {
	env   Envelope
	acked chan struct{}
	nakCh chan time.Duration
	once  sync.Once
}

func (d *memDelivery) Envelope() Envelope { return d.env }
func (d *memDelivery) Ack() error {
	d.once.Do(func() { close(d.acked) })
	return nil
}
func (d *memDelivery) Nak(delay time.Duration) error {
	d.once.Do(func() {
		d.nakCh <- delay
		close(d.acked)
	})
	return nil
}

// Term ends the delivery without requeue (dead-lettered jobs).
func (d *memDelivery) Term() error {
	d.once.Do(func() { close(d.acked) })
	return nil
}

// InMemoryJobBus is a channel-backed async worker pool used when NATS is not configured or unreachable.
type InMemoryJobBus struct {
	mu       sync.RWMutex
	queues   map[string]chan Envelope
	handlers map[string]Handler
	closed   chan struct{}
	wg       sync.WaitGroup
	once     sync.Once

	// Batch 6: in-process dead-letter queue (parity with the ECO_JOBS_DLQ stream).
	dlqMu sync.Mutex
	dlq   []DeadLetter
}

func NewInMemoryJobBus() *InMemoryJobBus {
	return &InMemoryJobBus{
		queues:   make(map[string]chan Envelope),
		handlers: make(map[string]Handler),
		closed:   make(chan struct{}),
	}
}

func (b *InMemoryJobBus) Name() string { return "memory" }

func (b *InMemoryJobBus) queue(subject string) chan Envelope {
	b.mu.Lock()
	defer b.mu.Unlock()
	q, ok := b.queues[subject]
	if !ok {
		q = make(chan Envelope, 256)
		b.queues[subject] = q
	}
	return q
}

func (b *InMemoryJobBus) Publish(ctx context.Context, env Envelope) error {
	q := b.queue(env.Subject)
	select {
	case <-b.closed:
		return context.Canceled
	case q <- env:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *InMemoryJobBus) Subscribe(ctx context.Context, subject string, handler Handler) error {
	q := b.queue(subject)
	b.mu.Lock()
	b.handlers[subject] = handler
	b.mu.Unlock()
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		for {
			select {
			case <-b.closed:
				return
			case <-ctx.Done():
				return
			case env := <-q:
				b.dispatch(ctx, q, handler, env)
			}
		}
	}()
	return nil
}

func (b *InMemoryJobBus) dispatch(ctx context.Context, q chan Envelope, handler Handler, env Envelope) {
	d := &memDelivery{env: env, acked: make(chan struct{}), nakCh: make(chan time.Duration, 1)}
	handler(ctx, d)
	select {
	case delay := <-d.nakCh:
		retry := env
		retry.Attempt++
		go func() {
			t := time.NewTimer(delay)
			defer t.Stop()
			select {
			case <-t.C:
				select {
				case q <- retry:
				case <-b.closed:
				}
			case <-b.closed:
			}
		}()
	default:
	}
}

// PublishDeadLetter appends to the in-process dead-letter queue.
func (b *InMemoryJobBus) PublishDeadLetter(_ context.Context, dl DeadLetter) error {
	b.dlqMu.Lock()
	defer b.dlqMu.Unlock()
	b.dlq = append(b.dlq, dl)
	return nil
}

// DeadLetters returns a copy of the in-process dead-letter queue.
func (b *InMemoryJobBus) DeadLetters() []DeadLetter {
	b.dlqMu.Lock()
	defer b.dlqMu.Unlock()
	return append([]DeadLetter{}, b.dlq...)
}

func (b *InMemoryJobBus) Close() error {
	b.once.Do(func() { close(b.closed) })
	b.wg.Wait()
	return nil
}
