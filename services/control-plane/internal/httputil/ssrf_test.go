package httputil

import (
	"context"
	"net"
	"testing"
)

func TestIsPrivateOrReservedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.255",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"::1",
		"fe80::1",
		"fc00::1",
		"::ffff:127.0.0.1",
		"::ffff:169.254.169.254",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("failed to parse IP %q", s)
		}
		if !IsPrivateOrReservedIP(ip) {
			t.Errorf("expected %s to be blocked as private/reserved", s)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"2606:4700:4700::1111",
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsPrivateOrReservedIP(ip) {
			t.Errorf("expected public IP %s to be allowed", s)
		}
	}
}

func TestValidatePublicURLAndPostgres(t *testing.T) {
	ctx := context.Background()
	blockedURLs := []string{
		"http://127.0.0.1:8080/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/internal",
		"http://192.168.1.10/hook",
		"http://172.16.5.4/hook",
		"http://[::1]:8080/",
		"http://localhost:5432/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://user:pass@1.1.1.1/hook",
		"file:///etc/passwd",
	}
	for _, u := range blockedURLs {
		if err := ValidatePublicURL(ctx, u, false); err == nil {
			t.Errorf("expected ValidatePublicURL(%q) to fail", u)
		}
	}

	if err := ValidatePublicURL(ctx, "https://1.1.1.1/webhook", false); err != nil {
		t.Errorf("expected public IP URL to pass, got %v", err)
	}
	if err := ValidatePublicURL(ctx, "http://127.0.0.1:8080/hook", true); err != nil {
		t.Errorf("expected loopback URL to pass when allowPrivate=true, got %v", err)
	}

	blockedPG := []string{
		"postgres://user:pass@127.0.0.1:5432/db",
		"postgresql://user:pass@169.254.169.254:5432/db",
		"postgres://user:pass@10.0.0.1:5432/db",
		"postgres://user:pass@[::1]:5432/db",
		"postgres://user:pass@localhost:5432/db",
	}
	for _, u := range blockedPG {
		if err := ValidatePublicPostgresURL(ctx, u, false); err == nil {
			t.Errorf("expected ValidatePublicPostgresURL(%q) to fail", u)
		}
	}
	if err := ValidatePublicPostgresURL(ctx, "postgres://user:pass@1.1.1.1:5432/db?sslmode=require", false); err != nil {
		t.Errorf("expected public postgres URL to pass, got %v", err)
	}
}
