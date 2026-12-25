package domain

import "time"

// SecurityAlert represents a durable security event or test alert scoped to an organization.
type SecurityAlert struct {
	ID             string         `json:"id"`
	OrgID          string         `json:"org_id"`
	Severity       string         `json:"severity"` // info | warning | critical
	Category       string         `json:"category"` // rate_limit | auth_lockout | quota | webhook_auth | config | test
	Title          string         `json:"title"`
	Message        string         `json:"message"`
	Metadata       map[string]any `json:"metadata"`
	AcknowledgedAt *time.Time     `json:"acknowledged_at,omitempty"`
	AcknowledgedBy string         `json:"acknowledged_by,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// OrgSecurityPolicy stores per-organization security alerting & auth hardening preferences.
type OrgSecurityPolicy struct {
	OrgID                 string    `json:"org_id"`
	AlertEmail            string    `json:"alert_email"`
	AlertWebhookURL       string    `json:"alert_webhook_url"`
	NotifyOnRateLimit     bool      `json:"notify_on_rate_limit"`
	NotifyOnAuthFailures  bool      `json:"notify_on_auth_failures"`
	NotifyOnQuotaExceeded bool      `json:"notify_on_quota_exceeded"`
	RequireVerifiedEmail  bool      `json:"require_verified_email"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// DefaultOrgSecurityPolicy returns sensible defaults when an org has not yet customized its policy.
func DefaultOrgSecurityPolicy(orgID string) OrgSecurityPolicy {
	return OrgSecurityPolicy{
		OrgID:                 orgID,
		NotifyOnRateLimit:     true,
		NotifyOnAuthFailures:  true,
		NotifyOnQuotaExceeded: true,
		RequireVerifiedEmail:  false,
	}
}

// SecurityRateLimits exposes active per-route-class rate limits in requests per minute.
type SecurityRateLimits struct {
	AuthPerMin    int `json:"auth_per_min"`
	APIPerMin     int `json:"api_per_min"`
	WebhookPerMin int `json:"webhook_per_min"`
}

// SecurityPosture summarizes active control-plane hardening configuration.
type SecurityPosture struct {
	DemoLoginEnabled        bool               `json:"demo_login_enabled"`
	QuotaEnforcementEnabled bool               `json:"quota_enforcement_enabled"`
	RateLimitEnabled        bool               `json:"rate_limit_enabled"`
	RateLimits              SecurityRateLimits `json:"rate_limits"`
	EncryptionConfigured    bool               `json:"encryption_configured"`
	JWTSecretStrong         bool               `json:"jwt_secret_strong"`
	CORSRestricted          bool               `json:"cors_restricted"`
	EmailDeliveryMode       string             `json:"email_delivery_mode"`
	TurnstileEnabled        bool               `json:"turnstile_enabled"`
}

// SecurityCheck is a single scored production-readiness item.
type SecurityCheck struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Status      string `json:"status"` // pass | warn | fail
	Detail      string `json:"detail"`
	Remediation string `json:"remediation"`
}

// SecurityOverview is returned by GET /api/v1/orgs/{orgId}/security/overview.
type SecurityOverview struct {
	Score                int               `json:"score"`
	Grade                string            `json:"grade"`
	Posture              SecurityPosture   `json:"posture"`
	Checks               []SecurityCheck   `json:"checks"`
	Policy               OrgSecurityPolicy `json:"policy"`
	UnacknowledgedAlerts int               `json:"unacknowledged_alerts"`
}
