package databases

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// Upgrade 38: real backup restore.
//
// When a local_fs backup archive exists and a target Postgres connection is configured, restore
// verifies the archive SHA-256, extracts snapshot.sql, and applies it with psql using
// ON_ERROR_STOP=1 inside a single transaction and a bounded timeout. Stub backups (no real dump)
// keep the previous metadata-only behaviour so in-memory / unit-test mode keeps working.

var (
	// ErrRestoreArtifactMissing is returned when a local_fs backup archive is gone.
	ErrRestoreArtifactMissing = errors.New("backup archive not found")
	// ErrRestoreChecksumMismatch is returned when the archive SHA-256 does not match metadata.
	ErrRestoreChecksumMismatch = errors.New("backup archive checksum mismatch")
	// ErrRestoreNoTarget is returned when no Postgres target connection is configured.
	ErrRestoreNoTarget = errors.New("no target postgres connection configured for restore")
	// ErrRestoreFailed is returned when psql fails to apply the dump.
	ErrRestoreFailed = errors.New("backup restore failed")
)

// RestoreResult describes how a restore was performed.
type RestoreResult struct {
	Executed   bool   `json:"executed"`
	Mode       string `json:"mode"` // psql | metadata_only
	DurationMs int64  `json:"duration_ms"`
	Bytes      int    `json:"sql_bytes"`
	Details    string `json:"details"`
}

// BackupRestorer is optionally implemented by provisioners that can execute real restores.
type BackupRestorer interface {
	RestoreBackup(ctx context.Context, db domain.DatabaseInstance, backup domain.DatabaseBackup) (RestoreResult, error)
}

func restoreTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("BACKUP_RESTORE_TIMEOUT")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return 2 * time.Minute
}

const maxRestoreSQLBytes = 512 << 20 // 512 MiB safety bound on extracted dump size

// extractSnapshotSQL verifies the archive checksum (when recorded) and returns snapshot.sql.
func extractSnapshotSQL(backup domain.DatabaseBackup) ([]byte, error) {
	localPath := strings.TrimPrefix(backup.ArchiveURI, "file://")
	f, err := os.Open(localPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrRestoreArtifactMissing, localPath)
		}
		return nil, err
	}
	defer f.Close()
	if backup.ChecksumSHA256 != "" {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return nil, err
		}
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), backup.ChecksumSHA256) {
			return nil, ErrRestoreChecksumMismatch
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("invalid backup archive gzip: %w", err)
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid backup archive tar: %w", err)
		}
		if hdr.Name == "snapshot.sql" {
			data, err := io.ReadAll(io.LimitReader(tr, maxRestoreSQLBytes+1))
			if err != nil {
				return nil, err
			}
			if len(data) > maxRestoreSQLBytes {
				return nil, fmt.Errorf("%w: snapshot exceeds %d bytes", ErrRestoreFailed, maxRestoreSQLBytes)
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("%w: snapshot.sql missing from archive", ErrRestoreArtifactMissing)
}

func (p *StubProvisioner) RestoreBackup(_ context.Context, _ domain.DatabaseInstance, _ domain.DatabaseBackup) (RestoreResult, error) {
	return RestoreResult{Executed: false, Mode: "metadata_only", Details: "stub provisioner: no real dump or target database attached"}, nil
}

// RestoreBackup executes a real psql restore for local_fs archives.
func (p *LocalPostgresProvisioner) RestoreBackup(ctx context.Context, db domain.DatabaseInstance, backup domain.DatabaseBackup) (RestoreResult, error) {
	start := time.Now()
	if backup.StorageMode != "local_fs" || !strings.HasPrefix(backup.ArchiveURI, "file://") {
		return RestoreResult{Executed: false, Mode: "metadata_only", Details: "backup has no local SQL dump artifact (storage_mode=" + backup.StorageMode + ")"}, nil
	}
	if db.ProvisionMode != "local_postgres" {
		return RestoreResult{Executed: false, Mode: "metadata_only", Details: "database is not provisioned on local Postgres"}, nil
	}
	if strings.TrimSpace(p.connString) == "" {
		return RestoreResult{}, ErrRestoreNoTarget
	}
	sqlBytes, err := extractSnapshotSQL(backup)
	if err != nil {
		return RestoreResult{}, err
	}
	psqlPath, err := exec.LookPath("psql")
	if err != nil {
		return RestoreResult{}, fmt.Errorf("%w: psql client not installed", ErrRestoreFailed)
	}

	target := p.connString
	var script strings.Builder
	dedicated := db.IsolationLevel == "database" && db.TenantDB != ""
	if dedicated {
		if !validSchemaIdentRe.MatchString(db.TenantDB) {
			return RestoreResult{}, fmt.Errorf("%w: invalid tenant database identifier", ErrRestoreFailed)
		}
		u, uerr := url.Parse(p.connString)
		if uerr != nil {
			return RestoreResult{}, fmt.Errorf("%w: invalid target connection url", ErrRestoreFailed)
		}
		u.Path = "/" + db.TenantDB
		target = u.String()
		// Dedicated tenant database: reset its public schema inside the restore transaction.
		script.WriteString("DROP SCHEMA IF EXISTS public CASCADE;\nCREATE SCHEMA public;\n")
	} else if db.TenantSchema != "" {
		if !validSchemaIdentRe.MatchString(db.TenantSchema) {
			return RestoreResult{}, fmt.Errorf("%w: invalid tenant schema identifier", ErrRestoreFailed)
		}
		// Drop the tenant schema inside the same transaction so pg_dump output recreates it cleanly;
		// any failure rolls the drop back together with the restore.
		fmt.Fprintf(&script, "DROP SCHEMA IF EXISTS %s CASCADE;\n", db.TenantSchema)
	}
	script.Write(sqlBytes)

	tmp, err := os.CreateTemp("", "popdeploy-restore-*.sql")
	if err != nil {
		return RestoreResult{}, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(script.String()); err != nil {
		_ = tmp.Close()
		return RestoreResult{}, err
	}
	if err := tmp.Close(); err != nil {
		return RestoreResult{}, err
	}

	rctx, cancel := context.WithTimeout(ctx, restoreTimeout())
	defer cancel()
	cmd := exec.CommandContext(rctx, psqlPath, "--no-psqlrc", "--quiet", "--single-transaction",
		"-v", "ON_ERROR_STOP=1", "-f", tmpName, target)
	cmd.Env = append(os.Environ(), "PGCONNECT_TIMEOUT=10")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 2000 {
			msg = msg[len(msg)-2000:]
		}
		if errors.Is(rctx.Err(), context.DeadlineExceeded) {
			return RestoreResult{}, fmt.Errorf("%w: restore timed out after %s", ErrRestoreFailed, restoreTimeout())
		}
		return RestoreResult{}, fmt.Errorf("%w: %v: %s", ErrRestoreFailed, err, msg)
	}
	return RestoreResult{
		Executed:   true,
		Mode:       "psql",
		DurationMs: time.Since(start).Milliseconds(),
		Bytes:      len(sqlBytes),
		Details:    "snapshot.sql applied with psql --single-transaction ON_ERROR_STOP=1 (checksum verified)",
	}, nil
}
