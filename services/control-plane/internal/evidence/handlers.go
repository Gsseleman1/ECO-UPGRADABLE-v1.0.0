package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store   store.Store
	Service *Service
}

func (h *Handler) svc() *Service {
	if h.Service == nil {
		h.Service = &Service{Store: h.Store}
	}
	return h.Service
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

func (h *Handler) GetPlatformEvidence(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	res, err := h.svc().PlatformEvidence(r.Context())
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "evidence_fetch_failed", err.Error(), nil)
		return
	}
	payload, err := json.Marshal(res)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "evidence_encode_failed", err.Error(), nil)
		return
	}
	sum := sha256.Sum256(payload)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=30")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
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
	httputil.WriteJSON(w, http.StatusCreated, run)
}
