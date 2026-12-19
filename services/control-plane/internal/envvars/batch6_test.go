package envvars

import (
	"testing"
	"time"
)

func TestBatch6KeyRingMultiKeyDecryptAndRotationOrder(t *testing.T) {
	oldRing, err := NewKeyRingFromEnv("", "old-single-key")
	if err != nil {
		t.Fatal(err)
	}
	if oldRing.PrimaryKeyVersion() != "env-v1" {
		t.Fatalf("single key version = %s", oldRing.PrimaryKeyVersion())
	}
	ctOld, _ := oldRing.Encrypt("secret-old")

	ring, err := NewKeyRingFromEnv("v2:second-secret,v1:"+""+"unused", "")
	_ = ring
	ring, err = NewKeyRing([][2]string{{"v2", "second-secret"}, {"env-v1", "old-single-key"}, {"v1", "first"}})
	if err != nil {
		t.Fatal(err)
	}
	if ring.PrimaryKeyVersion() != "v2" || len(ring.AvailableKeyVersions()) != 3 || ring.AvailableKeyVersions()[0] != "v2" {
		t.Fatalf("primary/order wrong: %s %v", ring.PrimaryKeyVersion(), ring.AvailableKeyVersions())
	}
	ct, version, err := ring.EncryptWithVersion("hello")
	if err != nil || version != "v2" {
		t.Fatalf("encrypt primary: %v %s", err, version)
	}
	if got, err := ring.DecryptWithVersion(ct, "v2"); err != nil || got != "hello" {
		t.Fatalf("decrypt primary: %q %v", got, err)
	}
	// Old ciphertext encrypted by the single ECO_ENCRYPTION_KEY (env-v1) stays readable.
	if got, err := ring.DecryptWithVersion(ctOld, "env-v1"); err != nil || got != "secret-old" {
		t.Fatalf("decrypt old key: %q %v", got, err)
	}
	if _, err := ring.DecryptWithVersion("v1.missing.AAAA", "missing"); err == nil {
		t.Fatal("unknown key version should fail")
	}
	ph, _ := NewKeyRingFromEnv("", "")
	if !ph.IsPlaceholder() || ph.PrimaryKeyVersion() != DevPlaceholderKeyVersion {
		t.Fatalf("placeholder fallback broken: %s", ph.PrimaryKeyVersion())
	}
	legacy, _ := NewCipherFromKey("")
	ctLegacy, _ := legacy.Encrypt("compat")
	if got, err := ph.Decrypt(ctLegacy); err != nil || got != "compat" {
		t.Fatalf("placeholder ring must read legacy placeholder ciphertexts: %q %v", got, err)
	}
}

func TestBatch6RevealLimiterSlidingWindow(t *testing.T) {
	l := NewRevealLimiter(5, time.Minute)
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("u1", "p1"); !ok {
			t.Fatalf("reveal %d should be allowed", i+1)
		}
	}
	ok, retry := l.Allow("u1", "p1")
	if ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("6th reveal should be denied with retry, got ok=%v retry=%s", ok, retry)
	}
	if ok, _ := l.Allow("u2", "p1"); !ok {
		t.Fatal("other user should have its own window")
	}
	if ok, _ := l.Allow("u1", "p2"); !ok {
		t.Fatal("other project should have its own window")
	}
	now = now.Add(61 * time.Second)
	if ok, _ := l.Allow("u1", "p1"); !ok {
		t.Fatal("window should slide open after a minute")
	}
}
