package jobs

import (
	"errors"
	"net/http"

	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type HTTPHandler struct {
	Manager *Manager
	Store   store.Store
}

func (h *HTTPHandler) ListByProject(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID,
		"bus":        h.Manager.Bus.Name(),
		"subjects":   Subjects,
		"jobs":       h.Manager.ListJobs(r.Context(), project.ID),
	})
}

func (h *HTTPHandler) Get(w http.ResponseWriter, r *http.Request) {
	user, _ := identity.CurrentUser(r.Context())
	job, err := h.Manager.GetJob(r.Context(), r.PathValue("jobId"))
	if err != nil {
		if errors.Is(err, ErrJobNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "job_not_found", "job not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "job_error", "failed to load job", nil)
		return
	}
	project, err := h.Store.GetProject(r.Context(), job.ProjectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "job_not_found", "job not found", nil)
		return
	}
	if _, err := h.Store.GetOrgMemberRole(r.Context(), project.OrgID, user.ID); err != nil {
		httputil.WriteError(w, r, http.StatusForbidden, "forbidden", "you do not have access to this job", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, job)
}
