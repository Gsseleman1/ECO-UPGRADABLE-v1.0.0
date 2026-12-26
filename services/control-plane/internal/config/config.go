package config

import (
	"github.com/eco-upgradable/control-plane/internal/databases"
	"os"
	"strings"
	"time"
)

type Config struct {
	Port               string
	Env                string
	DatabaseURL        string
	JWTSecret          string
	CORSAllowedOrigins []string
	R2AccountID        string
	R2Endpoint         string

	// Batch 2
	NATSURL        string
	RedisURL       string
	R2Mode         string
	CFAccountID    string
	CFAPIToken     string
	R2AccessKeyID  string
	R2SecretKey    string
	JobStepDelayMs int

	// Batch 4
	WebhookMode string

	// Batch 5
	EncryptionKey string

	// Batch 6
	EncryptionKeys   string
	DeployMode       string
	RevealRateLimit  int
	RevealRateWindow time.Duration

	// Batch 7
	APIRateLimit  int
	APIRateWindow time.Duration

	// Phase 2 Batch 1
	BundleDir string

	// Phase 2 Batch 2 & Production Batch 1
	DBProvisionMode   string
	DBIsolationMode   string
	BackupDir         string
	TenantDatabaseURL string

	// Phase 2 Batch 3
	PaymentMode          string
	PaymentWebhookSecret string

	// Production Batch 2 (v1.0.0): Observability retention defaults
	LogRetentionDays       int
	MetricRetentionDays    int
	ObservabilityAutoPrune bool

	// CloudflareWorkersSubdomain overrides the account's *.workers.dev subdomain (e.g. "popdeployhq").
	CloudflareWorkersSubdomain string

	// Milestone 1: real sign-up, passwords & email verification
	AuthAllowDemoLogin    bool   // AUTH_ALLOW_DEMO_LOGIN (default true): passwordless login for accounts without a password
	AuthAllowDemoLoginSet bool   // true when AUTH_ALLOW_DEMO_LOGIN was provided explicitly (zero-value Config keeps the default true)
	ResendAPIKey          string // RESEND_API_KEY (optional): enables real email delivery via Resend
	EmailFrom             string // EMAIL_FROM
	ConsolePublicURL      string // CONSOLE_PUBLIC_URL: base URL for verification & reset links

	// Milestone 2: real tenant Postgres databases via the Neon API
	DatabaseProvisionerMode string // DATABASE_PROVISIONER_MODE: stub (default) | live
	NeonAPIKey              string // NEON_API_KEY (optional; required for live)
	NeonAPIBaseURL          string // NEON_API_BASE_URL (default https://console.neon.tech/api/v2)
	NeonDefaultRegion       string // NEON_DEFAULT_REGION (default aws-us-east-1)
	NeonOrgID               string // NEON_ORG_ID (optional; required for organization API keys)

	// Milestone 3: real billing & payments (Stripe + East Africa mobile money via Flutterwave)
	BillingProviderMode    string // BILLING_PROVIDER_MODE: stub (default) | live
	StripeSecretKey        string // STRIPE_SECRET_KEY
	StripeWebhookSecret    string // STRIPE_WEBHOOK_SECRET
	StripePricePro         string // STRIPE_PRICE_PRO
	StripePriceTeam        string // STRIPE_PRICE_TEAM (Enterprise plan price; alias STRIPE_PRICE_ENTERPRISE)
	StripeAPIBaseURL       string // STRIPE_API_BASE_URL (default https://api.stripe.com)
	FlutterwaveSecretKey   string // FLUTTERWAVE_SECRET_KEY
	FlutterwaveWebhookHash string // FLUTTERWAVE_WEBHOOK_HASH (dashboard "secret hash", sent as verif-hash)
	FlutterwaveAPIBaseURL  string // FLUTTERWAVE_API_BASE_URL (default https://api.flutterwave.com/v3)

	// Milestone 4: custom domains & branded URLs
	CustomDomainMode   string // CUSTOM_DOMAIN_MODE: stub (default) | live (Cloudflare for SaaS custom hostnames)
	CloudflareZoneID   string // CLOUDFLARE_ZONE_ID (optional; zone hosting custom hostnames)
	PopDeployAppDomain string // POPDEPLOY_APP_DOMAIN (optional; e.g. popdeploy.dev)

	// Upgrade 1: free-tier quota guardrails
	QuotaEnforcementEnabled    bool // QUOTA_ENFORCEMENT_ENABLED (default true): enforce per-plan resource limits
	QuotaEnforcementEnabledSet bool // true when QUOTA_ENFORCEMENT_ENABLED was provided explicitly (zero-value Config keeps the default true)

	// Upgrade 2: GitHub auto-deploy & branch previews
	APIPublicURL string // API_PUBLIC_URL (optional; e.g. https://api.popdeploy.dev)

	// Upgrade 4: production hardening — per-route rate limits
	RateLimitEnabled       bool // RATE_LIMIT_ENABLED (default true)
	RateLimitEnabledSet    bool // true when RATE_LIMIT_ENABLED was explicitly provided
	RateLimitAuthPerMin    int  // RATE_LIMIT_AUTH_PER_MIN (default 30)
	RateLimitAPIPerMin     int  // RATE_LIMIT_API_PER_MIN (default 300)
	RateLimitWebhookPerMin int  // RATE_LIMIT_WEBHOOK_PER_MIN (default 120)

	// Upgrade 6: OAuth 2.0 sign-in (GitHub & Google)
	GitHubOAuthClientID     string // GITHUB_OAUTH_CLIENT_ID
	GitHubOAuthClientSecret string // GITHUB_OAUTH_CLIENT_SECRET
	GoogleOAuthClientID     string // GOOGLE_OAUTH_CLIENT_ID
	GoogleOAuthClientSecret string // GOOGLE_OAUTH_CLIENT_SECRET

	// Upgrade 9: SSRF guard — private/loopback probes disabled by default in production
	AllowPrivateNetworkProbes bool // ALLOW_PRIVATE_NETWORK_PROBES (default false)
	// Upgrade 35: Automatic background synthetic journey probes
	ProbesEnabled bool          // POPDEPLOY_PROBES_ENABLED (default true)
	ProbeInterval time.Duration // POPDEPLOY_PROBE_INTERVAL (default 15m)

	// Upgrade 10: Cloudflare Turnstile bot protection
	TurnstileSiteKey   string // TURNSTILE_SITE_KEY
	TurnstileSecretKey string // TURNSTILE_SECRET_KEY
	TurnstileVerifyURL string // TURNSTILE_VERIFY_URL

	// Upgrade 15: Git-to-Build Pipeline & PR Preview Comments
	GitHubToken            string // GITHUB_TOKEN (optional; enables PR preview comments)
	GitHubAPIBaseURL       string // GITHUB_API_BASE_URL (default https://api.github.com)
	AllowLocalRepoFixtures bool   // ALLOW_LOCAL_REPO_FIXTURES (default false; allows file:// git fixtures in tests/dev)
}

func Load() Config {
	envName := strings.ToLower(strings.TrimSpace(getEnv("ENVIRONMENT", getEnv("ENV", "development"))))
	defaultOrigins := "https://popdeploy.dev,https://www.popdeploy.dev,http://localhost:3000,http://127.0.0.1:3000"
	if envName == "production" || envName == "prod" {
		defaultOrigins = "https://popdeploy.dev,https://www.popdeploy.dev"
	}
	originsRaw := getEnv("CORS_ALLOWED_ORIGINS", defaultOrigins)
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	return Config{
		Port:                       getEnv("PORT", "8080"),
		Env:                        envName,
		DatabaseURL:                os.Getenv("DATABASE_URL"),
		JWTSecret:                  getEnv("JWT_SECRET", "eco-dev-hmac-secret-change-in-production"),
		CORSAllowedOrigins:         origins,
		R2AccountID:                getEnv("R2_ACCOUNT_ID", getEnv("CLOUDFLARE_ACCOUNT_ID", "demo-cf-account-001")),
		R2Endpoint:                 getEnv("R2_ENDPOINT", "https://"+getEnv("CLOUDFLARE_ACCOUNT_ID", getEnv("R2_ACCOUNT_ID", "demo-cf-account-001"))+".r2.cloudflarestorage.com"),
		NATSURL:                    os.Getenv("NATS_URL"),
		RedisURL:                   os.Getenv("REDIS_URL"),
		R2Mode:                     strings.ToLower(getEnv("CLOUDFLARE_R2_MODE", getEnv("R2_MODE", "stub"))),
		CFAccountID:                getEnv("CLOUDFLARE_ACCOUNT_ID", getEnv("R2_ACCOUNT_ID", "demo-cf-account-001")),
		CFAPIToken:                 os.Getenv("CLOUDFLARE_API_TOKEN"),
		R2AccessKeyID:              getEnv("R2_ACCESS_KEY_ID", os.Getenv("CLOUDFLARE_R2_ACCESS_KEY_ID")),
		R2SecretKey:                getEnv("R2_SECRET_ACCESS_KEY", os.Getenv("CLOUDFLARE_R2_SECRET_ACCESS_KEY")),
		JobStepDelayMs:             getEnvInt("JOB_STEP_DELAY_MS", 400),
		WebhookMode:                strings.ToLower(getEnv("WEBHOOK_MODE", "stub")),
		EncryptionKey:              os.Getenv("ECO_ENCRYPTION_KEY"),
		EncryptionKeys:             os.Getenv("ECO_ENCRYPTION_KEYS"),
		DeployMode:                 strings.ToLower(getEnv("CLOUDFLARE_DEPLOY_MODE", "stub")),
		CloudflareWorkersSubdomain: NormalizeWorkersSubdomain(os.Getenv("CLOUDFLARE_WORKERS_SUBDOMAIN")),
		RevealRateLimit:            getEnvInt("ECO_REVEAL_RATE_LIMIT", 5),
		RevealRateWindow:           time.Minute,
		APIRateLimit:               getEnvInt("ECO_API_RATE_LIMIT", 300),
		APIRateWindow:              time.Minute,
		BundleDir:                  getEnv("ECO_BUNDLE_DIR", "/tmp/eco-bundles"),
		DBProvisionMode:            strings.ToLower(getEnv("ECO_DB_PROVISION_MODE", "stub")),
		DBIsolationMode:            strings.ToLower(getEnv("ECO_DB_ISOLATION_MODE", "schema")),
		BackupDir:                  databases.ResolveConfiguredBackupDir(getEnv("ECO_BACKUP_DIR", os.Getenv("BACKUP_DIR"))),
		TenantDatabaseURL:          getEnv("ECO_TENANT_DATABASE_URL", os.Getenv("DATABASE_URL")),
		PaymentMode:                strings.ToLower(getEnv("PAYMENT_MODE", "stub")),
		PaymentWebhookSecret:       getEnv("ECO_PAYMENT_WEBHOOK_SECRET", "whsec_eco_dev_payment_placeholder"),
		LogRetentionDays:           getEnvInt("ECO_LOG_RETENTION_DAYS", 30),
		MetricRetentionDays:        getEnvInt("ECO_METRIC_RETENTION_DAYS", 90),
		ObservabilityAutoPrune:     getEnvBool("ECO_OBSERVABILITY_AUTO_PRUNE", true),
		AuthAllowDemoLogin:         getEnvBool("AUTH_ALLOW_DEMO_LOGIN", true),
		AuthAllowDemoLoginSet:      strings.TrimSpace(os.Getenv("AUTH_ALLOW_DEMO_LOGIN")) != "",
		ResendAPIKey:               strings.TrimSpace(os.Getenv("RESEND_API_KEY")),
		EmailFrom:                  getEnv("EMAIL_FROM", "PopDeploy <noreply@popdeploy.dev>"),
		ConsolePublicURL:           strings.TrimRight(getEnv("CONSOLE_PUBLIC_URL", "http://localhost:3000"), "/"),
		DatabaseProvisionerMode:    strings.ToLower(getEnv("DATABASE_PROVISIONER_MODE", "stub")),
		NeonAPIKey:                 strings.TrimSpace(os.Getenv("NEON_API_KEY")),
		NeonAPIBaseURL:             strings.TrimRight(getEnv("NEON_API_BASE_URL", "https://console.neon.tech/api/v2"), "/"),
		NeonDefaultRegion:          strings.ToLower(getEnv("NEON_DEFAULT_REGION", "aws-us-east-1")),
		NeonOrgID:                  strings.TrimSpace(os.Getenv("NEON_ORG_ID")),
		BillingProviderMode:        strings.ToLower(getEnv("BILLING_PROVIDER_MODE", "stub")),
		StripeSecretKey:            strings.TrimSpace(os.Getenv("STRIPE_SECRET_KEY")),
		StripeWebhookSecret:        strings.TrimSpace(os.Getenv("STRIPE_WEBHOOK_SECRET")),
		StripePricePro:             strings.TrimSpace(os.Getenv("STRIPE_PRICE_PRO")),
		StripePriceTeam:            firstNonEmpty(os.Getenv("STRIPE_PRICE_TEAM"), os.Getenv("STRIPE_PRICE_ENTERPRISE")),
		StripeAPIBaseURL:           strings.TrimRight(getEnv("STRIPE_API_BASE_URL", "https://api.stripe.com"), "/"),
		FlutterwaveSecretKey:       strings.TrimSpace(os.Getenv("FLUTTERWAVE_SECRET_KEY")),
		FlutterwaveWebhookHash:     strings.TrimSpace(os.Getenv("FLUTTERWAVE_WEBHOOK_HASH")),
		FlutterwaveAPIBaseURL:      strings.TrimRight(getEnv("FLUTTERWAVE_API_BASE_URL", "https://api.flutterwave.com/v3"), "/"),
		CustomDomainMode:           strings.ToLower(getEnv("CUSTOM_DOMAIN_MODE", "stub")),
		CloudflareZoneID:           strings.TrimSpace(os.Getenv("CLOUDFLARE_ZONE_ID")),
		PopDeployAppDomain:         NormalizeAppDomain(os.Getenv("POPDEPLOY_APP_DOMAIN")),
		QuotaEnforcementEnabled:    getEnvBool("QUOTA_ENFORCEMENT_ENABLED", true),
		QuotaEnforcementEnabledSet: strings.TrimSpace(os.Getenv("QUOTA_ENFORCEMENT_ENABLED")) != "",
		APIPublicURL:               strings.TrimRight(strings.TrimSpace(os.Getenv("API_PUBLIC_URL")), "/"),
		RateLimitEnabled:           getEnvBool("RATE_LIMIT_ENABLED", true),
		RateLimitEnabledSet:        strings.TrimSpace(os.Getenv("RATE_LIMIT_ENABLED")) != "",
		RateLimitAuthPerMin:        getEnvInt("RATE_LIMIT_AUTH_PER_MIN", 30),
		RateLimitAPIPerMin:         getEnvInt("RATE_LIMIT_API_PER_MIN", 0),
		RateLimitWebhookPerMin:     getEnvInt("RATE_LIMIT_WEBHOOK_PER_MIN", 120),
		GitHubOAuthClientID:        strings.TrimSpace(os.Getenv("GITHUB_OAUTH_CLIENT_ID")),
		GitHubOAuthClientSecret:    strings.TrimSpace(os.Getenv("GITHUB_OAUTH_CLIENT_SECRET")),
		GoogleOAuthClientID:        strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_CLIENT_ID")),
		GoogleOAuthClientSecret:    strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_CLIENT_SECRET")),
		AllowPrivateNetworkProbes:  getEnvBool("ALLOW_PRIVATE_NETWORK_PROBES", false),
		ProbesEnabled:              getEnvBool("POPDEPLOY_PROBES_ENABLED", true),
		ProbeInterval:              getEnvDuration("POPDEPLOY_PROBE_INTERVAL", 15*time.Minute),
		TurnstileSiteKey:           strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileSecretKey:         strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),
		TurnstileVerifyURL:         getEnv("TURNSTILE_VERIFY_URL", "https://challenges.cloudflare.com/turnstile/v0/siteverify"),
		GitHubToken:                strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		GitHubAPIBaseURL:           strings.TrimRight(getEnv("GITHUB_API_BASE_URL", "https://api.github.com"), "/"),
		AllowLocalRepoFixtures:     getEnvBool("ALLOW_LOCAL_REPO_FIXTURES", false),
	}
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		n := 0
		for _, c := range v {
			if c < '0' || c > '9' {
				return fallback
			}
			n = n*10 + int(c-'0')
		}
		return n
	}
	return fallback
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

// NormalizeWorkersSubdomain accepts "popdeployhq", "PopDeployHQ.workers.dev" or
// "https://popdeployhq.workers.dev/" and returns the bare subdomain label ("popdeployhq").
func NormalizeWorkersSubdomain(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	v = strings.Trim(v, "/.")
	v = strings.TrimSuffix(v, ".workers.dev")
	return strings.Trim(v, "/.")
}

// DemoLoginAllowed reports whether passwordless login is allowed for accounts without a password.
// Defaults to true unless AUTH_ALLOW_DEMO_LOGIN was explicitly set to a false value, so Config
// literals built by existing tests keep the historical passwordless login behavior.
func (c Config) DemoLoginAllowed() bool {
	if !c.AuthAllowDemoLoginSet && !c.AuthAllowDemoLogin {
		return true
	}
	return c.AuthAllowDemoLogin
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// NormalizeAppDomain accepts "popdeploy.dev", "https://popdeploy.dev/" or ".popdeploy.dev" and
// returns the bare lowercased domain ("popdeploy.dev").
func NormalizeAppDomain(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	if i := strings.IndexAny(v, "/?#"); i >= 0 {
		v = v[:i]
	}
	return strings.Trim(v, ".")
}

// QuotaEnforcement reports whether per-plan resource limits are enforced.
// Defaults to true unless QUOTA_ENFORCEMENT_ENABLED was explicitly set to a false value, so
// Config literals built by existing tests get the production default.
func (c Config) QuotaEnforcement() bool {
	if !c.QuotaEnforcementEnabledSet && !c.QuotaEnforcementEnabled {
		return true
	}
	return c.QuotaEnforcementEnabled
}

// RateLimitEffective reports whether per-route rate limiting is enabled.
// Defaults to true unless RATE_LIMIT_ENABLED was explicitly set to false.
func (c Config) RateLimitEffective() bool {
	if !c.RateLimitEnabledSet && !c.RateLimitEnabled {
		return true
	}
	return c.RateLimitEnabled
}

// EffectiveRateLimitAuth returns the auth route-class requests/minute limit (default 30).
func (c Config) EffectiveRateLimitAuth() int {
	if c.RateLimitAuthPerMin > 0 {
		return c.RateLimitAuthPerMin
	}
	return 30
}

// EffectiveRateLimitAPI returns the general API route-class requests/minute limit (default 300).
func (c Config) EffectiveRateLimitAPI() int {
	if c.RateLimitAPIPerMin > 0 {
		return c.RateLimitAPIPerMin
	}
	if c.APIRateLimit > 0 {
		return c.APIRateLimit
	}
	return 300
}

// EffectiveRateLimitWebhook returns the webhook route-class requests/minute limit (default 120).
func (c Config) EffectiveRateLimitWebhook() int {
	if c.RateLimitWebhookPerMin > 0 {
		return c.RateLimitWebhookPerMin
	}
	return 120
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
