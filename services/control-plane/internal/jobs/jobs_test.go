package jobs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestInMemoryBusPublishConsumeRetry(t *testing.T) {
	bus := NewInMemoryJobBus()
	defer bus.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls atomic.Int32
	done := make(chan Envelope, 4)
	err := bus.Subscribe(ctx, SubjectDeployments, func(_ context.Context, d Delivery) {
		n := calls.Add(1)
		if n == 1 {
			_ = d.Nak(5 * time.Millisecond)
			return
		}
		_ = d.Ack()
		done <- d.Envelope()
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(ctx, Envelope{JobID: "job_1", Subject: SubjectDeployments}); err != nil {
		t.Fatal(err)
	}
	select {
	case env := <-done:
		if env.JobID != "job_1" || env.Attempt != 1 {
			t.Fatalf("unexpected envelope after retry: %+v", env)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job not processed")
	}
	if bus.Name() != "memory" {
		t.Fatalf("unexpected bus name")
	}
}

func TestRegistryLifecycle(t *testing.T) {
	r := NewRegistry()
	j := r.Create(Envelope{JobID: "job_a", ProjectID: "prj_1", Subject: SubjectDatabases, MaxAttempts: 3})
	if j.Status != "queued" {
		t.Fatalf("expected queued")
	}
	r.MarkRunning("job_a", 1)
	r.Log("job_a", "info", "working")
	r.MarkCompleted("job_a")
	got, err := r.Get("job_a")
	if err != nil || got.Status != "completed" || got.Attempts != 1 || len(got.Logs) != 3 || got.FinishedAt == nil {
		t.Fatalf("unexpected job: %+v %v", got, err)
	}
	if len(r.ListByProject("prj_1")) != 1 || len(r.ListByProject("other")) != 0 {
		t.Fatalf("list by project failed")
	}
	if Backoff(1) != 250*time.Millisecond || Backoff(3) != time.Second || Backoff(20) != 8*time.Second {
		t.Fatalf("unexpected backoff curve")
	}
}
