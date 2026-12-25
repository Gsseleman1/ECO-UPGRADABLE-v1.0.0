package domain

import "time"

// SQLSavedQuery stores a named, reusable SQL query scoped to a project database.
type SQLSavedQuery struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	DatabaseID string    `json:"database_id"`
	Name       string    `json:"name"`
	QuerySQL   string    `json:"query_sql"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// SQLQueryHistoryEntry records a single SQL execution in SQL Studio.
type SQLQueryHistoryEntry struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	DatabaseID   string    `json:"database_id"`
	UserID       string    `json:"user_id"`
	UserEmail    string    `json:"user_email"`
	QuerySQL     string    `json:"query_sql"`
	ReadOnly     bool      `json:"read_only"`
	RowCount     int       `json:"row_count"`
	DurationMs   int       `json:"duration_ms"`
	Status       string    `json:"status"` // ok | error
	ErrorMessage string    `json:"error_message,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}
