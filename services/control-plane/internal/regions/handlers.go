package regions

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store store.Store
}

// ListRegions handles GET /api/v1/regions?capability=&jurisdiction=.
func (h *Handler) ListRegions(w http.ResponseWriter, r *http.Request) {
	capability := r.URL.Query().Get("capability")
	jurisdiction := r.URL.Query().Get("jurisdiction")
	regs, err := h.Store.ListRegions(r.Context(), capability, jurisdiction)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list regions", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"regions": regs})
}

func (h *Handler) buildPolicyResponse(r *http.Request, project domain.Project) (domain.ProjectRegionPolicy, error) {
	res := NormalizeResidency(project.DataResidency)
	primary := project.PrimaryRegion
	if primary == "" {
		primary = "global-edge"
	}

	allRegions, err := h.Store.ListRegions(r.Context(), "", "")
	if err != nil {
		return domain.ProjectRegionPolicy{}, err
	}
	allowed := make([]domain.Region, 0, len(allRegions))
	for _, reg := range allRegions {
		if RegionSatisfiesResidency(reg, res) {
			allowed = append(allowed, reg)
		}
	}

	placement := make([]domain.RegionPlacementItem, 0)
	if dbs, err := h.Store.ListDatabases(r.Context(), project.ID); err == nil {
		for _, db := range dbs {
			_, verr := ValidateDatabaseRegion(primary, res, db.Region)
			placement = append(placement, domain.RegionPlacementItem{
				Kind:      "database",
				ID:        db.ID,
				Name:      db.Name,
				Location:  db.Region,
				Compliant: verr == nil,
			})
		}
	}
	if buckets, err := h.Store.ListBuckets(r.Context(), project.ID); err == nil {
		for _, b := range buckets {
			_, verr := ValidateBucketJurisdiction(res, b.Jurisdiction, "")
			placement = append(placement, domain.RegionPlacementItem{
				Kind:      "r2_bucket",
				ID:        b.ID,
				Name:      b.Name,
				Location:  b.Jurisdiction,
				Compliant: verr == nil,
			})
		}
	}

	return domain.ProjectRegionPolicy{
		ProjectID:      project.ID,
		PrimaryRegion:  primary,
		DataResidency:  res,
		AllowedRegions: allowed,
		Placement:      placement,
	}, nil
}

// GetProjectPolicy handles GET /api/v1/projects/{projectId}/region-policy.
func (h *Handler) GetProjectPolicy(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	resp, err := h.buildPolicyResponse(r, project)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load region policy", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type updateRegionPolicyRequest struct {
	PrimaryRegion string `json:"primary_region"`
	DataResidency string `json:"data_residency"`
}

// UpdateProjectPolicy handles PUT /api/v1/projects/{projectId}/region-policy.
func (h *Handler) UpdateProjectPolicy(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	var req updateRegionPolicyRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}

	res := strings.ToLower(strings.TrimSpace(req.DataResidency))
	if res == "" {
		res = NormalizeResidency(project.DataResidency)
	}
	if !ValidResidency(res) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_residency", "data_residency must be one of: any, us, eu, af, apac", nil)
		return
	}

	primary := strings.ToLower(strings.TrimSpace(req.PrimaryRegion))
	if primary == "" {
		primary = project.PrimaryRegion
		if primary == "" {
			primary = "global-edge"
		}
	}

	reg, err := h.Store.GetRegion(r.Context(), primary)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_region", "unknown region code: "+primary, nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to lookup region", nil)
		return
	}

	if !RegionSatisfiesResidency(reg, res) {
		httputil.WriteError(w, r, http.StatusBadRequest, "residency_violation",
			fmt.Sprintf("primary_region %q (jurisdiction %s) violates data_residency policy %q", reg.Code, reg.Jurisdiction, res),
			map[string]any{
				"primary_region": reg.Code,
				"jurisdiction":   reg.Jurisdiction,
				"data_residency": res,
			})
		return
	}

	updated, err := h.Store.UpdateProjectRegionPolicy(r.Context(), project.ID, reg.Code, res)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update project region policy", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ActorID:      actor.ID,
		Action:       "project.region_policy_updated",
		ResourceType: "project",
		ResourceID:   project.ID,
		Metadata: map[string]any{
			"previous_primary_region": project.PrimaryRegion,
			"previous_data_residency": project.DataResidency,
			"primary_region":          updated.PrimaryRegion,
			"data_residency":          updated.DataResidency,
		},
	})

	resp, err := h.buildPolicyResponse(r, updated)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load updated policy", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type recommendPlacementRequest struct {
	WorkloadType    string `json:"workload_type"`
	PreferredRegion string `json:"preferred_region"`
}

// RecommendPlacement handles POST /api/v1/projects/{projectId}/placement/recommend (viewer+).
func (h *Handler) RecommendPlacement(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())

	var req recommendPlacementRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if strings.TrimSpace(req.WorkloadType) == "" {
		req.WorkloadType = "postgres"
	}

	decision, err := RecommendPlacement(r.Context(), h.Store, project, req.WorkloadType, req.PreferredRegion)
	if err != nil {
		var rerr *ResidencyError
		if errors.As(err, &rerr) {
			httputil.WriteError(w, r, http.StatusBadRequest, "residency_violation", rerr.Error(), map[string]any{
				"data_residency":   project.DataResidency,
				"preferred_region": req.PreferredRegion,
			})
			return
		}
		if errors.Is(err, ErrInvalidWorkloadType) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_workload_type", err.Error(), nil)
			return
		}
		if errors.Is(err, ErrNoEligibleRegion) {
			httputil.WriteError(w, r, http.StatusUnprocessableEntity, "no_eligible_region", err.Error(), map[string]any{
				"data_residency": project.DataResidency,
				"workload_type":  req.WorkloadType,
			})
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "placement_error", "failed to compute placement recommendation", nil)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, decision)
}
