package databases

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// mockNeon is an in-memory fake of the Neon REST API v2.
type mockNeon struct {
	mu       sync.Mutex
	srv      *httptest.Server
	projects map[string]bool
	branches map[string]string // branch id -> project id
	calls    []string
	authSeen string
	orgSeen  string
	failNext int
	seq      int
}

func newMockNeon(t *testing.T) *mockNeon {
	t.Helper()
	m := &mockNeon{projects: map[string]bool{}, branches: map[string]string{}}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockNeon) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, r.Method+" "+r.URL.Path)
	m.authSeen = r.Header.Get("Authorization")
	w.Header().Set("Content-Type", "application/json")
	if m.authSeen != "Bearer test-neon-key" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"authentication failed"}`))
		return
	}
	if m.failNext > 0 {
		m.failNext--
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"injected failure"}`))
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/projects":
		m.orgSeen = r.URL.Query().Get("org_id")
		list := []map[string]any{}
		for id := range m.projects {
			list = append(list, map[string]any{"id": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"projects": list})
	case r.Method == http.MethodPost && r.URL.Path == "/projects":
		var body struct {
			Project struct {
				Name     string `json:"name"`
				RegionID string `json:"region_id"`
				PGVer    int    `json:"pg_version"`
				OrgID    string `json:"org_id"`
			} `json:"project"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Project.PGVer != 17 || !strings.HasPrefix(body.Project.RegionID, "aws-") && !strings.HasPrefix(body.Project.RegionID, "azure-") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"bad project payload"}`))
			return
		}
		m.orgSeen = body.Project.OrgID
		m.seq++
		pid := fmt.Sprintf("proud-proj-%d", m.seq)
		bid := fmt.Sprintf("br-main-%d", m.seq)
		m.projects[pid] = true
		m.branches[bid] = pid
		host := fmt.Sprintf("ep-cool-%d.%s.aws.neon.tech", m.seq, strings.TrimPrefix(body.Project.RegionID, "aws-"))
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(neonPayload(pid, bid, host, body.Project.RegionID, true))
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "projects" && parts[2] == "branches":
		pid := parts[1]
		if !m.projects[pid] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body struct {
			Branch struct {
				Name     string `json:"name"`
				ParentID string `json:"parent_id"`
			} `json:"branch"`
			Endpoints []map[string]any `json:"endpoints"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Branch.ParentID == "" || len(body.Endpoints) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"branch requires parent_id and endpoint"}`))
			return
		}
		m.seq++
		bid := fmt.Sprintf("br-child-%d", m.seq)
		m.branches[bid] = pid
		host := fmt.Sprintf("ep-branch-%d.us-east-1.aws.neon.tech", m.seq)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(neonPayload(pid, bid, host, "", false))
	case r.Method == http.MethodDelete && len(parts) == 4 && parts[2] == "branches":
		if _, ok := m.branches[parts[3]]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(m.branches, parts[3])
		_ = json.NewEncoder(w).Encode(map[string]any{})
	case r.Method == http.MethodDelete && len(parts) == 2 && parts[0] == "projects":
		if !m.projects[parts[1]] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(m.projects, parts[1])
		for b, p := range m.branches {
			if p == parts[1] {
				delete(m.branches, b)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func neonPayload(pid, bid, host, region string, withURIs bool) map[string]any {
	out := map[string]any{
		"branch":    map[string]any{"id": bid},
		"databases": []map[string]any{{"name": "neondb", "branch_id": bid}},
		"roles":     []map[string]any{{"name": "neondb_owner", "password": "npg_S3cretPass", "branch_id": bid}},
		"endpoints": []map[string]any{{"id": strings.Split(host, ".")[0], "host": host, "branch_id": bid, "type": "read_write"}},
	}
	if pid != "" && region != "" {
		out["project"] = map[string]any{"id": pid, "region_id": region, "pg_version": 17}
	}
	if withURIs {
		out["connection_uris"] = []map[string]any{{
			"connection_uri": "postgresql://neondb_owner:npg_S3cretPass@" + host + "/neondb?sslmode=require",
			"connection_parameters": map[string]any{
				"database": "neondb", "password": "npg_S3cretPass", "role": "neondb_owner", "host": host,
				"pooler_host": PooledHost(host),
			},
		}}
	}
	return out
}

func (m *mockNeon) called(prefix string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func TestSplitPooledDirectAndRegionMapping(t *testing.T) {
	d, p := SplitPooledDirect("postgresql://u:pw@ep-x-1-pooler.us-east-1.aws.neon.tech/neondb?sslmode=require")
	if d != "postgresql://u:pw@ep-x-1.us-east-1.aws.neon.tech/neondb?sslmode=require" {
		t.Fatalf("direct = %s", d)
	}
	if p != "postgresql://u:pw@ep-x-1-pooler.us-east-1.aws.neon.tech/neondb?sslmode=require" {
		t.Fatalf("pooled = %s", p)
	}
	cases := map[string]string{
		"iad-us-east": "aws-us-east-1", "fra-eu-central": "aws-eu-central-1", "sin-ap-southeast": "aws-ap-southeast-1",
		"jnb-af-south": "aws-ap-southeast-1", "aws-eu-west-2": "aws-eu-west-2", "": "aws-us-east-2",
	}
	for in, want := range cases {
		if got := MapRegionToNeon(in, "aws-us-east-2"); got != want {
			t.Errorf("MapRegionToNeon(%q) = %q, want %q", in, got, want)
		}
	}
	if IsNeonRegion("iad-us-east") || !IsNeonRegion("aws-us-east-1") || IsNeonRegion("aws-us-east-1;drop") {
		t.Fatal("IsNeonRegion validation failed")
	}
}

func TestNeonClientCreateBranchDeleteAndProbe(t *testing.T) {
	m := newMockNeon(t)
	c := NewNeonClient(m.srv.URL, "test-neon-key", "org-123")
	ctx := context.Background()

	res, err := c.CreateDatabase(ctx, ProvisionRequest{DatabaseID: "db_abc", Name: "shop", Version: "17.2", Pooling: true}, "aws-eu-central-1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if res.ProjectID == "" || res.BranchID == "" || res.Database != "neondb" || res.Role != "neondb_owner" {
		t.Fatalf("unexpected result %+v", res)
	}
	if !strings.Contains(res.PooledURI, "-pooler.") || strings.Contains(res.DirectURI, "-pooler.") {
		t.Fatalf("pooled/direct mismatch: %s / %s", res.PooledURI, res.DirectURI)
	}
	if !strings.Contains(res.DirectURI, "npg_S3cretPass") || !strings.HasPrefix(res.Host, "ep-cool-") {
		t.Fatalf("missing credentials or host: %+v", res)
	}
	if m.authSeen != "Bearer test-neon-key" || m.orgSeen != "org-123" {
		t.Fatalf("auth=%q org=%q", m.authSeen, m.orgSeen)
	}

	br, err := c.CreateBranch(ctx, res.ProjectID, res.BranchID, "shop-branch")
	if err != nil {
		t.Fatalf("branch: %v", err)
	}
	if br.BranchID == "" || br.ProjectID != res.ProjectID {
		t.Fatalf("unexpected branch %+v", br)
	}
	// Branch payload omitted connection_uris: client falls back to /connection_uri which the mock 404s,
	// so URIs may be empty here; the handler reconstructs them from the parent.
	if err := c.DeleteBranch(ctx, res.ProjectID, br.BranchID); err != nil {
		t.Fatalf("delete branch: %v", err)
	}
	if err := c.DeleteBranch(ctx, res.ProjectID, br.BranchID); err != nil {
		t.Fatalf("delete branch is not idempotent on 404: %v", err)
	}
	probe, err := c.LiveProbe(ctx)
	if err != nil || !probe.Reachable || probe.ProjectCount != 1 {
		t.Fatalf("probe %+v err %v", probe, err)
	}
	if err := c.DeleteDatabase(ctx, res.ProjectID); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	if len(m.projects) != 0 {
		t.Fatalf("project not deleted")
	}

	bad := NewNeonClient(m.srv.URL, "wrong", "")
	if _, err := bad.LiveProbe(ctx); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 probe error, got %v", err)
	}
	nokey := NewNeonClient(m.srv.URL, "", "")
	if _, err := nokey.CreateDatabase(ctx, ProvisionRequest{Name: "x"}, ""); err == nil {
		t.Fatal("expected error without API key")
	}
}

func TestNeonProvisionerInterface(t *testing.T) {
	m := newMockNeon(t)
	var p Provisioner = NewNeonProvisioner(NewNeonClient(m.srv.URL, "test-neon-key", ""))
	if p.Mode() != "neon" {
		t.Fatalf("mode %s", p.Mode())
	}
	res, err := p.Provision(context.Background(), ProvisionRequest{DatabaseID: "db_1", Name: "api", Version: "17.2", Region: "fra-eu-central", Pooling: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProvisionMode != "neon" || !strings.Contains(res.ConnectionURI, "-pooler.") {
		t.Fatalf("unexpected provision result %+v", res)
	}
	art, err := p.CreateBackup(context.Background(), domain.DatabaseInstance{ID: "db_1", ProjectID: "prj_1", Name: "api", StorageMB: 128}, "bkp_1", "manual")
	if err != nil || art.ChecksumSHA256 == "" {
		t.Fatalf("backup %+v %v", art, err)
	}
}
