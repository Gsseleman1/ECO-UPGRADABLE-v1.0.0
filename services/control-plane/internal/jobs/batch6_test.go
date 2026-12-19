package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/store"
)

type fakeDelivery struct {
	env        Envelope
	acked      bool
	naked      bool
	nakDelay   time.Duration
	terminated bool
}

func (d *fakeDelivery) Envelope() Envelope { return d.env }
func (d *fakeDelivery) Ack() error         { d.acked = true; return nil }
func (d *fakeDelivery) Nak(delay time.Duration) error {
	d.naked = true
	d.nakDelay = delay
	return nil
}
func (d *fakeDelivery) Term() error { d.terminated = true; return nil }

// TestBatch6RetryBackoffPersistedAndDeadLetter verifies that repeated handler failures
// persist attempts/last_error/next_retry_at and finally dead-letter the job + publish to the DLQ.
func TestBatch6RetryBackoffPersistedAndDeadLetter(t *testing.T) {
	st := store.NewMemoryStore()
	bus := NewInMemoryJobBus()
	m := NewManager(bus, st, nil, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	env := Envelope{JobID: "job_retry_test", ProjectID: "prj_edge_01", Subject: "eco.jobs.unknown", Type: "test.always_fails", ResourceID: "res", MaxAttempts: 3, EnqueuedAt: time.Now().UTC()}
	created := m.Registry.Create(env)
	if _, err := st.CreateJob(ctx, toDomainJob(created)); err != nil {
		t.Fatal(err)
	}

	// Attempt 1 -> retry scheduled
	d1 := &fakeDelivery{env: env}
	before := time.Now().UTC()
	m.handle(ctx, d1)
	if !d1.naked || d1.terminated || d1.acked {
		t.Fatalf("attempt 1 should Nak: %+v", d1)
	}
	if d1.nakDelay != Backoff(1) {
		t.Fatalf("attempt 1 backoff = %s, want %s", d1.nakDelay, Backoff(1))
	}
	j, err := st.GetJob(ctx, env.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != "queued" || j.Attempts != 1 || j.LastError == "" || j.NextRetryAt == nil || j.NextRetryAt.Before(before) {
		t.Fatalf("retry state not persisted after attempt 1: %+v", j)
	}

	// Attempt 2 -> retry scheduled with larger backoff
	env2 := env
	env2.Attempt = 1
	d2 := &fakeDelivery{env: env2}
	m.handle(ctx, d2)
	if !d2.naked || d2.nakDelay != Backoff(2) || Backoff(2) <= Backoff(1) {
		t.Fatalf("attempt 2 should Nak with exponential backoff: %+v", d2)
	}
	j, _ = st.GetJob(ctx, env.JobID)
	if j.Attempts != 2 || j.NextRetryAt == nil {
		t.Fatalf("retry state not persisted after attempt 2: %+v", j)
	}

	// Attempt 3 -> dead letter
	env3 := env
	env3.Attempt = 2
	d3 := &fakeDelivery{env: env3}
	m.handle(ctx, d3)
	if !d3.terminated || d3.naked {
		t.Fatalf("final attempt should Term the message: %+v", d3)
	}
	j, _ = st.GetJob(ctx, env.JobID)
	if j.Status != StatusDead || j.Attempts != 3 || j.DeadLetteredAt == nil || j.DLQReason == "" || j.NextRetryAt != nil {
		t.Fatalf("job not dead-lettered: %+v", j)
	}
	dlq := bus.DeadLetters()
	if len(dlq) != 1 || dlq[0].Envelope.JobID != env.JobID || dlq[0].Attempts != 3 || dlq[0].Reason == "" {
		t.Fatalf("dead-letter not published: %+v", dlq)
	}
}

// TestBatch6PermanentFailureDeadLettersImmediately verifies missing resources go straight to the DLQ.
func TestBatch6PermanentFailureDeadLettersImmediately(t *testing.T) {
	st := store.NewMemoryStore()
	bus := NewInMemoryJobBus()
	m := NewManager(bus, st, nil, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	env := Envelope{JobID: "job_missing", ProjectID: "prj_edge_01", Subject: SubjectDeployments, Type: "deployment.build", ResourceID: "dep_does_not_exist", MaxAttempts: 3}
	created := m.Registry.Create(env)
	_, _ = st.CreateJob(ctx, toDomainJob(created))
	d := &fakeDelivery{env: env}
	m.handle(ctx, d)
	j, err := st.GetJob(ctx, env.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != StatusDead || !d.terminated || len(bus.DeadLetters()) != 1 {
		t.Fatalf("permanent failure should dead-letter: %+v terminated=%v dlq=%d", j, d.terminated, len(bus.DeadLetters()))
	}
}

// TestBatch6NATSDeadLetterStream verifies the ECO_JOBS_DLQ stream and eco.jobs.dlq publishing.
func TestBatch6NATSDeadLetterStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	bus, err := ConnectNATS(ctx, "nats://localhost:4222")
	if err != nil {
		t.Skip("NATS not available: " + err.Error())
	}
	defer bus.Close()
	name, before, err := bus.DLQStreamInfo(ctx)
	if err != nil || name != DLQStream {
		t.Fatalf("dlq stream: %s %v", name, err)
	}
	id := NewID("job_dlq")
	if err := bus.PublishDeadLetter(ctx, DeadLetter{Envelope: Envelope{JobID: id, Subject: SubjectDeployments}, Attempts: 3, Reason: "test", DeadLetteredAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	_, after, _ := bus.DLQStreamInfo(ctx)
	if after != before+1 {
		t.Fatalf("dlq messages %d -> %d", before, after)
	}
	found := false
	for _, dl := range bus.DeadLetters() {
		found = found || dl.Envelope.JobID == id
	}
	if !found {
		t.Fatal("published dead letter not readable from ECO_JOBS_DLQ")
	}
	_ = errors.New
}
