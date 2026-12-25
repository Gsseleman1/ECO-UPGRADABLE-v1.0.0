package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	emailVerifyTTL   = 24 * time.Hour
	passwordResetTTL = time.Hour
	minPasswordLen   = 8
	maxPasswordLen   = 128
	maxPasswordBytes = 72 // bcrypt input limit
)

// SetAuthOptions configures Milestone 1 real-auth behaviour on the handler.
func (h *Handler) SetAuthOptions(mailer Mailer, allowDemoLogin bool, consolePublicURL string, logger *slog.Logger) {
	h.Mailer = mailer
	h.AllowDemoLogin = allowDemoLogin
	h.ConsolePublicURL = strings.TrimRight(consolePublicURL, "/")
	h.Logger = logger
}

func (h *Handler) mailer() Mailer {
	if h.Mailer == nil {
		return NewLogMailer("", h.Logger)
	}
	return h.Mailer
}

func (h *Handler) consoleURL() string {
	if h.ConsolePublicURL == "" {
		return "http://localhost:3000"
	}
	return h.ConsolePublicURL
}

func (h *Handler) log() *slog.Logger {
	if h.Logger == nil {
		return slog.Default()
	}
	return h.Logger
}

func validEmail(email string) bool {
	if email == "" || len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	at := strings.LastIndex(email, "@")
	return at > 0 && strings.Contains(email[at+1:], ".")
}

func validateNewPassword(pw string) string {
	if len([]rune(pw)) < minPasswordLen {
		return "password must be at least 8 characters"
	}
	if len([]rune(pw)) > maxPasswordLen || len(pw) > maxPasswordBytes {
		return "password must be at most 72 bytes (128 characters)"
	}
	return ""
}

func newRawToken() (string, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(b)
	return raw, HashAuthToken(raw), nil
}

// HashAuthToken returns the hex SHA-256 of a raw auth token.
func HashAuthToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

var slugStrip = regexp.MustCompile(`[^a-z0-9]+`)

func slugifyAuth(s string) string {
	s = slugStrip.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}

func randomSuffix() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// issueAuthToken invalidates older unused tokens of the same purpose, stores a new hashed token and returns the raw token.
func (h *Handler) issueAuthToken(ctx context.Context, userID, purpose string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	_ = h.Store.InvalidateAuthTokens(ctx, userID, purpose, now)
	raw, hash, err := newRawToken()
	if err != nil {
		return "", err
	}
	if _, err := h.Store.CreateAuthToken(ctx, domain.AuthToken{
		UserID: userID, TokenHash: hash, Purpose: purpose, ExpiresAt: now.Add(ttl), CreatedAt: now,
	}); err != nil {
		return "", err
	}
	return raw, nil
}

func (h *Handler) sendVerificationEmail(ctx context.Context, user domain.User) (string, error) {
	raw, err := h.issueAuthToken(ctx, user.ID, domain.AuthTokenEmailVerify, emailVerifyTTL)
	if err != nil {
		return "", err
	}
	link := h.consoleURL() + "/verify-email?verify_token=" + raw
	subject := "Verify your PopDeploy email"
	text := fmt.Sprintf("Hi %s,\n\nWelcome to PopDeploy! Please verify your email address by opening this link (valid for 24 hours):\n\n%s\n\nIf you did not create a PopDeploy account, you can ignore this email.\n", user.Name, link)
	htmlBody := fmt.Sprintf(`<div style="font-family:Inter,Arial,sans-serif;background:#09090b;color:#fafafa;padding:32px"><h2 style="color:#ef4444">PopDeploy</h2><p>Hi %s,</p><p>Welcome to PopDeploy! Please verify your email address:</p><p><a href="%s" style="display:inline-block;background:#dc2626;color:#ffffff;padding:10px 18px;border-radius:8px;text-decoration:none">Verify email</a></p><p style="color:#a1a1aa;font-size:12px">This link is valid for 24 hours. If you did not create a PopDeploy account, you can ignore this email.</p></div>`, html.EscapeString(user.Name), html.EscapeString(link))
	if err := h.mailer().Send(ctx, user.Email, subject, htmlBody, text); err != nil {
		h.log().Warn("verification_email_failed", "user_id", user.ID, "error", err.Error())
		return raw, err
	}
	return raw, nil
}

func (h *Handler) sendPasswordResetEmail(ctx context.Context, user domain.User) (string, error) {
	raw, err := h.issueAuthToken(ctx, user.ID, domain.AuthTokenPasswordReset, passwordResetTTL)
	if err != nil {
		return "", err
	}
	link := h.consoleURL() + "/login?reset_token=" + raw
	subject := "Reset your PopDeploy password"
	text := fmt.Sprintf("Hi %s,\n\nWe received a request to reset your PopDeploy password. Open this link (valid for 1 hour) to choose a new password:\n\n%s\n\nIf you did not request this, you can ignore this email; your password will not change.\n", user.Name, link)
	htmlBody := fmt.Sprintf(`<div style="font-family:Inter,Arial,sans-serif;background:#09090b;color:#fafafa;padding:32px"><h2 style="color:#ef4444">PopDeploy</h2><p>Hi %s,</p><p>We received a request to reset your PopDeploy password:</p><p><a href="%s" style="display:inline-block;background:#dc2626;color:#ffffff;padding:10px 18px;border-radius:8px;text-decoration:none">Reset password</a></p><p style="color:#a1a1aa;font-size:12px">This link is valid for 1 hour. If you did not request this, ignore this email.</p></div>`, html.EscapeString(user.Name), html.EscapeString(link))
	if err := h.mailer().Send(ctx, user.Email, subject, htmlBody, text); err != nil {
		h.log().Warn("password_reset_email_failed", "user_id", user.ID, "error", err.Error())
		return raw, err
	}
	return raw, nil
}

type signupRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
	OrgName  string `json:"org_name,omitempty"`
}

// Signup: POST /api/v1/auth/signup — real account creation with password, workspace and starter project.
func (h *Handler) Signup(w http.ResponseWriter, r *http.Request) {
	var req signupRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	name := strings.TrimSpace(req.Name)
	if !validEmail(email) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_email", "a valid email address is required", nil)
		return
	}
	if name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_name", "name is required", nil)
		return
	}
	if len(name) > 120 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_name", "name must be at most 120 characters", nil)
		return
	}
	if msg := validateNewPassword(req.Password); msg != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "weak_password", msg, nil)
		return
	}
	if _, err := h.Store.GetUserByEmail(r.Context(), email); err == nil {
		httputil.WriteError(w, r, http.StatusConflict, "email_exists", "an account with this email already exists", nil)
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to check existing account", nil)
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to hash password", nil)
		return
	}
	user, err := h.Store.CreateUserWithPassword(r.Context(), email, name, hash)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "email_exists", "an account with this email already exists", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to create user", nil)
		return
	}

	orgName := strings.TrimSpace(req.OrgName)
	if orgName == "" {
		orgName = name + "'s Workspace"
	}
	base := slugifyAuth(orgName)
	if base == "" {
		base = "workspace"
	}
	var org domain.Organization
	for attempt := 0; attempt < 5; attempt++ {
		slug := base
		if attempt > 0 {
			slug = base + "-" + randomSuffix()
		}
		org, err = h.Store.CreateOrg(r.Context(), domain.Organization{Name: orgName, Slug: slug, Plan: "free"}, user.ID)
		if err == nil || !errors.Is(err, store.ErrConflict) {
			break
		}
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create workspace", nil)
		return
	}
	project, err := h.Store.CreateProject(r.Context(), domain.Project{OrgID: org.ID, Name: "My First App", Slug: "my-first-app", Region: "auto"})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create starter project", nil)
		return
	}
	org.Role = domain.RoleOwner

	rawVerify, mailErr := h.sendVerificationEmail(r.Context(), user)
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: org.ID, ActorID: user.ID, ActorEmail: user.Email,
		Action: "auth.signup", ResourceType: "user", ResourceID: user.ID,
		Summary: "new account signed up: " + user.Email,
	})

	token, err := h.Signer.Sign(user.ID, user.Email, user.Name)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to sign session token", nil)
		return
	}
	memberships, err := h.Store.ListUserMemberships(r.Context(), user.ID)
	if err != nil {
		memberships = []domain.OrgMembership{}
	}
	if fresh, ferr := h.Store.GetUserByID(r.Context(), user.ID); ferr == nil {
		user = fresh
	}
	resp := map[string]any{
		"token":             token,
		"user":              user,
		"org":               org,
		"project":           project,
		"memberships":       memberships,
		"verification_sent": mailErr == nil,
	}
	if mailErr != nil {
		resp["verification_error"] = "verification email could not be delivered; use Resend Verification after checking mail settings"
	}
	if h.mailer().DevPreview() && rawVerify != "" {
		resp["verification_preview_token"] = rawVerify
	}
	httputil.WriteJSON(w, http.StatusCreated, resp)
}

type tokenRequest struct {
	Token string `json:"token"`
}

// consumeAuthToken validates a raw token for the given purpose and marks it used.
func (h *Handler) consumeAuthToken(ctx context.Context, raw, purpose string) (domain.AuthToken, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return domain.AuthToken{}, "missing"
	}
	tok, err := h.Store.GetAuthTokenByHash(ctx, HashAuthToken(raw), purpose)
	if err != nil {
		return domain.AuthToken{}, "invalid"
	}
	if tok.UsedAt != nil {
		return tok, "used"
	}
	if time.Now().UTC().After(tok.ExpiresAt) {
		return tok, "expired"
	}
	return tok, ""
}

// VerifyEmail: POST /api/v1/auth/verify-email
func (h *Handler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	tok, problem := h.consumeAuthToken(r.Context(), req.Token, domain.AuthTokenEmailVerify)
	if problem != "" {
		// Re-clicking a link after verification succeeded is harmless: report success if already verified.
		if problem == "used" {
			if u, err := h.Store.GetUserByID(r.Context(), tok.UserID); err == nil && u.EmailVerified {
				httputil.WriteJSON(w, http.StatusOK, map[string]any{"verified": true, "already_verified": true, "user": u})
				return
			}
		}
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_or_expired_token", "verification link is invalid, expired or already used", map[string]any{"reason": problem})
		return
	}
	now := time.Now().UTC()
	user, err := h.Store.MarkUserEmailVerified(r.Context(), tok.UserID, now)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to verify email", nil)
		return
	}
	if err := h.Store.MarkAuthTokenUsed(r.Context(), tok.ID, now); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to consume verification token", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"verified": true, "user": user})
}

// ResendVerification: POST /api/v1/auth/resend-verification (authenticated)
func (h *Handler) ResendVerification(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	if fresh, err := h.Store.GetUserByID(r.Context(), user.ID); err == nil {
		user = fresh
	}
	if user.EmailVerified {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"verification_sent": false, "already_verified": true, "user": user})
		return
	}
	raw, err := h.sendVerificationEmail(r.Context(), user)
	if err != nil && raw == "" {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create verification token", nil)
		return
	}
	resp := map[string]any{"verification_sent": err == nil, "already_verified": false}
	if err != nil {
		resp["delivery_error"] = "email delivery failed; try again later"
	}
	if h.mailer().DevPreview() && raw != "" {
		resp["verification_preview_token"] = raw
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
}

// ForgotPassword: POST /api/v1/auth/forgot-password — always 200 to prevent email enumeration.
func (h *Handler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotPasswordRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	resp := map[string]any{"ok": true, "message": "If an account exists for that email, a password reset link has been sent."}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email != "" {
		if user, err := h.Store.GetUserByEmail(r.Context(), email); err == nil {
			raw, _ := h.sendPasswordResetEmail(r.Context(), user)
			if h.mailer().DevPreview() && raw != "" {
				resp["reset_preview_token"] = raw
			}
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type resetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

// ResetPassword: POST /api/v1/auth/reset-password
func (h *Handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetPasswordRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if msg := validateNewPassword(req.NewPassword); msg != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "weak_password", msg, nil)
		return
	}
	tok, problem := h.consumeAuthToken(r.Context(), req.Token, domain.AuthTokenPasswordReset)
	if problem != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_or_expired_token", "password reset link is invalid, expired or already used", map[string]any{"reason": problem})
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to hash password", nil)
		return
	}
	if err := h.Store.UpdateUserPassword(r.Context(), tok.UserID, hash); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update password", nil)
		return
	}
	now := time.Now().UTC()
	_ = h.Store.MarkAuthTokenUsed(r.Context(), tok.ID, now)
	_ = h.Store.InvalidateAuthTokens(r.Context(), tok.UserID, domain.AuthTokenPasswordReset, now)
	// Revoke existing JWT sessions: tokens issued before the current second boundary are rejected.
	_ = h.Store.RevokeUserSessions(r.Context(), tok.UserID, now.Truncate(time.Second))
	if user, err := h.Store.GetUserByID(r.Context(), tok.UserID); err == nil {
		if orgID := h.userPrimaryOrgIDNoReq(r.Context(), user.ID); orgID != "" {
			_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
				OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
				Action: "auth.password_reset", ResourceType: "user", ResourceID: user.ID,
				Summary: "password reset completed for " + user.Email,
			})
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "password_reset": true, "sessions_revoked": true})
}

func (h *Handler) userPrimaryOrgIDNoReq(ctx context.Context, userID string) string {
	if ms, err := h.Store.ListUserMemberships(ctx, userID); err == nil && len(ms) > 0 {
		return ms[0].OrgID
	}
	return ""
}

// AuthConfig handles GET /api/v1/auth/config (public, no auth required).
// Used by the Console /login page to dynamically show or hide Demo Sign-In.
func (h *Handler) AuthConfig(w http.ResponseWriter, _ *http.Request) {
	mode := "log"
	if h.Mailer != nil && !h.Mailer.DevPreview() {
		mode = "resend_live"
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"demo_login_enabled":  h.AllowDemoLogin,
		"signup_enabled":      true,
		"email_delivery_mode": mode,
	})
}
