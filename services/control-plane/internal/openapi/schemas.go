package openapi

func buildComponents() map[string]any {
	str := map[string]any{"type": "string"}
	dt := map[string]any{"type": "string", "format": "date-time"}
	num := map[string]any{"type": "number"}
	integer := map[string]any{"type": "integer"}
	boolean := map[string]any{"type": "boolean"}
	strArr := map[string]any{"type": "array", "items": str}
	obj := map[string]any{"type": "object", "additionalProperties": true}

	pathParam := func(name, desc string) map[string]any {
		return map[string]any{
			"name":        name,
			"in":          "path",
			"required":    true,
			"description": desc,
			"schema":      str,
		}
	}
	errResp := func(desc string) map[string]any {
		return map[string]any{
			"description": desc,
			"content":     jsonContent(schemaRef("ErrorEnvelope")),
		}
	}

	return map[string]any{
		"securitySchemes": map[string]any{
			"BearerAuth": map[string]any{
				"type":         "http",
				"scheme":       "bearer",
				"bearerFormat": "JWT",
				"description":  "Operator session JWT or Personal Access Token (PAT) for Control Plane routes.",
			},
			"EndUserJWT": map[string]any{
				"type":         "http",
				"scheme":       "bearer",
				"bearerFormat": "JWT",
				"description":  "Per-project end-user JWT carrying a revocable jti claim for BaaS Auth, REST RLS, Storage, and Realtime.",
			},
			"ProjectAPIKey": map[string]any{
				"type":        "apiKey",
				"in":          "header",
				"name":        "apikey",
				"description": "Per-project BaaS API key (anon pk_live_* or service_role sk_live_*).",
			},
		},
		"parameters": map[string]any{
			"orgId":      pathParam("orgId", "Organization identifier"),
			"projectId":  pathParam("projectId", "Project identifier"),
			"releaseId":  pathParam("releaseId", "Immutable release manifest identifier"),
			"runId":      pathParam("runId", "Migration safety run identifier"),
			"keyId":      pathParam("keyId", "Project API key identifier"),
			"incidentId": pathParam("incidentId", "Platform incident identifier"),
			"table":      pathParam("table", "PostgreSQL table name exposed via Auto-REST"),
			"bucket":     pathParam("bucket", "R2 storage bucket name"),
			"key":        pathParam("key", "Object key inside the R2 bucket"),
			"IdempotencyKey": map[string]any{
				"name":        "Idempotency-Key",
				"in":          "header",
				"required":    false,
				"description": "Client-generated idempotency key for crash-resumable mutations.",
				"schema":      str,
			},
			"plane": map[string]any{
				"name":        "plane",
				"in":          "query",
				"required":    false,
				"description": "Optional probe plane filter (control_plane or data_plane).",
				"schema":      map[string]any{"type": "string", "enum": []string{"control_plane", "data_plane"}},
			},
			"limit": map[string]any{
				"name":        "limit",
				"in":          "query",
				"required":    false,
				"description": "Maximum number of records to return (1-200).",
				"schema":      map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
			},
		},
		"responses": map[string]any{
			"BadRequest400":    errResp("Bad Request — invalid input or malformed payload"),
			"Unauthorized401":  errResp("Unauthorized — missing, invalid, expired, or revoked credentials"),
			"Forbidden403":     errResp("Forbidden — caller lacks required org/project role or scope"),
			"NotFound404":      errResp("Not Found — requested resource does not exist"),
			"Conflict409":      errResp("Conflict — preflight/parity gate not passed or resource locked"),
			"RateLimited429":   errResp("Too Many Requests — sliding-window rate limit exceeded"),
			"InternalError500": errResp("Internal Server Error"),
		},
		"schemas": map[string]any{
			"ErrorEnvelope": map[string]any{
				"type":     "object",
				"required": []string{"error"},
				"properties": map[string]any{
					"error": map[string]any{
						"type":     "object",
						"required": []string{"code", "message", "request_id"},
						"properties": map[string]any{
							"code":       str,
							"message":    str,
							"request_id": str,
							"details":    obj,
						},
					},
				},
			},
			"PaginationMeta": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"total":       integer,
					"limit":       integer,
					"offset":      integer,
					"next_cursor": str,
				},
			},
			"AuthCredentialsRequest": map[string]any{
				"type":     "object",
				"required": []string{"email", "password"},
				"properties": map[string]any{
					"email":    map[string]any{"type": "string", "format": "email"},
					"password": str,
					"name":     str,
				},
			},
			"AuthSessionResponse": map[string]any{
				"type":     "object",
				"required": []string{"token", "user"},
				"properties": map[string]any{
					"token": str,
					"user":  obj,
				},
			},
			"Organization": map[string]any{
				"type":     "object",
				"required": []string{"id", "name", "slug"},
				"properties": map[string]any{
					"id":         str,
					"name":       str,
					"slug":       str,
					"created_at": dt,
				},
			},
			"Project": map[string]any{
				"type":     "object",
				"required": []string{"id", "org_id", "name", "slug"},
				"properties": map[string]any{
					"id":         str,
					"org_id":     str,
					"name":       str,
					"slug":       str,
					"framework":  str,
					"created_at": dt,
				},
			},
			"Deployment": map[string]any{
				"type":     "object",
				"required": []string{"id", "project_id", "status"},
				"properties": map[string]any{
					"id":         str,
					"project_id": str,
					"status":     str,
					"commit_sha": str,
					"url":        str,
					"created_at": dt,
				},
			},
			"ReleaseManifest": map[string]any{
				"type":     "object",
				"required": []string{"id", "project_id", "environment", "version", "status", "env_config_digest"},
				"properties": map[string]any{
					"id":                   str,
					"project_id":           str,
					"environment":          str,
					"version":              integer,
					"status":               map[string]any{"type": "string", "enum": []string{"candidate", "canary", "live", "rolled_back", "superseded"}},
					"traffic_pct":          integer,
					"env_config_digest":    str,
					"flag_snapshot_digest": str,
					"preflight_passed":     boolean,
					"rollback_duration_ms": integer,
					"created_at":           dt,
				},
			},
			"IdempotentOperation": map[string]any{
				"type":     "object",
				"required": []string{"id", "idempotency_key", "resource_key", "state"},
				"properties": map[string]any{
					"id":              str,
					"idempotency_key": str,
					"resource_key":    str,
					"state":           map[string]any{"type": "string", "enum": []string{"in_progress", "completed", "failed"}},
					"provider_ref":    str,
					"checkpoint":      obj,
					"updated_at":      dt,
				},
			},
			"MigrationSafetyRun": map[string]any{
				"type":     "object",
				"required": []string{"id", "project_id", "source_provider", "mode", "stage"},
				"properties": map[string]any{
					"id":              str,
					"project_id":      str,
					"source_provider": str,
					"mode":            str,
					"stage":           str,
					"parity_passed":   boolean,
					"updated_at":      dt,
				},
			},
			"PortableExitBundle": map[string]any{
				"type":     "object",
				"required": []string{"schema_sql", "rls_policies_sql", "env_keys_template", "checksum_sha256", "lock_in_free"},
				"properties": map[string]any{
					"schema_sql":            str,
					"rls_policies_sql":      str,
					"env_keys_template":     str,
					"release_manifest_json": str,
					"checksum_sha256":       str,
					"lock_in_free":          boolean,
				},
			},
			"ProjectBudget": map[string]any{
				"type":     "object",
				"required": []string{"project_id", "monthly_limit_cents", "current_spend_cents", "enforcement_mode"},
				"properties": map[string]any{
					"project_id":          str,
					"monthly_limit_cents": integer,
					"current_spend_cents": integer,
					"enforcement_mode":    map[string]any{"type": "string", "enum": []string{"warn_only", "throttle_non_critical", "block_paid_overages"}},
					"hard_cap_triggered":  boolean,
					"updated_at":          dt,
				},
			},
			"PilotEvidenceRun": map[string]any{
				"type":     "object",
				"required": []string{"id", "suite_name", "status", "checks_passed", "checks_total"},
				"properties": map[string]any{
					"id":            str,
					"project_id":    str,
					"suite_name":    str,
					"status":        str,
					"checks_passed": integer,
					"checks_total":  integer,
					"duration_ms":   integer,
					"metrics":       obj,
					"created_at":    dt,
				},
			},
			"SLOReport": map[string]any{
				"type":     "object",
				"required": []string{"slo_target_pct", "availability_pct", "burn_rate", "burn_status"},
				"properties": map[string]any{
					"generated_at":               dt,
					"slo_target_pct":             num,
					"availability_pct":           num,
					"total_requests":             integer,
					"error_5xx_requests":         integer,
					"error_budget_total_pct":     num,
					"error_budget_remaining_pct": num,
					"burn_rate":                  num,
					"burn_status":                map[string]any{"type": "string", "enum": []string{"healthy", "warning", "critical"}},
					"p50_ms":                     num,
					"p95_ms":                     num,
					"p99_ms":                     num,
					"uptime_seconds":             num,
					"rolling_windows":            map[string]any{"type": "array", "items": schemaRef("RollingSLOWindow")},
					"per_route_latency":          map[string]any{"type": "array", "items": schemaRef("RouteLatencySummary")},
				},
			},
			"RollingSLOWindow": map[string]any{
				"type":     "object",
				"required": []string{"window", "window_hours", "total_requests", "availability_pct", "denominator_type", "window_sufficient", "data_loss_indicator"},
				"properties": map[string]any{
					"window":                     map[string]any{"type": "string", "enum": []string{"1h", "24h", "7d", "30d"}},
					"window_hours":               integer,
					"total_requests":             integer,
					"error_5xx_requests":         integer,
					"availability_pct":           num,
					"slo_target_pct":             num,
					"denominator_type":           str,
					"denominator_definition":     str,
					"observation_hours":          num,
					"first_sample_at":            dt,
					"last_sample_at":             dt,
					"window_sufficient":          boolean,
					"burn_rate":                  num,
					"error_budget_remaining_pct": num,
					"data_loss_indicator":        boolean,
				},
			},
			"RouteLatencySummary": map[string]any{
				"type":     "object",
				"required": []string{"route", "region", "sample_count", "p50_ms", "p95_ms", "p99_ms"},
				"properties": map[string]any{
					"route":              str,
					"region":             str,
					"sample_count":       integer,
					"p50_ms":             num,
					"p95_ms":             num,
					"p99_ms":             num,
					"error_5xx_count":    integer,
					"error_rate_pct":     num,
					"cache_hit_rate_pct": num,
				},
			},
			"SyntheticJourneyProbe": map[string]any{
				"type":     "object",
				"required": []string{"id", "journey_name", "plane", "region", "status", "latency_ms", "http_status", "probed_at"},
				"properties": map[string]any{
					"id":           str,
					"journey_name": str,
					"plane":        map[string]any{"type": "string", "enum": []string{"control_plane", "data_plane"}},
					"region":       str,
					"status":       map[string]any{"type": "string", "enum": []string{"pass", "fail", "timeout"}},
					"latency_ms":   integer,
					"http_status":  integer,
					"error_detail": str,
					"probed_at":    dt,
				},
			},
			"JourneyProbeSummary": map[string]any{
				"type":     "object",
				"required": []string{"journey_name", "plane", "latest_status", "pass_count", "total_count", "pass_rate_pct"},
				"properties": map[string]any{
					"journey_name":       str,
					"plane":              str,
					"latest_status":      str,
					"latest_latency_ms":  integer,
					"latest_http_status": integer,
					"pass_count":         integer,
					"total_count":        integer,
					"pass_rate_pct":      num,
					"last_probed_at":     dt,
				},
			},
			"PlatformIncident": map[string]any{
				"type":     "object",
				"required": []string{"id", "title", "severity", "status", "started_at"},
				"properties": map[string]any{
					"id":                  str,
					"title":               str,
					"severity":            map[string]any{"type": "string", "enum": []string{"minor", "major", "critical", "maintenance"}},
					"status":              map[string]any{"type": "string", "enum": []string{"investigating", "identified", "monitoring", "resolved", "scheduled"}},
					"affected_components": strArr,
					"summary":             str,
					"postmortem_url":      str,
					"started_at":          dt,
					"resolved_at":         dt,
				},
			},
			"PlatformStatusResponse": map[string]any{
				"type":     "object",
				"required": []string{"status", "checked_at", "components", "slo", "rolling_windows", "per_route_latency", "journey_probes", "incidents", "subprocessors"},
				"properties": map[string]any{
					"status":            str,
					"checked_at":        dt,
					"active_incidents":  integer,
					"components":        map[string]any{"type": "array", "items": obj},
					"slo":               schemaRef("SLOReport"),
					"rolling_windows":   map[string]any{"type": "array", "items": schemaRef("RollingSLOWindow")},
					"per_route_latency": map[string]any{"type": "array", "items": schemaRef("RouteLatencySummary")},
					"journey_probes": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"summary": map[string]any{"type": "array", "items": schemaRef("JourneyProbeSummary")},
							"recent":  map[string]any{"type": "array", "items": schemaRef("SyntheticJourneyProbe")},
						},
					},
					"incidents":     map[string]any{"type": "array", "items": schemaRef("PlatformIncident")},
					"subprocessors": map[string]any{"type": "array", "items": obj},
				},
			},
			"ProjectAPIKey": map[string]any{
				"type":     "object",
				"required": []string{"id", "project_id", "name", "role", "prefix"},
				"properties": map[string]any{
					"id":                  str,
					"project_id":          str,
					"name":                str,
					"role":                map[string]any{"type": "string", "enum": []string{"anon", "service_role"}},
					"prefix":              str,
					"expires_at":          dt,
					"rotated_from_key_id": str,
					"created_at":          dt,
				},
			},
			"RotateAPIKeyRequest": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"grace_period_hours": integer,
					"name":               str,
				},
			},
			"RotateAPIKeyResponse": map[string]any{
				"type":     "object",
				"required": []string{"new_key", "raw_key", "previous_key", "grace_period_hours"},
				"properties": map[string]any{
					"new_key":            schemaRef("ProjectAPIKey"),
					"raw_key":            str,
					"previous_key":       schemaRef("ProjectAPIKey"),
					"grace_period_hours": integer,
				},
			},
			"CompatibilityMatrixResponse": map[string]any{
				"type":     "object",
				"required": []string{"version", "updated_at", "policy", "categories"},
				"properties": map[string]any{
					"version":    str,
					"updated_at": str,
					"policy":     str,
					"categories": map[string]any{"type": "array", "items": obj},
				},
			},
			"GenericObject": obj,
		},
	}
}
