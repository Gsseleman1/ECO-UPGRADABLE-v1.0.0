package openapi

func buildCorePaths() map[string]any {
	pub := []map[string]any{}
	bearer := []map[string]any{{"BearerAuth": []string{}}}
	apiKey := []map[string]any{{"ProjectAPIKey": []string{}}}
	baasUser := []map[string]any{{"ProjectAPIKey": []string{}, "EndUserJWT": []string{}}}

	listOf := func(field, ref string) map[string]any {
		return map[string]any{
			"type":     "object",
			"required": []string{field},
			"properties": map[string]any{
				field:        map[string]any{"type": "array", "items": schemaRef(ref)},
				"pagination": schemaRef("PaginationMeta"),
			},
		}
	}
	wrap := func(field, ref string) map[string]any {
		return map[string]any{
			"type":       "object",
			"required":   []string{field},
			"properties": map[string]any{field: schemaRef(ref)},
		}
	}
	obj := schemaRef("GenericObject")

	return map[string]any{
		"/api/v1/auth/register": map[string]any{
			"post": makeOp("authRegister", "Auth", "Register operator account", pub, nil, schemaRef("AuthCredentialsRequest"), "201", "Operator registered", schemaRef("AuthSessionResponse"), "409"),
		},
		"/api/v1/auth/login": map[string]any{
			"post": makeOp("authLogin", "Auth", "Sign in operator account", pub, nil, schemaRef("AuthCredentialsRequest"), "200", "Authenticated operator session", schemaRef("AuthSessionResponse"), "401"),
		},
		"/api/v1/orgs": map[string]any{
			"get":  makeOp("listOrgs", "Orgs", "List organizations", bearer, nil, nil, "200", "Organization list", listOf("orgs", "Organization")),
			"post": makeOp("createOrg", "Orgs", "Create organization", bearer, nil, obj, "201", "Created organization", wrap("org", "Organization"), "409"),
		},
		"/api/v1/orgs/{orgId}/projects": map[string]any{
			"get":  makeOp("listProjects", "Projects", "List projects in organization", bearer, []map[string]any{paramRef("orgId")}, nil, "200", "Project list", listOf("projects", "Project"), "404"),
			"post": makeOp("createProject", "Projects", "Create project in organization", bearer, []map[string]any{paramRef("orgId")}, obj, "201", "Created project", wrap("project", "Project"), "409"),
		},
		"/api/v1/projects/{projectId}/deployments": map[string]any{
			"get":  makeOp("listDeployments", "Deployments", "List project deployments", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Deployment list", listOf("deployments", "Deployment"), "404"),
			"post": makeOp("createDeployment", "Deployments", "Trigger deployment", bearer, []map[string]any{paramRef("projectId"), paramRef("IdempotencyKey")}, obj, "201", "Triggered deployment", wrap("deployment", "Deployment")),
		},
		"/api/v1/projects/{projectId}/releases": map[string]any{
			"get":  makeOp("listReleases", "Releases", "List immutable release manifests", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Release manifests", listOf("releases", "ReleaseManifest")),
			"post": makeOp("createRelease", "Releases", "Create candidate release manifest", bearer, []map[string]any{paramRef("projectId"), paramRef("IdempotencyKey")}, obj, "201", "Created release manifest", wrap("release", "ReleaseManifest"), "409"),
		},
		"/api/v1/projects/{projectId}/releases/{releaseId}/preflight": map[string]any{
			"post": makeOp("preflightRelease", "Releases", "Run release preflight checks", bearer, []map[string]any{paramRef("projectId"), paramRef("releaseId")}, obj, "200", "Preflight evaluation", wrap("release", "ReleaseManifest"), "404", "409"),
		},
		"/api/v1/projects/{projectId}/releases/{releaseId}/promote": map[string]any{
			"post": makeOp("promoteRelease", "Releases", "Promote release canary or 100% live", bearer, []map[string]any{paramRef("projectId"), paramRef("releaseId")}, obj, "200", "Promoted release", wrap("release", "ReleaseManifest"), "404", "409"),
		},
		"/api/v1/projects/{projectId}/releases/{releaseId}/rollback": map[string]any{
			"post": makeOp("rollbackRelease", "Releases", "Instant rollback to prior release", bearer, []map[string]any{paramRef("projectId"), paramRef("releaseId")}, obj, "200", "Rolled-back release", wrap("release", "ReleaseManifest"), "404", "409"),
		},
		"/api/v1/projects/{projectId}/operations": map[string]any{
			"get":  makeOp("listOperations", "Operations", "List idempotent provisioning operations", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Operations list", listOf("operations", "IdempotentOperation")),
			"post": makeOp("acquireOperation", "Operations", "Acquire or resume idempotent provisioning operation", bearer, []map[string]any{paramRef("projectId"), paramRef("IdempotencyKey")}, obj, "200", "Operation lease result", wrap("operation", "IdempotentOperation"), "409"),
		},
		"/api/v1/projects/{projectId}/databases": map[string]any{
			"get":  makeOp("listDatabases", "Databases", "List project PostgreSQL databases", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Database instances", obj),
			"post": makeOp("createDatabase", "Databases", "Provision PostgreSQL database", bearer, []map[string]any{paramRef("projectId"), paramRef("IdempotencyKey")}, obj, "201", "Provisioned database", obj, "409"),
		},
		"/api/v1/baas/{projectId}/auth/v1/signup": map[string]any{
			"post": makeOp("baasSignup", "BaaS Auth", "Register project end-user", apiKey, []map[string]any{paramRef("projectId")}, schemaRef("AuthCredentialsRequest"), "201", "End-user session with revocable jti", schemaRef("AuthSessionResponse"), "409"),
		},
		"/api/v1/baas/{projectId}/auth/logout": map[string]any{
			"post": makeOp("baasLogout", "BaaS Auth", "Revoke current end-user JWT jti immediately", baasUser, []map[string]any{paramRef("projectId")}, nil, "200", "Token revoked", obj),
		},
		"/api/v1/baas/{projectId}/rest/v1/{table}": map[string]any{
			"get":  makeOp("baasRestQuery", "BaaS Auto-REST", "Query table with transaction-scoped SET LOCAL RLS", baasUser, []map[string]any{paramRef("projectId"), paramRef("table"), paramRef("limit")}, nil, "200", "Filtered table rows", obj, "404"),
			"post": makeOp("baasRestInsert", "BaaS Auto-REST", "Insert row with transaction-scoped SET LOCAL RLS", baasUser, []map[string]any{paramRef("projectId"), paramRef("table")}, obj, "201", "Inserted row", obj, "404", "409"),
		},
		"/api/v1/baas/{projectId}/realtime/v1/events": map[string]any{
			"get": makeOp("baasRealtimeStream", "BaaS Realtime", "Stream authenticated project realtime SSE events", baasUser, []map[string]any{paramRef("projectId")}, nil, "200", "SSE event stream", obj),
		},
		"/api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}/rotate": map[string]any{
			"post": makeOp("rotateProjectAPIKey", "BaaS", "Zero-downtime project API key rotation with configurable grace window", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId"), paramRef("keyId")}, schemaRef("RotateAPIKeyRequest"), "200", "Rotated API key pair", schemaRef("RotateAPIKeyResponse"), "404"),
		},
		"/api/v1/orgs/{orgId}/projects/{projectId}/storage/buckets": map[string]any{
			"get":  makeOp("listStorageBuckets", "Storage & MediaOpt", "List R2 storage buckets", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, nil, "200", "Storage buckets", obj),
			"post": makeOp("createStorageBucket", "Storage & MediaOpt", "Create R2 storage bucket", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, obj, "201", "Created storage bucket", obj, "409"),
		},
		"/api/v1/img/{projectId}/{bucket}/{key}": map[string]any{
			"get": makeOp("transformEdgeImage", "Storage & MediaOpt", "Edge image optimization & transform", pub, []map[string]any{paramRef("projectId"), paramRef("bucket"), paramRef("key")}, nil, "200", "Transformed image metadata/stream", obj, "404"),
		},
		"/api/v1/orgs/{orgId}/projects/{projectId}/flags": map[string]any{
			"get":  makeOp("listFeatureFlags", "Edge Flags", "List feature flags", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, nil, "200", "Feature flags", obj),
			"post": makeOp("createFeatureFlag", "Edge Flags", "Create feature flag", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, obj, "201", "Created feature flag", obj, "409"),
		},
		"/api/v1/orgs/{orgId}/projects/{projectId}/waf/policy": map[string]any{
			"get": makeOp("getWafPolicy", "Edge WAF", "Get project WAF policy", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, nil, "200", "WAF policy", obj),
			"put": makeOp("updateWafPolicy", "Edge WAF", "Update project WAF policy", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, obj, "200", "Updated WAF policy", obj),
		},
		"/api/v1/orgs/{orgId}/projects/{projectId}/queues": map[string]any{
			"get":  makeOp("listJobQueues", "Queues & Email", "List durable job queues", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, nil, "200", "Job queues", obj),
			"post": makeOp("createJobQueue", "Queues & Email", "Create durable job queue", bearer, []map[string]any{paramRef("orgId"), paramRef("projectId")}, obj, "201", "Created job queue", obj, "409"),
		},
		"/api/v1/ai/{projectId}/v1/chat/completions": map[string]any{
			"post": makeOp("aiChatCompletions", "AI Gateway", "OpenAI-compatible AI Edge Gateway chat completions (budget-guarded)", apiKey, []map[string]any{paramRef("projectId")}, obj, "200", "Chat completion response", obj, "402"),
		},
		"/api/v1/projects/{projectId}/migrations": map[string]any{
			"get":  makeOp("listMigrationRuns", "Migration Safety", "List 6-step migration safety runs", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Migration safety runs", listOf("runs", "MigrationSafetyRun")),
			"post": makeOp("createMigrationRun", "Migration Safety", "Start migration run & execute Stage 1 Discover", bearer, []map[string]any{paramRef("projectId")}, obj, "201", "Created migration run", wrap("run", "MigrationSafetyRun")),
		},
		"/api/v1/projects/{projectId}/migrations/{runId}/plan": map[string]any{
			"post": makeOp("planMigrationRun", "Migration Safety", "Stage 2: Generate deterministic migration plan", bearer, []map[string]any{paramRef("projectId"), paramRef("runId")}, obj, "200", "Planned migration run", wrap("run", "MigrationSafetyRun"), "404"),
		},
		"/api/v1/projects/{projectId}/migrations/{runId}/rehearse": map[string]any{
			"post": makeOp("rehearseMigrationRun", "Migration Safety", "Stage 3: Run row-count + SHA-256 checksum parity rehearsal", bearer, []map[string]any{paramRef("projectId"), paramRef("runId")}, obj, "200", "Rehearsal parity report", wrap("run", "MigrationSafetyRun"), "404"),
		},
		"/api/v1/projects/{projectId}/migrations/{runId}/approve-cutover": map[string]any{
			"post": makeOp("approveMigrationCutover", "Migration Safety", "Stage 4: Operator approval gate (requires parity_passed)", bearer, []map[string]any{paramRef("projectId"), paramRef("runId")}, obj, "200", "Approved migration run", wrap("run", "MigrationSafetyRun"), "404", "409"),
		},
		"/api/v1/projects/{projectId}/migrations/{runId}/cutover": map[string]any{
			"post": makeOp("executeMigrationCutover", "Migration Safety", "Stage 5: Execute approved cutover", bearer, []map[string]any{paramRef("projectId"), paramRef("runId")}, obj, "200", "Cutover result", wrap("run", "MigrationSafetyRun"), "404", "409"),
		},
		"/api/v1/projects/{projectId}/migrations/{runId}/rollback": map[string]any{
			"post": makeOp("rollbackMigrationRun", "Migration Safety", "Instant rollback to source infrastructure", bearer, []map[string]any{paramRef("projectId"), paramRef("runId")}, obj, "200", "Rolled-back migration run", wrap("run", "MigrationSafetyRun"), "404"),
		},
		"/api/v1/projects/{projectId}/migrations/{runId}/export": map[string]any{
			"get": makeOp("exportPortableExitBundle", "Migration Safety", "Stage 6: Download Portable Exit Bundle (zero lock-in)", bearer, []map[string]any{paramRef("projectId"), paramRef("runId")}, nil, "200", "Portable exit bundle", schemaRef("PortableExitBundle"), "404"),
		},
		"/api/v1/projects/{projectId}/budget": map[string]any{
			"get": makeOp("getProjectBudget", "Budgets", "Get project budget config, utilization & alert history", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Project budget state", wrap("budget", "ProjectBudget")),
			"put": makeOp("upsertProjectBudget", "Budgets", "Configure monthly limit, alert thresholds & enforcement mode", bearer, []map[string]any{paramRef("projectId")}, schemaRef("ProjectBudget"), "200", "Updated project budget", wrap("budget", "ProjectBudget")),
		},
		"/api/v1/projects/{projectId}/budget/record-spend": map[string]any{
			"post": makeOp("recordProjectSpend", "Budgets", "Record metered spend & evaluate threshold alerts / hard cap", bearer, []map[string]any{paramRef("projectId")}, obj, "200", "Evaluated budget state", wrap("budget", "ProjectBudget")),
		},
		"/api/v1/projects/{projectId}/budget/reset": map[string]any{
			"post": makeOp("resetProjectBudget", "Budgets", "Reset monthly spend & clear hard cap", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Reset project budget", wrap("budget", "ProjectBudget")),
		},
	}
}
