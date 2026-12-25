package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func setupTestEnv(t *testing.T) (*Handler, *store.MemoryStore, string, string, string) {
	t.Helper()
	st := store.NewMemoryStore()
	ctx := context.Background()
	user, err := st.FindOrCreateUser(ctx, "ai@popdeploy.dev", "AI Dev")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	org, err := st.CreateOrg(ctx, domain.Organization{ID: "org_ai_1", Name: "AI Org", Slug: "ai-org"}, user.ID)
	if err != nil {
		t.Fatalf("CreateOrg: %v", err)
	}
	proj, err := st.CreateProject(ctx, domain.Project{ID: "proj_ai_1", OrgID: org.ID, Name: "AI App", Slug: "ai-app"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	rawKey := "sk_live_test_gateway_key_123456"
	_, err = st.CreateProjectAPIKey(ctx, domain.ProjectAPIKey{
		ID:        "key_ai_1",
		ProjectID: proj.ID,
		Name:      "service",
		Role:      "service_role",
		KeyPrefix: "sk_live_test",
		KeyHash:   hashKey(rawKey),
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateProjectAPIKey: %v", err)
	}
	signer := identity.NewTokenSigner("test-secret-u22", time.Hour)
	jwtTok, err := signer.Sign(user.ID, user.Email, user.Name)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	ring, err := envvars.NewKeyRingFromEnv("", "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	h := &Handler{
		Store:  st,
		Cache:  NewSemanticCache(""),
		Cipher: ring,
		Tokens: signer,
	}
	return h, st, proj.ID, rawKey, jwtTok
}

func TestAIGateway_SemanticCacheHitMissAndStats(t *testing.T) {
	h, _, projectID, rawKey, _ := setupTestEnv(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/ai/{projectId}/v1/chat/completions", h.ChatCompletions)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/ai/stats", h.GetStats)

	body := `{"model":"grok-3-mini","temperature":0.2,"messages":[{"role":"user","content":"Explain PopDeploy semantic caching in one sentence."}]}`

	// 1st call: Cache MISS
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/ai/"+projectID+"/v1/chat/completions", strings.NewReader(body))
	req1.Header.Set("Authorization", "Bearer "+rawKey)
	rec1 := httptest.NewRecorder()
	mux.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("1st call status=%d body=%s", rec1.Code, rec1.Body.String())
	}
	if rec1.Header().Get("X-PopDeploy-Cache") != "MISS" {
		t.Fatalf("expected X-PopDeploy-Cache=MISS, got %q", rec1.Header().Get("X-PopDeploy-Cache"))
	}

	// 2nd identical call: Cache HIT at $0.00
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/ai/"+projectID+"/v1/chat/completions", strings.NewReader(body))
	req2.Header.Set("apikey", rawKey)
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("2nd call status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get("X-PopDeploy-Cache") != "HIT" {
		t.Fatalf("expected X-PopDeploy-Cache=HIT, got %q", rec2.Header().Get("X-PopDeploy-Cache"))
	}
	if rec2.Header().Get("X-PopDeploy-Cost-USD") != "0.000000" {
		t.Fatalf("expected $0 cost on HIT, got %q", rec2.Header().Get("X-PopDeploy-Cost-USD"))
	}

	// Verify stats report 2 requests, 1 hit, 50% hit rate, savings > 0
	sReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID+"/ai/stats?range=24h", nil)
	sRec := httptest.NewRecorder()
	mux.ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusOK {
		t.Fatalf("stats status=%d", sRec.Code)
	}
	var out struct {
		Stats domain.AIGatewayStats `json:"stats"`
	}
	if err := json.Unmarshal(sRec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if out.Stats.TotalRequests != 2 || out.Stats.CacheHits != 1 || out.Stats.CacheHitRatePct != 50 {
		t.Fatalf("unexpected stats: %+v", out.Stats)
	}
	if out.Stats.EstimatedSavingsUSD <= 0 {
		t.Fatalf("expected positive estimated savings, got %f", out.Stats.EstimatedSavingsUSD)
	}
}

func TestAIGateway_ProviderFallbackAndBudgetCap(t *testing.T) {
	h, st, projectID, _, jwtTok := setupTestEnv(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/ai/{projectId}/v1/chat/completions", h.ChatCompletions)
	mux.HandleFunc("PUT /api/v1/projects/{projectId}/ai/config", h.UpdateConfig)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/ai/config", h.GetConfig)

	// Update config with encrypted key + tight budget
	cfgBody := `{"default_provider":"xai","fallback_providers":["openai","anthropic"],"monthly_budget_usd":0.00002,"provider_keys":{"xai":"xai-secret-live-9988"}}`
	uReq := httptest.NewRequest(http.MethodPut, "/api/v1/projects/"+projectID+"/ai/config", strings.NewReader(cfgBody))
	uRec := httptest.NewRecorder()
	mux.ServeHTTP(uRec, uReq)
	if uRec.Code != http.StatusOK {
		t.Fatalf("PUT config status=%d body=%s", uRec.Code, uRec.Body.String())
	}
	if strings.Contains(uRec.Body.String(), "xai-secret-live-9988") {
		t.Fatalf("raw provider key leaked in response!")
	}
	if !strings.Contains(uRec.Body.String(), "9988") {
		t.Fatalf("expected masked key suffix in response: %s", uRec.Body.String())
	}

	// Simulate primary provider failure -> automatic fallback to openai (using JWT auth)
	fbBody := `{"messages":[{"role":"user","content":"Fallback test prompt"}],"bypass_cache":true}`
	fbReq := httptest.NewRequest(http.MethodPost, "/api/v1/ai/"+projectID+"/v1/chat/completions", strings.NewReader(fbBody))
	fbReq.Header.Set("Authorization", "Bearer "+jwtTok)
	fbReq.Header.Set("x-popdeploy-simulate-fail", "xai")
	fbRec := httptest.NewRecorder()
	mux.ServeHTTP(fbRec, fbReq)
	if fbRec.Code != http.StatusOK {
		t.Fatalf("fallback call status=%d body=%s", fbRec.Code, fbRec.Body.String())
	}
	if fbRec.Header().Get("X-PopDeploy-Provider") != "openai" || fbRec.Header().Get("X-PopDeploy-Fallback") != "true" {
		t.Fatalf("expected fallback to openai, got provider=%q fallback=%q",
			fbRec.Header().Get("X-PopDeploy-Provider"), fbRec.Header().Get("X-PopDeploy-Fallback"))
	}

	// Seed spend above budget cap -> next uncached call returns 429 budget_exceeded
	_, _ = st.InsertAIGatewayRequest(context.Background(), domain.AIGatewayRequest{
		ProjectID: projectID, Provider: "openai", Model: "gpt-4o-mini", CostUSD: 0.05, StatusCode: 200,
	})
	capBody := `{"messages":[{"role":"user","content":"Over budget prompt"}],"bypass_cache":true}`
	capReq := httptest.NewRequest(http.MethodPost, "/api/v1/ai/"+projectID+"/v1/chat/completions", strings.NewReader(capBody))
	capReq.Header.Set("Authorization", "Bearer "+jwtTok)
	capRec := httptest.NewRecorder()
	mux.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusTooManyRequests || !strings.Contains(capRec.Body.String(), "budget_exceeded") {
		t.Fatalf("expected 429 budget_exceeded, got %d body=%s", capRec.Code, capRec.Body.String())
	}
}

func TestPgVectorStudio_CreateUpsertAndCosineSearch(t *testing.T) {
	h, _, projectID, _, _ := setupTestEnv(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/projects/{projectId}/ai/vectors/collections", h.CreateCollection)
	mux.HandleFunc("GET /api/v1/projects/{projectId}/ai/vectors/collections", h.ListCollections)
	mux.HandleFunc("POST /api/v1/projects/{projectId}/ai/vectors/collections/{collectionId}/upsert", h.UpsertDocument)
	mux.HandleFunc("POST /api/v1/projects/{projectId}/ai/vectors/collections/{collectionId}/search", h.SearchDocuments)
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/ai/vectors/collections/{collectionId}", h.DeleteCollection)

	// 1. Create collection
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+projectID+"/ai/vectors/collections",
		strings.NewReader(`{"name":"docs-kb","dimensions":64,"distance_metric":"cosine"}`))
	cRec := httptest.NewRecorder()
	mux.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusCreated {
		t.Fatalf("CreateCollection status=%d body=%s", cRec.Code, cRec.Body.String())
	}
	var cOut struct {
		Collection  domain.AIVectorCollection `json:"collection"`
		PgVectorSQL string                    `json:"pgvector_sql"`
	}
	_ = json.Unmarshal(cRec.Body.Bytes(), &cOut)
	if cOut.Collection.ID == "" || !strings.Contains(cOut.PgVectorSQL, "CREATE EXTENSION IF NOT EXISTS vector") {
		t.Fatalf("unexpected create response: %+v", cOut)
	}

	// 2. Upsert 3 docs
	docs := []map[string]any{
		{"external_id": "d1", "content": "PopDeploy Edge CDN deploys static and SPA assets to Cloudflare R2 with atomic rollbacks.", "metadata": map[string]any{"topic": "edge"}},
		{"external_id": "d2", "content": "Neon Postgres branching isolates pull request database schemas automatically.", "metadata": map[string]any{"topic": "database"}},
		{"external_id": "d3", "content": "Semantic prompt caching in Redis reduces LLM token spend and latency.", "metadata": map[string]any{"topic": "ai"}},
	}
	for _, d := range docs {
		b, _ := json.Marshal(d)
		uReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+projectID+"/ai/vectors/collections/"+cOut.Collection.ID+"/upsert", bytes.NewReader(b))
		uRec := httptest.NewRecorder()
		mux.ServeHTTP(uRec, uReq)
		if uRec.Code != http.StatusCreated {
			t.Fatalf("Upsert status=%d body=%s", uRec.Code, uRec.Body.String())
		}
	}

	// 3. Cosine search for Redis LLM caching should rank d3 #1
	sReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+projectID+"/ai/vectors/collections/"+cOut.Collection.ID+"/search",
		strings.NewReader(`{"query":"Redis semantic prompt caching LLM latency","top_k":3}`))
	sRec := httptest.NewRecorder()
	mux.ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusOK {
		t.Fatalf("Search status=%d body=%s", sRec.Code, sRec.Body.String())
	}
	var sOut struct {
		Matches     []domain.AIVectorSearchMatch `json:"matches"`
		PgVectorSQL string                       `json:"pgvector_sql"`
	}
	_ = json.Unmarshal(sRec.Body.Bytes(), &sOut)
	if len(sOut.Matches) != 3 || sOut.Matches[0].ExternalID != "d3" {
		t.Fatalf("expected d3 as top match, got %+v", sOut.Matches)
	}
	if !strings.Contains(sOut.PgVectorSQL, "ORDER BY embedding <=> $1::vector") {
		t.Fatalf("expected cosine operator in pgvector SQL: %s", sOut.PgVectorSQL)
	}

	// 4. Delete collection
	dReq := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/"+projectID+"/ai/vectors/collections/"+cOut.Collection.ID, nil)
	dRec := httptest.NewRecorder()
	mux.ServeHTTP(dRec, dReq)
	if dRec.Code != http.StatusOK {
		t.Fatalf("Delete status=%d", dRec.Code)
	}
}
