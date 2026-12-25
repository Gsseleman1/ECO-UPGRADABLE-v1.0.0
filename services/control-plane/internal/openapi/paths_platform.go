package openapi

func buildPlatformPaths() map[string]any {
	pub := []map[string]any{}
	bearer := []map[string]any{{"BearerAuth": []string{}}}
	obj := schemaRef("GenericObject")

	probesResp := map[string]any{
		"type":     "object",
		"required": []string{"probes", "summary"},
		"properties": map[string]any{
			"probes":              map[string]any{"type": "array", "items": schemaRef("SyntheticJourneyProbe")},
			"summary":             map[string]any{"type": "array", "items": schemaRef("JourneyProbeSummary")},
			"control_plane_count": map[string]any{"type": "integer"},
			"data_plane_count":    map[string]any{"type": "integer"},
			"checked_at":          map[string]any{"type": "string", "format": "date-time"},
		},
	}

	return map[string]any{
		"/api/v1/openapi.json": map[string]any{
			"get": makeOp("getOpenAPISpec", "Platform", "Canonical OpenAPI 3.1.0 specification (ETag cached)", pub, nil, nil, "200", "OpenAPI 3.1.0 JSON document", obj, "304"),
		},
		"/api/v1/platform/compatibility": map[string]any{
			"get": makeOp("getCompatibilityMatrix", "Platform", "Honest GA / Beta / Experimental / Planned compatibility matrix", pub, nil, nil, "200", "Compatibility matrix", schemaRef("CompatibilityMatrixResponse")),
		},
		"/api/v1/platform/status": map[string]any{
			"get": makeOp("getPlatformStatus", "Platform", "Public platform status, durable 1h/24h/7d/30d rolling SLO windows, per-route p50/p95/p99 latency, synthetic journey probes, incidents & subprocessors", pub, nil, nil, "200", "Platform status snapshot", schemaRef("PlatformStatusResponse"), "304"),
		},
		"/api/v1/platform/probes": map[string]any{
			"get": makeOp("listPlatformProbes", "Platform", "Public recent synthetic customer-journey probe history & summary (control plane vs data plane)", pub, []map[string]any{paramRef("plane"), paramRef("limit")}, nil, "200", "Synthetic journey probe history", probesResp),
		},
		"/api/v1/platform/probes/run": map[string]any{
			"post": makeOp("runPlatformProbes", "Platform", "Execute 5-journey synthetic probe sweep across control and data planes (Developer+)", bearer, nil, nil, "200", "Completed synthetic probe sweep", probesResp),
		},
		"/api/v1/platform/incidents": map[string]any{
			"post": makeOp("createPlatformIncident", "Platform", "Create a platform incident or scheduled maintenance notice (Admin+)", bearer, nil, obj, "201", "Created platform incident", map[string]any{"type": "object", "required": []string{"incident"}, "properties": map[string]any{"incident": schemaRef("PlatformIncident")}}),
		},
		"/api/v1/platform/incidents/{incidentId}": map[string]any{
			"patch": makeOp("updatePlatformIncident", "Platform", "Update or resolve a platform incident (Admin+)", bearer, []map[string]any{paramRef("incidentId")}, obj, "200", "Updated platform incident", map[string]any{"type": "object", "required": []string{"incident"}, "properties": map[string]any{"incident": schemaRef("PlatformIncident")}}, "404"),
		},
		"/api/v1/platform/evidence": map[string]any{
			"get": makeOp("getPlatformEvidence", "Platform", "Published reliability & pilot evidence pack (PopApp pilot, isolation matrix, canary rollback RTO, pg_dump backup/restore RTO)", pub, nil, nil, "200", "Published reliability evidence", obj, "304"),
		},
		"/api/v1/projects/{projectId}/evidence": map[string]any{
			"get": makeOp("listProjectEvidence", "Reliability", "List recorded reliability & pilot drill runs for a project (Viewer+)", bearer, []map[string]any{paramRef("projectId")}, nil, "200", "Project pilot evidence runs", map[string]any{"type": "object", "required": []string{"runs"}, "properties": map[string]any{"runs": map[string]any{"type": "array", "items": schemaRef("PilotEvidenceRun")}}}, "404"),
		},
		"/api/v1/projects/{projectId}/evidence/run-pilot": map[string]any{
			"post": makeOp("runProjectPilot", "Reliability", "Execute live PopApp social pilot & timed canary rollback drill and persist measured telemetry (Developer+)", bearer, []map[string]any{paramRef("projectId")}, nil, "201", "Completed pilot evidence run", map[string]any{"type": "object", "required": []string{"run"}, "properties": map[string]any{"run": schemaRef("PilotEvidenceRun")}}, "404"),
		},
		"/api/v1/observability/slo": map[string]any{
			"get": makeOp("getObservabilitySLO", "Observability", "Live 99.9% SLO availability, durable rolling windows (1h/24h/7d/30d), per-route p50/p95/p99 latency & error-budget burn rate", bearer, nil, nil, "200", "SLO report with durable rolling windows", schemaRef("SLOReport")),
		},
	}
}
