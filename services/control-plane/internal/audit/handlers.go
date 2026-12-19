// Package audit exposes persisted audit log queries for organizations and projects.
package audit

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store store.Store
}

func parseFilter(r *http.Request) domain.AuditFilter {
	q := r.URL.Query()
	f := domain.AuditFilter{
		Action:       strings.TrimSpace(q.Get("action")),
		ResourceType: strings.TrimSpace(q.Get("resource_type")),
		Actor:        strings.TrimSpace(q.Get("actor")),
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		f.Limit = n
	}
	return f
}

func respond(w http.ResponseWriter, r *http.Request, logs []domain.AuditLog, err error, scope, scopeID string, f domain.AuditFilter) {
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list audit logs", nil)
		return
	}
	if logs == nil {
		logs = []domain.AuditLog{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"audit_logs": logs, "count": len(logs), "scope": scope, "scope_id": scopeID,
		"filters": map[string]any{"action": f.Action, "resource_type": f.ResourceType, "actor": f.Actor, "limit": f.Limit},
	})
}

// OrgLogs: GET /api/v1/orgs/{orgId}/audit-logs (viewer+)
func (h *Handler) OrgLogs(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	f := parseFilter(r)
	logs, err := h.Store.ListAuditLogsByOrg(r.Context(), orgID, f)
	respond(w, r, logs, err, "org", orgID, f)
}

// ProjectLogs: GET /api/v1/projects/{projectId}/audit-logs (viewer+)
func (h *Handler) ProjectLogs(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	f := parseFilter(r)
	logs, err := h.Store.ListAuditLogsByProject(r.Context(), projectID, f)
	respond(w, r, logs, err, "project", projectID, f)
}
