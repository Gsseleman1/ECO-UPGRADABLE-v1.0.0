package flags

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var flagKeyRegex = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{1,62}$")

// Handler serves Edge Feature Flags, A/B Experiments & Instant Kill Switch endpoints.
type Handler struct {
	Store store.Store
	Obs   *observability.Hub
	Salt  string

	// manifests is the Upgrade 27 15s write-invalidated cache for ManifestJSON (lazy-initialized).
	manifests manifestSnapshotCache
}

// manifestCacheTTL is the Upgrade 27 in-memory TTL for public Edge manifest snapshots.
const manifestCacheTTL = 15 * time.Second

// manifestCacheMaxEntries bounds the per-isolate manifest cache.
const manifestCacheMaxEntries = 10000

type manifestCacheEntry struct {
	body      []byte
	etag      string
	expiresAt time.Time
}

// manifestSnapshotCache is a thread-safe, lazily-initialized TTL cache keyed by projectID.
// The zero value is ready to use, so &Handler{...} literals keep working unchanged.
type manifestSnapshotCache struct {
	mu      sync.RWMutex
	entries map[string]manifestCacheEntry
	gens    map[string]uint64
}

func (c *manifestSnapshotCache) get(projectID string) (manifestCacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.entries == nil {
		return manifestCacheEntry{}, false
	}
	e, ok := c.entries[projectID]
	if !ok || !time.Now().Before(e.expiresAt) {
		return manifestCacheEntry{}, false
	}
	return e, true
}

// generation returns the current invalidation generation for projectID; callers capture it
// before loading from the store so a concurrent write cannot be overwritten by a stale fill.
func (c *manifestSnapshotCache) generation(projectID string) uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.gens == nil {
		return 0
	}
	return c.gens[projectID]
}

func (c *manifestSnapshotCache) put(projectID string, gen uint64, body []byte, etag string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]manifestCacheEntry)
	}
	if c.gens[projectID] != gen {
		return
	}
	if len(c.entries) >= manifestCacheMaxEntries {
		now := time.Now()
		for k, e := range c.entries {
			if !now.Before(e.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= manifestCacheMaxEntries {
			c.entries = make(map[string]manifestCacheEntry)
		}
	}
	c.entries[projectID] = manifestCacheEntry{body: body, etag: etag, expiresAt: time.Now().Add(manifestCacheTTL)}
}

func (c *manifestSnapshotCache) invalidate(projectID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries != nil {
		delete(c.entries, projectID)
	}
	if c.gens == nil {
		c.gens = make(map[string]uint64)
	}
	c.gens[projectID]++
}

// serveManifestEntry writes a cached or freshly built manifest with ETag / 304 handling.
func serveManifestEntry(w http.ResponseWriter, r *http.Request, entry manifestCacheEntry, cacheState string) {
	w.Header().Set("X-PopDeploy-Manifest-Cache", cacheState)
	w.Header().Set("ETag", entry.etag)
	w.Header().Set("Cache-Control", "public, max-age=15")
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == entry.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.body)
}

func setPublicCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-PopDeploy-Key")
}

// PublicPreflight handles CORS preflight for /evaluate and /convert.
func (h *Handler) PublicPreflight(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

// ManifestJSON serves a lightweight cacheable snapshot of all project flags for Edge Workers.
func (h *Handler) ManifestJSON(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	if cached, ok := h.manifests.get(projectID); ok {
		serveManifestEntry(w, r, cached, "HIT")
		return
	}
	gen := h.manifests.generation(projectID)
	flags, err := h.Store.ListFeatureFlags(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load flags", nil)
		return
	}
	// Hash only deterministic content (excluding generated_at) so ETag remains
	// stable across 15s cache TTL refreshes when no flags have changed.
	etagRaw, _ := json.Marshal(map[string]any{
		"project_id": projectID,
		"count":      len(flags),
		"flags":      flags,
	})
	sum := sha256.Sum256(etagRaw)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	payload := map[string]any{
		"project_id":   projectID,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"count":        len(flags),
		"flags":        flags,
	}
	raw, _ := json.Marshal(payload)
	entry := manifestCacheEntry{body: raw, etag: etag}
	h.manifests.put(projectID, gen, raw, etag)
	serveManifestEntry(w, r, entry, "MISS")
}

type evaluateRequest struct {
	SubjectID      string   `json:"subject_id"`
	Country        string   `json:"country"`
	Device         string   `json:"device"`
	Email          string   `json:"email"`
	Keys           []string `json:"keys"`
	RecordExposure *bool    `json:"record_exposure"`
	LCPMs          *float64 `json:"lcp_ms"`
}

// Evaluate deterministically evaluates one or all project flags for a subject and optionally logs exposures.
func (h *Handler) Evaluate(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	var req evaluateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid evaluation payload", nil)
		return
	}
	if req.Country == "" {
		req.Country = strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	}
	if req.Country == "" {
		req.Country = "ZZ"
	}
	if req.Device == "" {
		req.Device = "desktop"
	}
	flags, err := h.Store.ListFeatureFlags(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load feature flags", nil)
		return
	}
	wanted := map[string]bool{}
	for _, k := range req.Keys {
		k = strings.TrimSpace(k)
		if k != "" {
			wanted[k] = true
		}
	}
	sub := EvalSubject{
		SubjectID: req.SubjectID,
		Country:   req.Country,
		Device:    req.Device,
		Email:     req.Email,
	}
	recordExposure := true
	if req.RecordExposure != nil {
		recordExposure = *req.RecordExposure
	}
	subHash := HashSubject(projectID, req.SubjectID, h.Salt)
	results := make(map[string]domain.FeatureFlagEvaluation, len(flags))
	list := make([]domain.FeatureFlagEvaluation, 0, len(flags))
	for _, f := range flags {
		if len(wanted) > 0 && !wanted[f.Key] {
			continue
		}
		ev := EvaluateFlag(f, sub)
		results[f.Key] = ev
		list = append(list, ev)
		if recordExposure {
			_ = h.Store.InsertFeatureFlagEvent(r.Context(), domain.FeatureFlagEvent{
				ProjectID:   projectID,
				FlagKey:     f.Key,
				Variant:     ev.Variant,
				EventType:   "exposure",
				SubjectHash: subHash,
				Country:     strings.ToUpper(req.Country),
				DeviceType:  strings.ToLower(req.Device),
				LCPMs:       req.LCPMs,
			})
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id":   projectID,
		"subject_hash": subHash,
		"flags":        results,
		"evaluations":  list,
	})
}

type convertRequest struct {
	FlagKey         string   `json:"flag_key"`
	Variant         string   `json:"variant"`
	SubjectID       string   `json:"subject_id"`
	Country         string   `json:"country"`
	Device          string   `json:"device"`
	LCPMs           *float64 `json:"lcp_ms"`
	ConversionValue *float64 `json:"conversion_value"`
}

// Convert records an A/B experiment conversion event with optional LCP ms and conversion value.
func (h *Handler) Convert(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	var req convertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid conversion payload", nil)
		return
	}
	req.FlagKey = strings.TrimSpace(req.FlagKey)
	req.Variant = strings.TrimSpace(req.Variant)
	if projectID == "" || req.FlagKey == "" || req.Variant == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "flag_key and variant are required", nil)
		return
	}
	if req.Country == "" {
		req.Country = strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	}
	if req.Country == "" {
		req.Country = "ZZ"
	}
	if req.Device == "" {
		req.Device = "desktop"
	}
	ev := domain.FeatureFlagEvent{
		ProjectID:       projectID,
		FlagKey:         req.FlagKey,
		Variant:         req.Variant,
		EventType:       "conversion",
		SubjectHash:     HashSubject(projectID, req.SubjectID, h.Salt),
		Country:         strings.ToUpper(req.Country),
		DeviceType:      strings.ToLower(req.Device),
		LCPMs:           req.LCPMs,
		ConversionValue: req.ConversionValue,
	}
	if err := h.Store.InsertFeatureFlagEvent(r.Context(), ev); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record conversion", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "flag_key": req.FlagKey, "variant": req.Variant})
}

// List returns all feature flags for a project.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	flags, err := h.Store.ListFeatureFlags(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list feature flags", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"flags": flags})
}

type upsertFlagRequest struct {
	Key            string                            `json:"key"`
	Name           string                            `json:"name"`
	Description    string                            `json:"description"`
	FlagType       string                            `json:"flag_type"`
	Enabled        *bool                             `json:"enabled"`
	KillSwitched   *bool                             `json:"kill_switched"`
	RolloutPercent *int                              `json:"rollout_percent"`
	DefaultVariant string                            `json:"default_variant"`
	Variants       []domain.FeatureFlagVariant       `json:"variants"`
	TargetingRules []domain.FeatureFlagTargetingRule `json:"targeting_rules"`
}

// Create creates a new project feature flag or A/B experiment.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	var req upsertFlagRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid JSON body", nil)
		return
	}
	key := strings.ToLower(strings.TrimSpace(req.Key))
	if !flagKeyRegex.MatchString(key) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_key", "key must be 2-63 lowercase letters, numbers, hyphens, or underscores", nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = key
	}
	flagType := strings.ToLower(strings.TrimSpace(req.FlagType))
	if flagType == "" {
		flagType = "boolean"
	}
	if flagType != "boolean" && flagType != "multivariate" && flagType != "experiment" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_flag_type", "flag_type must be boolean, multivariate, or experiment", nil)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	killSwitched := false
	if req.KillSwitched != nil {
		killSwitched = *req.KillSwitched
	}
	rollout := 100
	if req.RolloutPercent != nil {
		rollout = *req.RolloutPercent
	}
	if rollout < 0 || rollout > 100 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rollout", "rollout_percent must be between 0 and 100", nil)
		return
	}
	variants := req.Variants
	defVar := strings.TrimSpace(req.DefaultVariant)
	if flagType == "boolean" {
		if defVar == "" {
			defVar = "off"
		}
		if len(variants) == 0 {
			variants = []domain.FeatureFlagVariant{
				{Name: "off", Weight: 0},
				{Name: "on", Weight: 100},
			}
		}
	} else {
		if len(variants) == 0 {
			variants = []domain.FeatureFlagVariant{
				{Name: "control", Weight: 50},
				{Name: "variant_b", Weight: 50},
			}
		}
		if defVar == "" {
			defVar = variants[0].Name
		}
	}
	created, err := h.Store.CreateFeatureFlag(r.Context(), domain.FeatureFlag{
		ProjectID:      projectID,
		Key:            key,
		Name:           name,
		Description:    strings.TrimSpace(req.Description),
		FlagType:       flagType,
		Enabled:        enabled,
		KillSwitched:   killSwitched,
		RolloutPercent: rollout,
		DefaultVariant: defVar,
		Variants:       variants,
		TargetingRules: req.TargetingRules,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "flag_exists", "a feature flag with that key already exists", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create feature flag", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusCreated, created)
}

// Update patches an existing feature flag's rollout, variants, targeting rules, or enabled state.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	flagID := r.PathValue("flagId")
	existing, err := h.Store.GetFeatureFlag(r.Context(), projectID, flagID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "feature flag not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load feature flag", nil)
		return
	}
	var req upsertFlagRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid JSON body", nil)
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	if req.Description != "" {
		existing.Description = strings.TrimSpace(req.Description)
	}
	if req.FlagType != "" {
		ft := strings.ToLower(strings.TrimSpace(req.FlagType))
		if ft == "boolean" || ft == "multivariate" || ft == "experiment" {
			existing.FlagType = ft
		}
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.KillSwitched != nil {
		existing.KillSwitched = *req.KillSwitched
	}
	if req.RolloutPercent != nil {
		if *req.RolloutPercent < 0 || *req.RolloutPercent > 100 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rollout", "rollout_percent must be 0..100", nil)
			return
		}
		existing.RolloutPercent = *req.RolloutPercent
	}
	if strings.TrimSpace(req.DefaultVariant) != "" {
		existing.DefaultVariant = strings.TrimSpace(req.DefaultVariant)
	}
	if req.Variants != nil {
		existing.Variants = req.Variants
	}
	if req.TargetingRules != nil {
		existing.TargetingRules = req.TargetingRules
	}
	updated, err := h.Store.UpdateFeatureFlag(r.Context(), existing)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update feature flag", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusOK, updated)
}

// Delete deletes a feature flag.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	flagID := r.PathValue("flagId")
	if err := h.Store.DeleteFeatureFlag(r.Context(), projectID, flagID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "feature flag not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete feature flag", nil)
		return
	}
	h.manifests.invalidate(projectID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": flagID})
}

type killSwitchRequest struct {
	KillSwitched *bool  `json:"kill_switched"`
	Reason       string `json:"reason"`
}

// ToggleKillSwitch flips the Instant Kill Switch, bumps version immediately, and records an audit event.
func (h *Handler) ToggleKillSwitch(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	flagID := r.PathValue("flagId")
	existing, err := h.Store.GetFeatureFlag(r.Context(), projectID, flagID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "feature flag not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load feature flag", nil)
		return
	}
	var req killSwitchRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	nextState := !existing.KillSwitched
	if req.KillSwitched != nil {
		nextState = *req.KillSwitched
	}
	existing.KillSwitched = nextState
	existing.Version++
	updated, err := h.Store.UpdateFeatureFlag(r.Context(), existing)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to toggle kill switch", nil)
		return
	}
	h.manifests.invalidate(projectID)
	actorID, actorEmail := "", "system"
	if actor, ok := identity.CurrentUser(r.Context()); ok {
		actorID = actor.ID
		if actor.Email != "" {
			actorEmail = actor.Email
		}
	}
	orgID := ""
	if proj, pErr := h.Store.GetProject(r.Context(), projectID); pErr == nil {
		orgID = proj.OrgID
	}
	action := "flag.kill_switch.disarmed"
	if updated.KillSwitched {
		action = "flag.kill_switch.engaged"
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ProjectID:    projectID,
		ActorID:      actorID,
		ActorEmail:   actorEmail,
		Action:       action,
		ResourceType: "feature_flag",
		ResourceID:   updated.ID,
		Summary:      fmt.Sprintf("Flag %q kill switch set to %v (v%d) %s", updated.Key, updated.KillSwitched, updated.Version, strings.TrimSpace(req.Reason)),
		Metadata:     map[string]any{"flag_key": updated.Key, "kill_switched": updated.KillSwitched, "version": updated.Version},
	})
	httputil.WriteJSON(w, http.StatusOK, updated)
}

// GetResults computes per-variant A/B experiment conversion lift and Upgrade 20 avg LCP ms.
func (h *Handler) GetResults(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	flagID := r.PathValue("flagId")
	flag, err := h.Store.GetFeatureFlag(r.Context(), projectID, flagID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "feature flag not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load feature flag", nil)
		return
	}
	rangeLabel, since := ParseRange(r.URL.Query().Get("range"))
	events, err := h.Store.ListFeatureFlagEvents(r.Context(), projectID, flag.Key, since, 10000)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load flag events", nil)
		return
	}
	results := ComputeResults(flag, events, rangeLabel)
	httputil.WriteJSON(w, http.StatusOK, results)
}
