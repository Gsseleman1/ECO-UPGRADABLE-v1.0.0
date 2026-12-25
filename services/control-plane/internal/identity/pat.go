package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	PATPrefixStr       = "popd_"
	LegacyPATPrefixStr = "eco_pat_"
)

// GeneratePAT creates a new PopDeploy Personal Access Token (plaintext, display prefix, SHA-256 hex hash).
func GeneratePAT() (plaintext, prefix, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", "", err
	}
	hexBody := hex.EncodeToString(b)
	plaintext = PATPrefixStr + hexBody
	prefix = PATPrefixStr + hexBody[:8]
	hash = HashPAT(plaintext)
	return plaintext, prefix, hash, nil
}

// HashPAT returns the lowercase SHA-256 hex digest of a PAT.
func HashPAT(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// IsPAT reports whether a bearer token is a Personal Access Token (popd_* or legacy eco_pat_*).
func IsPAT(token string) bool {
	return strings.HasPrefix(token, PATPrefixStr) || strings.HasPrefix(token, LegacyPATPrefixStr)
}
