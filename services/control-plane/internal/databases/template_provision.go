package databases

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// ProvisionError carries an HTTP-ish status + code so callers (e.g. starter templates) can
// surface the same failures as POST /databases.
type ProvisionError struct {
	Status  int
	Code    string
	Message string
}

func (e *ProvisionError) Error() string { return e.Message }

// ProvisionForTemplate provisions a real Postgres database for a project using the exact same
// provisioner path as POST /api/v1/projects/{projectId}/databases (live Neon when enabled,
// otherwise the configured stub / local_postgres provisioner). It returns the stored instance
// and the plaintext connection URI (for sealing into the project's encrypted env vars).
// Quota checks are the caller's responsibility (templates pre-check org quotas up front).
func (h *Handler) ProvisionForTemplate(ctx context.Context, project domain.Project, actorID, name string) (domain.DatabaseInstance, string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !dbNameRe.MatchString(name) {
		return domain.DatabaseInstance{}, "", &ProvisionError{400, "invalid_db_name", "database name must be 3-48 lowercase alphanumeric characters or hyphens"}
	}
	tier := "micro"
	storageGB := tierStorageGB[tier]
	version := "17.2"
	region, rerr := regions.ValidateDatabaseRegion(project.PrimaryRegion, project.DataResidency, "")
	if rerr != nil {
		return domain.DatabaseInstance{}, "", &ProvisionError{400, "residency_violation", rerr.Error()}
	}
	decision, perr := regions.RecommendPlacement(ctx, h.Store, project, "postgres", "")
	if perr == nil && decision.SelectedRegion != "" {
		region = decision.SelectedRegion
	}
	pooling := true
	dbID := store.NewID("db")
	provReq := ProvisionRequest{
		DatabaseID: dbID, ProjectID: project.ID, Name: name, Version: version, Tier: tier, Region: region, Pooling: pooling,
	}

	var inst domain.DatabaseInstance
	plainURI := ""
	if h.neonLive() {
		neonRegion, nerr := h.neonRegionFor("", region)
		if nerr != nil {
			return domain.DatabaseInstance{}, "", &ProvisionError{400, "invalid_neon_region", nerr.Error()}
		}
		inst = domain.DatabaseInstance{
			ID: dbID, ProjectID: project.ID, Name: name, Engine: "postgres", Version: version, Tier: tier,
			Region: region, PoolingEnabled: pooling, StorageGB: storageGB, StorageMB: storageGB * 1024,
			WALLSN:         NextLSN(time.Now().UTC()),
			FailoverRegion: decision.FailoverRegion, PlacementScore: decision.Score, PlacementReason: decision.Reason,
		}
		if err := h.provisionNeon(ctx, &inst, provReq, neonRegion); err != nil {
			if h.Obs != nil {
				h.Obs.Log("error", "databases", project.ID, "", "neon provisioning failed: "+err.Error(), map[string]any{"database_id": dbID})
			}
			return domain.DatabaseInstance{}, "", &ProvisionError{502, "neon_provision_failed", "Neon provisioning failed: " + err.Error()}
		}
		if pooled, direct, derr := h.decryptNeonURIs(inst); derr == nil {
			plainURI = pooled
			if plainURI == "" {
				plainURI = direct
			}
		}
	} else {
		provRes, err := h.provisioner().Provision(ctx, provReq)
		if err != nil {
			return domain.DatabaseInstance{}, "", &ProvisionError{500, "provision_error", "failed to provision tenant database"}
		}
		inst = domain.DatabaseInstance{
			ID: dbID, ProjectID: project.ID, Name: name, Engine: "postgres", Version: version, Tier: tier,
			Region: region, PoolingEnabled: pooling, StorageGB: storageGB, StorageMB: storageGB * 1024,
			ConnectionURI: provRes.ConnectionURI, WALLSN: provRes.WALLSN,
			ProvisionMode: provRes.ProvisionMode, TenantSchema: provRes.TenantSchema,
			IsolationLevel: provRes.IsolationLevel, TenantDB: provRes.TenantDB, TenantRole: provRes.TenantRole,
			FailoverRegion: decision.FailoverRegion, PlacementScore: decision.Score, PlacementReason: decision.Reason,
		}
		plainURI = provRes.ConnectionURI
	}
	// Starter launches are synchronous: the database is usable as soon as the response returns.
	inst.Status = "running"
	db, err := h.Store.CreateDatabase(ctx, inst)
	if err != nil {
		if inst.Provider == "neon" && inst.ExternalProjectID != "" && h.Neon != nil {
			_ = h.Neon.DeleteDatabase(ctx, inst.ExternalProjectID)
		}
		if errors.Is(err, store.ErrConflict) {
			return domain.DatabaseInstance{}, "", &ProvisionError{409, "database_exists", "a database instance with that name already exists in this project"}
		}
		return domain.DatabaseInstance{}, "", &ProvisionError{500, "store_error", "failed to provision database"}
	}
	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actorID, Action: "database.provisioned", ResourceType: "database", ResourceID: db.ID,
		Metadata: map[string]any{"name": db.Name, "tier": db.Tier, "region": db.Region, "provider": db.Provider, "source": "starter_template"},
	})
	if h.Obs != nil {
		h.Obs.Log("info", "databases", project.ID, "", "provisioning database "+db.Name+" from starter template", map[string]any{"database_id": db.ID})
	}
	return db, plainURI, nil
}

// DeprovisionForTemplate removes a template-provisioned database (Neon project included) during rollback.
func (h *Handler) DeprovisionForTemplate(ctx context.Context, projectID string, db domain.DatabaseInstance) {
	if db.Provider == "neon" {
		_ = h.deprovisionNeon(ctx, projectID, db)
	} else if db.ProvisionMode == "local_postgres" {
		_ = h.provisioner().Deprovision(ctx, db)
	}
	_ = h.Store.DeleteDatabase(ctx, projectID, db.ID)
}
