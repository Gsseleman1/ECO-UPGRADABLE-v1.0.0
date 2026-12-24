package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type fakeNeon struct {
	mu       sync.Mutex
	projects map[string]bool
	branches map[string]string
	deleted  []string
	regions  []string
}

func startFakeNeon(t *testing.T) (*fakeNeon, *httptest.Server) {
	f := &fakeNeon{projects: map[string]bool{}, branches: map[string]string{}}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer neon-secret" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"message":"invalid api key"}`))
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		payload := func(pid, bid, host string) map[string]any {
			return map[string]any{
				"project":   map[string]any{"id": pid, "region_id": "aws-eu-central-1"},
				"branch":    map[string]any{"id": bid},
				"databases": []map[string]any{{"name": "neondb"}},
				"roles":     []map[string]any{{"name": "neondb_owner", "password": "npg_TopSecret"}},
				"endpoints": []map[string]any{{"host": host, "type": "read_write"}},
				"connection_uris": []map[string]any{{
					"connection_uri": "postgresql://neondb_owner:npg_TopSecret@" + host + "/neondb?sslmode=require",
				}},
			}
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/projects":
			_ = json.NewEncoder(w).Encode(map[string]any{"projects": []map[string]any{{"id": "p"}}})
		case r.Method == "POST" && r.URL.Path == "/projects":
			var body struct {
				Project struct {
					RegionID string `json:"region_id"`
				} `json:"project"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.regions = append(f.regions, body.Project.RegionID)
			n++
			pid := fmt.Sprintf("neon-prj-%d", n)
			f.projects[pid] = true
			bid := fmt.Sprintf("br-root-%d", n)
			f.branches[bid] = pid
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(payload(pid, bid, fmt.Sprintf("ep-root-%d.eu-central-1.aws.neon.tech", n)))
		case r.Method == "POST" && len(parts) == 3 && parts[2] == "branches":
			n++
			bid := fmt.Sprintf("br-child-%d", n)
			f.branches[bid] = parts[1]
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(payload(parts[1], bid, fmt.Sprintf("ep-child-%d.eu-central-1.aws.neon.tech", n)))
		case r.Method == "DELETE" && len(parts) == 4 && parts[2] == "branches":
			f.deleted = append(f.deleted, "branch:"+parts[3])
			delete(f.branches, parts[3])
			_, _ = w.Write([]byte("{}"))
		case r.Method == "DELETE" && len(parts) == 2:
			f.deleted = append(f.deleted, "project:"+parts[1])
			delete(f.projects, parts[1])
			_, _ = w.Write([]byte("{}"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func neonTestServer(baseURL string) http.Handler {
	cfg := config.Config{
		Port: "8080", Env: "test", JWTSecret: "test-secret-key",
		CORSAllowedOrigins:      []string{"http://localhost:3000"},
		DatabaseProvisionerMode: "live",
		NeonAPIKey:              "neon-secret", NeonAPIBaseURL: baseURL,
		NeonDefaultRegion: "aws-us-east-1",
	}
	return server.NewHandler(cfg, store.NewMemoryStore(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestNeonLiveDatabaseLifecycleAndConnectionReveal(t *testing.T) {
	f, neon := startFakeNeon(t)
	h := neonTestServer(neon.URL)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	dev := loginAs(t, h, "dev@acmecloud.dev")
	viewer := loginAs(t, h, "auditor@acmecloud.dev")

	rec, st := doJSON(t, h, http.MethodGet, "/api/v1/system/databases/provisioner?probe=true", owner, nil)
	if rec.Code != 200 || st["live"] != true || st["provider"] != "neon" {
		t.Fatalf("status %d %v", rec.Code, st)
	}
	if probe, _ := st["probe"].(map[string]any); probe == nil || probe["reachable"] != true {
		t.Fatalf("probe failed: %v", st)
	}

	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", owner, map[string]any{
		"name": "neon-shop", "tier": "micro", "neon_region": "aws-eu-central-1",
	})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("create status %d body %s", rec.Code, rec.Body.String())
	}
	dbID, _ := created["id"].(string)
	if created["provider"] != "neon" || created["external_project_id"] == "" || created["neon_region"] != "aws-eu-central-1" {
		t.Fatalf("missing neon metadata: %v", created)
	}
	if uri, _ := created["connection_uri"].(string); strings.Contains(uri, "npg_TopSecret") || !strings.Contains(uri, "••") {
		t.Fatalf("connection_uri must be masked, got %q", uri)
	}
	if strings.Contains(rec.Body.String(), "npg_TopSecret") || strings.Contains(rec.Body.String(), "_enc") {
		t.Fatalf("secret leaked in create response: %s", rec.Body.String())
	}
	if len(f.regions) != 1 || f.regions[0] != "aws-eu-central-1" {
		t.Fatalf("neon region not forwarded: %v", f.regions)
	}

	rec, list := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/databases", viewer, nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "npg_TopSecret") {
		t.Fatalf("list leaked secret or failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = list

	base := "/api/v1/projects/prj_edge_01/databases/" + dbID + "/connection"
	rec, masked := doJSON(t, h, http.MethodGet, base, viewer, nil)
	if rec.Code != 200 || masked["revealed"] != false || strings.Contains(rec.Body.String(), "npg_TopSecret") {
		t.Fatalf("masked connection %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, base+"?reveal=true", viewer, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer reveal should be 403, got %d", rec.Code)
	}
	rec, revealed := doJSON(t, h, http.MethodGet, base+"?reveal=true", dev, nil)
	if rec.Code != 200 || revealed["revealed"] != true {
		t.Fatalf("developer reveal %d %s", rec.Code, rec.Body.String())
	}
	pooled, _ := revealed["pooled_uri"].(string)
	direct, _ := revealed["direct_uri"].(string)
	if !strings.Contains(pooled, "npg_TopSecret") || !strings.Contains(pooled, "-pooler.") || strings.Contains(direct, "-pooler.") || !strings.Contains(direct, "npg_TopSecret") {
		t.Fatalf("unexpected revealed uris pooled=%q direct=%q", pooled, direct)
	}

	rec, bad := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", owner, map[string]any{"name": "bad-region", "neon_region": "mars-1"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid neon region should be 400, got %d %v", rec.Code, bad)
	}

	rec, branched := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/branch", dev, map[string]string{"name": "neon-shop-br"})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("branch %d %s", rec.Code, rec.Body.String())
	}
	branchID, _ := branched["id"].(string)
	if branched["provider"] != "neon" || branched["external_branch_id"] == "" || strings.Contains(rec.Body.String(), "npg_TopSecret") {
		t.Fatalf("branch metadata %v", branched)
	}
	rec, brConn := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+branchID+"/connection?reveal=true", owner, nil)
	if rec.Code != 200 || !strings.Contains(fmt.Sprint(brConn["direct_uri"]), "ep-child-") {
		t.Fatalf("branch connection %d %v", rec.Code, brConn)
	}

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/databases/"+dbID, owner, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("deleting parent with branches should be 409, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/databases/"+branchID, owner, nil)
	if rec.Code != 200 {
		t.Fatalf("delete branch %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/databases/"+dbID, owner, nil)
	if rec.Code != 200 {
		t.Fatalf("delete root %d %s", rec.Code, rec.Body.String())
	}
	joined := strings.Join(f.deleted, ",")
	if !strings.Contains(joined, "branch:br-child-") || !strings.Contains(joined, "project:neon-prj-") {
		t.Fatalf("neon deletes not propagated: %v", f.deleted)
	}
	if len(f.projects) != 0 {
		t.Fatalf("neon project leaked: %v", f.projects)
	}
}

func TestNeonStubDefaultAndMissingKeyFallback(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.NewHandler(config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}}, store.NewMemoryStore(), logger)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	rec, st := doJSON(t, h, http.MethodGet, "/api/v1/system/databases/provisioner", owner, nil)
	if rec.Code != 200 || st["live"] != false || st["mode"] != "stub" {
		t.Fatalf("default provisioner status %d %v", rec.Code, st)
	}
	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", owner, map[string]any{"name": "stub-db", "neon_region": "aws-eu-central-1"})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("stub create %d %s", rec.Code, rec.Body.String())
	}
	if created["provider"] != "stub" {
		t.Fatalf("expected stub provider, got %v", created["provider"])
	}
	id, _ := created["id"].(string)
	rec, conn := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+id+"/connection?reveal=true", owner, nil)
	if rec.Code != 200 || !strings.HasPrefix(fmt.Sprint(conn["direct_uri"]), "postgres://") {
		t.Fatalf("stub connection %d %v", rec.Code, conn)
	}

	h2 := server.NewHandler(config.Config{JWTSecret: "test-secret-key", DatabaseProvisionerMode: "live"}, store.NewMemoryStore(), logger)
	owner2 := loginAs(t, h2, "gidion@acmecloud.dev")
	_, st2 := doJSON(t, h2, http.MethodGet, "/api/v1/system/databases/provisioner", owner2, nil)
	if st2["live"] != false || !strings.Contains(fmt.Sprint(st2["note"]), "NEON_API_KEY") {
		t.Fatalf("missing key fallback not reported: %v", st2)
	}
}
