package openapi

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
