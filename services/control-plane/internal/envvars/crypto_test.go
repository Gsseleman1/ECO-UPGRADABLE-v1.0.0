package envvars

import (
	"strings"
	"testing"
)

func TestCipherRoundTripAndTamper(t *testing.T) {
	c, err := NewCipherFromKey("")
	if err != nil {
		t.Fatal(err)
	}
	if !c.IsPlaceholder() || c.KeyVersion() != DevPlaceholderKeyVersion {
		t.Fatalf("expected placeholder key, got %s", c.KeyVersion())
	}
	enc, err := c.Encrypt("hello secret")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "hello") || !strings.HasPrefix(enc, "v1.local-dev-v1.") {
		t.Fatalf("unexpected ciphertext %q", enc)
	}
	enc2, _ := c.Encrypt("hello secret")
	if enc == enc2 {
		t.Fatal("nonce reuse: identical ciphertexts")
	}
	got, err := c.Decrypt(enc)
	if err != nil || got != "hello secret" {
		t.Fatalf("decrypt: %q %v", got, err)
	}
	b := []byte(enc)
	b[len(b)-3] ^= 1
	tampered := string(b)
	if _, err := c.Decrypt(tampered); err == nil {
		t.Fatal("tampered ciphertext should fail authentication")
	}
	other, _ := NewCipherFromKey("a-different-production-key")
	if other.IsPlaceholder() {
		t.Fatal("custom key should not be placeholder")
	}
	if _, err := other.Decrypt(enc); err == nil {
		t.Fatal("decrypting with another key version should fail")
	}
}
