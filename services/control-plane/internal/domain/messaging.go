package domain

import (
	"encoding/json"
	"time"
)

// QueueMessageStatus enumerates the lifecycle states of a durable queue message.
type QueueMessageStatus string

const (
	QueueStatusQueued     QueueMessageStatus = "queued"
	QueueStatusProcessing QueueMessageStatus = "processing"
	QueueStatusSucceeded  QueueMessageStatus = "succeeded"
	QueueStatusRetrying   QueueMessageStatus = "retrying"
	QueueStatusDeadLetter QueueMessageStatus = "dead_letter"
)

// JobQueue represents a durable background HTTP job queue for a project.
type JobQueue struct {
	ID                 string    `json:"id"`
	ProjectID          string    `json:"project_id"`
	Name               string    `json:"name"`
	TargetURL          string    `json:"target_url"`
	SigningSecret      string    `json:"signing_secret"`
	MaxRetries         int       `json:"max_retries"`
	BackoffBaseSeconds int       `json:"backoff_base_seconds"`
	RateLimitPerMin    int       `json:"rate_limit_per_min"`
	ConcurrencyLimit   int       `json:"concurrency_limit"`
	Paused             bool      `json:"paused"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// QueueMessage is a single durable job enqueued onto a JobQueue.
type QueueMessage struct {
	ID             string             `json:"id"`
	QueueID        string             `json:"queue_id"`
	ProjectID      string             `json:"project_id"`
	PayloadJSON    json.RawMessage    `json:"payload_json"`
	Status         QueueMessageStatus `json:"status"`
	Attempts       int                `json:"attempts"`
	MaxRetries     int                `json:"max_retries"`
	NextRunAt      time.Time          `json:"next_run_at"`
	LastHTTPStatus int                `json:"last_http_status"`
	LastError      string             `json:"last_error"`
	LastDurationMs int                `json:"last_duration_ms"`
	CreatedAt      time.Time          `json:"created_at"`
	CompletedAt    *time.Time         `json:"completed_at,omitempty"`
}

// EmailTemplate is a reusable transactional email template with {{variable}} interpolation.
type EmailTemplate struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	Slug            string    `json:"slug"`
	Name            string    `json:"name"`
	SubjectTemplate string    `json:"subject_template"`
	HTMLTemplate    string    `json:"html_template"`
	TextTemplate    string    `json:"text_template"`
	FromName        string    `json:"from_name"`
	UpdatedAt       time.Time `json:"updated_at"`
	CreatedAt       time.Time `json:"created_at"`
}

// EmailDelivery records a single transactional email send attempt.
type EmailDelivery struct {
	ID                string    `json:"id"`
	ProjectID         string    `json:"project_id"`
	TemplateSlug      string    `json:"template_slug"`
	ToEmail           string    `json:"to_email"`
	SubjectRendered   string    `json:"subject_rendered"`
	Provider          string    `json:"provider"` // resend_live | sandbox
	Status            string    `json:"status"`   // sent | failed | sandbox_logged
	ProviderMessageID string    `json:"provider_message_id"`
	ErrorMessage      string    `json:"error_message"`
	CreatedAt         time.Time `json:"created_at"`
}
