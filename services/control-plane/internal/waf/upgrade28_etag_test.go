package waf

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade28_WafManifestETagStableAcrossTTLRefresh(t *testing.T) {
	st := store.NewMemoryStore()
	h := &Handler{Store: st}

	_, err := st.UpsertWafPolicy(context.Background(), domain.WafPolicy{
		ProjectID:              "prj_waf_etag_u28",
		Enabled:                true,
		Mode:                   "enforce",
		RateLimitRequests:      100,
		RateLimitWindowSeconds: 60,
		BlockKnownBots:         true,
	})
	if err != nil {
		t.Fatalf("upsert policy: %v", err)
	}

	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/waf/prj_waf_etag_u28/manifest.json", nil)
	req1.SetPathValue("projectId", "prj_waf_etag_u28")
	rec1 := httptest.NewRecorder()
	h.PublicManifestJSON(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec1.Code)
	}
	etag1 := rec1.Header().Get("ETag")
	if etag1 == "" {
		t.Fatalf("expected non-empty ETag")
	}

	// Simulate 15s TTL expiration without changing policy/rules.
	h.manifests.invalidate("prj_waf_etag_u28")

	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/waf/prj_waf_etag_u28/manifest.json", nil)
	req2.SetPathValue("projectId", "prj_waf_etag_u28")
	req2.Header.Set("If-None-Match", etag1)
	rec2 := httptest.NewRecorder()
	h.PublicManifestJSON(rec2, req2)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified after cache refresh with unchanged policy, got %d (etag1=%s etag2=%s)", rec2.Code, etag1, rec2.Header().Get("ETag"))
	}
	if rec2.Header().Get("ETag") != etag1 {
		t.Fatalf("expected identical ETag across TTL refresh, got %s vs %s", rec2.Header().Get("ETag"), etag1)
	}
}
