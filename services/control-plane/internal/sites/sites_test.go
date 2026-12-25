package sites_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/sites"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestCollectAssetBundle_MetadataAndCacheHeaders(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("index.html", "<!doctype html><html><body>Hello PopDeploy</body></html>")
	mustWrite("assets/app-a1b2c3d4.js", "console.log('edge');")
	mustWrite("assets/main-98765432.css", "body{background:#050506;color:#fff}")
	mustWrite("logo.svg", "<svg xmlns='http://www.w3.org/2000/svg'></svg>")
	mustWrite(".env", "SECRET=should_be_ignored")
	mustWrite(".git/HEAD", "ref: refs/heads/main")

	bundle, err := sites.CollectAssetBundle(dir)
	if err != nil {
		t.Fatalf("CollectAssetBundle: %v", err)
	}
	if bundle.FileCount != 4 {
		t.Fatalf("expected 4 files (dotfiles ignored), got %d", bundle.FileCount)
	}
	byPath := make(map[string]domain.SiteAssetFile)
	for _, f := range bundle.Files {
		byPath[f.Path] = f
	}

	idx := byPath["/index.html"]
	if idx.ContentType != "text/html; charset=utf-8" || idx.CacheControl != sites.CacheControlHTML || idx.Immutable {
		t.Fatalf("unexpected index.html metadata: %+v", idx)
	}
	if len(idx.SHA256) != 64 {
		t.Fatalf("expected 64-char sha256, got %q", idx.SHA256)
	}

	js := byPath["/assets/app-a1b2c3d4.js"]
	if js.ContentType != "application/javascript; charset=utf-8" || js.CacheControl != sites.CacheControlImmut || !js.Immutable {
		t.Fatalf("unexpected js metadata: %+v", js)
	}

	css := byPath["/assets/main-98765432.css"]
	if css.ContentType != "text/css; charset=utf-8" || !css.Immutable {
		t.Fatalf("unexpected css metadata: %+v", css)
	}

	svg := byPath["/logo.svg"]
	if svg.ContentType != "image/svg+xml" {
		t.Fatalf("unexpected svg content-type: %q", svg.ContentType)
	}
}

func TestCollectAssetBundle_RejectsEscapingSymlink(t *testing.T) {
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>ok</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(dir, "leak.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	_, err := sites.CollectAssetBundle(dir)
	if !errors.Is(err, sites.ErrSymlinkEscape) {
		t.Fatalf("expected ErrSymlinkEscape, got %v", err)
	}
}

func TestGenerateEdgeRouterWorker_ContainsRoutingAndCaching(t *testing.T) {
	man := domain.SiteAssetManifest{
		ID:          "man_test123",
		ProjectID:   "prj_1",
		Framework:   "vite",
		SPAFallback: true,
		FileCount:   2,
		TotalBytes:  64,
		R2Prefix:    "sites/prj_1/man_test123",
		Files: []domain.SiteAssetFile{
			{Path: "/index.html", SHA256: strings.Repeat("a", 64), SizeBytes: 20, ContentType: "text/html; charset=utf-8", CacheControl: sites.CacheControlHTML},
			{Path: "/assets/app-123456.js", SHA256: strings.Repeat("b", 64), SizeBytes: 44, ContentType: "application/javascript; charset=utf-8", CacheControl: sites.CacheControlImmut, Immutable: true},
		},
	}
	rules := []domain.SiteRoutingRule{
		{ID: "srl_1", RuleType: "redirect", SourcePattern: "/old", Destination: "/new", StatusCode: 301, Enabled: true},
		{ID: "srl_2", RuleType: "rewrite", SourcePattern: "/docs/*", Destination: "/index.html", Enabled: true},
		{ID: "srl_3", RuleType: "header", SourcePattern: "/*", HeaderName: "X-Frame-Options", HeaderValue: "DENY", Enabled: true},
	}
	inline := map[string][]byte{
		"/index.html":           []byte("<h1>Edge CDN</h1>"),
		"/assets/app-123456.js": []byte("console.log('ok')"),
	}

	script := string(sites.GenerateEdgeRouterWorker(man, rules, inline))
	for _, want := range []string{
		"/_popdeploy/manifest",
		"If-None-Match",
		"status: 304",
		"ASSETS_BUCKET",
		"spa_fallback",
		"X-Frame-Options",
		"DENY",
		"/old",
		"/new",
		"X-Content-Type-Options",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("generated worker missing %q", want)
		}
	}
}

func TestHandlers_AtomicPromoteAndRuleValidation(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	user, err := st.FindOrCreateUser(ctx, "dev@popdeploy.dev", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrg(ctx, domain.Organization{Name: "Org", Slug: "org"}, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := st.CreateProject(ctx, domain.Project{OrgID: org.ID, Name: "Web", Slug: "web"})
	if err != nil {
		t.Fatal(err)
	}

	m1, _ := st.CreateSiteAssetManifest(ctx, domain.SiteAssetManifest{
		ProjectID: proj.ID, Framework: "vite", FileCount: 2, TotalBytes: 1024, IsActive: true, CreatedAt: time.Now().Add(-time.Minute),
	})
	m2, _ := st.CreateSiteAssetManifest(ctx, domain.SiteAssetManifest{
		ProjectID: proj.ID, Framework: "vite", FileCount: 3, TotalBytes: 2048, IsActive: true, CreatedAt: time.Now(),
	})

	got1, _ := st.GetSiteAssetManifest(ctx, proj.ID, m1.ID)
	if got1.IsActive {
		t.Fatalf("expected m1 to be inactive after m2 creation")
	}

	signer := identity.NewTokenSigner("test-secret-0123456789", time.Hour)
	token, err := signer.Sign(user.ID, user.Email, user.Name)
	if err != nil {
		t.Fatal(err)
	}
	guard := &identity.Guard{Store: st, Signer: signer}
	h := &sites.Handler{
		Store:            st,
		Adapter:          deployments.NewDeployAdapterWithSubdomain("stub", "", "", "popdeployhq"),
		WorkersSubdomain: "popdeployhq",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/projects/{projectId}/sites/manifests", guard.RequireProjectRole(domain.RoleViewer, h.ListManifests))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/sites/manifests/{manifestId}/promote", guard.RequireProjectRole(domain.RoleDeveloper, h.PromoteManifest))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/sites/rules", guard.RequireProjectRole(domain.RoleViewer, h.ListRules))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/sites/rules", guard.RequireProjectRole(domain.RoleDeveloper, h.CreateRule))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/sites/rules/{ruleId}", guard.RequireProjectRole(domain.RoleDeveloper, h.DeleteRule))

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Promote m1 back atomically
	rec := doReq(http.MethodPost, "/api/v1/projects/"+proj.ID+"/sites/manifests/"+m1.ID+"/promote", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("promote status=%d body=%s", rec.Code, rec.Body.String())
	}

	got1, _ = st.GetSiteAssetManifest(ctx, proj.ID, m1.ID)
	got2, _ := st.GetSiteAssetManifest(ctx, proj.ID, m2.ID)
	if !got1.IsActive || got2.IsActive {
		t.Fatalf("expected m1 active and m2 inactive after promote; got m1=%v m2=%v", got1.IsActive, got2.IsActive)
	}

	// Reject forbidden hop-by-hop header
	badRec := doReq(http.MethodPost, "/api/v1/projects/"+proj.ID+"/sites/rules", map[string]any{
		"rule_type":      "header",
		"source_pattern": "/*",
		"header_name":    "Host",
		"header_value":   "evil.com",
	})
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for forbidden header, got %d", badRec.Code)
	}

	// Create valid redirect rule and delete it
	goodRec := doReq(http.MethodPost, "/api/v1/projects/"+proj.ID+"/sites/rules", map[string]any{
		"rule_type":      "redirect",
		"source_pattern": "/legacy",
		"destination":    "/app",
		"status_code":    301,
	})
	if goodRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid rule, got %d body=%s", goodRec.Code, goodRec.Body.String())
	}
	var created struct {
		Rule domain.SiteRoutingRule `json:"rule"`
	}
	_ = json.Unmarshal(goodRec.Body.Bytes(), &created)

	delRec := doReq(http.MethodDelete, "/api/v1/projects/"+proj.ID+"/sites/rules/"+created.Rule.ID, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete rule, got %d", delRec.Code)
	}
}
