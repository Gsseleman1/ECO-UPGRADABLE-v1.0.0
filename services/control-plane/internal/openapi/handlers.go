package openapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

type Handler struct {
	ServerURL string
}

func setPublicCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, If-None-Match")
}

func (h *Handler) Preflight(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) OpenAPIJSON(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	spec := BuildSpec(h.ServerURL)
	payload, err := json.Marshal(spec)
	if err != nil {
		http.Error(w, "failed to encode openapi spec", http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(payload)
	etag := `"popdeploy-openapi-` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("ETag", etag)
	if match := strings.TrimSpace(r.Header.Get("If-None-Match")); match != "" && (match == etag || match == "W/"+etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (h *Handler) CompatibilityMatrix(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	payload, err := json.Marshal(BuildCompatibilityMatrix())
	if err != nil {
		http.Error(w, "failed to encode compatibility matrix", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}
