package databases

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var dbNameRe = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,46}[a-z0-9]$")

var tierStorageGB = map[string]int{"nano": 10, "micro": 20, "small": 50, "medium": 100}

// JobEnqueuer publishes background jobs (implemented by jobs.Manager).
type JobEnqueuer interface {
	Enqueue(ctx context.Context, projectID, subject, jobType, resourceID string, payload map[string]any) (string, error)
}

type Handler struct {
	Store       store.Store
	Jobs        JobEnqueuer
	Obs         *observability.Hub
	Provisioner Provisioner

	// Milestone 2: live Neon provisioning (nil = stub / existing behaviour)
	Neon     NeonAPI
	Cipher   SecretCipher
	NeonOpts NeonOptions

	// Upgrade 1: optional per-plan quota guardrails (nil = disabled)
	Quotas *billing.QuotaGuard

	// Upgrade 12: SSRF guard toggle for SQL Studio live Postgres connections
	AllowPrivateNetworkProbes bool
}

func (h *Handler) provisioner() Provisioner {
	if h.Provisioner != nil {
		return h.Provisioner
	}
	return &StubProvisioner{}
}

func randomSecret() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "ecopg_" + hex.EncodeToString(b)
}

func buildConnectionURI(name string, pooling bool) string {
	port := 5432
	if pooling {
		port = 6432
	}
	return fmt.Sprintf("postgres://eco_app:%s@%s.db.eco-upgradable.internal:%d/%s?sslmode=require",
		randomSecret(), name, port, strings.ReplaceAll(name, "-", "_"))
}

// IsRunning reports whether a database accepts connections and branching.
func IsRunning(status string) bool { return status == "running" || status == "ready" }

// ---------- State machine ----------

// TransitionError describes an invalid lifecycle transition (HTTP 409).
type TransitionError struct {
	Action string
	Status string
	Reason string
}

func (e *TransitionError) Error() string {
	return fmt.Sprintf("cannot %s database in status %q: %s", e.Action, e.Status, e.Reason)
}

// ValidatePause checks whether a pause is allowed from the current status.
func ValidatePause(status string) error {
	switch status {
	case "running", "ready":
		return nil
	case "paused":
		return &TransitionError{"pause", status, "database is already paused"}
	case "pausing", "resuming", "provisioning", "branching", "deleting":
		return &TransitionError{"pause", status, "a lifecycle operation is in progress or the database is not running"}
	}
	return &TransitionError{"pause", status, "only running databases can be paused"}
}

// ValidateResume checks whether a resume is allowed from the current status.
func ValidateResume(status string) error {
	switch status {
	case "paused":
		return nil
	case "running", "ready":
		return &TransitionError{"resume", status, "database is already running"}
	case "pausing", "resuming", "provisioning", "branching", "deleting":
		return &TransitionError{"resume", status, "a lifecycle operation is in progress or the database is not paused"}
	}
	return &TransitionError{"resume", status, "only paused databases can be resumed"}
}

// ValidateBranch checks whether a branch can be created from the parent.
func ValidateBranch(status string) error {
	if IsRunning(status) {
		return nil
	}
	return &TransitionError{"branch", status, "branches can only be created from a running database"}
}

// NextLSN returns a realistic, monotonically increasing WAL LSN "X/YYYYYYYY" derived from time.
func NextLSN(t time.Time) string {
	// Postgres LSNs are byte offsets; simulate ~16MB/s of WAL since a fixed epoch.
	epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	off := uint64(0x01000000) + uint64(t.Sub(epoch).Milliseconds())*16
	return fmt.Sprintf("%X/%X", off>>32, uint32(off))
}

// BranchLSN derives a copy-on-write branch point LSN slightly behind the parent's current LSN.
func BranchLSN(parent domain.DatabaseInstance, at time.Time) string {
	cur := NextLSN(at)
	if parent.WALLSN != "" {
		cur = parent.WALLSN
	}
	var hi uint64
	var lo uint32
	if _, err := fmt.Sscanf(cur, "%X/%X", &hi, &lo); err != nil {
		return "0/1A4F2C0"
	}
	off := (hi << 32) | uint64(lo)
	h := sha256.Sum256([]byte(parent.ID + at.Format(time.RFC3339Nano)))
	back := uint64(binary.BigEndian.Uint32(h[:4])%4096) * 8
	if off > back {
		off -= back
	}
	return fmt.Sprintf("%X/%X", off>>32, uint32(off))
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	dbs, err := h.Store.ListDatabases(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list databases", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"databases": dbs})
}

func (h *Handler) loadDB(w http.ResponseWriter, r *http.Request, projectID string) (domain.DatabaseInstance, bool) {
	db, err := h.Store.GetDatabase(r.Context(), projectID, r.PathValue("dbId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "database_not_found", "database instance not found", nil)
		} else {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load database", nil)
		}
		return db, false
	}
	return db, true
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	httputil.WriteJSON(w, http.StatusOK, db)
}

type createDBRequest struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	Tier           string `json:"tier"`
	Region         string `json:"region"`
	PoolingEnabled *bool  `json:"pooling_enabled"`
	IsolationLevel string `json:"isolation_level,omitempty"`
	NeonRegion     string `json:"neon_region,omitempty"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	var req createDBRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	name := strings.ToLower(strings.TrimSpace(req.Name))
	if !dbNameRe.MatchString(name) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_db_name", "database name must be 3-48 lowercase alphanumeric characters or hyphens", nil)
		return
	}
	tier := strings.ToLower(strings.TrimSpace(req.Tier))
	if tier == "" {
		tier = "micro"
	}
	storageGB, ok := tierStorageGB[tier]
	if !ok {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_tier", "tier must be nano, micro, small, or medium", nil)
		return
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = "17.2"
	}
	region, rerr := regions.ValidateDatabaseRegion(project.PrimaryRegion, project.DataResidency, req.Region)
	if rerr != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "residency_violation", rerr.Error(), map[string]any{
			"data_residency":   project.DataResidency,
			"requested_region": req.Region,
		})
		return
	}
	// Evaluate regional workload placement engine for failover, score, and reason.
	decision, perr := regions.RecommendPlacement(r.Context(), h.Store, project, "postgres", req.Region)
	if perr == nil {
		if strings.TrimSpace(req.Region) == "" && decision.SelectedRegion != "" {
			region = decision.SelectedRegion
		}
	}
	pooling := true
	if req.PoolingEnabled != nil {
		pooling = *req.PoolingEnabled
	}

	if !h.Quotas.CheckProject(w, r, project, billing.ResourceDatabases) {
		return
	}
	dbID := store.NewID("db")
	provReq := ProvisionRequest{
		DatabaseID:     dbID,
		ProjectID:      project.ID,
		Name:           name,
		Version:        version,
		Tier:           tier,
		Region:         region,
		Pooling:        pooling,
		IsolationLevel: req.IsolationLevel,
	}
	if h.neonLive() {
		h.createNeon(w, r, project, actor.ID, dbID, name, version, tier, region, pooling, provReq, req.NeonRegion, decision)
		return
	}
	provRes, err := h.provisioner().Provision(r.Context(), ProvisionRequest{
		DatabaseID:     dbID,
		ProjectID:      project.ID,
		Name:           name,
		Version:        version,
		Tier:           tier,
		Region:         region,
		Pooling:        pooling,
		IsolationLevel: req.IsolationLevel,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "provision_error", "failed to provision tenant database", nil)
		return
	}

	initial := "provisioning"
	if h.Jobs == nil {
		initial = "running" // synchronous mode: no worker will finish provisioning
	}
	db, err := h.Store.CreateDatabase(r.Context(), domain.DatabaseInstance{
		ID: dbID, ProjectID: project.ID, Name: name, Engine: "postgres", Version: version, Tier: tier,
		Region: region, Status: initial, PoolingEnabled: pooling, StorageGB: storageGB, StorageMB: storageGB * 1024,
		ConnectionURI: provRes.ConnectionURI, WALLSN: provRes.WALLSN,
		ProvisionMode: provRes.ProvisionMode, TenantSchema: provRes.TenantSchema,
		IsolationLevel: provRes.IsolationLevel, TenantDB: provRes.TenantDB, TenantRole: provRes.TenantRole,
		FailoverRegion: decision.FailoverRegion, PlacementScore: decision.Score, PlacementReason: decision.Reason,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "database_exists", "a database instance with that name already exists in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to provision database", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "database.provisioned", ResourceType: "database", ResourceID: db.ID,
		Metadata: map[string]any{"name": db.Name, "tier": db.Tier, "region": db.Region},
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "provisioning database "+db.Name, map[string]any{"database_id": db.ID, "tier": db.Tier, "region": db.Region})
	if h.Jobs != nil {
		jobID, _ := h.Jobs.Enqueue(r.Context(), project.ID, "eco.jobs.databases", "db.provision", db.ID, map[string]any{"tier": db.Tier, "region": db.Region})
		httputil.WriteJSON(w, http.StatusAccepted, dbWithJob{DatabaseInstance: db, JobID: jobID})
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, db)
}

type dbWithJob struct {
	domain.DatabaseInstance
	JobID string `json:"job_id,omitempty"`
}

func writeTransitionErr(w http.ResponseWriter, r *http.Request, err error) {
	var te *TransitionError
	if errors.As(err, &te) {
		httputil.WriteError(w, r, http.StatusConflict, "invalid_database_state", te.Error(), map[string]any{"action": te.Action, "status": te.Status})
		return
	}
	httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update database status", nil)
}

func (h *Handler) Pause(w http.ResponseWriter, r *http.Request)  { h.lifecycle(w, r, "pause") }
func (h *Handler) Resume(w http.ResponseWriter, r *http.Request) { h.lifecycle(w, r, "resume") }

// lifecycle handles pause/resume with state-machine validation and async job execution.
func (h *Handler) lifecycle(w http.ResponseWriter, r *http.Request, action string) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	var err error
	if action == "pause" {
		err = ValidatePause(db.Status)
	} else {
		err = ValidateResume(db.Status)
	}
	if err != nil {
		h.Obs.Log("warn", "databases", project.ID, httputil.RequestID(r.Context()), err.Error(), map[string]any{"database_id": db.ID})
		writeTransitionErr(w, r, err)
		return
	}
	if action == "pause" {
		db.Status = "pausing"
	} else {
		db.Status = "resuming"
	}
	updated, err := h.Store.UpdateDatabase(r.Context(), db)
	if err != nil {
		writeTransitionErr(w, r, err)
		return
	}
	auditAction := "database.pause_requested"
	if action == "resume" {
		auditAction = "database.resume_requested"
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: auditAction, ResourceType: "database", ResourceID: db.ID,
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "database "+db.Name+" -> "+updated.Status, map[string]any{"database_id": db.ID, "action": action})

	if h.Jobs != nil {
		jobID, _ := h.Jobs.Enqueue(r.Context(), project.ID, "eco.jobs.databases", "db."+action, db.ID, map[string]any{"action": action})
		httputil.WriteJSON(w, http.StatusAccepted, dbWithJob{DatabaseInstance: updated, JobID: jobID})
		return
	}
	// Synchronous fallback when no job bus is configured.
	done := CompleteLifecycle(updated, action, time.Now().UTC())
	done, err = h.Store.UpdateDatabase(r.Context(), done)
	if err != nil {
		writeTransitionErr(w, r, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, done)
}

// CompleteLifecycle applies the terminal state of a pause/resume operation.
func CompleteLifecycle(db domain.DatabaseInstance, action string, now time.Time) domain.DatabaseInstance {
	switch action {
	case "pause":
		db.WALLSN = NextLSN(now)
		db.Status = "paused"
		t := now
		db.PausedAt = &t
	case "resume":
		db.Status = "running"
		t := now
		db.ResumedAt = &t
	}
	return db
}

type branchDBRequest struct {
	Name        string `json:"name"`
	BranchName  string `json:"branch_name"`
	PointInTime string `json:"point_in_time"`
}

func (h *Handler) Branch(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	parent, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	var req branchDBRequest
	if r.ContentLength != 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
			return
		}
	}
	if err := ValidateBranch(parent.Status); err != nil {
		h.Obs.Log("warn", "databases", project.ID, httputil.RequestID(r.Context()), err.Error(), map[string]any{"database_id": parent.ID})
		writeTransitionErr(w, r, err)
		return
	}
	branchName := strings.ToLower(strings.TrimSpace(req.BranchName))
	if branchName == "" {
		branchName = strings.ToLower(strings.TrimSpace(req.Name))
	}
	if branchName == "" {
		branchName = parent.Name + "-branch"
	}
	if !dbNameRe.MatchString(branchName) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_branch_name", "branch name must be 3-48 lowercase alphanumeric characters or hyphens", nil)
		return
	}
	now := time.Now().UTC()
	var pit *time.Time
	if s := strings.TrimSpace(req.PointInTime); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_point_in_time", "point_in_time must be an RFC3339 timestamp", nil)
			return
		}
		t = t.UTC()
		if t.After(now.Add(time.Minute)) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_point_in_time", "point_in_time cannot be in the future", nil)
			return
		}
		if t.Before(parent.CreatedAt) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_point_in_time", "point_in_time is before the parent database was created", nil)
			return
		}
		pit = &t
	}
	lsnAt := now
	if pit != nil {
		lsnAt = *pit
	}
	lsn := BranchLSN(parent, lsnAt)
	if pit == nil {
		t := now
		pit = &t
	}

	// A branch is a new database instance, so it counts against the databases quota.
	if !h.Quotas.CheckProject(w, r, project, billing.ResourceDatabases) {
		return
	}

	status := "provisioning"
	if h.Jobs == nil {
		status = "branching"
	}
	branchInstance := domain.DatabaseInstance{
		ProjectID: project.ID, Name: branchName, Engine: "postgres", Version: parent.Version, Tier: parent.Tier, Region: parent.Region,
		Status: status, PoolingEnabled: parent.PoolingEnabled, StorageGB: parent.StorageGB, StorageMB: parent.StorageMB,
		ParentDBID: parent.ID, ParentID: parent.ID, BranchName: branchName, BranchPointLSN: lsn, BranchPointInTime: pit,
		ConnectionURI: buildConnectionURI(branchName, parent.PoolingEnabled),
	}
	if parent.Provider == "neon" {
		if !h.neonLive() {
			httputil.WriteError(w, r, http.StatusConflict, "neon_not_configured", "this database lives on Neon but live Neon provisioning is not enabled on this server", nil)
			return
		}
		if err := h.branchNeon(r.Context(), parent, &branchInstance, branchName); err != nil {
			h.Obs.Log("error", "databases", project.ID, httputil.RequestID(r.Context()), "neon branch failed: "+err.Error(), map[string]any{"database_id": parent.ID})
			httputil.WriteError(w, r, http.StatusBadGateway, "neon_branch_failed", "Neon branch creation failed: "+err.Error(), nil)
			return
		}
	}
	branched, err := h.Store.CreateDatabase(r.Context(), branchInstance)
	if err != nil {
		if branchInstance.Provider == "neon" {
			_ = h.Neon.DeleteBranch(r.Context(), branchInstance.ExternalProjectID, branchInstance.ExternalBranchID)
		}
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "database_exists", "a database instance with that branch name already exists", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to branch database", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "database.branched", ResourceType: "database", ResourceID: branched.ID,
		Metadata: map[string]any{"parent_db_id": parent.ID, "branch_point_lsn": lsn},
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "branch "+branchName+" created from "+parent.Name+" at LSN "+lsn, map[string]any{"database_id": branched.ID, "parent_id": parent.ID, "branch_point_lsn": lsn})
	if h.Jobs != nil {
		jobID, _ := h.Jobs.Enqueue(r.Context(), project.ID, "eco.jobs.databases", "db.branch", branched.ID, map[string]any{"parent_db_id": parent.ID, "branch_point_lsn": lsn})
		httputil.WriteJSON(w, http.StatusAccepted, dbWithJob{DatabaseInstance: branched, JobID: jobID})
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, branched)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	dbID := r.PathValue("dbId")
	if existing, gerr := h.Store.GetDatabase(r.Context(), project.ID, dbID); gerr == nil {
		if existing.Provider == "neon" {
			if err := h.deprovisionNeon(r.Context(), project.ID, existing); err != nil {
				if errors.Is(err, errNeonHasBranches) {
					httputil.WriteError(w, r, http.StatusConflict, "database_has_branches", err.Error(), nil)
					return
				}
				h.Obs.Log("error", "databases", project.ID, httputil.RequestID(r.Context()), "neon delete failed: "+err.Error(), map[string]any{"database_id": dbID})
				httputil.WriteError(w, r, http.StatusBadGateway, "neon_delete_failed", "Neon deletion failed: "+err.Error(), nil)
				return
			}
		} else {
			_ = h.provisioner().Deprovision(r.Context(), existing)
		}
	}
	if err := h.Store.DeleteDatabase(r.Context(), project.ID, dbID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "database_not_found", "database instance not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete database", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "database.deleted", ResourceType: "database", ResourceID: dbID,
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "database deleted", map[string]any{"database_id": dbID})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "database_id": dbID})
}
