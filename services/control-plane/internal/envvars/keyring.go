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

// ErrUnknownKeyVersion is returned when a ciphertext references a key version not in the ring.
var ErrUnknownKeyVersion = errors.New("unknown encryption key version")

// KeyRing holds multiple named AES-256-GCM keys with one primary key used for new encryptions.
// Older ciphertexts remain readable as long as their key version is still in the ring.
type KeyRing struct {
	primary     string
	order       []string
	keys        map[string]cipher.AEAD
	legacy      Cipher // optional wrapped single cipher (tests / injected deps)
	placeholder bool
}

func deriveKey(secret string) []byte {
	secret = strings.TrimSpace(secret)
	if b, err := hex.DecodeString(secret); err == nil && len(b) == 32 {
		return b
	}
	if b, err := base64.StdEncoding.DecodeString(secret); err == nil && len(b) == 32 {
		return b
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func newAEAD(secret string) (cipher.AEAD, error) {
	block, err := aes.NewCipher(deriveKey(secret))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// NewKeyRing builds a ring from ordered (version, secret) pairs; the first is primary.
func NewKeyRing(entries [][2]string) (*KeyRing, error) {
	kr := &KeyRing{keys: map[string]cipher.AEAD{}}
	for _, e := range entries {
		version, secret := strings.TrimSpace(e[0]), strings.TrimSpace(e[1])
		if version == "" || secret == "" {
			return nil, fmt.Errorf("invalid key ring entry %q", version)
		}
		if strings.Contains(version, ".") {
			return nil, fmt.Errorf("key version %q must not contain '.'", version)
		}
		if _, dup := kr.keys[version]; dup {
			return nil, fmt.Errorf("duplicate key version %q", version)
		}
		aead, err := newAEAD(secret)
		if err != nil {
			return nil, err
		}
		kr.keys[version] = aead
		kr.order = append(kr.order, version)
	}
	if len(kr.order) == 0 {
		return nil, errors.New("key ring requires at least one key")
	}
	kr.primary = kr.order[0]
	return kr, nil
}

// NewKeyRingFromEnv parses ECO_ENCRYPTION_KEYS="v2:<secret2>,v1:<secret1>" (first entry primary).
// When empty it falls back to single ECO_ENCRYPTION_KEY (version env-v1), then the dev placeholder (local-dev-v1).
func NewKeyRingFromEnv(keysSpec, singleKey string) (*KeyRing, error) {
	keysSpec = strings.TrimSpace(keysSpec)
	if keysSpec != "" {
		entries := [][2]string{}
		for _, part := range strings.Split(keysSpec, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			version, secret, ok := strings.Cut(part, ":")
			if !ok {
				return nil, fmt.Errorf("invalid ECO_ENCRYPTION_KEYS entry %q (expected version:secret)", part)
			}
			entries = append(entries, [2]string{version, secret})
		}
		return NewKeyRing(entries)
	}
	if strings.TrimSpace(singleKey) == "" {
		kr, err := NewKeyRing([][2]string{{DevPlaceholderKeyVersion, devPlaceholderSecret}})
		if err != nil {
			return nil, err
		}
		kr.placeholder = true
		return kr, nil
	}
	return NewKeyRing([][2]string{{"env-v1", singleKey}})
}

// WrapCipher adapts an injected Cipher into a KeyRing-compatible wrapper.
func WrapCipher(c Cipher) *KeyRing {
	return &KeyRing{legacy: c, primary: c.KeyVersion(), order: []string{c.KeyVersion()}, keys: map[string]cipher.AEAD{}, placeholder: c.IsPlaceholder()}
}

func (k *KeyRing) KeyVersion() string  { return k.primary }
func (k *KeyRing) IsPlaceholder() bool { return k.placeholder }

// PrimaryKeyVersion returns the version used for new encryptions.
func (k *KeyRing) PrimaryKeyVersion() string { return k.primary }

// AvailableKeyVersions lists key versions in the ring, primary first.
func (k *KeyRing) AvailableKeyVersions() []string { return append([]string{}, k.order...) }

// Encrypt encrypts with the primary key (Cipher compatibility).
func (k *KeyRing) Encrypt(plaintext string) (string, error) {
	ct, _, err := k.EncryptWithVersion(plaintext)
	return ct, err
}

// EncryptWithVersion encrypts with the primary key and returns (ciphertext, primaryKeyVersion).
func (k *KeyRing) EncryptWithVersion(plaintext string) (string, string, error) {
	if k.legacy != nil {
		ct, err := k.legacy.Encrypt(plaintext)
		return ct, k.primary, err
	}
	aead := k.keys[k.primary]
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), []byte(k.primary))
	return "v1." + k.primary + "." + base64.RawStdEncoding.EncodeToString(sealed), k.primary, nil
}

// Decrypt decrypts using the key version embedded in the ciphertext.
func (k *KeyRing) Decrypt(ciphertext string) (string, error) {
	return k.DecryptWithVersion(ciphertext, "")
}

// DecryptWithVersion looks up keyVersion in the ring (or the embedded version when empty).
func (k *KeyRing) DecryptWithVersion(ciphertext, keyVersion string) (string, error) {
	if k.legacy != nil {
		return k.legacy.Decrypt(ciphertext)
	}
	parts := strings.SplitN(ciphertext, ".", 3)
	if len(parts) != 3 || parts[0] != "v1" {
		return "", errors.New("unsupported ciphertext format")
	}
	version := parts[1]
	if keyVersion != "" && keyVersion != version {
		version = keyVersion
	}
	aead, ok := k.keys[version]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownKeyVersion, version)
	}
	sealed, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return "", err
	}
	ns := aead.NonceSize()
	if len(sealed) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := aead.Open(nil, sealed[:ns], sealed[ns:], []byte(parts[1]))
	if err != nil {
		return "", errors.New("decryption failed: authentication error")
	}
	return string(plain), nil
}
