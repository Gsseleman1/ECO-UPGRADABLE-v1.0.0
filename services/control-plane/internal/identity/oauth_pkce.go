package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"
)

// Upgrade 38: OAuth 2.0 PKCE (RFC 7636, S256) for GitHub/Google sign-in.
//
// The code_verifier is derived as BASE64URL(HMAC(server_secret, "oauth-pkce:" + state)). The
// provider only ever sees the state and the S256 challenge, never the verifier, and the server can
// recompute the verifier on callback without an extra cookie (so existing browser flows keep
// working). Each state is consumable exactly once (bounded in-memory replay guard with expiry).

// GeneratePKCEVerifier returns a random RFC 7636 code_verifier (43 chars).
func GeneratePKCEVerifier() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// PKCEChallengeS256 computes BASE64URL(SHA256(verifier)).
func PKCEChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// VerifyPKCES256 checks that verifier matches the S256 challenge.
func VerifyPKCES256(verifier, challenge string) bool {
	if verifier == "" || challenge == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(PKCEChallengeS256(verifier)), []byte(challenge)) == 1
}

func (h *Handler) pkceVerifierForState(state string) string {
	if h.Signer == nil || state == "" {
		return ""
	}
	mac := h.Signer.SignState("pkce|" + state)
	// SignState returns base64(payload).mac ; use the MAC part plus a hash to reach >= 43 chars.
	sum := sha256.Sum256([]byte("oauth-pkce:" + mac))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type oauthStateUse struct {
	expires time.Time
}

var (
	oauthUsedMu     sync.Mutex
	oauthUsedStates = map[string]oauthStateUse{}
)

// consumeOAuthStateOnce records state as used; returns false if it was already consumed.
func consumeOAuthStateOnce(state string, ttl time.Duration) bool {
	now := time.Now().UTC()
	sum := sha256.Sum256([]byte(state))
	key := base64.RawURLEncoding.EncodeToString(sum[:])
	oauthUsedMu.Lock()
	defer oauthUsedMu.Unlock()
	if len(oauthUsedStates) > 20000 {
		for k, v := range oauthUsedStates {
			if now.After(v.expires) {
				delete(oauthUsedStates, k)
			}
		}
	}
	if u, ok := oauthUsedStates[key]; ok && now.Before(u.expires) {
		return false
	}
	oauthUsedStates[key] = oauthStateUse{expires: now.Add(ttl)}
	return true
}
