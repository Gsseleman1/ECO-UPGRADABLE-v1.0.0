package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrInvalidToken = errors.New("invalid or expired token")

const mfaChallengePurpose = "mfa_challenge"

type Claims struct {
	Sub     string `json:"sub"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Purpose string `json:"purpose,omitempty"`
	Iat     int64  `json:"iat"`
	Exp     int64  `json:"exp"`
}

type TokenSigner struct {
	secret []byte
	ttl    time.Duration
}

func NewTokenSigner(secret string, ttl time.Duration) *TokenSigner {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &TokenSigner{secret: []byte(secret), ttl: ttl}
}

func (ts *TokenSigner) signClaims(claims Claims) (string, error) {
	headerBytes, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	header := base64.RawURLEncoding.EncodeToString(headerBytes)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := header + "." + payload
	return signingInput + "." + ts.computeMAC(signingInput), nil
}

func (ts *TokenSigner) verifyRaw(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return Claims{}, ErrInvalidToken
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var hdr struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if hdr.Alg != "HS256" || (hdr.Typ != "" && hdr.Typ != "JWT") {
		return Claims{}, ErrInvalidToken
	}
	signingInput := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(parts[2]), []byte(ts.computeMAC(signingInput))) {
		return Claims{}, ErrInvalidToken
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if claims.Sub == "" || time.Now().UTC().Unix() > claims.Exp {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

func (ts *TokenSigner) Sign(userID, email, name string) (string, error) {
	now := time.Now().UTC()
	return ts.signClaims(Claims{
		Sub:   userID,
		Email: email,
		Name:  name,
		Iat:   now.Unix(),
		Exp:   now.Add(ts.ttl).Unix(),
	})
}

func (ts *TokenSigner) Verify(token string) (Claims, error) {
	claims, err := ts.verifyRaw(token)
	if err != nil {
		return Claims{}, err
	}
	// Reject purpose-scoped tokens (e.g., mfa_challenge) from authenticating regular API requests.
	if claims.Purpose != "" {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

// SignMFAChallenge issues a short-lived (5-minute) challenge token for two-step TOTP login.
// Challenge tokens cannot access regular API endpoints.
func (ts *TokenSigner) SignMFAChallenge(userID, email, name string) (string, error) {
	now := time.Now().UTC()
	return ts.signClaims(Claims{
		Sub:     userID,
		Email:   email,
		Name:    name,
		Purpose: mfaChallengePurpose,
		Iat:     now.Unix(),
		Exp:     now.Add(5 * time.Minute).Unix(),
	})
}

// VerifyMFAChallenge validates an MFA challenge token issued by SignMFAChallenge.
func (ts *TokenSigner) VerifyMFAChallenge(token string) (Claims, error) {
	claims, err := ts.verifyRaw(token)
	if err != nil {
		return Claims{}, err
	}
	if claims.Purpose != mfaChallengePurpose {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

func (ts *TokenSigner) computeMAC(input string) string {
	mac := hmac.New(sha256.New, ts.secret)
	mac.Write([]byte(input))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// SignState produces a URL-safe HMAC-SHA256 signed state string from an opaque payload.
func (ts *TokenSigner) SignState(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return enc + "." + ts.computeMAC("oauth-state:"+enc)
}

// VerifyState validates a signed state string and returns the original payload.
func (ts *TokenSigner) VerifyState(state string) (string, bool) {
	parts := strings.Split(state, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	if !hmac.Equal([]byte(parts[1]), []byte(ts.computeMAC("oauth-state:"+parts[0]))) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	return string(raw), true
}
