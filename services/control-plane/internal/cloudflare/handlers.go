package cloudflare

import (
	"net/http"

	"github.com/eco-upgradable/control-plane/internal/httputil"
)

type Handler struct {
	Service *Service
}

func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, h.Service.Status())
}

func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	res := h.Service.Verify(r.Context())
	httputil.WriteJSON(w, http.StatusOK, res)
}
