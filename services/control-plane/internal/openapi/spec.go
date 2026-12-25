package openapi

// BuildSpec returns PopDeploy's live machine-readable OpenAPI 3.1.0 specification.
func BuildSpec(serverURL string) map[string]any {
	if serverURL == "" {
		serverURL = "https://api.popdeploy.io"
	}
	okResp := func(desc string) map[string]any {
		return map[string]any{
			"200": map[string]any{"description": desc},
			"401": map[string]any{"description": "Unauthorized", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorEnvelope"}}}},
		}
	}
	op := func(tag, summary string, sec []map[string]any) map[string]any {
		o := map[string]any{
			"tags":      []string{tag},
			"summary":   summary,
			"responses": okResp(summary + " response"),
		}
		if sec != nil {
			o["security"] = sec
		}
		return o
	}
	bearer := []map[string]any{{"BearerAuth": []string{}}}
	apiKey := []map[string]any{{"ProjectAPIKey": []string{}}}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "PopDeploy Control Plane & BaaS API",
			"version":     "1.0.0",
			"description": "Unified Cloudflare-first frontend hosting, managed PostgreSQL 17 BaaS, Auth, Storage, Edge WAF, AI Gateway, Immutable Release Manifests, Migration Safety System, and Budget Guardrails.",
		},
		"servers": []map[string]any{
			{"url": serverURL, "description": "Primary PopDeploy Control Plane"},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"BearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "JWT",
					"description":  "Operator JWT or Personal Access Token (PAT) for Control Plane routes.",
				},
				"ProjectAPIKey": map[string]any{
					"type":        "apiKey",
					"in":          "header",
					"name":        "apikey",
					"description": "Per-project BaaS API key (pk_live_* or sk_live_*).",
				},
			},
			"schemas": map[string]any{
				"ErrorEnvelope": map[string]any{
					"type":     "object",
					"required": []string{"error"},
					"properties": map[string]any{
						"error": map[string]any{
							"type":     "object",
							"required": []string{"code", "message"},
							"properties": map[string]any{
								"code":       map[string]any{"type": "string"},
								"message":    map[string]any{"type": "string"},
								"request_id": map[string]any{"type": "string"},
								"details":    map[string]any{"type": "object"},
							},
						},
					},
				},
			},
		},
		"paths": map[string]any{
			"/api/v1/auth/register":                                     map[string]any{"post": op("Auth", "Register operator account", nil)},
			"/api/v1/auth/login":                                        map[string]any{"post": op("Auth", "Sign in operator account", nil)},
			"/api/v1/orgs":                                              map[string]any{"get": op("Orgs", "List organizations", bearer), "post": op("Orgs", "Create organization", bearer)},
			"/api/v1/orgs/{orgId}/projects":                             map[string]any{"get": op("Projects", "List projects", bearer), "post": op("Projects", "Create project", bearer)},
			"/api/v1/projects/{projectId}/deployments":                  map[string]any{"get": op("Deployments", "List deployments", bearer), "post": op("Deployments", "Trigger deployment", bearer)},
			"/api/v1/projects/{projectId}/releases":                     map[string]any{"get": op("Releases", "List immutable release manifests", bearer), "post": op("Releases", "Create candidate release manifest", bearer)},
			"/api/v1/projects/{projectId}/releases/{releaseId}/preflight": map[string]any{"post": op("Releases", "Run release preflight checks", bearer)},
			"/api/v1/projects/{projectId}/releases/{releaseId}/promote": map[string]any{"post": op("Releases", "Promote release to live", bearer)},
			"/api/v1/projects/{projectId}/releases/{releaseId}/rollback": map[string]any{"post": op("Releases", "Instant rollback to prior release", bearer)},
			"/api/v1/projects/{projectId}/operations":                   map[string]any{"get": op("Operations", "List idempotent provisioning operations", bearer), "post": op("Operations", "Acquire or resume idempotent operation", bearer)},
			"/api/v1/projects/{projectId}/databases":                    map[string]any{"get": op("Databases", "List project Postgres databases", bearer), "post": op("Databases", "Provision Postgres database", bearer)},
			"/api/v1/baas/{projectId}/auth/v1/signup":                   map[string]any{"post": op("BaaS Auth", "Register project end-user", apiKey)},
			"/api/v1/baas/{projectId}/rest/v1/{table}":                  map[string]any{"get": op("BaaS Auto-REST", "Query table with transaction-scoped RLS", apiKey), "post": op("BaaS Auto-REST", "Insert row with transaction-scoped RLS", apiKey)},
			"/api/v1/baas/{projectId}/realtime/v1/events":               map[string]any{"get": op("BaaS Realtime", "Stream project realtime events", apiKey)},
			"/api/v1/orgs/{orgId}/projects/{projectId}/storage/buckets": map[string]any{"get": op("Storage & MediaOpt", "List R2 storage buckets", bearer), "post": op("Storage & MediaOpt", "Create R2 storage bucket", bearer)},
			"/api/v1/img/{projectId}/{bucket}/{key}":                    map[string]any{"get": op("Storage & MediaOpt", "Edge image optimization & transform", nil)},
			"/api/v1/orgs/{orgId}/projects/{projectId}/flags":           map[string]any{"get": op("Edge Flags", "List feature flags", bearer), "post": op("Edge Flags", "Create feature flag", bearer)},
			"/api/v1/orgs/{orgId}/projects/{projectId}/waf/policy":      map[string]any{"get": op("Edge WAF", "Get project WAF policy", bearer), "put": op("Edge WAF", "Update project WAF policy", bearer)},
			"/api/v1/orgs/{orgId}/projects/{projectId}/queues":          map[string]any{"get": op("Queues & Email", "List durable job queues", bearer), "post": op("Queues & Email", "Create durable job queue", bearer)},
			"/api/v1/ai/{projectId}/v1/chat/completions":                map[string]any{"post": op("AI Gateway", "OpenAI-compatible AI Edge Gateway chat completions (budget-guarded)", apiKey)},
			"/api/v1/projects/{projectId}/migrations":                   map[string]any{"get": op("Migration Safety", "List 6-step migration safety runs", bearer), "post": op("Migration Safety", "Start migration run & execute Stage 1 Discover", bearer)},
			"/api/v1/projects/{projectId}/migrations/{runId}/plan":      map[string]any{"post": op("Migration Safety", "Stage 2: Generate deterministic migration plan", bearer)},
			"/api/v1/projects/{projectId}/migrations/{runId}/rehearse":  map[string]any{"post": op("Migration Safety", "Stage 3: Run row-count + SHA-256 checksum parity rehearsal", bearer)},
			"/api/v1/projects/{projectId}/migrations/{runId}/approve-cutover": map[string]any{"post": op("Migration Safety", "Stage 4: Operator approval gate (requires parity_passed)", bearer)},
			"/api/v1/projects/{projectId}/migrations/{runId}/cutover":   map[string]any{"post": op("Migration Safety", "Stage 5: Execute approved cutover", bearer)},
			"/api/v1/projects/{projectId}/migrations/{runId}/rollback":  map[string]any{"post": op("Migration Safety", "Instant rollback to source infrastructure", bearer)},
			"/api/v1/projects/{projectId}/migrations/{runId}/export":    map[string]any{"get": op("Migration Safety", "Stage 6: Download Portable Exit Bundle (zero lock-in)", bearer)},
			"/api/v1/projects/{projectId}/budget":                       map[string]any{"get": op("Budgets", "Get project budget config, utilization & alert history", bearer), "put": op("Budgets", "Configure monthly limit, alert thresholds & enforcement mode", bearer)},
			"/api/v1/projects/{projectId}/budget/record-spend":          map[string]any{"post": op("Budgets", "Record metered spend & evaluate threshold alerts / hard cap", bearer)},
			"/api/v1/projects/{projectId}/budget/reset":                 map[string]any{"post": op("Budgets", "Reset monthly spend & clear hard cap", bearer)},
			"/api/v1/openapi.json":                                      map[string]any{"get": op("Platform", "Machine-readable OpenAPI 3.1.0 specification (ETag cached)", nil)},
			"/api/v1/platform/evidence": map[string]any{
				"get": map[string]any{
					"summary":   "Published reliability & pilot evidence pack (PopApp pilot, 2x2 isolation, canary rollback RTO, pg_dump backup/restore RTO)",
					"tags":      []string{"Platform"},
					"responses": map[string]any{"200": map[string]any{"description": "Verified reliability evidence summary"}, "304": map[string]any{"description": "Not Modified (ETag match)"}},
				},
			},
			"/api/v1/projects/{projectId}/evidence": map[string]any{
				"get": map[string]any{
					"summary":   "List recorded reliability & pilot drill runs for a project",
					"tags":      []string{"Reliability"},
					"responses": map[string]any{"200": map[string]any{"description": "Project pilot evidence runs"}},
				},
			},
			"/api/v1/projects/{projectId}/evidence/run-pilot": map[string]any{
				"post": map[string]any{
					"summary":   "Execute live PopApp social pilot & timed canary rollback drill and persist measured telemetry",
					"tags":      []string{"Reliability"},
					"responses": map[string]any{"201": map[string]any{"description": "Completed pilot evidence run"}},
				},
			},
			"/api/v1/platform/status":                                   map[string]any{"get": op("Platform", "Public platform status, live component probes, SLO error-budget burn rate, incidents & subprocessor inventory", nil)},
			"/api/v1/platform/incidents":                                map[string]any{"post": op("Platform", "Create a platform incident or maintenance notice (Admin+)", bearer)},
			"/api/v1/observability/slo":                                 map[string]any{"get": op("Observability", "Live 99.9% SLO availability, error-budget remaining, burn rate, and p50/p95/p99 latency", bearer)},
			"/api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}/rotate": map[string]any{"post": op("BaaS", "Zero-downtime project API key rotation with configurable grace window", bearer)},
			"/api/v1/platform/compatibility":                            map[string]any{"get": op("Platform", "Honest GA / Beta / Experimental compatibility matrix", nil)},
		},
	}
}

// BuildCompatibilityMatrix returns the Honest GA / Beta / Experimental / Planned Compatibility Matrix.
func BuildCompatibilityMatrix() map[string]any {
	return map[string]any{
		"version":    "1.0.0",
		"updated_at": "2026-12-25",
		"policy":     "PopDeploy only marks a capability GA when backed by automated integration tests and verified runtime behavior. Beta and Planned items state their exact boundaries transparently.",
		"categories": []map[string]any{
			{
				"category": "Hosting & Edge",
				"items": []map[string]any{
					{
						"id":                         "static-ssr-edge",
						"name":                       "Static & Next.js / Vite Edge Deployments",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Vercel Deployments & Edge Network",
						"tested_limit":               "Immutable release manifests, 100% promote & instant rollback verified in Go + Playwright E2E",
						"honest_notes":               "Static/Vite/Next.js artifacts and Cloudflare Worker routing are production-tested. Arbitrary multi-region ISR edge caches remain in Beta.",
					},
					{
						"id":                         "edge-waf-flags",
						"name":                       "Per-Project Edge WAF, Rate Limiting & Feature Flags",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Vercel Firewall + Edge Config",
						"tested_limit":               "Sliding-window RPM limits, country/path block rules, deterministic hash rollouts",
						"honest_notes":               "Evaluated in-process and exported as edge manifests; enterprise DDoS L3/L4 scrubbing relies on upstream Cloudflare.",
					},
				},
			},
			{
				"category": "Postgres & BaaS",
				"items": []map[string]any{
					{
						"id":                         "postgres-rls-autorest",
						"name":                       "PostgreSQL 17 BaaS Auto-REST & Transaction-Scoped RLS",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Supabase PostgREST + Postgres RLS",
						"tested_limit":               "Verified by 2x2 cross-org & cross-project isolation matrix on PostgreSQL 17.12",
						"honest_notes":               "Uses SET LOCAL transaction-scoped JWT claims so pooled connections never leak tenant identity. Full PostgREST embedded join parity is Beta.",
					},
					{
						"id":                         "preview-db-branches",
						"name":                       "Full-Stack PR Preview Database Branches",
						"status":                     "Beta",
						"vercel_supabase_equivalent": "Vercel Preview + Supabase Branching",
						"tested_limit":               "Schema-isolated branches with automatic teardown",
						"honest_notes":               "Schema-level isolation is verified; copy-on-write storage snapshots for multi-terabyte databases require Neon/external snapshot provider.",
					},
				},
			},
			{
				"category": "Auth & Security",
				"items": []map[string]any{
					{
						"id":                         "end-user-auth-revocation",
						"name":                       "End-User JWT Auth, MFA/SSO & Immediate Token Revocation",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Supabase Auth (GoTrue)",
						"tested_limit":               "Per-project jti revocation list + org RBAC verified in integration tests",
						"honest_notes":               "Email/password, OAuth, MFA, and immediate token revocation are production-verified. SAML 2.0 IdP-initiated enterprise federation is Beta.",
					},
				},
			},
			{
				"category": "Storage & Media",
				"items": []map[string]any{
					{
						"id":                         "r2-signed-mediaopt",
						"name":                       "R2 Object Storage, Signed URLs & Edge Image Optimization",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Supabase Storage + Vercel Image Optimization",
						"tested_limit":               "Single-use signed R2 tokens and WebP/AVIF transform cache HIT/MISS verified",
						"honest_notes":               "Zero egress on Cloudflare R2; live R2 bucket provisioning requires configured R2 credentials in production.",
					},
				},
			},
			{
				"category": "Observability & Ops",
				"items": []map[string]any{
					{
						"id":                         "budget-guardrails",
						"name":                       "Per-Project Budget Alerts & Hard Spend Caps",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Vercel Spend Management",
						"tested_limit":               "50%/80%/100% non-duplicating threshold alerts + 402 hard cap enforcement on AI Gateway",
						"honest_notes":               "Budget enforcement and audit events are GA. Live Stripe/Selcom production billing keys remain paused pending business registration certificates.",
					},
					{
						"id":                         "sdk-cli-openapi",
						"name":                       "Live OpenAPI 3.1 Spec, TypeScript SDK & CLI",
						"status":                     "Beta",
						"vercel_supabase_equivalent": "Vercel CLI + Supabase JS SDK",
						"tested_limit":               "Live ETag-cached /api/v1/openapi.json spec is GA; monorepo SDK & CLI tested locally",
						"honest_notes":               "Public npm publish of @popdeploy/sdk and @popdeploy/cli is pending final registry release.",
					},
				},
			},
			{
				"category": "Migration & Portability",
				"items": []map[string]any{
					{
						"id":                         "migration-safety-system",
						"name":                       "6-Step Migration Safety System & Keep-Existing-Supabase Wedge",
						"status":                     "GA",
						"vercel_supabase_equivalent": "Zero-downtime Vercel/Supabase Migration & Exit",
						"tested_limit":               "Discover -> Plan -> SHA-256 Parity Rehearsal -> Cutover Gate -> Rollback -> Portable Exit Bundle",
						"honest_notes":               "Parity mismatch strictly blocks cutover (409 parity_not_passed). Portable Exit Bundle exports standard SQL, RLS, env template & manifest with zero lock-in.",
					},
					{
						"id":                         "cdc-live-replication",
						"name":                       "Logical Replication / Live CDC Streaming",
						"status":                     "Planned",
						"vercel_supabase_equivalent": "Sub-second continuous DB replication",
						"tested_limit":               "Roadmap item for zero-second multi-GB database cutovers",
						"honest_notes":               "Currently supported via snapshot + short read-only drain window or the Keep-Existing-Supabase hosting wedge.",
					},
				},
			},
		},
	}
}
