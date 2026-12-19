package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

const (
	SubjectDeployments = "eco.jobs.deployments"
	SubjectUpgrades    = "eco.jobs.upgrades"
	SubjectDatabases   = "eco.jobs.databases"
	StreamName         = "ECO_JOBS"

	// Batch 6: dead-letter subject + stream so the
	// work-queue ECO_JOBS stream never captures (and consumes away) DLQ messages.
	SubjectDLQ = "eco.jobs.dlq"
	DLQStream  = "ECO_JOBS_DLQ"
	StatusDead = "dead_letter"
)

var Subjects = []string{SubjectDeployments, SubjectUpgrades, SubjectDatabases}

var ErrJobNotFound = errors.New("job not found")

// Envelope is the JSON message published onto the bus.
type Envelope struct {
	JobID       string         `json:"job_id"`
	ProjectID   string         `json:"project_id"`
	Subject     string         `json:"subject"`
	Type        string         `json:"type"`
	ResourceID  string         `json:"resource_id"`
	Payload     map[string]any `json:"payload,omitempty"`
	Attempt     int            `json:"attempt"`
	MaxAttempts int            `json:"max_attempts"`
	EnqueuedAt  time.Time      `json:"enqueued_at"`
}

// LogEntry is one line in a job's step log.
type LogEntry struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

// Job is the inspectable background job record.
type Job struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"project_id"`
	Subject     string         `json:"subject"`
	Type        string         `json:"type"`
	ResourceID  string         `json:"resource_id"`
	Status      string         `json:"status"` // queued | running | completed | failed
	Attempts    int            `json:"attempts"`
	MaxAttempts int            `json:"max_attempts"`
	Payload     map[string]any `json:"payload,omitempty"`
	Logs        []LogEntry     `json:"logs"`
	LastError   string         `json:"last_error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
	// Batch 6
	NextRetryAt    *time.Time `json:"next_retry_at,omitempty"`
	DeadLetteredAt *time.Time `json:"dead_lettered_at,omitempty"`
	DLQReason      string     `json:"dlq_reason,omitempty"`
}

// DeadLetter is the envelope published to the dead-letter subject when a job
// exhausts its attempts.
type DeadLetter struct {
	Envelope       Envelope  `json:"envelope"`
	Attempts       int       `json:"attempts"`
	Reason         string    `json:"reason"`
	DeadLetteredAt time.Time `json:"dead_lettered_at"`
}

// Delivery is a consumed message with ack/nak controls.
type Delivery interface {
	Envelope() Envelope
	Ack() error
	Nak(delay time.Duration) error
	// Term stops redelivery permanently (used when a job is dead-lettered).
	Term() error
}

// DeadLetterPublisher is implemented by buses that support a dead-letter subject.
type DeadLetterPublisher interface {
	PublishDeadLetter(ctx context.Context, dl DeadLetter) error
	DeadLetters() []DeadLetter
}

type Handler func(ctx context.Context, d Delivery)

// Bus publishes and consumes async job messages.
type Bus interface {
	Name() string
	Publish(ctx context.Context, env Envelope) error
	Subscribe(ctx context.Context, subject string, handler Handler) error
	Close() error
}

func NewID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// Registry stores job state for inspection via the API.
type Registry struct {
	mu   sync.RWMutex
	jobs map[string]*Job
}

func NewRegistry() *Registry { return &Registry{jobs: make(map[string]*Job)} }

func (r *Registry) Create(env Envelope) Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := &Job{
		ID: env.JobID, ProjectID: env.ProjectID, Subject: env.Subject, Type: env.Type,
		ResourceID: env.ResourceID, Status: "queued", MaxAttempts: env.MaxAttempts,
		Payload: env.Payload, Logs: []LogEntry{{At: time.Now().UTC(), Level: "info", Message: "job queued on " + env.Subject}},
		CreatedAt: time.Now().UTC(),
	}
	r.jobs[j.ID] = j
	return *j
}

func (r *Registry) update(id string, fn func(j *Job)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.jobs[id]; ok {
		fn(j)
	}
}

func (r *Registry) MarkRunning(id string, attempt int) {
	r.update(id, func(j *Job) {
		now := time.Now().UTC()
		j.Status = "running"
		j.Attempts = attempt
		if j.StartedAt == nil {
			j.StartedAt = &now
		}
	})
}

func (r *Registry) Log(id, level, msg string) {
	r.update(id, func(j *Job) {
		j.Logs = append(j.Logs, LogEntry{At: time.Now().UTC(), Level: level, Message: msg})
	})
}

func (r *Registry) MarkCompleted(id string) {
	r.update(id, func(j *Job) {
		now := time.Now().UTC()
		j.Status = "completed"
		j.FinishedAt = &now
		j.Logs = append(j.Logs, LogEntry{At: now, Level: "info", Message: "job completed"})
	})
}

func (r *Registry) MarkRetry(id, errMsg string, delay time.Duration) {
	r.update(id, func(j *Job) {
		j.Status = "queued"
		j.LastError = errMsg
		j.Logs = append(j.Logs, LogEntry{At: time.Now().UTC(), Level: "warn", Message: "attempt failed, retrying in " + delay.String() + ": " + errMsg})
	})
}

// MarkRetryScheduled records a failed attempt and the next retry time.
func (r *Registry) MarkRetryScheduled(id, errMsg string, attempts int, delay time.Duration) {
	r.update(id, func(j *Job) {
		next := time.Now().UTC().Add(delay)
		j.Status = "queued"
		j.Attempts = attempts
		j.LastError = errMsg
		j.NextRetryAt = &next
		j.Logs = append(j.Logs, LogEntry{At: time.Now().UTC(), Level: "warn", Message: fmt.Sprintf("attempt %d/%d failed, retrying in %s: %s", attempts, j.MaxAttempts, delay, errMsg)})
	})
}

// MarkDeadLetter transitions a job to dead_letter after exhausting attempts.
func (r *Registry) MarkDeadLetter(id, reason string, attempts int) {
	r.update(id, func(j *Job) {
		now := time.Now().UTC()
		j.Status = StatusDead
		j.Attempts = attempts
		j.LastError = reason
		j.DLQReason = reason
		j.DeadLetteredAt = &now
		j.FinishedAt = &now
		j.NextRetryAt = nil
		j.Logs = append(j.Logs, LogEntry{At: now, Level: "error", Message: fmt.Sprintf("job dead-lettered after %d attempt(s): %s", attempts, reason)})
	})
}

// MarkCompleted clears any pending retry schedule.
func (r *Registry) MarkFailed(id, errMsg string) {
	r.update(id, func(j *Job) {
		now := time.Now().UTC()
		j.Status = "failed"
		j.LastError = errMsg
		j.FinishedAt = &now
		j.Logs = append(j.Logs, LogEntry{At: now, Level: "error", Message: "job failed: " + errMsg})
	})
}

func cloneJob(j *Job) Job {
	c := *j
	c.Logs = append([]LogEntry{}, j.Logs...)
	return c
}

func (r *Registry) Get(id string) (Job, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	j, ok := r.jobs[id]
	if !ok {
		return Job{}, ErrJobNotFound
	}
	return cloneJob(j), nil
}

func (r *Registry) ListByProject(projectID string) []Job {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []Job{}
	for _, j := range r.jobs {
		if j.ProjectID == projectID {
			out = append(out, cloneJob(j))
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].CreatedAt.After(out[b].CreatedAt) })
	return out
}

// Backoff returns exponential backoff for a retry attempt (250ms, 500ms, 1s, ... capped at 8s).
func Backoff(attempt int) time.Duration {
	d := 250 * time.Millisecond
	for i := 1; i < attempt; i++ {
		d *= 2
		if d >= 8*time.Second {
			return 8 * time.Second
		}
	}
	return d
}
