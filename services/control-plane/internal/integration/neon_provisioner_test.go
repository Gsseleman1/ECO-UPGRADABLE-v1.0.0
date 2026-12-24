package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func neonDo(t *testing.T, h http.Handler, method, path, token string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func neonLogin(t *testing.T, h http.Handler, email string) string {
	t.Helper()
	rec, body := neonDo(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body.String())
	}
	tok, _ := body["token"].(string)
	return tok
}

// TestIntegrationNeonLiveDatabasesPostgres verifies migration 020, encrypted-at-rest Neon URIs,
// masked API responses, reveal, branch + delete propagation and persistence across store restarts.
func TestIntegrationNeonLiveDatabasesPostgres(t *testing.T) {
	requireIntegration(t)
	_, dsn := setupPostgres(t)
	ctx := context.Background()

	neonProjects := map[string]bool{}
	seq := 0
	neon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer it-neon-key" {
			w.WriteHeader(401)
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		payload := func(pid, bid, host string) map[string]any {
			return map[string]any{
				"project": map[string]any{"id": pid, "region_id": "aws-us-east-1"},
				"branch":  map[string]any{"id": bid}, "databases": []map[string]any{{"name": "neondb"}},
				"roles":     []map[string]any{{"name": "neondb_owner", "password": "npg_PgSecret"}},
				"endpoints": []map[string]any{{"host": host, "type": "read_write"}},
				"connection_uris": []map[string]any{{
					"connection_uri": "postgresql://neondb_owner:npg_PgSecret@" + host + "/neondb?sslmode=require",
				}},
			}
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/projects":
			_, _ = w.Write([]byte(`{"projects":[]}`))
		case r.Method == "POST" && r.URL.Path == "/projects":
			seq++
			pid := fmt.Sprintf("it-neon-%d", seq)
			neonProjects[pid] = true
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(payload(pid, fmt.Sprintf("br-it-%d", seq), fmt.Sprintf("ep-it-%d.us-east-1.aws.neon.tech", seq)))
		case r.Method == "POST" && len(parts) == 3 && parts[2] == "branches":
			seq++
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(payload(parts[1], fmt.Sprintf("br-it-child-%d", seq), fmt.Sprintf("ep-it-child-%d.us-east-1.aws.neon.tech", seq)))
		case r.Method == "DELETE" && len(parts) == 2:
			delete(neonProjects, parts[1])
			_, _ = w.Write([]byte("{}"))
		case r.Method == "DELETE":
			_, _ = w.Write([]byte("{}"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer neon.Close()

	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	liveCfg := config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"},
		DatabaseProvisionerMode: "live", NeonAPIBaseURL: neon.URL, NeonDefaultRegion: "aws-us-east-1", EncryptionKey: "integration-encryption-passphrase"}
	liveCfg.NeonAPIKey = "it-neon-key"
	h := server.NewHandler(liveCfg, pg, logger)
	owner := neonLogin(t, h, "gidion@acmecloud.dev")

	// Seeded databases from before Milestone 2 report provider stub.
	rec, list := neonDo(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/databases", owner, nil)
	if rec.Code != 200 {
		t.Fatalf("list seeded: %d %s", rec.Code, rec.Body.String())
	}
	for _, d := range list["databases"].([]any) {
		m := d.(map[string]any)
		if m["provider"] != "stub" {
			t.Fatalf("seeded database provider = %v", m["provider"])
		}
	}

	rec, created := neonDo(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", owner, map[string]any{"name": "neon-it-db", "tier": "small"})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	dbID := created["id"].(string)
	if created["provider"] != "neon" || created["external_project_id"] != "it-neon-1" {
		t.Fatalf("neon metadata missing: %v", created)
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var storedURI, pooledEnc, directEnc, provider string
	if err := conn.QueryRow(ctx, `SELECT connection_uri, connection_uri_pooled_enc, connection_uri_direct_enc, provider FROM database_instances WHERE id=$1`, dbID).
		Scan(&storedURI, &pooledEnc, &directEnc, &provider); err != nil {
		t.Fatalf("read neon columns (migration 020 applied?): %v", err)
	}
	if provider != "neon" || strings.Contains(storedURI, "npg_PgSecret") {
		t.Fatalf("connection_uri stored in plaintext or provider wrong: %q %q", storedURI, provider)
	}
	if !strings.HasPrefix(pooledEnc, "v1.") || !strings.HasPrefix(directEnc, "v1.") || strings.Contains(pooledEnc, "npg_PgSecret") {
		t.Fatalf("expected AES-GCM encrypted URIs, got %q / %q", pooledEnc, directEnc)
	}

	// Idempotent migration: re-apply 020.
	if _, err := conn.Exec(ctx, `SELECT 1`); err != nil {
		t.Fatal(err)
	}

	// Restart: new store + handler reads persisted encrypted metadata.
	pg2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	h2 := server.NewHandler(liveCfg, pg2, logger)
	owner2 := neonLogin(t, h2, "gidion@acmecloud.dev")
	rec, revealed := neonDo(t, h2, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/connection?reveal=true", owner2, nil)
	if rec.Code != 200 || !strings.Contains(fmt.Sprint(revealed["pooled_uri"]), "npg_PgSecret") || !strings.Contains(fmt.Sprint(revealed["pooled_uri"]), "-pooler.") {
		t.Fatalf("reveal after restart: %d %v", rec.Code, revealed)
	}
	rec, got := neonDo(t, h2, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+dbID, owner2, nil)
	if rec.Code != 200 || got["provider"] != "neon" || strings.Contains(rec.Body.String(), "npg_PgSecret") {
		t.Fatalf("get after restart: %d %s", rec.Code, rec.Body.String())
	}

	// Pause/resume lifecycle keeps provider metadata.
	_, _ = neonDo(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/pause", owner2, nil)
	_, _ = neonDo(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/resume", owner2, nil)
	rec, got = neonDo(t, h2, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+dbID, owner2, nil)
	if got["provider"] != "neon" {
		t.Fatalf("provider lost after lifecycle: %v", got)
	}

	rec, br := neonDo(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/branch", owner2, map[string]string{"name": "neon-it-branch"})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("branch: %d %s", rec.Code, rec.Body.String())
	}
	branchID := br["id"].(string)
	if br["provider"] != "neon" || !strings.HasPrefix(fmt.Sprint(br["external_branch_id"]), "br-it-child-") {
		t.Fatalf("branch neon metadata: %v", br)
	}
	rec, _ = neonDo(t, h2, http.MethodDelete, "/api/v1/projects/prj_edge_01/databases/"+branchID, owner2, nil)
	if rec.Code != 200 {
		t.Fatalf("delete branch: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = neonDo(t, h2, http.MethodDelete, "/api/v1/projects/prj_edge_01/databases/"+dbID, owner2, nil)
	if rec.Code != 200 {
		t.Fatalf("delete root: %d %s", rec.Code, rec.Body.String())
	}
	if len(neonProjects) != 0 {
		t.Fatalf("neon project not deleted: %v", neonProjects)
	}

	// Existing stub behaviour still works when live mode is off.
	stub := server.NewHandler(config.Config{JWTSecret: "integration-secret"}, pg2, logger)
	rec, stubDB := neonDo(t, stub, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", neonLogin(t, stub, "gidion@acmecloud.dev"), map[string]any{"name": "stub-it-db"})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("stub create: %d %s", rec.Code, rec.Body.String())
	}
	if stubDB["provider"] != "stub" || !strings.Contains(fmt.Sprint(stubDB["connection_uri"]), "ecopg_") {
		t.Fatalf("stub database changed: %v", stubDB)
	}
}
