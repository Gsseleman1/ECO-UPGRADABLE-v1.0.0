package openapi

import "strings"

const CanonicalAPIServerURL = "https://api.popdeploy.dev"

// BuildSpec returns PopDeploy's canonical, machine-readable OpenAPI 3.1.0 specification.
func BuildSpec(serverURL string) map[string]any {
	serverURL = strings.TrimSpace(serverURL)
	if serverURL == "" || strings.Contains(serverURL, "popdeploy.io") {
		serverURL = CanonicalAPIServerURL
	}
	servers := []map[string]any{
		{"url": serverURL, "description": "Production PopDeploy Control Plane & BaaS API"},
		{"url": "http://localhost:8080", "description": "Local Development Control Plane"},
	}

	paths := map[string]any{}
	for k, v := range buildCorePaths() {
		paths[k] = v
	}
	for k, v := range buildPlatformPaths() {
		paths[k] = v
	}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "PopDeploy Control Plane & BaaS API",
			"version":     "1.0.0",
			"description": "Unified Cloudflare-first frontend hosting, managed PostgreSQL 17 BaaS with transaction-scoped RLS, Auth, Signed R2 Storage, Edge WAF, AI Gateway, Immutable Release Manifests, Migration Safety System, Budget Guardrails, and Durable Rolling-Window Telemetry.",
			"contact": map[string]any{
				"name":  "PopDeploy Engineering",
				"email": "security@popdeploy.dev",
				"url":   "https://popdeploy.dev/status",
			},
		},
		"servers":    servers,
		"components": buildComponents(),
		"paths":      paths,
	}
}

func schemaRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

func paramRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/parameters/" + name}
}

func respRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/responses/" + name}
}

func jsonContent(schema map[string]any) map[string]any {
	return map[string]any{
		"application/json": map[string]any{
			"schema": schema,
		},
	}
}

func makeOp(
	operationID, tag, summary string,
	security []map[string]any,
	params []map[string]any,
	reqBodySchema map[string]any,
	okCode string,
	okDesc string,
	okSchema map[string]any,
	extraErrors ...string,
) map[string]any {
	if security == nil {
		security = []map[string]any{}
	}
	resps := map[string]any{
		okCode: map[string]any{
			"description": okDesc,
			"content":     jsonContent(okSchema),
		},
		"400": respRef("BadRequest400"),
		"429": respRef("RateLimited429"),
		"500": respRef("InternalError500"),
	}
	if len(security) > 0 {
		resps["401"] = respRef("Unauthorized401")
		resps["403"] = respRef("Forbidden403")
	}
	for _, code := range extraErrors {
		switch code {
		case "304":
			resps["304"] = map[string]any{"description": "Not Modified (ETag match)"}
		case "401":
			resps["401"] = respRef("Unauthorized401")
		case "402":
			resps["402"] = map[string]any{
				"description": "Payment Required / Budget Hard Cap Exceeded",
				"content":     jsonContent(schemaRef("ErrorEnvelope")),
			}
		case "404":
			resps["404"] = respRef("NotFound404")
		case "409":
			resps["409"] = respRef("Conflict409")
		}
	}
	op := map[string]any{
		"operationId": operationID,
		"tags":        []string{tag},
		"summary":     summary,
		"security":    security,
		"responses":   resps,
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
	if reqBodySchema != nil {
		op["requestBody"] = map[string]any{
			"required": true,
			"content":  jsonContent(reqBodySchema),
		}
	}
	return op
}
