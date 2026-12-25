package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade22_PostgresAIGatewayAndVectorsEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	cfg := config.Config{
		JWTSecret:             "upgrade22-pg-secret",
		EncryptionKey:         "0123456789abcdef0123456789abcdef",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{}))
	defer srv.Close()

	email := fmt.Sprintf("u22-%d@popdeploy.dev", time.Now().UnixNano())
	token, orgID := doAuthSignup(t, srv.URL, email, "StrongPass!22", "U22 Tester")
	projectID := doCreateProject(t, srv.URL, token, orgID, "AI Gateway App", fmt.Sprintf("ai-app-%d", time.Now().UnixNano()))

	authedReq := func(method, path string, body any) *http.Response {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. Update AI Gateway config
	cResp := authedReq(http.MethodPut, "/api/v1/projects/"+projectID+"/ai/config", map[string]any{
		"default_provider":   "xai",
		"default_model":      "grok-3-mini",
		"fallback_providers": []string{"openai", "anthropic"},
		"cache_enabled":      true,
		"cache_ttl_seconds":  1800,
		"monthly_budget_usd": 50.0,
		"rate_limit_rpm":     120,
	})
	cResp.Body.Close()
	if cResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT ai/config status=%d", cResp.StatusCode)
	}

	// 2. Call OpenAI-compatible chat completions twice -> MISS then HIT
	promptBody := map[string]any{
		"model":       "grok-3-mini",
		"temperature": 0.2,
		"messages":    []map[string]string{{"role": "user", "content": "Summarize PopDeploy AI Edge Gateway."}},
	}
	r1 := authedReq(http.MethodPost, "/api/v1/ai/"+projectID+"/v1/chat/completions", promptBody)
	r1.Body.Close()
	if r1.StatusCode != http.StatusOK || r1.Header.Get("X-PopDeploy-Cache") != "MISS" {
		t.Fatalf("1st completion status=%d cache=%q", r1.StatusCode, r1.Header.Get("X-PopDeploy-Cache"))
	}
	r2 := authedReq(http.MethodPost, "/api/v1/ai/"+projectID+"/v1/chat/completions", promptBody)
	r2.Body.Close()
	if r2.StatusCode != http.StatusOK || r2.Header.Get("X-PopDeploy-Cache") != "HIT" {
		t.Fatalf("2nd completion status=%d cache=%q", r2.StatusCode, r2.Header.Get("X-PopDeploy-Cache"))
	}

	// 3. Check persisted telemetry stats
	sResp := authedReq(http.MethodGet, "/api/v1/projects/"+projectID+"/ai/stats?range=24h", nil)
	var sOut struct {
		Stats domain.AIGatewayStats `json:"stats"`
	}
	_ = json.NewDecoder(sResp.Body).Decode(&sOut)
	sResp.Body.Close()
	if sOut.Stats.TotalRequests < 2 || sOut.Stats.CacheHits < 1 {
		t.Fatalf("unexpected persisted stats: %+v", sOut.Stats)
	}

	// 4. pgvector Studio: create collection, upsert docs, cosine search
	colResp := authedReq(http.MethodPost, "/api/v1/projects/"+projectID+"/ai/vectors/collections", map[string]any{
		"name":            "product-docs",
		"dimensions":      64,
		"distance_metric": "cosine",
	})
	var colOut struct {
		Collection domain.AIVectorCollection `json:"collection"`
	}
	_ = json.NewDecoder(colResp.Body).Decode(&colOut)
	colResp.Body.Close()
	if colResp.StatusCode != http.StatusCreated || colOut.Collection.ID == "" {
		t.Fatalf("create collection failed: %d", colResp.StatusCode)
	}

	u1 := authedReq(http.MethodPost, "/api/v1/projects/"+projectID+"/ai/vectors/collections/"+colOut.Collection.ID+"/upsert", map[string]any{
		"external_id": "vec-1",
		"content":     "PopDeploy pgvector Studio indexes dense embeddings with HNSW on Neon Postgres.",
		"metadata":    map[string]any{"section": "vectors"},
	})
	u1.Body.Close()
	if u1.StatusCode != http.StatusCreated {
		t.Fatalf("upsert failed: %d", u1.StatusCode)
	}

	sr := authedReq(http.MethodPost, "/api/v1/projects/"+projectID+"/ai/vectors/collections/"+colOut.Collection.ID+"/search", map[string]any{
		"query": "Neon Postgres HNSW embeddings",
		"top_k": 3,
	})
	var srOut struct {
		Matches     []domain.AIVectorSearchMatch `json:"matches"`
		PgVectorSQL string                       `json:"pgvector_sql"`
	}
	_ = json.NewDecoder(sr.Body).Decode(&srOut)
	sr.Body.Close()
	if sr.StatusCode != http.StatusOK || len(srOut.Matches) != 1 || !strings.Contains(srOut.PgVectorSQL, "CREATE EXTENSION IF NOT EXISTS vector") {
		t.Fatalf("search failed: status=%d matches=%d", sr.StatusCode, len(srOut.Matches))
	}
}
