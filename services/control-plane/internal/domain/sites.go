package domain

import "time"

// SiteAssetFile represents one static asset inside a deployed Edge CDN bundle manifest.
type SiteAssetFile struct {
	Path         string `json:"path"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	ContentType  string `json:"content_type"`
	CacheControl string `json:"cache_control"`
	Immutable    bool   `json:"immutable"`
}

// SiteAssetManifest records an immutable multi-file static/SPA/SSR asset bundle for a project.
type SiteAssetManifest struct {
	ID           string          `json:"id"`
	ProjectID    string          `json:"project_id"`
	DeploymentID string          `json:"deployment_id"`
	BuildID      string          `json:"build_id"`
	Framework    string          `json:"framework"`
	SPAFallback  bool            `json:"spa_fallback"`
	FileCount    int             `json:"file_count"`
	TotalBytes   int64           `json:"total_bytes"`
	R2Prefix     string          `json:"r2_prefix"`
	PreviewURL   string          `json:"preview_url"`
	Files        []SiteAssetFile `json:"files"`
	IsActive     bool            `json:"is_active"`
	CreatedAt    time.Time       `json:"created_at"`
}

// SiteRoutingRule defines an edge redirect, rewrite, or custom response header rule.
type SiteRoutingRule struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"project_id"`
	RuleType      string    `json:"rule_type"` // redirect | rewrite | header
	SourcePattern string    `json:"source_pattern"`
	Destination   string    `json:"destination"`
	StatusCode    int       `json:"status_code"`
	HeaderName    string    `json:"header_name"`
	HeaderValue   string    `json:"header_value"`
	Priority      int       `json:"priority"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
}
