package budgets

import (
	"errors"
	"net/http"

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

func (h *Handler) GetBudget(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	sum, err := h.svc().GetSummary(r.Context(), project.OrgID, project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "get_budget_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sum)
}

func (h *Handler) UpsertBudget(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req struct {
		MonthlyLimitCents int64  `json:"monthly_limit_cents"`
		AlertThresholds   []int  `json:"alert_thresholds"`
		EnforcementMode   string `json:"enforcement_mode"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	sum, err := h.svc().Upsert(r.Context(), UpsertInput{
		OrgID:             project.OrgID,
		ProjectID:         project.ID,
		MonthlyLimitCents: req.MonthlyLimitCents,
		AlertThresholds:   req.AlertThresholds,
		EnforcementMode:   req.EnforcementMode,
		UpdatedBy:         actor.Email,
	})
	if err != nil {
		if errors.Is(err, ErrInvalidEnforcementMode) || errors.Is(err, ErrInvalidLimit) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_budget_config", err.Error(), nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "upsert_budget_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sum)
}

func (h *Handler) RecordSpend(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req struct {
		DeltaCents int64  `json:"delta_cents"`
		Source     string `json:"source"`
		Note       string `json:"note"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	sum, err := h.svc().RecordSpend(r.Context(), project.OrgID, project.ID, req.DeltaCents, req.Source, req.Note)
	if err != nil {
		if errors.Is(err, ErrBudgetNotConfigured) {
			httputil.WriteError(w, r, http.StatusNotFound, "budget_not_configured", err.Error(), nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "record_spend_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sum)
}

func (h *Handler) ResetBudget(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	sum, err := h.svc().Reset(r.Context(), project.OrgID, project.ID, actor.Email)
	if err != nil {
		if errors.Is(err, ErrBudgetNotConfigured) {
			httputil.WriteError(w, r, http.StatusNotFound, "budget_not_configured", err.Error(), nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "reset_budget_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sum)
}
