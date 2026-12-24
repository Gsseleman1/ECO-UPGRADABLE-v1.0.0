package databases

import (
	"errors"
	"net/http"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
	"time"
)

// createNeon provisions a live Neon project and stores only masked/encrypted connection data.
func (h *Handler) createNeon(w http.ResponseWriter, r *http.Request, project domain.Project, actorID, dbID, name, version, tier, region string, pooling bool, provReq ProvisionRequest, requestedNeonRegion string, decision domain.PlacementDecision) {
	neonRegion, nerr := h.neonRegionFor(requestedNeonRegion, region)
	if nerr != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_neon_region", nerr.Error(), nil)
		return
	}
	storageGB := tierStorageGB[tier]
	inst := domain.DatabaseInstance{
		ID: dbID, ProjectID: project.ID, Name: name, Engine: "postgres", Version: version, Tier: tier,
		Region: region, PoolingEnabled: pooling, StorageGB: storageGB, StorageMB: storageGB * 1024,
		WALLSN:         NextLSN(time.Now().UTC()),
		FailoverRegion: decision.FailoverRegion, PlacementScore: decision.Score, PlacementReason: decision.Reason,
	}
	if err := h.provisionNeon(r.Context(), &inst, provReq, neonRegion); err != nil {
		h.Obs.Log("error", "databases", project.ID, httputil.RequestID(r.Context()), "neon provisioning failed: "+err.Error(), map[string]any{"database_id": dbID, "neon_region": neonRegion})
		httputil.WriteError(w, r, http.StatusBadGateway, "neon_provision_failed", "Neon provisioning failed: "+err.Error(), nil)
		return
	}
	inst.Status = "provisioning"
	if h.Jobs == nil {
		inst.Status = "running"
	}
	db, err := h.Store.CreateDatabase(r.Context(), inst)
	if err != nil {
		// Roll back the Neon project so a failed insert does not leak billable resources.
		_ = h.Neon.DeleteDatabase(r.Context(), inst.ExternalProjectID)
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "database_exists", "a database instance with that name already exists in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to provision database", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actorID, Action: "database.provisioned", ResourceType: "database", ResourceID: db.ID,
		Metadata: map[string]any{"name": db.Name, "tier": db.Tier, "region": db.Region, "provider": "neon", "neon_region": db.NeonRegion, "neon_project_id": db.ExternalProjectID},
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "provisioning Neon database "+db.Name, map[string]any{"database_id": db.ID, "neon_region": db.NeonRegion, "neon_project_id": db.ExternalProjectID})
	if h.Jobs != nil {
		jobID, _ := h.Jobs.Enqueue(r.Context(), project.ID, "eco.jobs.databases", "db.provision", db.ID, map[string]any{"tier": db.Tier, "region": db.Region, "provider": "neon"})
		httputil.WriteJSON(w, http.StatusAccepted, dbWithJob{DatabaseInstance: db, JobID: jobID})
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, db)
}
