package config

import (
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
}

func Load() Config {
	originsRaw := getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://127.0.0.1:3000")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	return Config{
		Port:                       getEnv("PORT", "8080"),
		Env:                        getEnv("ENV", "development"),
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
		BackupDir:                  getEnv("ECO_BACKUP_DIR", "/tmp/eco-backups"),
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
