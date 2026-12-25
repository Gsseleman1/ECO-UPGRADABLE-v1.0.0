package domain

import "time"

// ProjectBuildConfig stores per-project Git-to-Build pipeline configuration (Upgrade 15).
type ProjectBuildConfig struct {
	ProjectID         string    `json:"project_id"`
	Framework         string    `json:"framework"`
	RootDirectory     string    `json:"root_directory"`
	InstallCommand    string    `json:"install_command"`
	BuildCommand      string    `json:"build_command"`
	OutputDirectory   string    `json:"output_directory"`
	EntryFile         string    `json:"entry_file"`
	NodeVersion       string    `json:"node_version"`
	AutoDetect        bool      `json:"auto_detect"`
	PRCommentsEnabled bool      `json:"pr_comments_enabled"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// DefaultBuildConfig returns the default auto-detect build configuration for a project.
func DefaultBuildConfig(projectID string) ProjectBuildConfig {
	return ProjectBuildConfig{
		ProjectID:         projectID,
		Framework:         "auto",
		RootDirectory:     "",
		InstallCommand:    "npm ci",
		BuildCommand:      "npm run build",
		OutputDirectory:   "dist",
		EntryFile:         "",
		NodeVersion:       "20",
		AutoDetect:        true,
		PRCommentsEnabled: true,
		UpdatedAt:         time.Now().UTC(),
	}
}

// BuildRun represents one execution of the Git-to-Build pipeline (Upgrade 15).
type BuildRun struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"project_id"`
	DeploymentID    string     `json:"deployment_id,omitempty"`
	RepoURL         string     `json:"repo_url,omitempty"`
	Branch          string     `json:"branch"`
	CommitSHA       string     `json:"commit_sha,omitempty"`
	PRNumber        int        `json:"pr_number,omitempty"`
	TriggerSource   string     `json:"trigger_source"`
	Framework       string     `json:"framework"`
	Status          string     `json:"status"` // queued | running | succeeded | failed | cancelled
	InstallCommand  string     `json:"install_command,omitempty"`
	BuildCommand    string     `json:"build_command,omitempty"`
	OutputDirectory string     `json:"output_directory,omitempty"`
	DurationMs      int        `json:"duration_ms"`
	PreviewURL      string     `json:"preview_url,omitempty"`
	PRCommentURL    string     `json:"pr_comment_url,omitempty"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// BuildRunLog is a single streamed log line produced by a build step (Upgrade 15).
type BuildRunLog struct {
	ID        int64     `json:"id"`
	BuildID   string    `json:"build_id"`
	Seq       int       `json:"seq"`
	Step      string    `json:"step"`
	Stream    string    `json:"stream"` // stdout | stderr | system
	Line      string    `json:"line"`
	CreatedAt time.Time `json:"created_at"`
}
