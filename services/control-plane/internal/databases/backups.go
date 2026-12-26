package databases

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type createBackupRequest struct {
	Label         string `json:"label"`
	BackupType    string `json:"backup_type"`
	BackupFormat  string `json:"backup_format,omitempty"`
	RetentionDays int    `json:"retention_days,omitempty"`
}

// ListBackups: GET /api/v1/projects/{projectId}/databases/{dbId}/backups (viewer+)
func (h *Handler) ListBackups(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	backups, err := h.Store.ListDatabaseBackups(r.Context(), project.ID, db.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list database backups", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"database_id":    db.ID,
		"last_backup_at": db.LastBackupAt,
		"backups":        backups,
		"count":          len(backups),
	})
}

// CreateBackup: POST /api/v1/projects/{projectId}/databases/{dbId}/backups (admin+)
func (h *Handler) CreateBackup(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	if db.Status == "deleting" || db.Status == "failed" {
		httputil.WriteError(w, r, http.StatusConflict, "invalid_database_state", "cannot create backup while database is "+db.Status, nil)
		return
	}
	var req createBackupRequest
	_ = httputil.DecodeJSON(r, &req)
	bType := strings.ToLower(strings.TrimSpace(req.BackupType))
	if bType == "" {
		bType = "manual"
	}
	if bType != "manual" && bType != "scheduled" && bType != "pre_upgrade" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_backup_type", "backup_type must be manual, scheduled, or pre_upgrade", nil)
		return
	}
	bFormat, okFmt := NormalizeBackupFormat(req.BackupFormat)
	if !okFmt {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_backup_format", "backup_format must be logical_sql or pg_basebackup_stub", nil)
		return
	}
	retentionDays := req.RetentionDays
	if retentionDays == 0 {
		retentionDays = 30
	}
	if retentionDays < 1 || retentionDays > 3650 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_retention_days", "retention_days must be between 1 and 3650", nil)
		return
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = fmt.Sprintf("%s-%s", bType, time.Now().UTC().Format("20060102-150405"))
	}
	now := time.Now().UTC()
	backupID := store.NewID("bkp")
	art, err := h.provisioner().CreateBackup(r.Context(), db, backupID, label, BackupOptions{
		BackupFormat:  bFormat,
		RetentionDays: retentionDays,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "backup_error", "failed to snapshot database backup", nil)
		return
	}
	backup, err := h.Store.CreateDatabaseBackup(r.Context(), domain.DatabaseBackup{
		ID:             backupID,
		DatabaseID:     db.ID,
		ProjectID:      project.ID,
		Label:          label,
		Status:         "completed",
		SizeMB:         art.SizeMB,
		WALLSN:         art.WALLSN,
		WALStartLSN:    art.WALStartLSN,
		WALEndLSN:      art.WALEndLSN,
		ArchiveURI:     art.ArchiveURI,
		ChecksumSHA256: art.ChecksumSHA256,
		StorageMode:    art.StorageMode,
		BackupFormat:   art.BackupFormat,
		RetentionDays:  art.RetentionDays,
		BackupType:     bType,
		CreatedBy:      actor.ID,
		CreatedAt:      now,
		CompletedAt:    &now,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create database backup", nil)
		return
	}
	db.LastBackupAt = &now
	if art.WALEndLSN != "" {
		db.WALLSN = art.WALEndLSN
	}
	updatedDB, err := h.Store.UpdateDatabase(r.Context(), db)
	if err == nil {
		db = updatedDB
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "database.backup_created", ResourceType: "database_backup", ResourceID: backup.ID,
		Summary: fmt.Sprintf("created %s backup %s for database %s (%s, %s)", backup.BackupType, backup.Label, db.Name, backup.StorageMode, backup.BackupFormat),
		Metadata: map[string]any{
			"database_id":     db.ID,
			"database_name":   db.Name,
			"wal_lsn":         backup.WALLSN,
			"wal_start_lsn":   backup.WALStartLSN,
			"wal_end_lsn":     backup.WALEndLSN,
			"storage_mode":    backup.StorageMode,
			"backup_format":   backup.BackupFormat,
			"retention_days":  backup.RetentionDays,
			"checksum_sha256": backup.ChecksumSHA256,
			"size_mb":         backup.SizeMB,
		},
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "created database backup "+backup.ID, map[string]any{
		"database_id": db.ID, "wal_start_lsn": backup.WALStartLSN, "wal_end_lsn": backup.WALEndLSN, "storage_mode": backup.StorageMode, "backup_format": backup.BackupFormat,
	})
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"backup":         backup,
		"database_id":    db.ID,
		"last_backup_at": db.LastBackupAt,
	})
}

// VerifyBackup: POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/verify (admin+)
func (h *Handler) VerifyBackup(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	backupID := r.PathValue("backupId")
	backup, err := h.Store.GetDatabaseBackup(r.Context(), project.ID, db.ID, backupID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "backup_not_found", "database backup not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load database backup", nil)
		return
	}

	res, err := h.provisioner().VerifyBackup(r.Context(), db, backup)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "verify_error", "failed to verify database backup", nil)
		return
	}

	if res.Verified && res.ChecksumMatch {
		now := time.Now().UTC()
		backup.VerifiedAt = &now
		updated, uerr := h.Store.UpdateDatabaseBackup(r.Context(), backup)
		if uerr == nil {
			backup = updated
		}
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "db.backup_verified", ResourceType: "database_backup", ResourceID: backup.ID,
		Summary: fmt.Sprintf("verified backup %s for database %s (verified=%v, checksum_match=%v)", backup.Label, db.Name, res.Verified, res.ChecksumMatch),
		Metadata: map[string]any{
			"database_id":    db.ID,
			"backup_id":      backup.ID,
			"verified":       res.Verified,
			"checksum_match": res.ChecksumMatch,
			"details":        res.Details,
		},
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"verified":       res.Verified,
		"checksum_match": res.ChecksumMatch,
		"details":        res.Details,
		"backup":         backup,
	})
}

type restoreDryRunCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass | warn | fail
	Detail string `json:"detail"`
}

// RestoreDryRun: POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore-dry-run (admin+)
// Validates backup status, archive integrity / SHA-256 checksum, WAL LSN metadata, and target DB readiness
// without mutating the live database.
func (h *Handler) RestoreDryRun(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	backupID := r.PathValue("backupId")
	backup, err := h.Store.GetDatabaseBackup(r.Context(), project.ID, db.ID, backupID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "backup_not_found", "database backup not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load database backup", nil)
		return
	}

	checks := make([]restoreDryRunCheck, 0, 4)
	safe := true

	// 1. Backup status check
	if backup.Status == "completed" {
		checks = append(checks, restoreDryRunCheck{
			Name:   "backup_status",
			Status: "pass",
			Detail: "backup status is completed and eligible for restore",
		})
	} else {
		safe = false
		checks = append(checks, restoreDryRunCheck{
			Name:   "backup_status",
			Status: "fail",
			Detail: "only completed backups can be restored (current status: " + backup.Status + ")",
		})
	}

	// 2. Archive integrity & SHA-256 verification
	verifyRes, verr := h.provisioner().VerifyBackup(r.Context(), db, backup)
	if verr != nil {
		safe = false
		checks = append(checks, restoreDryRunCheck{
			Name:   "archive_integrity",
			Status: "fail",
			Detail: "integrity verification error: " + verr.Error(),
		})
	} else if verifyRes.Verified && verifyRes.ChecksumMatch {
		checks = append(checks, restoreDryRunCheck{
			Name:   "archive_integrity",
			Status: "pass",
			Detail: verifyRes.Details,
		})
	} else {
		safe = false
		checks = append(checks, restoreDryRunCheck{
			Name:   "archive_integrity",
			Status: "fail",
			Detail: verifyRes.Details,
		})
	}

	// 3. WAL LSN continuity check
	walStart := backup.WALStartLSN
	walEnd := backup.WALEndLSN
	if walEnd == "" {
		walEnd = backup.WALLSN
	}
	if walStart == "" {
		walStart = walEnd
	}
	if walEnd != "" {
		checks = append(checks, restoreDryRunCheck{
			Name:   "wal_lsn_continuity",
			Status: "pass",
			Detail: fmt.Sprintf("WAL LSN range %s -> %s present", walStart, walEnd),
		})
	} else {
		safe = false
		checks = append(checks, restoreDryRunCheck{
			Name:   "wal_lsn_continuity",
			Status: "fail",
			Detail: "backup is missing WAL LSN coordinates",
		})
	}

	// 4. Target DB readiness check
	if db.Status == "deleting" || db.Status == "failed" {
		safe = false
		checks = append(checks, restoreDryRunCheck{
			Name:   "target_database_readiness",
			Status: "fail",
			Detail: "target database is in non-restorable status: " + db.Status,
		})
	} else if db.Status == "paused" {
		checks = append(checks, restoreDryRunCheck{
			Name:   "target_database_readiness",
			Status: "warn",
			Detail: "target database is paused; restore will resume it automatically",
		})
	} else {
		checks = append(checks, restoreDryRunCheck{
			Name:   "target_database_readiness",
			Status: "pass",
			Detail: "target database " + db.Name + " is ready (" + db.Status + ")",
		})
	}

	estRTO := int(10 + backup.SizeMB*0.25)
	if estRTO < 5 {
		estRTO = 5
	}
	isoLevel := db.IsolationLevel
	if isoLevel == "" {
		isoLevel = "schema"
	}
	bFormat := backup.BackupFormat
	if bFormat == "" {
		bFormat = "logical_sql"
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "database.backup_restore_dry_run", ResourceType: "database_backup", ResourceID: backup.ID,
		Summary: fmt.Sprintf("ran restore dry-run for backup %s on database %s (safe=%v)", backup.Label, db.Name, safe),
		Metadata: map[string]any{
			"database_id":           db.ID,
			"backup_id":             backup.ID,
			"safe_to_restore":       safe,
			"backup_format":         bFormat,
			"isolation_level":       isoLevel,
			"estimated_rto_seconds": estRTO,
		},
	})

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"safe_to_restore":       safe,
		"backup_id":             backup.ID,
		"database_id":           db.ID,
		"backup_format":         bFormat,
		"isolation_level":       isoLevel,
		"wal_start_lsn":         walStart,
		"wal_end_lsn":           walEnd,
		"estimated_rto_seconds": estRTO,
		"checks":                checks,
	})
}

// RestoreBackup: POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore (admin+)
func (h *Handler) RestoreBackup(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	backupID := r.PathValue("backupId")
	backup, err := h.Store.GetDatabaseBackup(r.Context(), project.ID, db.ID, backupID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "backup_not_found", "database backup not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load database backup", nil)
		return
	}
	if backup.Status != "completed" {
		httputil.WriteError(w, r, http.StatusConflict, "backup_not_restorable", "only completed backups can be restored (current status: "+backup.Status+")", nil)
		return
	}
	// Upgrade 38: execute the real restore (checksum verify + psql --single-transaction ON_ERROR_STOP=1)
	// before recording success. Failures are reported and never recorded as a successful restore.
	restoreRes := RestoreResult{Mode: "metadata_only", Details: "provisioner does not support real restore"}
	if restorer, ok := h.provisioner().(BackupRestorer); ok {
		res, rerr := restorer.RestoreBackup(r.Context(), db, backup)
		if rerr != nil {
			status, code := http.StatusBadGateway, "backup_restore_failed"
			switch {
			case errors.Is(rerr, ErrRestoreArtifactMissing):
				status, code = http.StatusConflict, "backup_artifact_missing"
			case errors.Is(rerr, ErrRestoreChecksumMismatch):
				status, code = http.StatusConflict, "backup_checksum_mismatch"
			case errors.Is(rerr, ErrRestoreNoTarget):
				status, code = http.StatusServiceUnavailable, "backup_restore_target_unavailable"
			}
			_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
				OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
				Action: "database.backup_restore_failed", ResourceType: "database_backup", ResourceID: backup.ID,
				Summary:  fmt.Sprintf("restore of database %s from backup %s failed", db.Name, backup.Label),
				Metadata: map[string]any{"database_id": db.ID, "backup_id": backup.ID, "error": rerr.Error()},
			})
			h.Obs.Log("error", "databases", project.ID, httputil.RequestID(r.Context()), "backup restore failed "+backup.ID, map[string]any{"database_id": db.ID, "error": rerr.Error()})
			httputil.WriteError(w, r, status, code, rerr.Error(), nil)
			return
		}
		restoreRes = res
	}
	now := time.Now().UTC()
	if db.Status == "paused" {
		db.Status = "ready"
	}
	db.BranchPointLSN = backup.WALLSN
	updatedDB, err := h.Store.UpdateDatabase(r.Context(), db)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update database after restore", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "database.backup_restored", ResourceType: "database_backup", ResourceID: backup.ID,
		Summary:  fmt.Sprintf("restored database %s from backup %s (%s)", db.Name, backup.Label, backup.WALLSN),
		Metadata: map[string]any{"database_id": db.ID, "backup_id": backup.ID, "wal_lsn": backup.WALLSN},
	})
	h.Obs.Log("info", "databases", project.ID, httputil.RequestID(r.Context()), "restored database "+db.Name+" from backup "+backup.ID, map[string]any{"database_id": db.ID, "backup_id": backup.ID})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"restored":    true,
		"restored_at": now,
		"restore":     restoreRes,
		"database":    updatedDB,
		"backup":      backup,
	})
}
