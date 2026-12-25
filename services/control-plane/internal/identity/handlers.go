package identity

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store  store.Store
	Signer *TokenSigner
	Cipher SecretCipher

	// Milestone 1: real sign-up, passwords & email verification
	Mailer           Mailer
	AllowDemoLogin   bool
	ConsolePublicURL string
	Logger           *slog.Logger

	// Upgrade 6: OAuth 2.0 sign-in (GitHub & Google)
	OAuth OAuthConfig

	// Upgrade 9: per-email + per-IP brute-force login lockout
	Lockout *LoginLockout

	// Upgrade 10: Cloudflare Turnstile bot protection
	Turnstile *TurnstileVerifier
}

type loginRequest struct {
	Email          string `json:"email"`
	Name           string `json:"name"`
	Password       string `json:"password,omitempty"`
	MFACode        string `json:"mfa_code,omitempty"`
	SSOAssertion   string `json:"sso_assertion,omitempty"`
	TurnstileToken string `json:"turnstile_token,omitempty"`
}

type registerRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if !h.verifyTurnstile(w, r, req.TurnstileToken) {
		return
	}
	email := strings.TrimSpace(req.Email)
	if email == "" || !strings.Contains(email, "@") {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_email", "a valid email address is required", nil)
		return
	}
	if len(req.Password) > MaxBcryptPasswordBytes {
		httputil.WriteError(w, r, http.StatusBadRequest, "password_too_long", "password must be at most 72 bytes", nil)
		return
	}
	clientIP := ClientIPFromRequest(r)
	if h.Lockout != nil {
		if locked, retryAfter := h.Lockout.Check(email, clientIP); locked {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			httputil.WriteError(w, r, http.StatusTooManyRequests, "account_temporarily_locked",
				"too many failed login attempts; please try again later",
				map[string]any{"retry_after_seconds": secs},
			)
			return
		}
	}
	// SSO domain enforcement check (Production Batch 1)
	if parts := strings.Split(strings.ToLower(email), "@"); len(parts) == 2 && parts[1] != "" {
		ssoAssertion := strings.TrimSpace(req.SSOAssertion)
		if ssoAssertion == "" {
			ssoAssertion = strings.TrimSpace(r.Header.Get("X-Eco-SSO-Assertion"))
		}
		if ssoCfg, serr := h.Store.FindOrgSSOByDomain(r.Context(), parts[1]); serr == nil && ssoCfg.Enabled && ssoCfg.Enforced && ssoAssertion == "" {
			httputil.WriteError(w, r, http.StatusForbidden, "sso_enforced",
				"Single Sign-On is enforced for this email domain; sign in via your organization's identity provider",
				map[string]any{
					"org_id":             ssoCfg.OrgID,
					"provider":           ssoCfg.Provider,
					"issuer_url":         ssoCfg.IssuerURL,
					"authorize_endpoint": "/api/v1/auth/sso/authorize",
				},
			)
			return
		}
	}

	var user domain.User
	existing, lookupErr := h.Store.GetUserByEmail(r.Context(), email)
	if lookupErr == nil {
		if existing.PasswordHash == "" && !h.AllowDemoLogin {
			httputil.WriteError(w, r, http.StatusUnauthorized, "password_required", "this account has no password set; use password reset to set one", nil)
			return
		}
		if existing.PasswordHash != "" {
			if !VerifyPassword(existing.PasswordHash, req.Password) {
				h.handleFailedLogin(w, r, email, clientIP, existing.ID)
				return
			}
		}
		user = existing
	} else if !errors.Is(lookupErr, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to look up user", nil)
		return
	} else {
		if !h.AllowDemoLogin {
			// Demo login disabled: unknown accounts cannot be auto-provisioned without signing up.
			h.handleFailedLogin(w, r, email, clientIP, "")
			return
		}
		var err error
		user, err = h.Store.FindOrCreateUser(r.Context(), email, req.Name)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to find or create user", nil)
			return
		}
	}

	// Login-time TOTP / recovery-code MFA enforcement (Production Batch 1)
	if mfa, merr := h.Store.GetUserMFA(r.Context(), user.ID); merr == nil && mfa.Enabled {
		code := strings.TrimSpace(req.MFACode)
		if code == "" {
			challengeToken, cerr := h.Signer.SignMFAChallenge(user.ID, user.Email, user.Name)
			if cerr != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to create MFA challenge", nil)
				return
			}
			httputil.WriteError(w, r, http.StatusUnauthorized, "mfa_required", "a valid 6-digit TOTP or recovery code is required to complete sign-in", map[string]any{
				"mfa_required":        true,
				"mfa_challenge_token": challengeToken,
				"user": map[string]any{
					"id":    user.ID,
					"email": user.Email,
					"name":  user.Name,
				},
			})
			return
		}
		secret, derr := h.decryptSecret(mfa.SecretEnc)
		if derr != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to decrypt MFA secret", nil)
			return
		}
		if !ValidateTOTP(secret, code, time.Now().UTC()) {
			remaining, ok := consumeRecoveryCode(mfa.RecoveryHashes, code)
			if !ok {
				if orgID := h.userPrimaryOrgID(r, user.ID); orgID != "" {
					_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
						OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
						Action: "auth.mfa_failed", ResourceType: "user_mfa", ResourceID: user.ID,
						Summary: "failed MFA verification during login for " + user.Email,
					})
				}
				httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_mfa_code", "invalid TOTP or recovery code", nil)
				return
			}
			mfa.RecoveryHashes = remaining
			mfa.UpdatedAt = time.Now().UTC()
			_, _ = h.Store.UpsertUserMFA(r.Context(), mfa)
		}
	}

	if h.Lockout != nil {
		h.Lockout.Reset(email, clientIP)
	}
	token, err := h.Signer.Sign(user.ID, user.Email, user.Name)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to sign session token", nil)
		return
	}
	memberships, err := h.Store.ListUserMemberships(r.Context(), user.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list memberships", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"token": token, "user": user, "memberships": memberships})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	memberships, err := h.Store.ListUserMemberships(r.Context(), user.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list memberships", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"user": user, "memberships": memberships})
}

func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	members, err := h.Store.ListOrgMembers(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list members", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"members": members})
}

type addMemberRequest struct {
	Email string         `json:"email"`
	Name  string         `json:"name"`
	Role  domain.OrgRole `json:"role"`
}

func (h *Handler) AddMember(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := CurrentUser(r.Context())
	actorRole, _ := CurrentOrgRole(r.Context())

	var req addMemberRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if !strings.Contains(strings.TrimSpace(req.Email), "@") {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_email", "a valid email is required", nil)
		return
	}
	if !req.Role.Valid() {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_role", "role must be one of owner, admin, developer, viewer", nil)
		return
	}
	if req.Role == domain.RoleOwner && actorRole != domain.RoleOwner {
		httputil.WriteError(w, r, http.StatusForbidden, "owner_only", "only an organization owner can assign the owner role", nil)
		return
	}

	targetUser, err := h.Store.FindOrCreateUser(r.Context(), req.Email, req.Name)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to resolve user", nil)
		return
	}
	rec, err := h.Store.UpsertOrgMember(r.Context(), orgID, targetUser.ID, req.Role)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to add organization member", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, Action: "member.added", ResourceType: "member", ResourceID: targetUser.ID,
		Metadata: map[string]any{"role": req.Role, "email": targetUser.Email},
	})
	httputil.WriteJSON(w, http.StatusCreated, rec)
}

type updateMemberRequest struct {
	Role domain.OrgRole `json:"role"`
}

func (h *Handler) UpdateMemberRole(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	targetUserID := r.PathValue("userId")
	actor, _ := CurrentUser(r.Context())
	actorRole, _ := CurrentOrgRole(r.Context())

	var req updateMemberRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if !req.Role.Valid() {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_role", "role must be one of owner, admin, developer, viewer", nil)
		return
	}
	existingRole, err := h.Store.GetOrgMemberRole(r.Context(), orgID, targetUserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "member_not_found", "member not found in organization", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load member", nil)
		return
	}
	if (existingRole == domain.RoleOwner || req.Role == domain.RoleOwner) && actorRole != domain.RoleOwner {
		httputil.WriteError(w, r, http.StatusForbidden, "owner_only", "only an organization owner can modify owner roles", nil)
		return
	}
	if existingRole == domain.RoleOwner && req.Role != domain.RoleOwner {
		owners, _ := h.Store.CountOrgOwners(r.Context(), orgID)
		if owners <= 1 {
			httputil.WriteError(w, r, http.StatusConflict, "last_owner", "cannot demote the last remaining owner of an organization", nil)
			return
		}
	}
	rec, err := h.Store.UpsertOrgMember(r.Context(), orgID, targetUserID, req.Role)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update member role", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, Action: "member.role_updated", ResourceType: "member", ResourceID: targetUserID,
		Metadata: map[string]any{"from": existingRole, "to": req.Role},
	})
	httputil.WriteJSON(w, http.StatusOK, rec)
}

func (h *Handler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	targetUserID := r.PathValue("userId")
	actor, _ := CurrentUser(r.Context())
	actorRole, _ := CurrentOrgRole(r.Context())

	existingRole, err := h.Store.GetOrgMemberRole(r.Context(), orgID, targetUserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "member_not_found", "member not found in organization", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load member", nil)
		return
	}
	if existingRole == domain.RoleOwner && actorRole != domain.RoleOwner {
		httputil.WriteError(w, r, http.StatusForbidden, "owner_only", "only an organization owner can remove another owner", nil)
		return
	}
	if existingRole == domain.RoleOwner {
		owners, _ := h.Store.CountOrgOwners(r.Context(), orgID)
		if owners <= 1 {
			httputil.WriteError(w, r, http.StatusConflict, "last_owner", "cannot remove the last remaining owner of an organization", nil)
			return
		}
	}
	if err := h.Store.RemoveOrgMember(r.Context(), orgID, targetUserID); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to remove member", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, Action: "member.removed", ResourceType: "member", ResourceID: targetUserID,
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"removed": true, "user_id": targetUserID})
}

// Register: POST /api/v1/auth/register — creates a password-protected user account.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	email := strings.TrimSpace(req.Email)
	if email == "" || !strings.Contains(email, "@") {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_email", "a valid email address is required", nil)
		return
	}
	if msg := validateNewPassword(req.Password); msg != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "weak_password", msg, nil)
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to hash password", nil)
		return
	}
	user, err := h.Store.CreateUserWithPassword(r.Context(), email, req.Name, hash)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "email_exists", "an account with this email already exists", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "auth_error", "failed to create user", nil)
		return
	}
	token, err := h.Signer.Sign(user.ID, user.Email, user.Name)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to sign session token", nil)
		return
	}
	memberships, err := h.Store.ListUserMemberships(r.Context(), user.ID)
	if err != nil {
		memberships = []domain.OrgMembership{}
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"token": token, "user": user, "memberships": memberships})
}

type createTokenRequest struct {
	Name          string   `json:"name"`
	OrgID         string   `json:"org_id,omitempty"`
	Scopes        []string `json:"scopes,omitempty"`
	ExpiresInDays int      `json:"expires_in_days,omitempty"`
}

// ListTokens: GET /api/v1/auth/tokens
func (h *Handler) ListTokens(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	tokens, err := h.Store.ListAPITokens(r.Context(), user.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list API tokens", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens, "count": len(tokens)})
}

// CreateToken: POST /api/v1/auth/tokens — returns plaintext token ONCE.
func (h *Handler) CreateToken(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	var req createTokenRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_name", "token name is required", nil)
		return
	}
	if len(name) > 80 {
		httputil.WriteError(w, r, http.StatusBadRequest, "name_too_long", "token name must be 80 characters or fewer", nil)
		return
	}
	plaintext, prefix, hash, err := GeneratePAT()
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to generate API token", nil)
		return
	}
	scopes, badScope := NormalizeAndValidateScopes(req.Scopes)
	if badScope != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_scope", "unknown token scope: "+badScope, map[string]any{"allowed_scopes": CanonicalScopes})
		return
	}
	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" {
		if memberships, mErr := h.Store.ListUserMemberships(r.Context(), user.ID); mErr == nil && len(memberships) > 0 {
			orgID = memberships[0].OrgID
		}
	}
	tok, err := h.Store.CreateAPIToken(r.Context(), domain.APIToken{
		UserID:      user.ID,
		OrgID:       orgID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      scopes,
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save API token", nil)
		return
	}
	if orgID != "" {
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
			Action: "api_token.created", ResourceType: "api_token", ResourceID: tok.ID,
			Summary:  "created personal access token " + tok.Name,
			Metadata: map[string]any{"name": tok.Name, "token_prefix": tok.TokenPrefix, "scopes": tok.Scopes},
		})
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"token":           tok,
		"plaintext_token": plaintext,
	})
}

// RevokeToken: DELETE /api/v1/auth/tokens/{tokenId}
func (h *Handler) RevokeToken(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	tokenID := r.PathValue("tokenId")
	tok, err := h.Store.RevokeAPIToken(r.Context(), user.ID, tokenID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "token_not_found", "API token not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to revoke API token", nil)
		return
	}
	orgID := tok.OrgID
	if orgID == "" {
		if memberships, mErr := h.Store.ListUserMemberships(r.Context(), user.ID); mErr == nil && len(memberships) > 0 {
			orgID = memberships[0].OrgID
		}
	}
	if orgID != "" {
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
			Action: "api_token.revoked", ResourceType: "api_token", ResourceID: tok.ID,
			Summary:  "revoked personal access token " + tok.Name,
			Metadata: map[string]any{"name": tok.Name, "token_prefix": tok.TokenPrefix},
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"revoked": true, "token": tok})
}

func (h *Handler) handleFailedLogin(w http.ResponseWriter, r *http.Request, email, clientIP, userID string) {
	if h.Lockout != nil {
		if locked, retryAfter := h.Lockout.RecordFailure(email, clientIP); locked {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			if userID != "" {
				if orgID := h.userPrimaryOrgID(r, userID); orgID != "" {
					_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
						OrgID: orgID, ActorID: userID, ActorEmail: email,
						Action: "auth.login_locked", ResourceType: "user", ResourceID: userID,
						Summary:  "Temporary login lockout triggered after repeated failed attempts from " + clientIP,
						Metadata: map[string]any{"client_ip": clientIP, "retry_after_seconds": secs},
					})
					_, _ = h.Store.CreateSecurityAlert(r.Context(), domain.SecurityAlert{
						OrgID:    orgID,
						Severity: "high",
						Category: "brute_force",
						Title:    "Repeated failed login attempts detected",
						Message:  "Temporary login lockout triggered for " + email + " from IP " + clientIP + ".",
						Metadata: map[string]any{"email": email, "client_ip": clientIP, "retry_after_seconds": secs},
					})
				}
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			httputil.WriteError(w, r, http.StatusTooManyRequests, "account_temporarily_locked",
				"too many failed login attempts; please try again later",
				map[string]any{"retry_after_seconds": secs},
			)
			return
		}
	}
	httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password", nil)
}

// verifyTurnstile validates the Cloudflare Turnstile token when Turnstile is enabled.
func (h *Handler) verifyTurnstile(w http.ResponseWriter, r *http.Request, token string) bool {
	if h.Turnstile == nil || !h.Turnstile.Enabled() {
		return true
	}
	if err := h.Turnstile.Verify(r.Context(), token, ClientIPFromRequest(r)); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "turnstile_verification_failed", err.Error(), nil)
		return false
	}
	return true
}
