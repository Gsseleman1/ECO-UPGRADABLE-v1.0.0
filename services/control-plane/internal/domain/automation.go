package domain

import "time"

// CronJob defines a scheduled HTTP/Worker invocation owned by a project.
type CronJob struct {
	ID            string            `json:"id"`
	ProjectID     string            `json:"project_id"`
	Name          string            `json:"name"`
	ScheduleCron  string            `json:"schedule_cron"`
	Timezone      string            `json:"timezone"`
	TargetURL     string            `json:"target_url"`
	HTTPMethod    string            `json:"http_method"`
	Headers       map[string]string `json:"headers"`
	PayloadJSON   string            `json:"payload_json"`
	SigningSecret string            `json:"signing_secret,omitempty"`
	Enabled       bool              `json:"enabled"`
	LastRunAt     *time.Time        `json:"last_run_at,omitempty"`
	LastStatus    string            `json:"last_status"`
	NextRunAt     *time.Time        `json:"next_run_at,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
}

// CronJobRun records a single scheduled or manual execution of a CronJob.
type CronJobRun struct {
	ID              string     `json:"id"`
	CronJobID       string     `json:"cron_job_id"`
	ProjectID       string     `json:"project_id"`
	TriggerSource   string     `json:"trigger_source"`
	Status          string     `json:"status"`
	HTTPStatus      int        `json:"http_status"`
	DurationMS      int        `json:"duration_ms"`
	ResponseSnippet string     `json:"response_snippet,omitempty"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}

// DBEventWebhook binds Postgres table mutations (INSERT/UPDATE/DELETE) to a signed Worker/HTTP webhook.
type DBEventWebhook struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"project_id"`
	Name            string     `json:"name"`
	TableName       string     `json:"table_name"`
	Events          []string   `json:"events"`
	TargetURL       string     `json:"target_url"`
	SigningSecret   string     `json:"signing_secret,omitempty"`
	Enabled         bool       `json:"enabled"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
	LastStatus      string     `json:"last_status"`
	TotalDeliveries int        `json:"total_deliveries"`
	CreatedAt       time.Time  `json:"created_at"`
}
