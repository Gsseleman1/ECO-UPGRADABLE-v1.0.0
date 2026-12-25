package domain

import "time"

// ProjectAPIKey is a project-scoped publishable (anon) or admin (service_role) API key
// used by @popdeploy/sdk and client applications to access BaaS Auth, Auto-REST, and Realtime.
type ProjectAPIKey struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	Name       string     `json:"name"`
	Role       string     `json:"role"` // "anon" | "service_role"
	KeyPrefix  string     `json:"key_prefix"`
	KeyHash    string     `json:"-"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	RotatedFromKeyID string     `json:"rotated_from_key_id,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
}

// ProjectEndUser is an end-user account belonging to a developer's deployed application
// (distinct from PopDeploy platform developer accounts).
type ProjectEndUser struct {
	ID             string         `json:"id"`
	ProjectID      string         `json:"project_id"`
	Email          string         `json:"email"`
	Name           string         `json:"name"`
	PasswordHash   string         `json:"-"`
	Role           string         `json:"role"`
	Metadata       map[string]any `json:"metadata"`
	EmailConfirmed bool           `json:"email_confirmed"`
	Banned         bool           `json:"banned"`
	LastSignInAt   *time.Time     `json:"last_sign_in_at,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// ProjectRLSPolicy describes a Postgres Row-Level Security policy managed visually in PopDeploy.
type ProjectRLSPolicy struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	SchemaName string    `json:"schema_name"`
	TableName  string    `json:"table_name"`
	PolicyName string    `json:"policy_name"`
	Command    string    `json:"command"` // SELECT | INSERT | UPDATE | DELETE | ALL
	UsingExpr  string    `json:"using_expr"`
	CheckExpr  string    `json:"check_expr"`
	Roles      []string  `json:"roles"`
	Enabled    bool      `json:"enabled"`
	AppliedSQL string    `json:"applied_sql"`
	CreatedAt  time.Time `json:"created_at"`
}

// ProjectRealtimeEvent is a database row change emitted by Auto-REST mutations and streamed via SSE.
type ProjectRealtimeEvent struct {
	ID          int64          `json:"id"`
	ProjectID   string         `json:"project_id"`
	SchemaName  string         `json:"schema_name"`
	TableName   string         `json:"table_name"`
	EventType   string         `json:"event_type"` // INSERT | UPDATE | DELETE
	Record      map[string]any `json:"record"`
	OldRecord   map[string]any `json:"old_record"`
	ActorUserID string         `json:"actor_user_id,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}
