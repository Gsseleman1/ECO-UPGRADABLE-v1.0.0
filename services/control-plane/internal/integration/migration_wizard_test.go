package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/migrations"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestIntegrationMigrationWizardPostgres verifies migration 027_migration_wizard.sql
// (idempotent re-apply), migration_runs persistence, and real live Postgres 17
// read-only schema & table parity inspection.
func TestIntegrationMigrationWizardPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	mig, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", "027_migration_wizard.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(mig)); err != nil {
		t.Fatalf("re-apply 027_migration_wizard.sql: %v", err)
	}

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()

	// 1. Persist and fetch migration_run in Postgres
	saved, err := pg.UpsertMigrationRun(ctx, domain.MigrationRun{
		OrgID:              "org_acme_01",
		ProjectID:          "prj_edge_01",
		SourcePlatform:     "vercel_supabase",
		Status:             "in_progress",
		TargetDatabaseID:   "db_pay_pg_01",
		TargetBucketID:     "r2_receipts_01",
		ImportedEnvCount:   7,
		VerifiedTableCount: 12,
		CreatedBy:          "usr_owner_01",
		Steps: map[string]any{
			"env_imported": map[string]any{"done": true, "imported_count": 7},
			"db_verified":  map[string]any{"done": true, "table_count": 12},
		},
	})
	if err != nil {
		t.Fatalf("upsert migration run: %v", err)
	}
	got, found, err := pg.GetLatestMigrationRun(ctx, "org_acme_01", "prj_edge_01")
	if err != nil || !found {
		t.Fatalf("get latest migration run: found=%v err=%v", found, err)
	}
	if got.ID != saved.ID || got.ImportedEnvCount != 7 || got.VerifiedTableCount != 12 {
		t.Fatalf("unexpected migration run from postgres: %+v", got)
	}

	// 2. Live read-only Postgres 17 schema & table parity inspection against real local DB
	srcInsp := migrations.InspectPostgres(ctx, dsn, true)
	tgtInsp := migrations.InspectPostgres(ctx, dsn, false)
	if srcInsp.Mode != "live" || !srcInsp.Reachable || srcInsp.TableCount == 0 {
		t.Fatalf("expected live reachable postgres inspection with tables, got %+v", srcInsp)
	}
	diff := migrations.ComputeTableParityDiff(srcInsp, tgtInsp)
	if diff.ParityPercent != 100 || len(diff.MissingInTarget) != 0 {
		t.Fatalf("expected 100%% parity comparing DB to itself, got %+v", diff)
	}
}
