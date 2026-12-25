package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestUpgrade32_PlatformStatusIncidentsSLOAndKeyRotation(t *testing.T) {
	srv, st, _ := setupU29Server(t)
	ctx := context.Background()

	devTok, orgID, projectID := u29CreateOrgAndProject(t, srv, "u32status")
	authHdr := map[string]string{"Authorization": "Bearer " + devTok}

	// 1. Public GET /api/v1/platform/status (no auth, CORS, ETag + 304)
	req1, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/platform/status", nil)
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatalf("GET /platform/status: %v", err)
	}
	defer resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /platform/status, got %d", resp1.StatusCode)
	}
	if resp1.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS *, got %q", resp1.Header.Get("Access-Control-Allow-Origin"))
	}
	etag := resp1.Header.Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header on /platform/status")
	}
	var stBody struct {
		Status          string `json:"status"`
		ActiveIncidents int    `json:"active_incidents"`
		Components      []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"components"`
		Subprocessors []struct {
			Name string `json:"name"`
		} `json:"subprocessors"`
	}
	if err := json.NewDecoder(resp1.Body).Decode(&stBody); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if len(stBody.Components) < 6 {
		t.Fatalf("expected at least 6 platform components, got %d", len(stBody.Components))
	}
	if len(stBody.Subprocessors) < 5 {
		t.Fatalf("expected at least 5 subprocessors, got %d", len(stBody.Subprocessors))
	}

	// Conditional 304 Not Modified with ETag
	req304, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/platform/status", nil)
	req304.Header.Set("If-None-Match", etag)
	resp304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatalf("GET 304 /platform/status: %v", err)
	}
	resp304.Body.Close()
	if resp304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified with matching ETag, got %d", resp304.StatusCode)
	}

	// 2. Admin creates an incident affecting edge-router -> status becomes degraded_performance
	code, incResp := u29Req(t, srv, http.MethodPost, "/api/v1/platform/incidents", authHdr, map[string]any{
		"title":               "Synthetic Edge Router Latency Drill",
		"severity":            "minor",
		"status":              "investigating",
		"affected_components": []string{"edge-router"},
		"summary":             "Upgrade 32 automated incident drill",
	})
	if code != http.StatusCreated {
		t.Fatalf("create incident expected 201, got %d: %v", code, incResp)
	}
	incObj := incResp["incident"].(map[string]any)
	incID := incObj["id"].(string)

	code, statusDegraded := u29Req(t, srv, http.MethodGet, "/api/v1/platform/status", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("get degraded status expected 200, got %d", code)
	}
	if statusDegraded["status"] != "degraded_performance" {
		t.Fatalf("expected degraded_performance during active minor incident, got %v", statusDegraded["status"])
	}

	// Resolve incident -> returns to operational
	code, resolvedResp := u29Req(t, srv, http.MethodPatch, "/api/v1/platform/incidents/"+incID, authHdr, map[string]any{
		"status":         "resolved",
		"summary":        "Drill resolved cleanly",
		"postmortem_url": "/guide#runbooks",
	})
	if code != http.StatusOK {
		t.Fatalf("resolve incident expected 200, got %d: %v", code, resolvedResp)
	}
	code, statusOk := u29Req(t, srv, http.MethodGet, "/api/v1/platform/status", nil, nil)
	if code != http.StatusOK || statusOk["status"] != "operational" {
		t.Fatalf("expected operational after resolving incident, got %d %v", code, statusOk["status"])
	}

	// 3. GET /api/v1/observability/slo returns live 99.9% SLO error-budget report
	reqSLO, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/observability/slo", nil)
	reqSLO.Header.Set("Authorization", "Bearer "+devTok)
	reqSLO.Header.Set("X-Request-Id", "u32-trace-check-001")
	respSLO, err := http.DefaultClient.Do(reqSLO)
	if err != nil {
		t.Fatalf("GET /observability/slo: %v", err)
	}
	defer respSLO.Body.Close()
	if respSLO.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /observability/slo, got %d", respSLO.StatusCode)
	}
	if respSLO.Header.Get("X-Request-Id") != "u32-trace-check-001" {
		t.Fatalf("expected X-Request-Id echo, got %q", respSLO.Header.Get("X-Request-Id"))
	}
	var sloBody map[string]any
	_ = json.NewDecoder(respSLO.Body).Decode(&sloBody)
	if sloBody["slo_target_pct"].(float64) != 99.9 {
		t.Fatalf("expected slo_target_pct 99.9, got %v", sloBody["slo_target_pct"])
	}
	if sloBody["burn_status"] != "healthy" {
		t.Fatalf("expected burn_status healthy, got %v", sloBody["burn_status"])
	}

	// 4. Zero-Downtime Project API Key Rotation with Grace Window
	code, keyCreate := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys", orgID, projectID), authHdr, map[string]any{
		"name": "Primary Anon Key",
		"role": "anon",
	})
	if code != http.StatusCreated {
		t.Fatalf("create api key expected 201, got %d: %v", code, keyCreate)
	}
	oldRawKey := keyCreate["raw_key"].(string)
	oldKeyID := keyCreate["key"].(map[string]any)["id"].(string)

	// Rotate with 1-hour grace window
	code, rotResp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys/%s/rotate", orgID, projectID, oldKeyID), authHdr, map[string]any{
		"grace_period_seconds": 3600,
	})
	if code != http.StatusCreated {
		t.Fatalf("rotate api key expected 201, got %d: %v", code, rotResp)
	}
	newRawKey := rotResp["raw_key"].(string)
	newKeyObj := rotResp["key"].(map[string]any)
	newKeyID := newKeyObj["id"].(string)
	if newKeyObj["rotated_from_key_id"] != oldKeyID {
		t.Fatalf("expected rotated_from_key_id=%s, got %v", oldKeyID, newKeyObj["rotated_from_key_id"])
	}

	// Both old key (in grace window) and new key must work!
	codeOld, _ := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/baas/%s/auth/signup", projectID), map[string]string{"apikey": oldRawKey}, map[string]any{
		"email": "oldkey-user@example.com", "password": "Password123!", "name": "Old Key User",
	})
	if codeOld != http.StatusCreated {
		t.Fatalf("old key during grace window expected 201, got %d", codeOld)
	}
	codeNew, _ := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/baas/%s/auth/signup", projectID), map[string]string{"apikey": newRawKey}, map[string]any{
		"email": "newkey-user@example.com", "password": "Password123!", "name": "New Key User",
	})
	if codeNew != http.StatusCreated {
		t.Fatalf("new rotated key expected 201, got %d", codeNew)
	}

	// Expire old key's grace window -> old key MUST fail with 401 while new key still succeeds
	if err := st.SetProjectAPIKeyExpiry(ctx, projectID, oldKeyID, time.Now().UTC().Add(-1*time.Minute)); err != nil {
		t.Fatalf("SetProjectAPIKeyExpiry: %v", err)
	}
	codeExpired, _ := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/baas/%s/auth/login", projectID), map[string]string{"apikey": oldRawKey}, map[string]any{
		"email": "oldkey-user@example.com", "password": "Password123!",
	})
	if codeExpired != http.StatusUnauthorized {
		t.Fatalf("expired grace-window key expected 401, got %d", codeExpired)
	}
	codeNewStillOk, _ := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/baas/%s/auth/login", projectID), map[string]string{"apikey": newRawKey}, map[string]any{
		"email": "newkey-user@example.com", "password": "Password123!",
	})
	if codeNewStillOk != http.StatusOK {
		t.Fatalf("new rotated key expected 200 after old key expiry, got %d", codeNewStillOk)
	}

	// Immediate rotation (grace_period_seconds=0) revokes previous key immediately
	codeImm, _ := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys/%s/rotate", orgID, projectID, newKeyID), authHdr, map[string]any{
		"grace_period_seconds": 0,
	})
	if codeImm != http.StatusCreated {
		t.Fatalf("immediate rotate expected 201, got %d", codeImm)
	}
	codeRevoked, _ := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/baas/%s/auth/login", projectID), map[string]string{"apikey": newRawKey}, map[string]any{
		"email": "newkey-user@example.com", "password": "Password123!",
	})
	if codeRevoked != http.StatusUnauthorized {
		t.Fatalf("immediately rotated key expected 401, got %d", codeRevoked)
	}

	// 5. Verify OpenAPI 3.1 advertises Upgrade 32 paths
	codeOAI, oai := u29Req(t, srv, http.MethodGet, "/api/v1/openapi.json", nil, nil)
	if codeOAI != http.StatusOK {
		t.Fatalf("GET /openapi.json expected 200, got %d", codeOAI)
	}
	paths := oai["paths"].(map[string]any)
	for _, p := range []string{
		"/api/v1/platform/status",
		"/api/v1/platform/incidents",
		"/api/v1/observability/slo",
		"/api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}/rotate",
	} {
		if _, ok := paths[p]; !ok {
			t.Fatalf("expected OpenAPI spec to advertise %s", p)
		}
	}
}
