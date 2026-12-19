// Package envvars manages project environment variables with encrypted-at-rest values.
package envvars

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// DevPlaceholderKeyVersion tags ciphertexts produced with the deterministic dev-only key.
const DevPlaceholderKeyVersion = "local-dev-v1"

// devPlaceholderSecret is intentionally public: it is only used when ECO_ENCRYPTION_KEY is unset.
const devPlaceholderSecret = "eco-upgradable-local-dev-placeholder-encryption-key"

// Cipher is the authenticated-encryption abstraction for secret values. It can be
// swapped for a KMS/Vault envelope-encryption implementation later.
type Cipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
	KeyVersion() string
	IsPlaceholder() bool
}

// AESGCMCipher is an AES-256-GCM implementation of Cipher.
type AESGCMCipher struct {
	aead        cipher.AEAD
	keyVersion  string
	placeholder bool
}

// NewCipherFromKey builds a cipher from ECO_ENCRYPTION_KEY. Accepted formats:
// 64 hex chars, base64 of 32 bytes, or any passphrase (hashed with SHA-256).
// An empty key falls back to the deterministic dev-only placeholder key.
func NewCipherFromKey(key string) (*AESGCMCipher, error) {
	key = strings.TrimSpace(key)
	placeholder := key == ""
	version := DevPlaceholderKeyVersion
	var raw []byte
	if placeholder {
		sum := sha256.Sum256([]byte(devPlaceholderSecret))
		raw = sum[:]
	} else {
		version = "env-v1"
		if b, err := hex.DecodeString(key); err == nil && len(b) == 32 {
			raw = b
		} else if b, err := base64.StdEncoding.DecodeString(key); err == nil && len(b) == 32 {
			raw = b
		} else {
			sum := sha256.Sum256([]byte(key))
			raw = sum[:]
		}
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESGCMCipher{aead: aead, keyVersion: version, placeholder: placeholder}, nil
}

func (c *AESGCMCipher) KeyVersion() string  { return c.keyVersion }
func (c *AESGCMCipher) IsPlaceholder() bool { return c.placeholder }

// Encrypt returns "v1.<key_version>.<base64(nonce|ciphertext|tag)>".
func (c *AESGCMCipher) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), []byte(c.keyVersion))
	return "v1." + c.keyVersion + "." + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt and verifies the authentication tag.
func (c *AESGCMCipher) Decrypt(ciphertext string) (string, error) {
	parts := strings.SplitN(ciphertext, ".", 3)
	if len(parts) != 3 || parts[0] != "v1" {
		return "", errors.New("unsupported ciphertext format")
	}
	if parts[1] != c.keyVersion {
		return "", fmt.Errorf("ciphertext was encrypted with key version %q, current key version is %q", parts[1], c.keyVersion)
	}
	sealed, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return "", err
	}
	ns := c.aead.NonceSize()
	if len(sealed) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := c.aead.Open(nil, sealed[:ns], sealed[ns:], []byte(parts[1]))
	if err != nil {
		return "", errors.New("decryption failed: authentication error")
	}
	return string(plain), nil
}
