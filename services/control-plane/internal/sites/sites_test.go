package sites_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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

func TestGenerateEdgeRouterWorker_ContainsInlineSlidingWindowRateLimiter(t *testing.T) {
	man := domain.SiteAssetManifest{
		ID: "man_u27", ProjectID: "prj_u27", Framework: "static", SPAFallback: true, FileCount: 1,
		Files: []domain.SiteAssetFile{{Path: "/index.html", SHA256: strings.Repeat("c", 64), SizeBytes: 12, ContentType: "text/html; charset=utf-8"}},
	}
	script := string(sites.GenerateEdgeRouterWorkerWithOptions(man, nil, map[string][]byte{"/index.html": []byte("<h1>u27</h1>")}, sites.EdgeRouterOptions{FlagsAPIBaseURL: "https://api.staging.example.test"}))
	for _, want := range []string{
		"const EDGE_WAF_RATE_WINDOWS = new Map()",
		"EDGE_WAF_RATE_MAX_KEYS = 5000",
		"function edgeWafSlidingWindowAllow(",
		`act === "rate_limit"`,
		"r.rate_limit_rpm",
		"p.rate_limit_requests",
		"p.rate_limit_window_seconds",
		"status: 429",
		"Retry-After",
		"X-RateLimit-Limit",
		"X-RateLimit-Remaining",
		`"X-PopDeploy-WAF-Action": "rate_limited"`,
		`headers.set("X-PopDeploy-WAF-Action", "logged")`,
		`const FLAGS_API_BASE = "https://api.staging.example.test"`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("generated worker missing %q", want)
		}
	}
	if strings.Contains(script, `(p.mode || "enforce").toLowerCase() === "monitor") return null`) {
		t.Fatalf("monitor mode must still evaluate and log inline WAF decisions")
	}
}

// TestGenerateEdgeRouterWorker_NodeSlidingWindowRateLimit executes the generated Worker in Node.js
// against a mock WAF manifest and verifies exact 50x200 + 50x429 enforcement (and monitor-mode pass-through).
func TestGenerateEdgeRouterWorker_NodeSlidingWindowRateLimit(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	man := domain.SiteAssetManifest{
		ID: "man_u27_node", ProjectID: "prj_u27_node", Framework: "static", SPAFallback: true, FileCount: 1,
		Files: []domain.SiteAssetFile{{Path: "/index.html", SHA256: strings.Repeat("d", 64), SizeBytes: 12, ContentType: "text/html; charset=utf-8"}},
	}
	script := sites.GenerateEdgeRouterWorkerWithOptions(man, nil, map[string][]byte{"/index.html": []byte("<h1>u27</h1>")}, sites.EdgeRouterOptions{FlagsAPIBaseURL: "https://api.staging.example.test"})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "worker.mjs"), script, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(nodeBin, "--check", filepath.Join(dir, "worker.mjs")).CombinedOutput(); err != nil {
		t.Fatalf("node --check failed: %v\n%s", err, out)
	}
	harness := `
import { pathToFileURL } from "node:url";
const dir = process.argv[2];
function manifest(mode) {
  return {
    project_id: "prj_u27_node",
    policy: { enabled: true, mode, rate_limit_requests: 50, rate_limit_window_seconds: 60, turnstile_challenge_enabled: false, block_known_bots: true, blocked_countries: ["KP"], blocked_ips: [], allowed_ips: [] },
    rules: [
      { id: "r_admin", name: "block-admin", priority: 10, enabled: true, match_field: "path", match_op: "prefix", match_value: "/admin", action: "block" },
      { id: "r_api", name: "api-rpm", priority: 20, enabled: true, match_field: "path", match_op: "prefix", match_value: "/api/", action: "rate_limit", rate_limit_rpm: 5 },
    ],
  };
}
let current = manifest("enforce");
globalThis.fetch = async () => new Response(JSON.stringify(current), { status: 200, headers: { "Content-Type": "application/json" } });
async function load(tag) {
  return (await import(pathToFileURL(dir + "/worker.mjs").href + "?" + tag)).default;
}
async function burst(worker, n, path, ip, country) {
  const counts = {};
  let last = null;
  let firstLimited = null;
  let allowedWithHeaders = 0;
  for (let i = 0; i < n; i++) {
    const res = await worker.fetch(new Request("https://site.example.test" + path, { headers: { "CF-Connecting-IP": ip, "CF-IPCountry": country || "TZ", "User-Agent": "Mozilla/5.0" } }), {});
    counts[res.status] = (counts[res.status] || 0) + 1;
    if (res.status === 200 && res.headers.get("X-RateLimit-Limit")) allowedWithHeaders++;
    if (res.status === 429 && !firstLimited) {
      firstLimited = { retry: res.headers.get("Retry-After"), limit: res.headers.get("X-RateLimit-Limit"), remaining: res.headers.get("X-RateLimit-Remaining"), action: res.headers.get("X-PopDeploy-WAF-Action"), ct: res.headers.get("Content-Type") };
    }
    last = { status: res.status, action: res.headers.get("X-PopDeploy-WAF-Action") };
  }
  return { counts, firstLimited, last, allowedWithHeaders };
}
const out = {};
const enforce = await load("enforce");
out.global = await burst(enforce, 100, "/", "203.0.113.10");
out.otherIP = await burst(enforce, 1, "/", "203.0.113.11");
out.admin = await burst(enforce, 1, "/admin/panel", "198.51.100.1");
out.kp = await burst(enforce, 1, "/", "198.51.100.2", "KP");
out.rule = await burst(enforce, 8, "/api/items", "198.51.100.3");
current = manifest("monitor");
const monitor = await load("monitor");
out.monitor = await burst(monitor, 100, "/", "203.0.113.10");
out.monitorAdmin = await burst(monitor, 1, "/admin", "203.0.113.20");
console.log(JSON.stringify(out));
`
	if err := os.WriteFile(filepath.Join(dir, "harness.mjs"), []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(nodeBin, filepath.Join(dir, "harness.mjs"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node harness failed: %v\n%s", err, out)
	}
	type burstResult struct {
		Counts       map[string]int `json:"counts"`
		FirstLimited *struct {
			Retry     string `json:"retry"`
			Limit     string `json:"limit"`
			Remaining string `json:"remaining"`
			Action    string `json:"action"`
			CT        string `json:"ct"`
		} `json:"firstLimited"`
		Last struct {
			Status int    `json:"status"`
			Action string `json:"action"`
		} `json:"last"`
		AllowedWithHeaders int `json:"allowedWithHeaders"`
	}
	var res struct {
		Global       burstResult `json:"global"`
		OtherIP      burstResult `json:"otherIP"`
		Admin        burstResult `json:"admin"`
		KP           burstResult `json:"kp"`
		Rule         burstResult `json:"rule"`
		Monitor      burstResult `json:"monitor"`
		MonitorAdmin burstResult `json:"monitorAdmin"`
	}
	line := strings.TrimSpace(string(out))
	if idx := strings.LastIndex(line, "\n"); idx >= 0 {
		line = line[idx+1:]
	}
	if err := json.Unmarshal([]byte(line), &res); err != nil {
		t.Fatalf("decode node output: %v\n%s", err, out)
	}
	t.Logf("node worker results: %s", line)
	if res.Global.Counts["200"] != 50 || res.Global.Counts["429"] != 50 {
		t.Fatalf("enforce 50/60s: expected 50x200 + 50x429, got %v", res.Global.Counts)
	}
	if fl := res.Global.FirstLimited; fl == nil || fl.Limit != "50" || fl.Remaining != "0" || fl.Action != "rate_limited" || fl.Retry == "" || !strings.Contains(fl.CT, "application/json") {
		t.Fatalf("unexpected 429 headers: %+v", res.Global.FirstLimited)
	}
	if res.Global.AllowedWithHeaders != 50 {
		t.Fatalf("expected 50 allowed responses with X-RateLimit-Limit, got %d", res.Global.AllowedWithHeaders)
	}
	if res.OtherIP.Counts["200"] != 1 {
		t.Fatalf("different IP should not share the window, got %v", res.OtherIP.Counts)
	}
	if res.Admin.Counts["403"] != 1 || res.KP.Counts["403"] != 1 {
		t.Fatalf("expected /admin 403 and KP 403, got admin=%v kp=%v", res.Admin.Counts, res.KP.Counts)
	}
	if res.Rule.Counts["200"] != 5 || res.Rule.Counts["429"] != 3 {
		t.Fatalf("per-rule rate_limit_rpm=5: expected 5x200 + 3x429, got %v", res.Rule.Counts)
	}
	if res.Monitor.Counts["200"] != 100 || res.Monitor.Counts["429"] != 0 {
		t.Fatalf("monitor mode: expected 100x200, got %v", res.Monitor.Counts)
	}
	if res.Monitor.Last.Action != "logged" {
		t.Fatalf("monitor mode over-limit response should carry X-PopDeploy-WAF-Action: logged, got %q", res.Monitor.Last.Action)
	}
	if res.MonitorAdmin.Counts["200"] != 1 || res.MonitorAdmin.Last.Action != "logged" {
		t.Fatalf("monitor mode /admin should be 200 logged, got %v action=%q", res.MonitorAdmin.Counts, res.MonitorAdmin.Last.Action)
	}
}
