package releases

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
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

func (h *Handler) ListReleases(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	env := strings.TrimSpace(r.URL.Query().Get("environment"))
	items, err := h.Store.ListReleaseManifests(r.Context(), project.ID, env, 50)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "list_releases_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"releases": items,
		"count":    len(items),
	})
}

func (h *Handler) CreateRelease(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req struct {
		Environment       string `json:"environment"`
		ArtifactDigest    string `json:"artifact_digest"`
		CommitSHA         string `json:"commit_sha"`
		FrameworkAdapter  string `json:"framework_adapter"`
		RuntimeCompatDate string `json:"runtime_compat_date"`
		SchemaVersion     string `json:"schema_version"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	m, err := h.svc().CreateRelease(r.Context(), CreateReleaseInput{
		OrgID:             project.OrgID,
		ProjectID:         project.ID,
		Environment:       req.Environment,
		ArtifactDigest:    req.ArtifactDigest,
		CommitSHA:         req.CommitSHA,
		FrameworkAdapter:  req.FrameworkAdapter,
		RuntimeCompatDate: req.RuntimeCompatDate,
		SchemaVersion:     req.SchemaVersion,
		CreatedBy:         actor.Email,
	})
	if err != nil {
		if errors.Is(err, ErrInvalidArtifactDigest) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_artifact_digest", err.Error(), nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "create_release_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"release": m})
}

func (h *Handler) RunPreflight(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	releaseID := r.PathValue("releaseId")
	var req struct {
		RequiredEnvKeys []string `json:"required_env_keys"`
		MigrationSQL    string   `json:"migration_sql"`
	}
	if r.ContentLength != 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
			return
		}
	}
	m, err := h.svc().RunPreflight(r.Context(), project.ID, releaseID, PreflightInput{
		RequiredEnvKeys: req.RequiredEnvKeys,
		MigrationSQL:    req.MigrationSQL,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "release_not_found", "release manifest not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "preflight_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"release": m})
}

func (h *Handler) PromoteRelease(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	releaseID := r.PathValue("releaseId")
	var req struct {
		RolloutPercent *int `json:"rollout_percent"`
		TrafficPercent *int `json:"traffic_percent"`
	}
	if r.ContentLength != 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
			return
		}
	}
	// Upgrade 36: rollout_percent is canonical; traffic_percent (older CLIs) is accepted as a fallback.
	pct := 0
	switch {
	case req.RolloutPercent != nil:
		pct = *req.RolloutPercent
	case req.TrafficPercent != nil:
		pct = *req.TrafficPercent
	}
	if (req.RolloutPercent != nil || req.TrafficPercent != nil) && (pct < 1 || pct > 100) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rollout_percent", ErrInvalidRolloutPercent.Error(), nil)
		return
	}
	m, err := h.svc().PromoteRelease(r.Context(), project.ID, releaseID, PromoteInput{
		RolloutPercent: pct,
		ActorID:        actor.ID,
		ActorEmail:     actor.Email,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			httputil.WriteError(w, r, http.StatusNotFound, "release_not_found", "release manifest not found", nil)
		case errors.Is(err, ErrPreflightNotPassed):
			httputil.WriteError(w, r, http.StatusConflict, "preflight_not_passed", err.Error(), nil)
		case errors.Is(err, ErrInvalidRolloutPercent):
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rollout_percent", err.Error(), nil)
		default:
			httputil.WriteError(w, r, http.StatusInternalServerError, "promote_release_failed", err.Error(), nil)
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"release": m})
}

func (h *Handler) RollbackRelease(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	releaseID := r.PathValue("releaseId")
	var req struct {
		TargetReleaseID string `json:"target_release_id"`
	}
	if r.ContentLength != 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
			return
		}
	}
	cur, restored, err := h.svc().RollbackRelease(r.Context(), project.ID, releaseID, RollbackInput{
		TargetReleaseID: req.TargetReleaseID,
		ActorID:         actor.ID,
		ActorEmail:      actor.Email,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			httputil.WriteError(w, r, http.StatusNotFound, "release_not_found", "release manifest not found", nil)
		case errors.Is(err, ErrNoRollbackTarget):
			httputil.WriteError(w, r, http.StatusConflict, "no_rollback_target", err.Error(), nil)
		default:
			httputil.WriteError(w, r, http.StatusInternalServerError, "rollback_release_failed", err.Error(), nil)
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"rolled_back_release":  cur,
		"restored_release":     restored,
		"rollback_duration_ms": cur.RollbackDurationMs,
	})
}

func (h *Handler) ListOperations(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	ops, err := h.Store.ListIdempotentOperations(r.Context(), project.ID, 50)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "list_operations_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"operations": ops,
		"count":      len(ops),
	})
}

func (h *Handler) CreateOrResumeOperation(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req struct {
		IdempotencyKey string         `json:"idempotency_key"`
		OperationType  string         `json:"operation_type"`
		ResourceKey    string         `json:"resource_key"`
		LeaseOwner     string         `json:"lease_owner"`
		LeaseTTLSec    int            `json:"lease_ttl_seconds"`
		ProviderRef    string         `json:"provider_ref"`
		Checkpoint     map[string]any `json:"checkpoint"`
		Complete       bool           `json:"complete"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(req.IdempotencyKey)
	}
	if idemKey == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_idempotency_key", "Idempotency-Key header or idempotency_key field is required", nil)
		return
	}
	opType := strings.TrimSpace(req.OperationType)
	if opType == "" {
		opType = "provision"
	}
	resKey := strings.TrimSpace(req.ResourceKey)
	if resKey == "" {
		resKey = "project:" + project.ID + ":" + opType
	}
	leaseOwner := strings.TrimSpace(req.LeaseOwner)
	if leaseOwner == "" {
		leaseOwner = actor.ID
	}
	leaseTTL := 30 * time.Second
	if req.LeaseTTLSec > 0 && req.LeaseTTLSec <= 600 {
		leaseTTL = time.Duration(req.LeaseTTLSec) * time.Second
	}

	res, err := h.Store.AcquireIdempotentOperation(r.Context(), domain.IdempotentOperation{
		OrgID:          project.OrgID,
		ProjectID:      project.ID,
		IdempotencyKey: idemKey,
		OperationType:  opType,
		ResourceKey:    resKey,
		LeaseOwner:     leaseOwner,
		ProviderRef:    strings.TrimSpace(req.ProviderRef),
		Checkpoint:     req.Checkpoint,
	}, leaseTTL)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "acquire_operation_failed", err.Error(), nil)
		return
	}
	if res.LockedByOther {
		httputil.WriteError(w, r, http.StatusConflict, "resource_locked", ErrResourceLocked.Error(), map[string]any{
			"resource_key":  resKey,
			"locked_by_op":  res.Operation.ID,
			"lease_owner":   res.Operation.LeaseOwner,
			"lease_expires": res.Operation.LeaseExpiresAt,
		})
		return
	}

	op := res.Operation
	if res.Acquired {
		if req.ProviderRef != "" || req.Checkpoint != nil {
			if updated, err := h.Store.SaveOperationCheckpoint(r.Context(), op.ID, leaseOwner, req.ProviderRef, req.Checkpoint, leaseTTL); err == nil {
				op = updated
			}
		}
		if req.Complete {
			if done, err := h.Store.CompleteIdempotentOperation(r.Context(), op.ID, leaseOwner, op.ProviderRef, op.Checkpoint); err == nil {
				op = done
			}
		}
	}

	status := http.StatusCreated
	if res.Existing && !res.Acquired {
		status = http.StatusOK
	}
	httputil.WriteJSON(w, status, map[string]any{
		"operation":         op,
		"acquired":          res.Acquired,
		"idempotent_replay": res.Existing && !res.Acquired,
		"resumed":           res.Existing && res.Acquired,
	})
}
