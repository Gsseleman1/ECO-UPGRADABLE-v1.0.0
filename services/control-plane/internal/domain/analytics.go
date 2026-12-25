package domain

import "time"

// AnalyticsPageview is a cookieless, zero-PII pageview event.
// No raw IP address is ever persisted; SessionHash is a daily salted SHA-256 hash.
type AnalyticsPageview struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Path         string    `json:"path"`
	ReferrerHost string    `json:"referrer_host"`
	Country      string    `json:"country"`
	DeviceType   string    `json:"device_type"` // desktop | mobile | tablet | bot
	Browser      string    `json:"browser"`
	SessionHash  string    `json:"session_hash"`
	StatusCode   int       `json:"status_code"`
	CreatedAt    time.Time `json:"created_at"`
}

// AnalyticsVital is a Core Web Vitals measurement (LCP, INP, CLS, FCP, TTFB).
type AnalyticsVital struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	Path        string    `json:"path"`
	MetricName  string    `json:"metric_name"`  // LCP | INP | CLS | FCP | TTFB
	MetricValue float64   `json:"metric_value"` // ms for LCP/INP/FCP/TTFB, unitless for CLS
	Rating      string    `json:"rating"`       // good | needs-improvement | poor
	DeviceType  string    `json:"device_type"`
	Country     string    `json:"country"`
	CreatedAt   time.Time `json:"created_at"`
}

// AnalyticsSettings controls per-project Edge Web Analytics & Speed Insights behavior.
type AnalyticsSettings struct {
	ProjectID        string    `json:"project_id"`
	Enabled          bool      `json:"enabled"`
	VitalsEnabled    bool      `json:"vitals_enabled"`
	AutoInjectBeacon bool      `json:"auto_inject_beacon"`
	SampleRate       float64   `json:"sample_rate"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// AnalyticsTimeBucket is one bucket in the pageview/visitor time-series.
type AnalyticsTimeBucket struct {
	Bucket    string `json:"bucket"`
	Pageviews int    `json:"pageviews"`
	Visitors  int    `json:"visitors"`
}

// AnalyticsTopItem represents an aggregated top page, referrer, device, or country.
type AnalyticsTopItem struct {
	Key      string `json:"key"`
	Count    int    `json:"count"`
	Visitors int    `json:"visitors,omitempty"`
}

// AnalyticsVitalSummary holds p75 and rating distribution for one Core Web Vital.
type AnalyticsVitalSummary struct {
	Metric              string  `json:"metric"`
	P75                 float64 `json:"p75"`
	Unit                string  `json:"unit"`
	Rating              string  `json:"rating"`
	GoodPct             float64 `json:"good_pct"`
	NeedsImprovementPct float64 `json:"needs_improvement_pct"`
	PoorPct             float64 `json:"poor_pct"`
	Samples             int     `json:"samples"`
}

// AnalyticsRatingDist holds overall Core Web Vitals rating distribution percentages.
type AnalyticsRatingDist struct {
	GoodPct             float64 `json:"good_pct"`
	NeedsImprovementPct float64 `json:"needs_improvement_pct"`
	PoorPct             float64 `json:"poor_pct"`
	TotalSamples        int     `json:"total_samples"`
}

// AnalyticsSummary is the aggregated dashboard response for GET /analytics/summary.
type AnalyticsSummary struct {
	ProjectID          string                  `json:"project_id"`
	Range              string                  `json:"range"`
	Pageviews          int                     `json:"pageviews"`
	UniqueVisitors     int                     `json:"unique_visitors"`
	ExperienceScore    int                     `json:"experience_score"`
	TimeSeries         []AnalyticsTimeBucket   `json:"time_series"`
	TopPages           []AnalyticsTopItem      `json:"top_pages"`
	TopReferrers       []AnalyticsTopItem      `json:"top_referrers"`
	Devices            []AnalyticsTopItem      `json:"devices"`
	Countries          []AnalyticsTopItem      `json:"countries"`
	Vitals             []AnalyticsVitalSummary `json:"vitals"`
	RatingDistribution AnalyticsRatingDist     `json:"rating_distribution"`
}
