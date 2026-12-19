package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestBatch6KeyRotationRevealRateLimitAndAudit(t *testing.T) {
	st := store.NewMemoryStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	base := config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}, RevealRateLimit: 5}

	// Phase 1: values written with the single legacy key (env-v1).
	oldRing, err := envvars.NewKeyRingFromEnv("", "batch6-old-key")
	if err != nil {
		t.Fatal(err)
	}
	h1 := server.New(base, st, logger, server.Deps{Cipher: oldRing})
	owner := loginAs(t, h1, "gidion@acmecloud.dev")
	viewer := loginAs(t, h1, "auditor@acmecloud.dev")

	ids := map[string]string{}
	for _, kv := range [][2]string{{"ROT_A", "alpha-secret"}, {"ROT_B", "bravo-secret"}} {
		rec, body := doJSON(t, h1, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", owner, map[string]any{"key": kv[0], "value": kv[1], "is_secret": true})
		if rec.Code != http.StatusCreated || body["key_version"] != "env-v1" {
			t.Fatalf("create %s: %d %v", kv[0], rec.Code, body)
		}
		ids[kv[0]], _ = body["id"].(string)
	}

	// Phase 2: new primary key v2 added in front of env-v1.
	newRing, err := envvars.NewKeyRingFromEnv("v2:batch6-new-key,env-v1:batch6-old-key", "")
	if err != nil {
		t.Fatal(err)
	}
	h2 := server.New(base, st, logger, server.Deps{Cipher: newRing})

	// Old values remain readable after adding the new primary.
	rec, rev := doJSON(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+ids["ROT_A"]+"/reveal", owner, nil)
	if rec.Code != http.StatusOK || rev["value"] != "alpha-secret" {
		t.Fatalf("reveal old value with new ring: %d %v", rec.Code, rev)
	}

	rec, status := doJSON(t, h2, http.MethodGet, "/api/v1/projects/prj_edge_01/env-vars/key-status", owner, nil)
	if rec.Code != http.StatusOK || status["primary_key_version"] != "v2" {
		t.Fatalf("key-status: %d %v", rec.Code, status)
	}
	counts := status["counts_by_key_version"].(map[string]any)
	if counts["env-v1"].(float64) != 2 || status["pending_rotation"].(float64) != 2 {
		t.Fatalf("key-status counts: %v", status)
	}
	rec, _ = doJSON(t, h2, http.MethodGet, "/api/v1/projects/prj_edge_01/env-vars/key-status", viewer, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer key-status should be 403, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/rotate", viewer, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer rotate should be 403, got %d", rec.Code)
	}

	rec, rot := doJSON(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/rotate", owner, nil)
	if rec.Code != http.StatusOK || rot["rotated_count"].(float64) != 2 || rot["already_current_count"].(float64) != 0 || rot["primary_key_version"] != "v2" {
		t.Fatalf("rotate: %d %v", rec.Code, rot)
	}
	rec, rot = doJSON(t, h2, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/rotate", owner, nil)
	if rec.Code != http.StatusOK || rot["rotated_count"].(float64) != 0 || rot["already_current_count"].(float64) != 2 {
		t.Fatalf("second rotate should be idempotent: %d %v", rec.Code, rot)
	}

	// Phase 3: a ring with only v2 can still read rotated values.
	onlyV2, _ := envvars.NewKeyRingFromEnv("v2:batch6-new-key", "")
	h3 := server.New(base, st, logger, server.Deps{Cipher: onlyV2})
	rec, rev = doJSON(t, h3, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+ids["ROT_B"]+"/reveal", owner, nil)
	if rec.Code != http.StatusOK || rev["value"] != "bravo-secret" || rev["key_version"] != "v2" {
		t.Fatalf("reveal rotated value: %d %v", rec.Code, rev)
	}

	// Rate limit: owner already used 1 reveal on h2... use a fresh user window via h3.
	limited := 0
	allowed := 0
	for i := 0; i < 7; i++ {
		rec, body := doJSON(t, h3, http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+ids["ROT_A"]+"/reveal", owner, nil)
		switch rec.Code {
		case http.StatusOK:
			allowed++
		case http.StatusTooManyRequests:
			limited++
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("429 missing Retry-After header")
			}
			errObj, _ := body["error"].(map[string]any)
			if errObj == nil || errObj["code"] != "rate_limit_exceeded" {
				t.Fatalf("429 error code: %s", rec.Body.String())
			}
		default:
			t.Fatalf("unexpected reveal status %d: %s", rec.Code, rec.Body.String())
		}
	}
	if allowed != 4 || limited != 3 {
		t.Fatalf("expected 4 allowed + 3 limited reveals (one reveal already used on this limiter), got %d/%d", allowed, limited)
	}

	rec, audit := doJSON(t, h3, http.MethodGet, "/api/v1/projects/prj_edge_01/audit-logs?action=env_var.*&limit=200", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit: %d", rec.Code)
	}
	acts := map[string]int{}
	raw, _ := json.Marshal(audit["audit_logs"])
	for _, l := range audit["audit_logs"].([]any) {
		acts[l.(map[string]any)["action"].(string)]++
	}
	if acts["env_var.keys_rotated"] != 2 || acts["env_var.reveal_denied"] < 2 || acts["env_var.revealed"] < 6 {
		t.Fatalf("audit actions missing: %v\n%s", acts, raw)
	}

	rec, usage := doJSON(t, h3, http.MethodGet, "/api/v1/projects/prj_edge_01/usage?meter=env.keys_rotated", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage: %d", rec.Code)
	}
	if evs := usage["recent_events"].([]any); len(evs) != 2 {
		t.Fatalf("expected 2 env.keys_rotated usage events, got %d", len(evs))
	}
	rec, usage = doJSON(t, h3, http.MethodGet, "/api/v1/projects/prj_edge_01/usage?meter=env.secret_revealed&limit=3", owner, nil)
	if rec.Code != http.StatusOK || len(usage["recent_events"].([]any)) != 3 {
		t.Fatalf("usage meter/limit filter: %d %v", rec.Code, usage["recent_events"])
	}
}
