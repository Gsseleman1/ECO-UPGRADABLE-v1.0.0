package domain

import "time"

// FeatureFlagVariant represents one weighted variant of a feature flag or A/B experiment.
type FeatureFlagVariant struct {
	Name    string `json:"name"`
	Weight  int    `json:"weight"`
	Payload any    `json:"payload,omitempty"`
}

// FeatureFlagTargetingRule routes matching subjects to a specific variant before rollout bucketing.
type FeatureFlagTargetingRule struct {
	Attribute string   `json:"attribute"` // country | user_id | email_domain | device
	Operator  string   `json:"operator"`  // in | equals | contains
	Values    []string `json:"values"`
	Variant   string   `json:"variant"`
}

// FeatureFlag is a project-scoped edge feature flag, multivariate rollout, or A/B experiment.
type FeatureFlag struct {
	ID             string                     `json:"id"`
	ProjectID      string                     `json:"project_id"`
	Key            string                     `json:"key"`
	Name           string                     `json:"name"`
	Description    string                     `json:"description"`
	FlagType       string                     `json:"flag_type"` // boolean | multivariate | experiment
	Enabled        bool                       `json:"enabled"`
	KillSwitched   bool                       `json:"kill_switched"`
	RolloutPercent int                        `json:"rollout_percent"`
	DefaultVariant string                     `json:"default_variant"`
	Variants       []FeatureFlagVariant       `json:"variants"`
	TargetingRules []FeatureFlagTargetingRule `json:"targeting_rules"`
	Version        int                        `json:"version"`
	UpdatedAt      time.Time                  `json:"updated_at"`
	CreatedAt      time.Time                  `json:"created_at"`
}

// FeatureFlagEvent records an exposure or conversion event with optional Core Web Vitals LCP ms.
type FeatureFlagEvent struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	FlagKey         string    `json:"flag_key"`
	Variant         string    `json:"variant"`
	EventType       string    `json:"event_type"` // exposure | conversion
	SubjectHash     string    `json:"subject_hash"`
	Country         string    `json:"country"`
	DeviceType      string    `json:"device_type"`
	LCPMs           *float64  `json:"lcp_ms,omitempty"`
	ConversionValue *float64  `json:"conversion_value,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// FeatureFlagEvaluation is the deterministic Edge evaluation outcome for a single flag.
type FeatureFlagEvaluation struct {
	Key      string `json:"key"`
	Variant  string `json:"variant"`
	Enabled  bool   `json:"enabled"`
	Payload  any    `json:"payload,omitempty"`
	Reason   string `json:"reason"`
	Bucket   int    `json:"bucket"`
	Version  int    `json:"version"`
	FlagType string `json:"flag_type"`
}

// FeatureFlagVariantResult aggregates A/B conversion lift and Upgrade 20 LCP per variant.
type FeatureFlagVariantResult struct {
	Variant        string  `json:"variant"`
	Exposures      int     `json:"exposures"`
	Conversions    int     `json:"conversions"`
	ConversionRate float64 `json:"conversion_rate"`
	LiftPct        float64 `json:"lift_pct"`
	Confidence     string  `json:"confidence"`
	AvgLCPMs       float64 `json:"avg_lcp_ms"`
	LCPSamples     int     `json:"lcp_samples"`
	TotalValue     float64 `json:"total_value"`
}

// FeatureFlagResults summarizes A/B experiment telemetry for one flag over a time window.
type FeatureFlagResults struct {
	FlagID           string                     `json:"flag_id"`
	FlagKey          string                     `json:"flag_key"`
	FlagName         string                     `json:"flag_name"`
	FlagType         string                     `json:"flag_type"`
	Range            string                     `json:"range"`
	ControlVariant   string                     `json:"control_variant"`
	TotalExposures   int                        `json:"total_exposures"`
	TotalConversions int                        `json:"total_conversions"`
	Variants         []FeatureFlagVariantResult `json:"variants"`
}
