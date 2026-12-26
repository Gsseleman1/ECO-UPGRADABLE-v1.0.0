package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type cachedEvidencePayload struct {
	payload []byte
	etag    string
}

type Handler struct {
	Store   store.Store
	Service *Service

	cacheOnce sync.Once
	cache     *observability.TTLCache[cachedEvidencePayload]
}

func (h *Handler) ensureCache() {
	h.cacheOnce.Do(func() {
		h.cache = observability.NewSWRCache[cachedEvidencePayload](15*time.Second, 90*time.Second)
	})
}

func (h *Handler) svc() *Service {
	if h.Service != nil {
		return h.Service
	}
	return &Service{Store: h.Store}
}

func setPublicCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, If-None-Match")
}

func (h *Handler) PublicPreflight(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) loadPlatformEvidence(ctx context.Context) (cachedEvidencePayload, error) {
	res, err := h.svc().PlatformEvidence(ctx)
	if err != nil {
		return cachedEvidencePayload{}, err
	}
	payload, err := json.Marshal(res)
	if err != nil {
		return cachedEvidencePayload{}, err
	}
	sum := sha256.Sum256(payload)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	return cachedEvidencePayload{payload: payload, etag: etag}, nil
}

func (h *Handler) GetPlatformEvidence(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	h.ensureCache()

	cached, hit, err := h.cache.GetOrLoad(r.Context(), "platform_evidence", func(ctx context.Context) (cachedEvidencePayload, error) {
		return h.loadPlatformEvidence(ctx)
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "evidence_fetch_failed", err.Error(), nil)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=5, stale-while-revalidate=10")
	if hit {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	w.Header().Set("ETag", cached.etag)
	if r.Header.Get("If-None-Match") == cached.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(cached.payload)
}

func (h *Handler) ListProjectEvidence(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	limit := 30
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	runs, err := h.svc().ListProjectEvidence(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "list_evidence_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID,
		"runs":       runs,
	})
}

func (h *Handler) RunProjectPilot(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	executedBy := actor.Email
	if executedBy == "" {
		executedBy = actor.ID
	}
	run, err := h.svc().RunLivePilot(r.Context(), project.OrgID, project.ID, executedBy)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "pilot_run_failed", err.Error(), nil)
		return
	}
	h.ensureCache()
	h.cache.InvalidateAll()
	httputil.WriteJSON(w, http.StatusCreated, run)
}
