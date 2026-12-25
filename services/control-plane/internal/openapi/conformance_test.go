package openapi_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/openapi"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var pathParamRe = regexp.MustCompile(`\{([^}]+)\}`)

func validateOpenAPISpec(t *testing.T, raw []byte) {
	t.Helper()
	if strings.Contains(string(raw), "popdeploy.io") {
		t.Fatalf("OpenAPI spec must not contain legacy popdeploy.io references")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal OpenAPI JSON: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %v", doc["openapi"])
	}
	servers, _ := doc["servers"].([]any)
	if len(servers) == 0 {
		t.Fatalf("expected at least one server entry")
	}
	firstSrv, _ := servers[0].(map[string]any)
	if firstSrv["url"] != openapi.CanonicalAPIServerURL {
		t.Fatalf("expected primary server %q, got %v", openapi.CanonicalAPIServerURL, firstSrv["url"])
	}

	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	paramsComp, _ := components["parameters"].(map[string]any)
	respsComp, _ := components["responses"].(map[string]any)
	secSchemes, _ := components["securitySchemes"].(map[string]any)
	for _, need := range []string{"BearerAuth", "EndUserJWT", "ProjectAPIKey"} {
		if _, ok := secSchemes[need]; !ok {
			t.Fatalf("missing securityScheme %q", need)
		}
	}

	// Recursively verify every $ref resolves inside components.
	var checkRefs func(v any)
	checkRefs = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				switch {
				case strings.HasPrefix(ref, "#/components/schemas/"):
					name := strings.TrimPrefix(ref, "#/components/schemas/")
					if _, exists := schemas[name]; !exists {
						t.Fatalf("unresolved schema $ref %q", ref)
					}
				case strings.HasPrefix(ref, "#/components/parameters/"):
					name := strings.TrimPrefix(ref, "#/components/parameters/")
					if _, exists := paramsComp[name]; !exists {
						t.Fatalf("unresolved parameter $ref %q", ref)
					}
				case strings.HasPrefix(ref, "#/components/responses/"):
					name := strings.TrimPrefix(ref, "#/components/responses/")
					if _, exists := respsComp[name]; !exists {
						t.Fatalf("unresolved response $ref %q", ref)
					}
				default:
					t.Fatalf("unexpected $ref target %q", ref)
				}
			}
			for _, child := range x {
				checkRefs(child)
			}
		case []any:
			for _, child := range x {
				checkRefs(child)
			}
		}
	}
	checkRefs(doc)

	paths, _ := doc["paths"].(map[string]any)
	if len(paths) < 30 {
		t.Fatalf("expected >= 30 documented paths, got %d", len(paths))
	}
	seenOpIDs := map[string]bool{}
	for pathTpl, pathItemAny := range paths {
		pathItem, _ := pathItemAny.(map[string]any)
		requiredParams := map[string]bool{}
		for _, m := range pathParamRe.FindAllStringSubmatch(pathTpl, -1) {
			requiredParams[m[1]] = true
		}
		for method, opAny := range pathItem {
			op, ok := opAny.(map[string]any)
			if !ok {
				continue
			}
			opID, _ := op["operationId"].(string)
			if opID == "" {
				t.Fatalf("%s %s missing operationId", method, pathTpl)
			}
			if seenOpIDs[opID] {
				t.Fatalf("duplicate operationId %q", opID)
			}
			seenOpIDs[opID] = true

			if _, hasSec := op["security"]; !hasSec {
				t.Fatalf("%s %s missing explicit security declaration", method, pathTpl)
			}

			// Verify every {param} in pathTpl is declared in parameters.
			declaredParams := map[string]bool{}
			if plist, ok := op["parameters"].([]any); ok {
				for _, pAny := range plist {
					pm, _ := pAny.(map[string]any)
					if ref, ok := pm["$ref"].(string); ok {
						name := strings.TrimPrefix(ref, "#/components/parameters/")
						if resolved, ok := paramsComp[name].(map[string]any); ok {
							if n, _ := resolved["name"].(string); n != "" {
								declaredParams[n] = true
							}
						}
					} else if n, _ := pm["name"].(string); n != "" {
						declaredParams[n] = true
					}
				}
			}
			for reqP := range requiredParams {
				if !declaredParams[reqP] {
					t.Fatalf("%s %s missing path parameter declaration for {%s}", method, pathTpl, reqP)
				}
			}

			// Verify typed success response schema and at least one 4xx/5xx error response.
			resps, _ := op["responses"].(map[string]any)
			has2xxTyped := false
			hasErrResp := false
			for code, rAny := range resps {
				if strings.HasPrefix(code, "2") {
					rm, _ := rAny.(map[string]any)
					content, _ := rm["content"].(map[string]any)
					appJSON, _ := content["application/json"].(map[string]any)
					if appJSON["schema"] != nil {
						has2xxTyped = true
					}
				}
				if strings.HasPrefix(code, "4") || strings.HasPrefix(code, "5") {
					hasErrResp = true
				}
			}
			if !has2xxTyped {
				t.Fatalf("%s %s missing typed application/json 2xx response schema", method, pathTpl)
			}
			if !hasErrResp {
				t.Fatalf("%s %s missing 4xx/5xx error responses", method, pathTpl)
			}
		}
	}
}

func TestOpenAPI31_StrictStructuralLint(t *testing.T) {
	spec := openapi.BuildSpec("")
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal spec: %v", err)
	}
	validateOpenAPISpec(t, raw)

	// Legacy popdeploy.io override must automatically normalize to canonical api.popdeploy.dev
	legacySpec := openapi.BuildSpec("https://api.popdeploy.io")
	legacyRaw, _ := json.Marshal(legacySpec)
	validateOpenAPISpec(t, legacyRaw)
}

func assertErrorEnvelope(t *testing.T, resp *http.Response, wantStatuses ...int) {
	t.Helper()
	defer resp.Body.Close()
	matched := false
	for _, s := range wantStatuses {
		if resp.StatusCode == s {
			matched = true
			break
		}
	}
	if !matched {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected status in %v, got %d body=%s", wantStatuses, resp.StatusCode, string(body))
	}
	var env struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode ErrorEnvelope: %v", err)
	}
	if env.Error.Code == "" || env.Error.Message == "" || env.Error.RequestID == "" {
		t.Fatalf("incomplete ErrorEnvelope: %+v", env.Error)
	}
}

func TestOpenAPI31_LiveHTTPContractConformance(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Config{
		JWTSecret:             "openapi-conformance-secret",
		EncryptionKey:         "0123456789abcdef0123456789abcdef",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
		APIRateWindow:         time.Minute,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	defer srv.Close()

	// 1. Public routes succeed with zero credentials
	for _, path := range []string{
		"/api/v1/openapi.json",
		"/api/v1/platform/compatibility",
		"/api/v1/platform/status",
		"/api/v1/platform/probes",
		"/api/v1/platform/evidence",
	} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("public GET %s expected 200, got %d (%s)", path, resp.StatusCode, string(body))
		}
		if path == "/api/v1/openapi.json" {
			validateOpenAPISpec(t, body)
		}
	}

	// 2. Protected routes reject absent, malformed, and expired credentials with canonical ErrorEnvelope
	expiredSigner := identity.NewTokenSigner(cfg.JWTSecret, -1*time.Hour)
	expiredTok, _ := expiredSigner.Sign("usr_expired", "expired@popdeploy.dev", "Expired User")
	wrongSecretSigner := identity.NewTokenSigner("wrong-secret-key", time.Hour)
	wrongScopeTok, _ := wrongSecretSigner.Sign("usr_wrong", "wrong@popdeploy.dev", "Wrong User")

	protectedCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/orgs"},
		{http.MethodGet, "/api/v1/observability/slo"},
		{http.MethodPost, "/api/v1/platform/probes/run"},
		{http.MethodGet, "/api/v1/projects/prj_demo/evidence"},
		{http.MethodPost, "/api/v1/projects/prj_demo/evidence/run-pilot"},
	}

	for _, tc := range protectedCases {
		for _, auth := range []struct {
			label string
			hdr   string
		}{
			{"absent", ""},
			{"malformed", "Bearer not-a-valid-jwt"},
			{"expired", "Bearer " + expiredTok},
			{"wrong_secret", "Bearer " + wrongScopeTok},
		} {
			req, _ := http.NewRequest(tc.method, srv.URL+tc.path, nil)
			if auth.hdr != "" {
				req.Header.Set("Authorization", auth.hdr)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("%s %s (%s): %v", tc.method, tc.path, auth.label, err)
			}
			assertErrorEnvelope(t, resp, http.StatusUnauthorized)
		}
	}
}
