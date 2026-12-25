package integration_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func u34MintExpiredEndUserJWT(secret, projectID, userID, email string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{
		"sub":        userID,
		"email":      email,
		"role":       "authenticated",
		"project_id": projectID,
		"jti":        fmt.Sprintf("jti_exp_%d", time.Now().UnixNano()),
		"iat":        time.Now().Add(-2 * time.Hour).Unix(),
		"exp":        time.Now().Add(-1 * time.Hour).Unix(),
	})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(header + "." + payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return header + "." + payload + "." + sig
}

func TestUpgrade34_AdversarialSecuritySuite(t *testing.T) {
	srv, st, dsn := setupU29Server(t)
	ctx := context.Background()
	suiteStart := time.Now()
	var stepDurations []int64

	// =========================================================================
	// TEST 1: Concurrent Pooled SET LOCAL RLS Non-Leakage (Commit, Rollback, Exception)
	// =========================================================================
	t1Start := time.Now()
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	poolCfg.MaxConns = 4 // Constrained pool to force aggressive connection reuse across 24 goroutines
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig: %v", err)
	}
	defer pool.Close()

	schema := fmt.Sprintf("u34_rls_%d", time.Now().UnixNano())
	_, err = pool.Exec(ctx, fmt.Sprintf(`
		CREATE SCHEMA %s;
		CREATE TABLE %s.tenant_records (
			id BIGSERIAL PRIMARY KEY,
			org_id TEXT NOT NULL,
			project_id TEXT NOT NULL,
			owner_id TEXT NOT NULL,
			body TEXT NOT NULL CHECK (char_length(body) <= 200)
		);
		ALTER TABLE %s.tenant_records ENABLE ROW LEVEL SECURITY;
		ALTER TABLE %s.tenant_records FORCE ROW LEVEL SECURITY;
		CREATE POLICY tenant_iso_select ON %s.tenant_records FOR SELECT
			USING (
				org_id = NULLIF(current_setting('popdeploy.org_id', true), '')
				AND project_id = NULLIF(current_setting('popdeploy.project_id', true), '')
				AND owner_id = NULLIF(current_setting('popdeploy.user_id', true), '')
			);
		CREATE POLICY tenant_iso_insert ON %s.tenant_records FOR INSERT
			WITH CHECK (
				org_id = NULLIF(current_setting('popdeploy.org_id', true), '')
				AND project_id = NULLIF(current_setting('popdeploy.project_id', true), '')
				AND owner_id = NULLIF(current_setting('popdeploy.user_id', true), '')
			);
		CREATE POLICY tenant_iso_update ON %s.tenant_records FOR UPDATE
			USING (
				org_id = NULLIF(current_setting('popdeploy.org_id', true), '')
				AND project_id = NULLIF(current_setting('popdeploy.project_id', true), '')
				AND owner_id = NULLIF(current_setting('popdeploy.user_id', true), '')
			);
		CREATE POLICY tenant_iso_delete ON %s.tenant_records FOR DELETE
			USING (
				org_id = NULLIF(current_setting('popdeploy.org_id', true), '')
				AND project_id = NULLIF(current_setting('popdeploy.project_id', true), '')
				AND owner_id = NULLIF(current_setting('popdeploy.user_id', true), '')
			);
	`, schema, schema, schema, schema, schema, schema, schema, schema))
	if err != nil {
		t.Fatalf("create RLS test schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
	})

	// Ensure a non-superuser role exists so Postgres strictly enforces RLS even against privileged DB users
	rlsRole := "popdeploy_u34_rls_worker"
	_, _ = pool.Exec(ctx, fmt.Sprintf(`
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '%s') THEN
				CREATE ROLE %s NOLOGIN NOSUPERUSER NOBYPASSRLS;
			END IF;
		END $$;
		GRANT USAGE ON SCHEMA %s TO %s;
		GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %s TO %s;
		GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %s TO %s;
	`, rlsRole, rlsRole, schema, rlsRole, schema, rlsRole, schema, rlsRole))

	type identityCtx struct {
		orgID     string
		projectID string
		userID    string
	}
	identities := []identityCtx{
		{"org_A", "prj_A", "usr_A1"},
		{"org_A", "prj_A", "usr_A2"},
		{"org_B", "prj_B", "usr_B1"},
		{"org_B", "prj_B", "usr_B2"},
		{"", "", ""}, // anonymous
	}

	// Seed 2 rows per authenticated user
	for _, id := range identities[:4] {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("seed begin: %v", err)
		}
		_, _ = tx.Exec(ctx, fmt.Sprintf("SET LOCAL ROLE %s", rlsRole))
		_, _ = tx.Exec(ctx, "SELECT set_config('popdeploy.org_id', $1, true), set_config('popdeploy.project_id', $2, true), set_config('popdeploy.user_id', $3, true)", id.orgID, id.projectID, id.userID)
		for k := 0; k < 2; k++ {
			if _, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s.tenant_records (org_id, project_id, owner_id, body) VALUES ($1,$2,$3,$4)", schema),
				id.orgID, id.projectID, id.userID, fmt.Sprintf("seed-%s-%d", id.userID, k)); err != nil {
				t.Fatalf("seed insert: %v", err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("seed commit: %v", err)
		}
	}

	var leakViolations atomic.Int64
	var staleClaimViolations atomic.Int64
	var completedOps atomic.Int64
	var wg sync.WaitGroup
	const workers = 24
	const iterationsPerWorker = 10

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			id := identities[workerID%len(identities)]
			for iter := 0; iter < iterationsPerWorker; iter++ {
				tx, err := pool.Begin(ctx)
				if err != nil {
					leakViolations.Add(1)
					return
				}
				// Verify NO stale claim leaked onto this pooled connection before setting SET LOCAL
				var prevUser string
				_ = tx.QueryRow(ctx, "SELECT COALESCE(current_setting('popdeploy.user_id', true), '')").Scan(&prevUser)
				if prevUser != "" {
					staleClaimViolations.Add(1)
				}

				_, _ = tx.Exec(ctx, fmt.Sprintf("SET LOCAL ROLE %s", rlsRole))
				if id.userID != "" {
					_, _ = tx.Exec(ctx, "SELECT set_config('popdeploy.org_id', $1, true), set_config('popdeploy.project_id', $2, true), set_config('popdeploy.user_id', $3, true)", id.orgID, id.projectID, id.userID)
				}

				switch iter % 4 {
				case 0: // SELECT must only return own rows (0 for anonymous)
					rows, err := tx.Query(ctx, fmt.Sprintf("SELECT org_id, project_id, owner_id FROM %s.tenant_records", schema))
					if err == nil {
						count := 0
						for rows.Next() {
							var o, p, u string
							_ = rows.Scan(&o, &p, &u)
							count++
							if id.userID == "" || o != id.orgID || p != id.projectID || u != id.userID {
								leakViolations.Add(1)
							}
						}
						rows.Close()
						if id.userID == "" && count > 0 {
							leakViolations.Add(1)
						}
					}
					_ = tx.Commit(ctx)
				case 1: // INSERT + UPDATE + DELETE own row then commit
					if id.userID != "" {
						var newID int64
						err := tx.QueryRow(ctx, fmt.Sprintf("INSERT INTO %s.tenant_records (org_id, project_id, owner_id, body) VALUES ($1,$2,$3,$4) RETURNING id", schema),
							id.orgID, id.projectID, id.userID, fmt.Sprintf("w%d-i%d", workerID, iter)).Scan(&newID)
						if err != nil {
							leakViolations.Add(1)
						} else {
							_, _ = tx.Exec(ctx, fmt.Sprintf("UPDATE %s.tenant_records SET body = 'updated' WHERE id = $1", schema), newID)
							_, _ = tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s.tenant_records WHERE id = $1", schema), newID)
						}
					} else {
						// Anonymous INSERT MUST be denied by RLS
						_, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s.tenant_records (org_id, project_id, owner_id, body) VALUES ('org_A','prj_A','usr_A1','anon-hack')", schema))
						if err == nil {
							leakViolations.Add(1)
						}
					}
					_ = tx.Commit(ctx)
				case 2: // Intentional SQL exception (check constraint / 22P02) + rollback -> must not leak claim
					_, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s.tenant_records (org_id, project_id, owner_id, body) VALUES ($1,$2,$3,$4)", schema),
						id.orgID, id.projectID, id.userID, strings.Repeat("X", 250))
					if err == nil {
						leakViolations.Add(1)
					}
					_ = tx.Rollback(ctx)
				case 3: // Cross-tenant INSERT attempt MUST be blocked by RLS WITH CHECK
					if id.userID != "" {
						other := identities[(workerID+1)%4]
						if other.userID != id.userID {
							_, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s.tenant_records (org_id, project_id, owner_id, body) VALUES ($1,$2,$3,'forged')", schema),
								other.orgID, other.projectID, other.userID)
							if err == nil {
								leakViolations.Add(1)
							}
						}
					}
					_ = tx.Rollback(ctx)
				}
				completedOps.Add(1)
			}
		}(w)
	}
	wg.Wait()
	if leakViolations.Load() != 0 {
		t.Fatalf("RLS leak violations detected under 24-worker pooled concurrency: %d", leakViolations.Load())
	}
	if staleClaimViolations.Load() != 0 {
		t.Fatalf("stale SET LOCAL claim leaked across pooled connections: %d", staleClaimViolations.Load())
	}
	stepDurations = append(stepDurations, time.Since(t1Start).Milliseconds())

	// =========================================================================
	// TEST 2: Credential Boundary & Revocation Enforcement
	// =========================================================================
	t2Start := time.Now()
	devA, orgA, prjA := u29CreateOrgAndProject(t, srv, "u34secA")
	devB, orgB, _ := u29CreateOrgAndProject(t, srv, "u34secB")
	hdrA := map[string]string{"Authorization": "Bearer " + devA}
	hdrB := map[string]string{"Authorization": "Bearer " + devB}

	// Create BaaS anon key for Org A
	code, keyResp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys", orgA, prjA), hdrA, map[string]any{
		"name": "u34-anon", "role": "anon",
	})
	if code != http.StatusCreated {
		t.Fatalf("create baas key: %d %v", code, keyResp)
	}
	rawKeyA := keyResp["raw_key"].(string)
	keyObjA := keyResp["key"].(map[string]any)
	keyIDA := keyObjA["id"].(string)

	// 2a. Absent token -> 401
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+prjA+"/releases", nil, nil); stCode != http.StatusUnauthorized {
		t.Fatalf("absent token expected 401, got %d", stCode)
	}
	// 2b. Malformed token -> 401
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+prjA+"/releases", map[string]string{"Authorization": "Bearer not.a.valid.jwt"}, nil); stCode != http.StatusUnauthorized {
		t.Fatalf("malformed token expected 401, got %d", stCode)
	}
	// 2c. Wrong-scope anon key used as operator Bearer token -> 401
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+prjA+"/releases", map[string]string{"Authorization": "Bearer " + rawKeyA, "apikey": rawKeyA}, nil); stCode != http.StatusUnauthorized && stCode != http.StatusForbidden {
		t.Fatalf("anon key on operator route expected 401/403, got %d", stCode)
	}
	// 2d. Expired end-user JWT -> 401
	uidA, tokA := u29SignUpEndUser(t, srv, prjA, rawKeyA, fmt.Sprintf("u34-user-%d@popapp.tz", time.Now().UnixNano()))
	expiredTok := u34MintExpiredEndUserJWT("upgrade29-pg-secret", prjA, uidA, "expired@popapp.tz")
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/auth/user", map[string]string{"apikey": rawKeyA, "Authorization": "Bearer " + expiredTok}, nil); stCode != http.StatusUnauthorized {
		t.Fatalf("expired end-user JWT expected 401, got %d", stCode)
	}

	// 2e. Rotated API key grace window -> succeeds before expiry, 401 after expiry
	code, rotResp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys/%s/rotate", orgA, prjA, keyIDA), hdrA, map[string]any{
		"grace_period_seconds": 3600,
	})
	if code != http.StatusCreated {
		t.Fatalf("rotate key: %d %v", code, rotResp)
	}
	newRawKeyA := rotResp["raw_key"].(string)
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/auth/user", map[string]string{"apikey": rawKeyA, "Authorization": "Bearer " + tokA}, nil); stCode != http.StatusOK {
		t.Fatalf("old key during grace window expected 200, got %d", stCode)
	}
	if err := st.SetProjectAPIKeyExpiry(ctx, prjA, keyIDA, time.Now().UTC().Add(-2*time.Minute)); err != nil {
		t.Fatalf("SetProjectAPIKeyExpiry: %v", err)
	}
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/auth/user", map[string]string{"apikey": rawKeyA, "Authorization": "Bearer " + tokA}, nil); stCode != http.StatusUnauthorized {
		t.Fatalf("expired rotated key expected 401, got %d", stCode)
	}
	if stCode, _ := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/auth/user", map[string]string{"apikey": newRawKeyA, "Authorization": "Bearer " + tokA}, nil); stCode != http.StatusOK {
		t.Fatalf("new rotated key expected 200, got %d", stCode)
	}

	// 2f. End-user logout -> instant revocation across /auth/user, /rest/{table}, and /realtime/stream
	if stCode, _ := u29Req(t, srv, http.MethodPost, "/api/v1/baas/"+prjA+"/auth/logout", map[string]string{"apikey": newRawKeyA, "Authorization": "Bearer " + tokA}, nil); stCode != http.StatusOK {
		t.Fatalf("logout expected 200, got %d", stCode)
	}
	for _, ep := range []string{
		"/api/v1/baas/" + prjA + "/auth/user",
		"/api/v1/baas/" + prjA + "/rest/nonexistent_table",
		"/api/v1/baas/" + prjA + "/realtime/stream",
	} {
		stCode, body := u29Req(t, srv, http.MethodGet, ep, map[string]string{"apikey": newRawKeyA, "Authorization": "Bearer " + tokA}, nil)
		if stCode != http.StatusUnauthorized {
			t.Fatalf("revoked JWT on %s expected 401, got %d (%v)", ep, stCode, body)
		}
	}
	stepDurations = append(stepDurations, time.Since(t2Start).Milliseconds())

	// =========================================================================
	// TEST 3: Full Control-Plane Cross-Org Resource-ID Ownership Matrix
	// =========================================================================
	t3Start := time.Now()
	// Create Org A resources first so Org B targets real resource IDs
	_, relA := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjA+"/releases", hdrA, map[string]any{
		"environment": "production", "artifact_digest": fmt.Sprintf("%064x", sha256.Sum256([]byte("u34-rel-a"))), "commit_sha": "abc1234", "framework_adapter": "nextjs-edge", "runtime_compat_date": "2026-12-26",
	})
	relAID, _ := relA["id"].(string)
	if relAID == "" {
		if r, ok := relA["release"].(map[string]any); ok {
			relAID, _ = r["id"].(string)
		}
	}
	_, migA := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjA+"/migrations", hdrA, map[string]any{
		"source_mode": "popdeploy_hosting_existing_supabase", "existing_supabase_url": "https://org-a.supabase.co",
		"source_tables": []map[string]any{{"name": "profiles", "row_count": 100, "has_rls": true}},
	})
	migAID := ""
	if r, ok := migA["run"].(map[string]any); ok {
		migAID, _ = r["id"].(string)
	}

	type crossOrgCheck struct {
		name   string
		method string
		path   string
		body   any
	}
	checks := []crossOrgCheck{
		{"list_releases", http.MethodGet, "/api/v1/projects/" + prjA + "/releases", nil},
		{"create_release", http.MethodPost, "/api/v1/projects/" + prjA + "/releases", map[string]any{"environment": "production", "artifact_digest": strings.Repeat("a", 64)}},
		{"rollback_release", http.MethodPost, "/api/v1/projects/" + prjA + "/releases/" + relAID + "/rollback", map[string]any{"target_release_id": relAID}},
		{"list_operations", http.MethodGet, "/api/v1/projects/" + prjA + "/operations", nil},
		{"create_operation", http.MethodPost, "/api/v1/projects/" + prjA + "/operations", map[string]any{"operation_type": "provision", "resource_key": "r1"}},
		{"list_migrations", http.MethodGet, "/api/v1/projects/" + prjA + "/migrations", nil},
		{"export_exit_bundle", http.MethodGet, "/api/v1/projects/" + prjA + "/migrations/" + migAID + "/export", nil},
		{"get_budget", http.MethodGet, "/api/v1/projects/" + prjA + "/budget", nil},
		{"put_budget", http.MethodPut, "/api/v1/projects/" + prjA + "/budget", map[string]any{"monthly_limit_cents": 1, "enforcement_mode": "block_paid_overages"}},
		{"list_evidence", http.MethodGet, "/api/v1/projects/" + prjA + "/evidence", nil},
		{"run_pilot_evidence", http.MethodPost, "/api/v1/projects/" + prjA + "/evidence/run-pilot", nil},
		{"list_baas_keys", http.MethodGet, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys", orgA, prjA), nil},
		{"rotate_baas_key", http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys/%s/rotate", orgA, prjA, keyIDA), map[string]any{"grace_period_seconds": 0}},
	}
	for _, chk := range checks {
		stCode, body := u29Req(t, srv, chk.method, chk.path, hdrB, chk.body)
		if stCode != http.StatusForbidden && stCode != http.StatusNotFound {
			t.Fatalf("cross-org %s (%s %s) MUST be 403/404, got %d: %v (orgB=%s)", chk.name, chk.method, chk.path, stCode, body, orgB)
		}
		rawBody, _ := json.Marshal(body)
		if strings.Contains(string(rawBody), rawKeyA) || strings.Contains(string(rawBody), newRawKeyA) {
			t.Fatalf("cross-org error payload leaked secret for %s", chk.name)
		}
	}
	stepDurations = append(stepDurations, time.Since(t3Start).Milliseconds())

	// =========================================================================
	// TEST 4: Idempotent Failure-Path Safety (Concurrent Duplicate Keys & Lock Contention)
	// =========================================================================
	t4Start := time.Now()
	idemKey := fmt.Sprintf("u34-idem-%d", time.Now().UnixNano())
	resKey := fmt.Sprintf("d1:u34-db-%d", time.Now().UnixNano())

	var opIDs sync.Map
	var opErrs atomic.Int64
	var opWg sync.WaitGroup
	for i := 0; i < 8; i++ {
		opWg.Add(1)
		go func() {
			defer opWg.Done()
			hdr := map[string]string{
				"Authorization":   "Bearer " + devA,
				"Idempotency-Key": idemKey,
			}
			stCode, resp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjA+"/operations", hdr, map[string]any{
				"operation_type": "provision_database",
				"resource_key":   resKey,
				"checkpoint":     map[string]any{"region": "ea-dar"},
			})
			if stCode != http.StatusOK && stCode != http.StatusCreated && stCode != http.StatusConflict {
				opErrs.Add(1)
				return
			}
			if op, ok := resp["operation"].(map[string]any); ok {
				if id, ok := op["id"].(string); ok && id != "" {
					opIDs.Store(id, true)
				}
			} else if id, ok := resp["id"].(string); ok && id != "" {
				opIDs.Store(id, true)
			}
		}()
	}
	opWg.Wait()
	if opErrs.Load() != 0 {
		t.Fatalf("unexpected non-idempotent error status on concurrent duplicate Idempotency-Key: %d", opErrs.Load())
	}
	uniqueOps := 0
	opIDs.Range(func(_, _ any) bool {
		uniqueOps++
		return true
	})
	if uniqueOps != 1 {
		t.Fatalf("expected exactly 1 unique operation ID for 8 concurrent duplicate Idempotency-Key requests, got %d", uniqueOps)
	}
	// Different Idempotency-Key targeting the SAME leased resource_key MUST return 409 resource_locked
	lockCode, lockResp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjA+"/operations", map[string]string{
		"Authorization":   "Bearer " + devA,
		"Idempotency-Key": idemKey + "-conflict",
	}, map[string]any{
		"operation_type": "provision_database",
		"resource_key":   resKey,
		"lease_owner":    "other-worker",
	})
	if lockCode != http.StatusConflict {
		t.Fatalf("conflicting resource_key expected 409 resource_locked, got %d: %v", lockCode, lockResp)
	}
	stepDurations = append(stepDurations, time.Since(t4Start).Milliseconds())

	totalMs := time.Since(suiteStart).Milliseconds()
	t.Logf("[UPGRADE34_SECURITY_METRIC] total_ms=%d rls_ops=%d workers=%d cross_org_checks=%d unique_idem_ops=%d step_ms=%v",
		totalMs, completedOps.Load(), workers, len(checks), uniqueOps, stepDurations)
}
