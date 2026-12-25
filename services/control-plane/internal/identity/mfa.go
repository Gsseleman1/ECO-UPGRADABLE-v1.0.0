package identity

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// SecretCipher abstracts AES-256-GCM encryption at rest (satisfied by *envvars.KeyRing).
type SecretCipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

const (
	totpPeriodSeconds = 30
	totpDigits        = 6
	totpIssuer        = "PopDeploy"
	recoveryCodeCount = 8
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret generates a 20-byte random Base32-encoded TOTP secret (RFC 6238).
func GenerateTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(b), nil
}

// GenerateTOTP computes the 6-digit RFC 6238 HMAC-SHA1 TOTP code for secret at timestamp t.
func GenerateTOTP(secret string, t time.Time) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(secret, " ", "")))
	key, err := base32NoPad.DecodeString(normalized)
	if err != nil {
		return "", fmt.Errorf("invalid base32 secret: %w", err)
	}
	counter := uint64(t.UTC().Unix() / totpPeriodSeconds)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	otp := binCode % 1000000
	return fmt.Sprintf("%06d", otp), nil
}

// ValidateTOTP verifies a 6-digit TOTP code against the current ±1 30-second window.
func ValidateTOTP(secret, code string, now time.Time) bool {
	cleaned := strings.TrimSpace(strings.ReplaceAll(code, " ", ""))
	if len(cleaned) != totpDigits {
		return false
	}
	for _, offset := range []int64{-1, 0, 1} {
		stepTime := now.UTC().Add(time.Duration(offset*totpPeriodSeconds) * time.Second)
		expected, err := GenerateTOTP(secret, stepTime)
		if err != nil {
			return false
		}
		if hmac.Equal([]byte(cleaned), []byte(expected)) {
			return true
		}
	}
	return false
}

// BuildOTPAuthURI constructs a standard otpauth://totp/... URI for authenticator apps.
func BuildOTPAuthURI(email, secret string) string {
	label := url.PathEscape(totpIssuer + ":" + email)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", totpIssuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateRecoveryCodes generates count one-time recovery codes (XXXX-XXXX) and their SHA-256 hashes.
func GenerateRecoveryCodes(count int) (plain []string, hashes []string, err error) {
	plain = make([]string, 0, count)
	hashes = make([]string, 0, count)
	for i := 0; i < count; i++ {
		b := make([]byte, 4)
		if _, err = rand.Read(b); err != nil {
			return nil, nil, err
		}
		h := strings.ToUpper(hex.EncodeToString(b))
		code := h[:4] + "-" + h[4:]
		plain = append(plain, code)
		hashes = append(hashes, hashRecoveryCode(code))
	}
	return plain, hashes, nil
}

func hashRecoveryCode(code string) string {
	norm := strings.ToUpper(strings.TrimSpace(code))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func consumeRecoveryCode(hashes []string, candidate string) ([]string, bool) {
	target := hashRecoveryCode(candidate)
	for i, h := range hashes {
		if hmac.Equal([]byte(h), []byte(target)) {
			remaining := make([]string, 0, len(hashes)-1)
			remaining = append(remaining, hashes[:i]...)
			remaining = append(remaining, hashes[i+1:]...)
			return remaining, true
		}
	}
	return hashes, false
}

func (h *Handler) encryptSecret(plain string) (string, error) {
	if h.Cipher == nil {
		return "", errors.New("encryption cipher not configured")
	}
	return h.Cipher.Encrypt(plain)
}

func (h *Handler) decryptSecret(ct string) (string, error) {
	if h.Cipher == nil {
		return "", errors.New("encryption cipher not configured")
	}
	return h.Cipher.Decrypt(ct)
}

func (h *Handler) userPrimaryOrgID(r *http.Request, userID string) string {
	if memberships, err := h.Store.ListUserMemberships(r.Context(), userID); err == nil && len(memberships) > 0 {
		return memberships[0].OrgID
	}
	return ""
}

// MFAStatus: GET /api/v1/auth/mfa/status
func (h *Handler) MFAStatus(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	mfa, err := h.Store.GetUserMFA(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"enabled":                  false,
				"enrolled":                 false,
				"recovery_codes_remaining": 0,
			})
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load MFA status", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled":                  mfa.Enabled,
		"enrolled":                 true,
		"recovery_codes_remaining": len(mfa.RecoveryHashes),
		"enrolled_at":              mfa.EnrolledAt,
		"verified_at":              mfa.VerifiedAt,
	})
}

// MFAEnroll: POST /api/v1/auth/mfa/enroll
func (h *Handler) MFAEnroll(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	secret, err := GenerateTOTPSecret()
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "mfa_error", "failed to generate TOTP secret", nil)
		return
	}
	secretEnc, err := h.encryptSecret(secret)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to encrypt TOTP secret", nil)
		return
	}
	plainCodes, hashes, err := GenerateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "mfa_error", "failed to generate recovery codes", nil)
		return
	}
	now := time.Now().UTC()
	_, err = h.Store.UpsertUserMFA(r.Context(), domain.UserMFA{
		UserID:         user.ID,
		SecretEnc:      secretEnc,
		Enabled:        false,
		RecoveryHashes: hashes,
		EnrolledAt:     now,
		VerifiedAt:     nil,
		UpdatedAt:      now,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save MFA enrollment", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"secret":         secret,
		"otpauth_uri":    BuildOTPAuthURI(user.Email, secret),
		"recovery_codes": plainCodes,
		"enabled":        false,
	})
}

type mfaCodeRequest struct {
	Code     string `json:"code"`
	Password string `json:"password,omitempty"`
}

// MFAVerify: POST /api/v1/auth/mfa/verify
func (h *Handler) MFAVerify(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	var req mfaCodeRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_code", "verification code is required", nil)
		return
	}
	mfa, err := h.Store.GetUserMFA(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "mfa_not_enrolled", "MFA is not enrolled for this user", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load MFA record", nil)
		return
	}
	secret, err := h.decryptSecret(mfa.SecretEnc)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to decrypt MFA secret", nil)
		return
	}
	usedRecovery := false
	if !ValidateTOTP(secret, code, time.Now().UTC()) {
		remaining, ok := consumeRecoveryCode(mfa.RecoveryHashes, code)
		if !ok {
			httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_mfa_code", "invalid TOTP or recovery code", nil)
			return
		}
		mfa.RecoveryHashes = remaining
		usedRecovery = true
	}
	now := time.Now().UTC()
	mfa.Enabled = true
	mfa.VerifiedAt = &now
	updated, err := h.Store.UpsertUserMFA(r.Context(), mfa)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to enable MFA", nil)
		return
	}
	if orgID := h.userPrimaryOrgID(r, user.ID); orgID != "" {
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
			Action: "auth.mfa_enabled", ResourceType: "user_mfa", ResourceID: user.ID,
			Summary:  "enabled TOTP MFA for " + user.Email,
			Metadata: map[string]any{"used_recovery_code": usedRecovery},
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled":                  updated.Enabled,
		"enrolled":                 true,
		"verified_at":              updated.VerifiedAt,
		"recovery_codes_remaining": len(updated.RecoveryHashes),
		"used_recovery_code":       usedRecovery,
	})
}

// MFADisable: DELETE /api/v1/auth/mfa
func (h *Handler) MFADisable(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	mfa, err := h.Store.GetUserMFA(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"disabled": true, "enabled": false})
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load MFA record", nil)
		return
	}
	if mfa.Enabled {
		var req mfaCodeRequest
		if r.Body != nil {
			_ = httputil.DecodeJSON(r, &req)
		}
		code := strings.TrimSpace(req.Code)
		passwordOK := req.Password != "" && user.PasswordHash != "" && VerifyPassword(user.PasswordHash, req.Password)
		if !passwordOK {
			if code == "" {
				httputil.WriteError(w, r, http.StatusBadRequest, "mfa_code_required", "a valid TOTP/recovery code or account password is required to disable MFA", nil)
				return
			}
			secret, err := h.decryptSecret(mfa.SecretEnc)
			if err != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to decrypt MFA secret", nil)
				return
			}
			if !ValidateTOTP(secret, code, time.Now().UTC()) {
				if _, ok := consumeRecoveryCode(mfa.RecoveryHashes, code); !ok {
					httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_mfa_code", "invalid TOTP or recovery code", nil)
					return
				}
			}
		}
	}
	if err := h.Store.DeleteUserMFA(r.Context(), user.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to disable MFA", nil)
		return
	}
	if orgID := h.userPrimaryOrgID(r, user.ID); orgID != "" {
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
			Action: "auth.mfa_disabled", ResourceType: "user_mfa", ResourceID: user.ID,
			Summary: "disabled TOTP MFA for " + user.Email,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"disabled": true, "enabled": false})
}

// MFARegenerateRecoveryCodes: POST /api/v1/auth/mfa/recovery-codes/regenerate (authenticated)
// Requires a valid current TOTP code when MFA is enabled, replaces all recovery hashes
// with 8 fresh one-time codes (returned ONCE), and audits auth.mfa_recovery_regenerated.
func (h *Handler) MFARegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	user, _ := CurrentUser(r.Context())
	mfa, err := h.Store.GetUserMFA(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "mfa_not_enrolled", "MFA is not enrolled for this user", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load MFA record", nil)
		return
	}

	if mfa.Enabled {
		var req mfaCodeRequest
		if r.Body != nil {
			_ = httputil.DecodeJSON(r, &req)
		}
		code := strings.TrimSpace(req.Code)
		if code == "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "mfa_code_required", "a valid current TOTP code is required to regenerate recovery codes", nil)
			return
		}
		secret, derr := h.decryptSecret(mfa.SecretEnc)
		if derr != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to decrypt MFA secret", nil)
			return
		}
		if !ValidateTOTP(secret, code, time.Now().UTC()) {
			httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_mfa_code", "invalid TOTP code", nil)
			return
		}
	}

	plainCodes, hashes, err := GenerateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "mfa_error", "failed to generate recovery codes", nil)
		return
	}
	mfa.RecoveryHashes = hashes
	mfa.UpdatedAt = time.Now().UTC()
	if _, err := h.Store.UpsertUserMFA(r.Context(), mfa); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save regenerated recovery codes", nil)
		return
	}
	if orgID := h.userPrimaryOrgID(r, user.ID); orgID != "" {
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
			Action: "auth.mfa_recovery_regenerated", ResourceType: "user_mfa", ResourceID: user.ID,
			Summary: "regenerated MFA recovery codes for " + user.Email,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"recovery_codes":           plainCodes,
		"recovery_codes_remaining": len(plainCodes),
	})
}

type mfaChallengeVerifyRequest struct {
	MFAChallengeToken string `json:"mfa_challenge_token"`
	Code              string `json:"code"`
}

// MFAChallengeVerify: POST /api/v1/auth/mfa/challenge (public, rate-limited + lockout-protected).
// Exchanges a short-lived MFA challenge token + valid TOTP or single-use recovery code for a full session JWT.
func (h *Handler) MFAChallengeVerify(w http.ResponseWriter, r *http.Request) {
	var req mfaChallengeVerifyRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	challengeToken := strings.TrimSpace(req.MFAChallengeToken)
	code := strings.TrimSpace(req.Code)
	if challengeToken == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_challenge_token", "mfa_challenge_token is required", nil)
		return
	}
	if code == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_code", "a 6-digit TOTP or recovery code is required", nil)
		return
	}
	claims, err := h.Signer.VerifyMFAChallenge(challengeToken)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_challenge_token", "MFA challenge token is invalid or expired; please sign in again", nil)
		return
	}
	clientIP := ClientIPFromRequest(r)
	if h.Lockout != nil {
		if locked, retryAfter := h.Lockout.Check(claims.Email, clientIP); locked {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			httputil.WriteError(w, r, http.StatusTooManyRequests, "account_temporarily_locked",
				"too many failed verification attempts; please try again later",
				map[string]any{"retry_after_seconds": secs},
			)
			return
		}
	}
	user, err := h.Store.GetUserByID(r.Context(), claims.Sub)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_challenge_token", "account not found", nil)
		return
	}
	mfa, err := h.Store.GetUserMFA(r.Context(), user.ID)
	if err != nil || !mfa.Enabled {
		httputil.WriteError(w, r, http.StatusBadRequest, "mfa_not_enabled", "MFA is not enabled for this account", nil)
		return
	}
	secret, derr := h.decryptSecret(mfa.SecretEnc)
	if derr != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to decrypt MFA secret", nil)
		return
	}
	usedRecovery := false
	if !ValidateTOTP(secret, code, time.Now().UTC()) {
		remaining, ok := consumeRecoveryCode(mfa.RecoveryHashes, code)
		if !ok {
			if orgID := h.userPrimaryOrgID(r, user.ID); orgID != "" {
				_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
					OrgID: orgID, ActorID: user.ID, ActorEmail: user.Email,
					Action: "auth.mfa_failed", ResourceType: "user_mfa", ResourceID: user.ID,
					Summary: "failed MFA challenge verification for " + user.Email,
				})
			}
			if h.Lockout != nil {
				if locked, retryAfter := h.Lockout.RecordFailure(user.Email, clientIP); locked {
					secs := int(retryAfter.Seconds())
					if secs < 1 {
						secs = 1
					}
					w.Header().Set("Retry-After", strconv.Itoa(secs))
					httputil.WriteError(w, r, http.StatusTooManyRequests, "account_temporarily_locked",
						"too many failed verification attempts; please try again later",
						map[string]any{"retry_after_seconds": secs},
					)
					return
				}
			}
			httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_mfa_code", "invalid TOTP or recovery code", nil)
			return
		}
		mfa.RecoveryHashes = remaining
		usedRecovery = true
	}
	now := time.Now().UTC()
	mfa.VerifiedAt = &now
	mfa.UpdatedAt = now
	_, _ = h.Store.UpsertUserMFA(r.Context(), mfa)

	if h.Lockout != nil {
		h.Lockout.Reset(user.Email, clientIP)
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
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"token":              token,
		"user":               user,
		"memberships":        memberships,
		"used_recovery_code": usedRecovery,
	})
}
