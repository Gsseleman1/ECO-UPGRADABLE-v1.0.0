package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func quotaServer(enabled, set bool) http.Handler {
	cfg := config.Config{
		Port: "8080", Env: "test", JWTSecret: "test-secret-key",
		CORSAllowedOrigins:         []string{"http://localhost:3000"},
		QuotaEnforcementEnabled:    enabled,
		QuotaEnforcementEnabledSet: set,
	}
	return server.NewHandler(cfg, store.NewMemoryStore(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

type quotaResp struct {
	OrgID              string `json:"org_id"`
	Plan               string `json:"plan"`
	EnforcementEnabled bool   `json:"enforcement_enabled"`
	Resources          []struct {
		Key      string  `json:"key"`
		Label    string  `json:"label"`
		Used     int     `json:"used"`
		Limit    int     `json:"limit"`
		Percent  float64 `json:"percent"`
		Exceeded bool    `json:"exceeded"`
	} `json:"resources"`
}

func getQuotas(t *testing.T, h http.Handler, orgID, tok string) quotaResp {
	t.Helper()
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+orgID+"/quotas", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET quotas %s: %d %s", orgID, rec.Code, rec.Body.String())
	}
	var q quotaResp
	if err := json.Unmarshal(rec.Body.Bytes(), &q); err != nil {
		t.Fatalf("decode quotas: %v", err)
	}
	return q
}

func quotaUsed(q quotaResp, key string) (int, int, bool) {
	for _, r := range q.Resources {
		if r.Key == key {
			return r.Used, r.Limit, r.Exceeded
		}
	}
	return -1, -1, false
}

func quotaErrCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		c, _ := e["code"].(string)
		return c
	}
	return ""
}

func errDetails(body map[string]any) map[string]any {
	if e, ok := body["error"].(map[string]any); ok {
		d, _ := e["details"].(map[string]any)
		return d
	}
	return nil
}

// signupFreeOrg creates a brand-new free-plan account and returns its token, org id and starter project id.
func signupFreeOrg(t *testing.T, h http.Handler, tag string) (string, string, string) {
	t.Helper()
	email := fmt.Sprintf("quota.%s.%d@example.com", tag, time.Now().UnixNano())
	rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/signup", "", map[string]string{"email": email, "name": "Quota " + tag, "password": "password123"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	tok, _ := body["token"].(string)
	org, _ := body["org"].(map[string]any)
	prj, _ := body["project"].(map[string]any)
	orgID, _ := org["id"].(string)
	prjID, _ := prj["id"].(string)
	if tok == "" || orgID == "" || prjID == "" {
		t.Fatalf("signup response missing token/org/project: %v", body)
	}
	return tok, orgID, prjID
}

func mustCreate(t *testing.T, h http.Handler, method, path, tok string, body any, want int, what string) map[string]any {
	t.Helper()
	rec, res := doJSON(t, h, method, path, tok, body)
	if rec.Code != want {
		t.Fatalf("%s: want %d got %d %s", what, want, rec.Code, rec.Body.String())
	}
	return res
}

func TestPlanResourceLimits(t *testing.T) {
	free := billing.PlanResourceLimits("free")
	if free != (billing.PlanLimits{Projects: 3, Databases: 2, Buckets: 3, CustomDomains: 2, DeploymentsPerDay: 20}) {
		t.Fatalf("free limits: %+v", free)
	}
	if billing.PlanResourceLimits("starter") != free {
		t.Fatalf("starter should alias free")
	}
	if got := billing.PlanResourceLimits("pro"); got != (billing.PlanLimits{Projects: 20, Databases: 10, Buckets: 25, CustomDomains: 25, DeploymentsPerDay: 500}) {
		t.Fatalf("pro limits: %+v", got)
	}
	if got := billing.PlanResourceLimits("enterprise"); got != (billing.PlanLimits{Projects: 200, Databases: 100, Buckets: 250, CustomDomains: 250, DeploymentsPerDay: 10000}) {
		t.Fatalf("enterprise limits: %+v", got)
	}
}

func TestQuotasEndpointDemoOrgCounts(t *testing.T) {
	h := quotaServer(false, false)
	tok := loginAs(t, h, "gidion@acmecloud.dev")
	q := getQuotas(t, h, "org_acme_01", tok)
	if q.OrgID != "org_acme_01" || q.Plan != "enterprise" || !q.EnforcementEnabled {
		t.Fatalf("unexpected quotas header: %+v", q)
	}
	if len(q.Resources) != 5 {
		t.Fatalf("expected 5 resources, got %d", len(q.Resources))
	}
	want := map[string][2]int{
		"projects": {2, 200}, "databases": {3, 100}, "buckets": {3, 250}, "custom_domains": {0, 250},
	}
	for k, wl := range want {
		u, l, _ := quotaUsed(q, k)
		if u != wl[0] || l != wl[1] {
			t.Fatalf("%s: want used=%d limit=%d got used=%d limit=%d", k, wl[0], wl[1], u, l)
		}
	}
	if _, l, _ := quotaUsed(q, "deployments_today"); l != 10000 {
		t.Fatalf("deployments_today limit: want 10000 got %d", l)
	}

	// Unauthenticated requests are rejected.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/orgs/org_acme_01/quotas", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated quotas: want 401 got %d", rec.Code)
	}
}

func TestFreePlanQuotaBlocksAtLimit(t *testing.T) {
	h := quotaServer(false, false)
	tok, orgID, prj := signupFreeOrg(t, h, "free")

	q := getQuotas(t, h, orgID, tok)
	if q.Plan != "free" {
		t.Fatalf("new sign-up org plan: want free got %q", q.Plan)
	}
	if u, l, _ := quotaUsed(q, "projects"); u != 1 || l != 3 {
		t.Fatalf("starter project count: used=%d limit=%d", u, l)
	}

	// Projects: starter + 2 = 3 allowed, the 4th is blocked.
	for i := 2; i <= 3; i++ {
		mustCreate(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", tok, map[string]string{"name": fmt.Sprintf("App %d", i)}, http.StatusCreated, "create project")
	}
	res := mustCreate(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", tok, map[string]string{"name": "App 4"}, http.StatusTooManyRequests, "4th project")
	if quotaErrCode(res) != "quota_exceeded" {
		t.Fatalf("4th project code: %v", res)
	}
	d := errDetails(res)
	if d["resource"] != "projects" || d["plan"] != "free" || d["upgrade_path"] != "/billing" || d["limit"].(float64) != 3 || d["used"].(float64) != 3 {
		t.Fatalf("quota_exceeded details: %v", d)
	}

	// Databases: 2 allowed, 3rd blocked.
	for i := 1; i <= 2; i++ {
		mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/databases", tok, map[string]string{"name": fmt.Sprintf("db-%d", i)}, http.StatusCreated, "db")
	}
	res = mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/databases", tok, map[string]string{"name": "db-3"}, http.StatusTooManyRequests, "3rd database")
	if quotaErrCode(res) != "quota_exceeded" || errDetails(res)["resource"] != "databases" {
		t.Fatalf("3rd database: %v", res)
	}

	// Buckets: 3 allowed, 4th blocked.
	for i := 1; i <= 3; i++ {
		mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/storage/buckets", tok, map[string]string{"name": fmt.Sprintf("bucket-%d", i)}, http.StatusCreated, "bucket")
	}
	res = mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/storage/buckets", tok, map[string]string{"name": "bucket-4"}, http.StatusTooManyRequests, "4th bucket")
	if quotaErrCode(res) != "quota_exceeded" || errDetails(res)["resource"] != "buckets" {
		t.Fatalf("4th bucket: %v", res)
	}

	// Custom domains: 2 allowed, 3rd blocked.
	for i := 1; i <= 2; i++ {
		mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/domains", tok, map[string]string{"hostname": fmt.Sprintf("shop%d.quota-example.com", i)}, http.StatusCreated, "domain")
	}
	res = mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/domains", tok, map[string]string{"hostname": "shop3.quota-example.com"}, http.StatusTooManyRequests, "3rd domain")
	if quotaErrCode(res) != "quota_exceeded" || errDetails(res)["resource"] != "custom_domains" {
		t.Fatalf("3rd domain: %v", res)
	}

	// Daily deployments: 20 allowed, 21st blocked.
	for i := 1; i <= 20; i++ {
		rec, body := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/deployments", tok, map[string]string{"branch": "main"})
		if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
			t.Fatalf("deployment %d: %d %v", i, rec.Code, body)
		}
	}
	res = mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/deployments", tok, map[string]string{"branch": "main"}, http.StatusTooManyRequests, "21st deployment")
	if quotaErrCode(res) != "quota_exceeded" || errDetails(res)["resource"] != "deployments_today" {
		t.Fatalf("21st deployment: %v", res)
	}

	q = getQuotas(t, h, orgID, tok)
	for _, k := range []string{"projects", "databases", "buckets", "custom_domains", "deployments_today"} {
		if _, _, ex := quotaUsed(q, k); !ex {
			t.Fatalf("%s should be exceeded: %+v", k, q.Resources)
		}
	}

	// Quota denials are audited.
	rec, audit := doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+orgID+"/audit-logs?limit=100", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit logs: %d %s", rec.Code, rec.Body.String())
	}
	found := 0
	logs, _ := audit["audit_logs"].([]any)
	if logs == nil {
		logs, _ = audit["logs"].([]any)
	}
	for _, l := range logs {
		if m, ok := l.(map[string]any); ok && m["action"] == "quota.exceeded" {
			found++
		}
	}
	if found == 0 {
		t.Fatalf("expected quota.exceeded audit events, got %s", rec.Body.String())
	}
}

func TestProPlanAllowsHigherLimits(t *testing.T) {
	h := quotaServer(false, false)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	rec, org := doJSON(t, h, http.MethodPost, "/api/v1/orgs", owner, map[string]string{"name": "Quota Pro Org", "slug": fmt.Sprintf("quota-pro-%d", time.Now().UnixNano()), "plan": "pro"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pro org: %d %s", rec.Code, rec.Body.String())
	}
	orgID, _ := org["id"].(string)
	q := getQuotas(t, h, orgID, owner)
	if q.Plan != "pro" {
		t.Fatalf("plan: want pro got %q", q.Plan)
	}
	var prj string
	for i := 1; i <= 5; i++ { // more than the free limit of 3
		res := mustCreate(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", owner, map[string]string{"name": fmt.Sprintf("Pro App %d", i)}, http.StatusCreated, "pro project")
		if prj == "" {
			prj, _ = res["id"].(string)
		}
	}
	for i := 1; i <= 4; i++ { // more than the free limit of 2
		rec, body := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/databases", owner, map[string]string{"name": fmt.Sprintf("pro-db-%d", i)})
		if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
			t.Fatalf("pro db %d: %d %v", i, rec.Code, body)
		}
	}
	for i := 1; i <= 4; i++ { // more than the free limit of 3
		mustCreate(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/storage/buckets", owner, map[string]string{"name": fmt.Sprintf("pro-bucket-%d", i)}, http.StatusCreated, "pro bucket")
	}
	q = getQuotas(t, h, orgID, owner)
	if u, l, ex := quotaUsed(q, "projects"); u != 5 || l != 20 || ex {
		t.Fatalf("pro projects: used=%d limit=%d exceeded=%v", u, l, ex)
	}
	if u, l, _ := quotaUsed(q, "databases"); u != 4 || l != 10 {
		t.Fatalf("pro databases: used=%d limit=%d", u, l)
	}
}

func TestQuotaEnforcementDisabledBypasses(t *testing.T) {
	h := quotaServer(false, true) // QUOTA_ENFORCEMENT_ENABLED=false
	tok, orgID, prj := signupFreeOrg(t, h, "off")
	q := getQuotas(t, h, orgID, tok)
	if q.EnforcementEnabled {
		t.Fatalf("enforcement_enabled should be false")
	}
	for i := 2; i <= 6; i++ {
		mustCreate(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", tok, map[string]string{"name": fmt.Sprintf("App %d", i)}, http.StatusCreated, "project with enforcement off")
	}
	for i := 1; i <= 4; i++ {
		rec, body := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+prj+"/databases", tok, map[string]string{"name": fmt.Sprintf("db-%d", i)})
		if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
			t.Fatalf("db %d with enforcement off: %d %v", i, rec.Code, body)
		}
	}
	q = getQuotas(t, h, orgID, tok)
	if u, _, ex := quotaUsed(q, "projects"); u != 6 || !ex {
		t.Fatalf("projects with enforcement off: used=%d exceeded=%v", u, ex)
	}
}
