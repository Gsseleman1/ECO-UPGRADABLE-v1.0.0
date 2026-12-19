package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/envvars"
)

func TestBatch5EnvVarsCryptoMaskingAndRBAC(t *testing.T) {
	h := newTestServer(t)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	admin := loginAs(t, h, "amara@acmecloud.dev")
	dev := loginAs(t, h, "dev@acmecloud.dev")
	viewer := loginAs(t, h, "auditor@acmecloud.dev")

	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", admin,
		map[string]any{"key": "API_TOKEN", "value": "super-secret-value", "environment": "production", "is_secret": true})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create secret: %d %s", rec.Code, rec.Body.String())
	}
	if created["value"] != envvars.MaskedValue || created["masked"] != true {
		t.Fatalf("secret must be masked on create response: %v", created)
	}
	id, _ := created["id"].(string)
	if strings.Contains(rec.Body.String(), "super-secret-value") {
		t.Fatal("plaintext leaked in create response")
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", admin,
		map[string]any{"key": "LOG_LEVEL", "value": "debug", "environment": "preview", "is_secret": false})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create plain: %d %s", rec.Code, rec.Body.String())
	}

	rec, list := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/env-vars?environment=all", viewer, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer list: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "super-secret-value") {
		t.Fatal("plaintext secret leaked in list response")
	}
	if !strings.Contains(rec.Body.String(), "debug") {
		t.Fatal("non-secret value should be visible")
	}
	if n := len(list["env_vars"].([]any)); n != 2 {
		t.Fatalf("expected 2 env vars, got %d", n)
	}
	_, preview := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/env-vars?environment=preview", viewer, nil)
	if n := len(preview["env_vars"].([]any)); n != 1 {
		t.Fatalf("expected 1 preview var, got %d", n)
	}

	// upsert same key
	rec, up := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", owner,
		map[string]any{"key": "API_TOKEN", "value": "rotated-secret", "environment": "production"})
	if rec.Code != http.StatusOK || up["id"] != id {
		t.Fatalf("upsert should update existing: %d %v", rec.Code, up)
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", dev, map[string]any{"key": "X", "value": "y"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("developer create should be 403, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+id+"/reveal", dev, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("developer reveal should be 403, got %d", rec.Code)
	}
	rec, rev := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+id+"/reveal", admin, nil)
	if rec.Code != http.StatusOK || rev["value"] != "rotated-secret" {
		t.Fatalf("admin reveal: %d %v", rec.Code, rev)
	}

	rec, patched := doJSON(t, h, http.MethodPatch, "/api/v1/projects/prj_edge_01/env-vars/"+id, admin, map[string]any{"is_secret": false, "description": "rotated"})
	if rec.Code != http.StatusOK || patched["value"] != "rotated-secret" || patched["description"] != "rotated" {
		t.Fatalf("patch: %d %v", rec.Code, patched)
	}

	_, audit := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/audit-logs?action=env_var.*", viewer, nil)
	logs := audit["audit_logs"].([]any)
	seen := map[string]bool{}
	for _, l := range logs {
		m := l.(map[string]any)
		seen[m["action"].(string)] = true
		if m["actor_email"] == "" || m["actor_email"] == nil {
			t.Fatalf("audit entry missing actor_email: %v", m)
		}
		if m["project_id"] != "prj_edge_01" {
			t.Fatalf("audit entry missing project_id: %v", m)
		}
		if strings.Contains(m["summary"].(string), "rotated-secret") {
			t.Fatal("audit summary leaked secret value")
		}
	}
	for _, a := range []string{"env_var.created", "env_var.updated", "env_var.revealed"} {
		if !seen[a] {
			t.Fatalf("missing audit action %s in %v", a, seen)
		}
	}

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/env-vars/"+id, admin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/env-vars?environment=mars", viewer, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad environment should be 400, got %d", rec.Code)
	}
}

func TestBatch5AuditLogsOrgScopeAndFilters(t *testing.T) {
	h := newTestServer(t)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	viewer := loginAs(t, h, "auditor@acmecloud.dev")

	doJSON(t, h, http.MethodPatch, "/api/v1/orgs/org_acme_01", owner, map[string]any{"name": "Acme Cloud Platform"})
	doJSON(t, h, http.MethodPatch, "/api/v1/projects/prj_edge_01", owner, map[string]any{"name": "Edge Gateway"})
	doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets", owner, map[string]any{"name": "audit-bucket"})

	rec, res := doJSON(t, h, http.MethodGet, "/api/v1/orgs/org_acme_01/audit-logs", viewer, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("org audit: %d %s", rec.Code, rec.Body.String())
	}
	actions := map[string]string{}
	for _, l := range res["audit_logs"].([]any) {
		m := l.(map[string]any)
		actions[m["action"].(string)], _ = m["actor_email"].(string)
	}
	for _, a := range []string{"org.updated", "project.updated", "r2.bucket_created"} {
		if email, ok := actions[a]; !ok || email != "gidion@acmecloud.dev" {
			t.Fatalf("expected %s by gidion, got %v", a, actions)
		}
	}
	_, filtered := doJSON(t, h, http.MethodGet, "/api/v1/orgs/org_acme_01/audit-logs?resource_type=project&actor=GIDION&limit=5", viewer, nil)
	for _, l := range filtered["audit_logs"].([]any) {
		if l.(map[string]any)["resource_type"] != "project" {
			t.Fatalf("resource_type filter failed: %v", l)
		}
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/orgs/org_acme_01/audit-logs", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated audit read should be 401, got %d", rec.Code)
	}
}

func TestBatch5ReleaseCatalogMetadata(t *testing.T) {
	h := newTestServer(t)
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	rec, res := doJSON(t, h, http.MethodGet, "/api/v1/upgrades/releases", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("releases: %d", rec.Code)
	}
	found := false
	for _, r := range res["releases"].([]any) {
		m := r.(map[string]any)
		if m["channel"] == "canary" {
			t.Fatalf("channel should be normalized to candidate: %v", m)
		}
		for _, k := range []string{"changelog", "migrations_included", "worker_compat_date", "min_from_version", "deprecation_notes", "released_at"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("release %v missing %s", m["version"], k)
			}
		}
		if m["version"] == "3.0.0-canary.1" {
			found = true
			if m["channel"] != "candidate" || m["breaking"] != true {
				t.Fatalf("unexpected candidate release: %v", m)
			}
		}
	}
	if !found {
		t.Fatal("candidate release not found")
	}

	rec, pre := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/preflight", owner, map[string]any{"target_version": "2.5.0"})
	if rec.Code != http.StatusOK {
		t.Fatalf("preflight: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range pre["checks"].([]any) {
		ev := c.(map[string]any)["evidence"].(map[string]any)
		for _, k := range []string{"current_version", "target_version", "pending_migrations", "r2_buckets_checked", "db_instances_checked", "active_deployments_count", "compat_date", "snapshot_target", "estimated_downtime_ms"} {
			if _, ok := ev[k]; !ok {
				t.Fatalf("check %v missing evidence %s: %v", c.(map[string]any)["name"], k, ev)
			}
		}
	}
}
