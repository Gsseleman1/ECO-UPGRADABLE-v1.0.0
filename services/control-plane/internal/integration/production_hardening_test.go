package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestIntegrationProductionHardeningPostgres verifies migration 025_production_hardening.sql
// (idempotent re-apply), org_security_policies persistence, and security_alerts create/list/ack.
func TestIntegrationProductionHardeningPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	mig, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", "025_production_hardening.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(mig)); err != nil {
		t.Fatalf("re-apply 025_production_hardening.sql: %v", err)
	}

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()

	// 1. Upsert & fetch security policy
	saved, err := pg.UpsertOrgSecurityPolicy(ctx, domain.OrgSecurityPolicy{
		OrgID:                 "org_acme_01",
		AlertEmail:            "security@acmecloud.dev",
		AlertWebhookURL:       "https://hooks.example.com/security",
		NotifyOnRateLimit:     true,
		NotifyOnAuthFailures:  true,
		NotifyOnQuotaExceeded: false,
		RequireVerifiedEmail:  true,
	})
	if err != nil {
		t.Fatalf("upsert security policy: %v", err)
	}
	got, ok, err := pg.GetOrgSecurityPolicy(ctx, "org_acme_01")
	if err != nil || !ok {
		t.Fatalf("get security policy: ok=%v err=%v", ok, err)
	}
	if got.AlertEmail != saved.AlertEmail || got.NotifyOnQuotaExceeded != false || !got.RequireVerifiedEmail {
		t.Fatalf("unexpected policy from postgres: %+v", got)
	}

	// 2. Create, list, and acknowledge security alert
	created, err := pg.CreateSecurityAlert(ctx, domain.SecurityAlert{
		OrgID:    "org_acme_01",
		Severity: "warning",
		Category: "test",
		Title:    "Postgres Integration Test Alert",
		Message:  "Verified security_alerts persistence.",
		Metadata: map[string]any{"source": "integration"},
	})
	if err != nil {
		t.Fatalf("create security alert: %v", err)
	}
	alerts, err := pg.ListSecurityAlerts(ctx, "org_acme_01", 20)
	if err != nil || len(alerts) == 0 {
		t.Fatalf("list security alerts: len=%d err=%v", len(alerts), err)
	}
	found := false
	for _, a := range alerts {
		if a.ID == created.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("created alert %s not found in list", created.ID)
	}

	acked, err := pg.AcknowledgeSecurityAlert(ctx, "org_acme_01", created.ID, "gidion@acmecloud.dev", time.Now().UTC())
	if err != nil {
		t.Fatalf("ack security alert: %v", err)
	}
	if acked.AcknowledgedAt == nil || acked.AcknowledgedBy != "gidion@acmecloud.dev" {
		t.Fatalf("expected acknowledged alert, got %+v", acked)
	}
}
