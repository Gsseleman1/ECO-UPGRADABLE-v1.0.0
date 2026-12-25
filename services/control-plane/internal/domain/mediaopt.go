package domain

import "time"

// ImageOptSettings configures per-project Edge Image Optimization behavior.
type ImageOptSettings struct {
	ProjectID       string    `json:"project_id"`
	OrgID           string    `json:"org_id"`
	Enabled         bool      `json:"enabled"`
	AllowedWidths   []int     `json:"allowed_widths"`
	DefaultQuality  int       `json:"default_quality"`
	AutoWebP        bool      `json:"auto_webp"`
	AutoAVIF        bool      `json:"auto_avif"`
	MaxFileSizeMB   int       `json:"max_file_size_mb"`
	CacheTTLSeconds int       `json:"cache_ttl_seconds"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// DefaultImageOptSettings returns sensible defaults for a project.
func DefaultImageOptSettings(orgID, projectID string) ImageOptSettings {
	return ImageOptSettings{
		ProjectID:       projectID,
		OrgID:           orgID,
		Enabled:         true,
		AllowedWidths:   []int{320, 640, 768, 1024, 1280, 1920},
		DefaultQuality:  80,
		AutoWebP:        true,
		AutoAVIF:        true,
		MaxFileSizeMB:   25,
		CacheTTLSeconds: 86400,
		UpdatedAt:       time.Now().UTC(),
	}
}

// StorageSignedToken represents a persisted HMAC-signed upload or download token record.
type StorageSignedToken struct {
	ID          string     `json:"id"`
	OrgID       string     `json:"org_id"`
	ProjectID   string     `json:"project_id"`
	BucketName  string     `json:"bucket_name"`
	ObjectKey   string     `json:"object_key"`
	Action      string     `json:"action"` // "upload" | "download"
	TokenHash   string     `json:"-"`
	ContentType string     `json:"content_type"`
	MaxBytes    int64      `json:"max_bytes"`
	ExpiresAt   time.Time  `json:"expires_at"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ImageTransformEvent records a single on-the-fly image optimization execution.
type ImageTransformEvent struct {
	ID               string    `json:"id"`
	OrgID            string    `json:"org_id"`
	ProjectID        string    `json:"project_id"`
	BucketName       string    `json:"bucket_name"`
	ObjectKey        string    `json:"object_key"`
	RequestedWidth   int       `json:"requested_width"`
	RequestedHeight  int       `json:"requested_height"`
	Quality          int       `json:"quality"`
	OutputFormat     string    `json:"output_format"`
	OriginalBytes    int64     `json:"original_bytes"`
	TransformedBytes int64     `json:"transformed_bytes"`
	CacheStatus      string    `json:"cache_status"` // "HIT" | "MISS"
	LatencyMs        int       `json:"latency_ms"`
	CreatedAt        time.Time `json:"created_at"`
}

// ImageTransformSummary aggregates transform telemetry for a project.
type ImageTransformSummary struct {
	ProjectID             string  `json:"project_id"`
	TotalTransforms       int64   `json:"total_transforms"`
	CacheHits             int64   `json:"cache_hits"`
	CacheMisses           int64   `json:"cache_misses"`
	CacheHitRatePct       float64 `json:"cache_hit_rate_pct"`
	OriginalBytesTotal    int64   `json:"original_bytes_total"`
	TransformedBytesTotal int64   `json:"transformed_bytes_total"`
	BandwidthSavedBytes   int64   `json:"bandwidth_saved_bytes"`
	BandwidthSavedPct     float64 `json:"bandwidth_saved_pct"`
	AvgLatencyMs          float64 `json:"avg_latency_ms"`
}
