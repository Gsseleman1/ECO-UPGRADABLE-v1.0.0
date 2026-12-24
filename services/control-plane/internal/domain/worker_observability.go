package domain

import "time"

// WorkerRuntimeLog is a persisted structured edge/worker/deploy/routing log entry (Upgrade 3).
type WorkerRuntimeLog struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	OrgID      string    `json:"org_id"`
	WorkerName string    `json:"worker_name"`
	Level      string    `json:"level"`  // info | warn | error
	Source     string    `json:"source"` // cloudflare_edge | deployment | webhook | routing | runtime
	Message    string    `json:"message"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	StatusCode int       `json:"status_code"`
	DurationMs float64   `json:"duration_ms"`
	RayID      string    `json:"ray_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// WorkerRuntimeLogFilter narrows worker runtime log queries.
type WorkerRuntimeLogFilter struct {
	ProjectID string
	Level     string // "" | "all" | "info" | "warn" | "error"
	Query     string
	Limit     int
}
