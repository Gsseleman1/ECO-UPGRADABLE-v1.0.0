package security

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const defaultDevJWTSecret = "eco-dev-hmac-secret-change-in-production"

type Handler struct {
	Store      store.Store
	Config     config.Config
	Mailer     identity.Mailer
	HTTPClient *http.Client
	Logger     *slog.Logger
}

func NewHandler(st store.Store, cfg config.Config, mailer identity.Mailer, logger *slog.Logger) *Handler {
	return &Handler{
		Store:      st,
		Config:     cfg,
		Mailer:     mailer,
		HTTPClient: httputil.NewSafeHTTPClient(5*time.Second, cfg.AllowPrivateNetworkProbes),
		Logger:     logger,
	}
}

func (h *Handler) evaluatePosture() (domain.SecurityPosture, []domain.SecurityCheck, int, string) {
	cfg := h.Config
	demoEnabled := cfg.DemoLoginAllowed()
	quotaEnabled := cfg.QuotaEnforcement()
	rateEnabled := cfg.RateLimitEffective()
	encConfigured := strings.TrimSpace(cfg.EncryptionKey) != "" || strings.TrimSpace(cfg.EncryptionKeys) != ""
	jwtStrong := len(strings.TrimSpace(cfg.JWTSecret)) >= 32 && strings.TrimSpace(cfg.JWTSecret) != defaultDevJWTSecret
	corsRestricted := isCORSRestricted(cfg.CORSAllowedOrigins)
	emailMode := "log"
	if strings.TrimSpace(cfg.ResendAPIKey) != "" {
		emailMode = "resend_live"
	}

	posture := domain.SecurityPosture{
		DemoLoginEnabled:        demoEnabled,
		QuotaEnforcementEnabled: quotaEnabled,
		RateLimitEnabled:        rateEnabled,
		RateLimits: domain.SecurityRateLimits{
			AuthPerMin:    cfg.EffectiveRateLimitAuth(),
			APIPerMin:     cfg.EffectiveRateLimitAPI(),
			WebhookPerMin: cfg.EffectiveRateLimitWebhook(),
		},
		EncryptionConfigured: encConfigured,
		JWTSecretStrong:      jwtStrong,
		CORSRestricted:       corsRestricted,
		EmailDeliveryMode:    emailMode,
		TurnstileEnabled:     strings.TrimSpace(h.Config.TurnstileSiteKey) != "" && strings.TrimSpace(h.Config.TurnstileSecretKey) != "",
	}

	type weightedCheck struct {
		check  domain.SecurityCheck
		weight int
	}
	items := []weightedCheck{
		{
			weight: 20,
			check: func() domain.SecurityCheck {
				if !demoEnabled {
					return domain.SecurityCheck{
						Key: "demo_login", Label: "Demo Login Disabled", Status: "pass",
						Detail:      "Passwordless demo sign-in is disabled; accounts must authenticate with passwords or SSO.",
						Remediation: "Keep AUTH_ALLOW_DEMO_LOGIN=false in production.",
					}
				}
				return domain.SecurityCheck{
					Key: "demo_login", Label: "Demo Login Disabled", Status: "warn",
					Detail:      "Passwordless demo login is currently enabled (recommended for local dev only).",
					Remediation: "Set AUTH_ALLOW_DEMO_LOGIN=false on Railway to lock down production sign-in.",
				}
			}(),
		},
		{
			weight: 15,
			check: func() domain.SecurityCheck {
				if rateEnabled {
					return domain.SecurityCheck{
						Key: "rate_limiting", Label: "Per-Route Rate Limiting", Status: "pass",
						Detail: fmt.Sprintf("Active limits: Auth %d/min, API %d/min, Webhooks %d/min.",
							posture.RateLimits.AuthPerMin, posture.RateLimits.APIPerMin, posture.RateLimits.WebhookPerMin),
						Remediation: "Tune RATE_LIMIT_AUTH_PER_MIN, RATE_LIMIT_API_PER_MIN, RATE_LIMIT_WEBHOOK_PER_MIN as needed.",
					}
				}
				return domain.SecurityCheck{
					Key: "rate_limiting", Label: "Per-Route Rate Limiting", Status: "fail",
					Detail:      "Rate limiting is disabled; auth and API endpoints are unprotected from bursts.",
					Remediation: "Set RATE_LIMIT_ENABLED=true on Railway.",
				}
			}(),
		},
		{
			weight: 10,
			check: func() domain.SecurityCheck {
				if quotaEnabled {
					return domain.SecurityCheck{
						Key: "quota_enforcement", Label: "Plan Quota Guardrails", Status: "pass",
						Detail:      "Free-tier resource caps are enforced across projects, databases, buckets, domains, and daily deploys.",
						Remediation: "Keep QUOTA_ENFORCEMENT_ENABLED=true.",
					}
				}
				return domain.SecurityCheck{
					Key: "quota_enforcement", Label: "Plan Quota Guardrails", Status: "warn",
					Detail:      "Per-plan resource quota enforcement is currently disabled.",
					Remediation: "Set QUOTA_ENFORCEMENT_ENABLED=true on Railway.",
				}
			}(),
		},
		{
			weight: 15,
			check: func() domain.SecurityCheck {
				if encConfigured {
					return domain.SecurityCheck{
						Key: "encryption_keys", Label: "Secret Encryption Key Ring", Status: "pass",
						Detail:      "AES-256-GCM encryption key is configured for env vars, webhook secrets, and DB credentials.",
						Remediation: "Rotate via ECO_ENCRYPTION_KEYS when needed.",
					}
				}
				return domain.SecurityCheck{
					Key: "encryption_keys", Label: "Secret Encryption Key Ring", Status: "warn",
					Detail:      "No explicit ECO_ENCRYPTION_KEY configured; falling back to ephemeral/dev key derivation.",
					Remediation: "Set ECO_ENCRYPTION_KEY (32-byte base64) on Railway.",
				}
			}(),
		},
		{
			weight: 20,
			check: func() domain.SecurityCheck {
				if jwtStrong {
					return domain.SecurityCheck{
						Key: "jwt_secret", Label: "Strong JWT Signing Secret", Status: "pass",
						Detail:      "Custom 32+ character HMAC signing secret is configured.",
						Remediation: "Rotate JWT_SECRET periodically with planned session expiry.",
					}
				}
				return domain.SecurityCheck{
					Key: "jwt_secret", Label: "Strong JWT Signing Secret", Status: "fail",
					Detail:      "Using default dev JWT secret or a secret shorter than 32 characters.",
					Remediation: "Set a random 32+ character JWT_SECRET on Railway.",
				}
			}(),
		},
		{
			weight: 10,
			check: func() domain.SecurityCheck {
				if corsRestricted {
					return domain.SecurityCheck{
						Key: "cors_origins", Label: "Restricted CORS Origins", Status: "pass",
						Detail:      fmt.Sprintf("Restricted to %d explicit production origin(s).", len(cfg.CORSAllowedOrigins)),
						Remediation: "Keep CORS_ALLOWED_ORIGINS scoped to your Console domains.",
					}
				}
				return domain.SecurityCheck{
					Key: "cors_origins", Label: "Restricted CORS Origins", Status: "warn",
					Detail:      "CORS allows wildcard or localhost origins.",
					Remediation: "Set CORS_ALLOWED_ORIGINS=https://popdeploy.dev on Railway.",
				}
			}(),
		},
		{
			weight: 10,
			check: func() domain.SecurityCheck {
				if emailMode == "resend_live" {
					return domain.SecurityCheck{
						Key: "email_delivery", Label: "Transactional Email (Resend)", Status: "pass",
						Detail:      "Resend API key is configured for verification, password resets, and security alerts.",
						Remediation: "Verify sender domain in Resend for high deliverability.",
					}
				}
				return domain.SecurityCheck{
					Key: "email_delivery", Label: "Transactional Email (Resend)", Status: "warn",
					Detail:      "Emails are currently logged to stdout (dev log mode).",
					Remediation: "Set RESEND_API_KEY and EMAIL_FROM on Railway for live delivery.",
				}
			}(),
		},
	}

	// Upgrade 9: advanced security readiness checks
	oauthConfigured := (strings.TrimSpace(cfg.GitHubOAuthClientID) != "" && strings.TrimSpace(cfg.GitHubOAuthClientSecret) != "") ||
		(strings.TrimSpace(cfg.GoogleOAuthClientID) != "" && strings.TrimSpace(cfg.GoogleOAuthClientSecret) != "")
	items = append(items,
		weightedCheck{
			weight: 10,
			check: func() domain.SecurityCheck {
				if !cfg.AllowPrivateNetworkProbes {
					return domain.SecurityCheck{
						Key: "ssrf_guard", Label: "SSRF Outbound IP Guard", Status: "pass",
						Detail:      "Private, loopback, link-local, and cloud metadata IPs (169.254.169.254) are blocked across webhooks, probes, and DB migration checks.",
						Remediation: "Keep ALLOW_PRIVATE_NETWORK_PROBES=false in production.",
					}
				}
				return domain.SecurityCheck{
					Key: "ssrf_guard", Label: "SSRF Outbound IP Guard", Status: "warn",
					Detail:      "Private-network probes are currently permitted (intended for local dev/tests only).",
					Remediation: "Unset ALLOW_PRIVATE_NETWORK_PROBES or set it to false in production.",
				}
			}(),
		},
		weightedCheck{
			weight: 10,
			check: domain.SecurityCheck{
				Key: "brute_force_lockout", Label: "Login Brute-Force Lockout", Status: "pass",
				Detail:      "Per-email + per-IP login lockout active (8 failed attempts / 15 min -> HTTP 429 + security alert), plus 72-byte bcrypt bounds and strict HS256 JWT validation.",
				Remediation: "Enabled by default across all auth endpoints.",
			},
		},
		weightedCheck{
			weight: 5,
			check: domain.SecurityCheck{
				Key: "request_size_limits", Label: "Request Body Size Limits & Headers", Status: "pass",
				Detail:      "Global 2 MB API / 25 MB upload body limits, HSTS, strict CSP, and sanitized 5xx errors are active.",
				Remediation: "Enabled by default in control-plane middleware.",
			},
		},
		weightedCheck{
			weight: 0,
			check: func() domain.SecurityCheck {
				if posture.TurnstileEnabled {
					return domain.SecurityCheck{
						Key: "turnstile_bot_protection", Label: "Cloudflare Turnstile Bot Protection", Status: "pass",
						Detail:      "Cloudflare Turnstile verification is enforced on sign-up, login, and password reset endpoints.",
						Remediation: "Keep TURNSTILE_SITE_KEY and TURNSTILE_SECRET_KEY configured in Railway.",
					}
				}
				return domain.SecurityCheck{
					Key: "turnstile_bot_protection", Label: "Cloudflare Turnstile Bot Protection", Status: "warn",
					Detail:      "Cloudflare Turnstile is not configured; auth forms rely on rate limiting and lockout alone.",
					Remediation: "Set TURNSTILE_SITE_KEY and TURNSTILE_SECRET_KEY on Railway to block automated signup bots.",
				}
			}(),
		},
		weightedCheck{
			weight: 0,
			check: func() domain.SecurityCheck {
				if oauthConfigured {
					return domain.SecurityCheck{
						Key: "oauth_providers", Label: "OAuth 2.0 Sign-In Providers", Status: "pass",
						Detail:      "External OAuth 2.0 provider(s) configured with HMAC-signed CSRF state cookies and single-use exchange codes.",
						Remediation: "Configure both GitHub and Google OAuth credentials in Railway.",
					}
				}
				return domain.SecurityCheck{
					Key: "oauth_providers", Label: "OAuth 2.0 Sign-In Providers", Status: "warn",
					Detail:      "No OAuth 2.0 providers configured; only email/password sign-in is active.",
					Remediation: "Set GITHUB_OAUTH_CLIENT_ID/SECRET and GOOGLE_OAUTH_CLIENT_ID/SECRET on Railway.",
				}
			}(),
		},
	)

	checks := make([]domain.SecurityCheck, 0, len(items))
	scoreFloat := 0.0
	for _, it := range items {
		checks = append(checks, it.check)
		switch it.check.Status {
		case "pass":
			scoreFloat += float64(it.weight)
		case "warn":
			scoreFloat += float64(it.weight) * 0.3
		}
	}
	score := int(math.Round(scoreFloat))
	if score > 100 {
		score = 100
	}
	return posture, checks, score, gradeForScore(score)
}

func isCORSRestricted(origins []string) bool {
	if len(origins) == 0 {
		return false
	}
	for _, o := range origins {
		low := strings.ToLower(strings.TrimSpace(o))
		if low == "*" || strings.Contains(low, "localhost") || strings.Contains(low, "127.0.0.1") {
			return false
		}
	}
	return true
}

func gradeForScore(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}

func (h *Handler) resolvePolicy(ctx context.Context, orgID string) (domain.OrgSecurityPolicy, error) {
	p, ok, err := h.Store.GetOrgSecurityPolicy(ctx, orgID)
	if err != nil {
		return domain.OrgSecurityPolicy{}, err
	}
	if !ok {
		return domain.DefaultOrgSecurityPolicy(orgID), nil
	}
	return p, nil
}

// Overview handles GET /api/v1/orgs/{orgId}/security/overview (Viewer+).
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	policy, err := h.resolvePolicy(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load security policy", nil)
		return
	}
	alerts, err := h.Store.ListSecurityAlerts(r.Context(), orgID, 50)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load security alerts", nil)
		return
	}
	unack := 0
	for _, a := range alerts {
		if a.AcknowledgedAt == nil {
			unack++
		}
	}
	posture, checks, score, grade := h.evaluatePosture()
	httputil.WriteJSON(w, http.StatusOK, domain.SecurityOverview{
		Score:                score,
		Grade:                grade,
		Posture:              posture,
		Checks:               checks,
		Policy:               policy,
		UnacknowledgedAlerts: unack,
	})
}

// GetPolicy handles GET /api/v1/orgs/{orgId}/security/policy (Viewer+).
func (h *Handler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	policy, err := h.resolvePolicy(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load security policy", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, policy)
}

// UpdatePolicy handles PUT /api/v1/orgs/{orgId}/security/policy (Admin/Owner).
func (h *Handler) UpdatePolicy(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	var req struct {
		AlertEmail            string `json:"alert_email"`
		AlertWebhookURL       string `json:"alert_webhook_url"`
		NotifyOnRateLimit     *bool  `json:"notify_on_rate_limit"`
		NotifyOnAuthFailures  *bool  `json:"notify_on_auth_failures"`
		NotifyOnQuotaExceeded *bool  `json:"notify_on_quota_exceeded"`
		RequireVerifiedEmail  *bool  `json:"require_verified_email"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	req.AlertEmail = strings.TrimSpace(req.AlertEmail)
	req.AlertWebhookURL = strings.TrimSpace(req.AlertWebhookURL)
	if req.AlertEmail != "" && !strings.Contains(req.AlertEmail, "@") {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "alert_email must be a valid email address", nil)
		return
	}
	if req.AlertWebhookURL != "" {
		if !strings.HasPrefix(req.AlertWebhookURL, "https://") && !strings.HasPrefix(req.AlertWebhookURL, "http://") {
			httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "alert_webhook_url must start with http:// or https://", nil)
			return
		}
		if err := httputil.ValidatePublicURL(r.Context(), req.AlertWebhookURL, h.Config.AllowPrivateNetworkProbes); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "alert_webhook_url blocked by SSRF guard: "+err.Error(), nil)
			return
		}
	}

	existing, err := h.resolvePolicy(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load security policy", nil)
		return
	}
	existing.OrgID = orgID
	existing.AlertEmail = req.AlertEmail
	existing.AlertWebhookURL = req.AlertWebhookURL
	if req.NotifyOnRateLimit != nil {
		existing.NotifyOnRateLimit = *req.NotifyOnRateLimit
	}
	if req.NotifyOnAuthFailures != nil {
		existing.NotifyOnAuthFailures = *req.NotifyOnAuthFailures
	}
	if req.NotifyOnQuotaExceeded != nil {
		existing.NotifyOnQuotaExceeded = *req.NotifyOnQuotaExceeded
	}
	if req.RequireVerifiedEmail != nil {
		existing.RequireVerifiedEmail = *req.RequireVerifiedEmail
	}
	existing.UpdatedAt = time.Now().UTC()

	saved, err := h.Store.UpsertOrgSecurityPolicy(r.Context(), existing)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save security policy", nil)
		return
	}

	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "security.policy_updated", ResourceType: "org_security_policy", ResourceID: orgID,
		Summary: "Updated organization security & alerting policy",
		Metadata: map[string]any{
			"alert_email_set":          saved.AlertEmail != "",
			"alert_webhook_set":        saved.AlertWebhookURL != "",
			"notify_on_rate_limit":     saved.NotifyOnRateLimit,
			"notify_on_auth_failures":  saved.NotifyOnAuthFailures,
			"notify_on_quota_exceeded": saved.NotifyOnQuotaExceeded,
			"require_verified_email":   saved.RequireVerifiedEmail,
		},
	})
	httputil.WriteJSON(w, http.StatusOK, saved)
}

// ListAlerts handles GET /api/v1/orgs/{orgId}/security/alerts (Viewer+).
func (h *Handler) ListAlerts(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	alerts, err := h.Store.ListSecurityAlerts(r.Context(), orgID, 50)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list security alerts", nil)
		return
	}
	unack := 0
	for _, a := range alerts {
		if a.AcknowledgedAt == nil {
			unack++
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"alerts":               alerts,
		"unacknowledged_count": unack,
	})
}

// AcknowledgeAlert handles POST /api/v1/orgs/{orgId}/security/alerts/{alertId}/ack (Admin/Owner).
func (h *Handler) AcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	alertID := r.PathValue("alertId")
	actor, _ := identity.CurrentUser(r.Context())
	actorLabel := actor.Email
	if actorLabel == "" {
		actorLabel = actor.ID
	}

	updated, err := h.Store.AcknowledgeSecurityAlert(r.Context(), orgID, alertID, actorLabel, time.Now().UTC())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "alert_not_found", "security alert not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to acknowledge security alert", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "security.alert_acknowledged", ResourceType: "security_alert", ResourceID: alertID,
		Summary: fmt.Sprintf("Acknowledged security alert %s", alertID),
	})
	httputil.WriteJSON(w, http.StatusOK, updated)
}

// SendTestAlert handles POST /api/v1/orgs/{orgId}/security/alerts/test (Admin/Owner).
func (h *Handler) SendTestAlert(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(r.Context())
	policy, err := h.resolvePolicy(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load security policy", nil)
		return
	}

	alert, err := h.Store.CreateSecurityAlert(r.Context(), domain.SecurityAlert{
		OrgID:    orgID,
		Severity: "info",
		Category: "test",
		Title:    "Test Security Alert",
		Message:  fmt.Sprintf("Synthetic security alert triggered by %s to verify alert routing.", actor.Email),
		Metadata: map[string]any{
			"triggered_by": actor.Email,
			"test":         true,
		},
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create test alert", nil)
		return
	}

	emailDispatched := false
	webhookDispatched := false

	if policy.AlertEmail != "" && h.Mailer != nil {
		subj := "[PopDeploy Security] Test Security Alert"
		txt := fmt.Sprintf("%s\n\n%s\nAlert ID: %s\n", alert.Title, alert.Message, alert.ID)
		htmlBody := fmt.Sprintf("<p><strong>%s</strong></p><p>%s</p><p>Alert ID: <code>%s</code></p>", alert.Title, alert.Message, alert.ID)
		if sendErr := h.Mailer.Send(r.Context(), policy.AlertEmail, subj, htmlBody, txt); sendErr == nil {
			emailDispatched = true
		} else if h.Logger != nil {
			h.Logger.Warn("security_alert_email_failed", "org_id", orgID, "error", sendErr)
		}
	}

	if policy.AlertWebhookURL != "" {
		if ssrfErr := httputil.ValidatePublicURL(r.Context(), policy.AlertWebhookURL, h.Config.AllowPrivateNetworkProbes); ssrfErr == nil {
			client := h.HTTPClient
			if client == nil {
				client = httputil.NewSafeHTTPClient(5*time.Second, h.Config.AllowPrivateNetworkProbes)
			}
			body, _ := json.Marshal(map[string]any{
				"event": "security.alert.test",
				"alert": alert,
			})
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, policy.AlertWebhookURL, bytes.NewReader(body)); reqErr == nil {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("User-Agent", "PopDeploy-SecurityAlerts/1.0")
				if resp, doErr := client.Do(req); doErr == nil {
					_ = resp.Body.Close()
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						webhookDispatched = true
					}
				} else if h.Logger != nil {
					h.Logger.Warn("security_alert_webhook_failed", "org_id", orgID, "error", doErr)
				}
			}
		}
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "security.test_alert_sent", ResourceType: "security_alert", ResourceID: alert.ID,
		Summary: "Triggered test security alert",
		Metadata: map[string]any{
			"email_dispatched":   emailDispatched,
			"webhook_dispatched": webhookDispatched,
		},
	})

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"alert": alert,
		"dispatched": map[string]bool{
			"email":   emailDispatched,
			"webhook": webhookDispatched,
		},
	})
}
