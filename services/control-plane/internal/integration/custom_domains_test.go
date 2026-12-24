package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestIntegrationCustomDomainsPostgres verifies migration 022_custom_domains.sql (applied twice for
// idempotency), case-insensitive hostname uniqueness, the custom domain lifecycle over HTTP, and
// ON DELETE CASCADE from projects.
func TestIntegrationCustomDomainsPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	mig, err := os.ReadFile(filepath.Join(repoRoot(t), "migrations", "022_custom_domains.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(mig)); err != nil {
		t.Fatalf("re-apply 022_custom_domains.sql: %v", err)
	}
	var idx int
	if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM pg_indexes WHERE tablename='custom_domains' AND indexname IN ('uq_custom_domains_hostname_lower','idx_custom_domains_project_id')`).Scan(&idx); err != nil || idx != 2 {
		t.Fatalf("expected custom_domains indexes, got %d (%v)", idx, err)
	}

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()

	created, err := pg.CreateCustomDomain(ctx, domain.CustomDomain{ProjectID: "prj_edge_01", Hostname: "Store.Example.com", VerificationToken: "popdeploy-verify=aa", CNAMETarget: "edge.popdeploy.dev"})
	if err != nil {
		t.Fatalf("store create: %v", err)
	}
	if created.Hostname != "store.example.com" || created.SSLStatus != "pending" || created.TargetType != "worker" {
		t.Fatalf("unexpected stored domain: %+v", created)
	}
	if _, err := pg.CreateCustomDomain(ctx, domain.CustomDomain{ProjectID: "prj_pay_02", Hostname: "STORE.example.com", VerificationToken: "popdeploy-verify=bb", CNAMETarget: "edge.popdeploy.dev"}); err != store.ErrConflict {
		t.Fatalf("expected ErrConflict for case-insensitive duplicate, got %v", err)
	}
	if _, err := pg.CreateCustomDomain(ctx, domain.CustomDomain{ProjectID: "prj_missing", Hostname: "x.example.com", VerificationToken: "popdeploy-verify=cc", CNAMETarget: "edge.popdeploy.dev"}); err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound for missing project, got %v", err)
	}

	h := server.NewHandler(config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}}, pg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	owner := neonLogin(t, h, "gidion@acmecloud.dev")
	viewer := neonLogin(t, h, "auditor@acmecloud.dev")

	rec, list := neonDo(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/domains", viewer, nil)
	if rec.Code != 200 || len(list["domains"].([]any)) != 1 || list["custom_domain_mode"] != "stub" {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", viewer, map[string]any{"hostname": "viewer.example.com"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create: %d, want 403", rec.Code)
	}
	rec, body := neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains", owner, map[string]any{"hostname": "api.example.co.tz", "target_type": "console"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := body["domain"].(map[string]any)["id"].(string)
	rec, _ = neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_pay_02/domains", owner, map[string]any{"hostname": "API.example.co.tz"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d, want 409", rec.Code)
	}
	rec, v := neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/domains/"+id+"/verify", owner, nil)
	if rec.Code != 200 || v["verified"] != false || v["ssl_status"] != "pending" {
		t.Fatalf("verify (no DNS published): %d %s", rec.Code, rec.Body.String())
	}
	var checked bool
	if err := conn.QueryRow(ctx, `SELECT last_checked_at IS NOT NULL FROM custom_domains WHERE id=$1`, id).Scan(&checked); err != nil || !checked {
		t.Fatalf("last_checked_at not persisted: %v %v", checked, err)
	}

	// Persistence across store instances.
	pg2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg2.Close()
	if got, err := pg2.FindCustomDomainByHostname(ctx, "Api.Example.CO.tz"); err != nil || got.ID != id {
		t.Fatalf("find by hostname: %+v %v", got, err)
	}

	rec, _ = neonDo(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/domains/"+id, owner, nil)
	if rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if _, err := conn.Exec(ctx, `DELETE FROM projects WHERE id='prj_edge_01'`); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	var remaining int
	if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM custom_domains WHERE project_id='prj_edge_01'`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("cascade delete failed: remaining=%d err=%v", remaining, err)
	}
}
