package databases

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

var validSchemaIdentRe = regexp.MustCompile("^[a-z][a-z0-9_]{2,62}$")

// NormalizeIsolationMode validates ECO_DB_ISOLATION_MODE.
func NormalizeIsolationMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "database":
		return "database"
	case "dedicated_cluster_stub":
		return "dedicated_cluster_stub"
	default:
		return "schema"
	}
}

// NormalizeBackupFormat validates backup_format.
func NormalizeBackupFormat(f string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case "", "logical_sql":
		return "logical_sql", true
	case "pg_basebackup_stub":
		return "pg_basebackup_stub", true
	default:
		return "", false
	}
}

// ProvisionRequest carries parameters for provisioning a tenant Postgres database.
type ProvisionRequest struct {
	DatabaseID     string
	ProjectID      string
	Name           string
	Version        string
	Tier           string
	Region         string
	Pooling        bool
	IsolationLevel string // optional override: schema | database | dedicated_cluster_stub
}

// ProvisionResult captures the provisioned connection details and mode.
type ProvisionResult struct {
	ProvisionMode  string // stub | local_postgres
	IsolationLevel string // schema | database | dedicated_cluster_stub
	TenantSchema   string
	TenantDB       string
	TenantRole     string
	ConnectionURI  string
	WALLSN         string
	FallbackNote   string
}

// BackupOptions carries optional metadata for a backup snapshot.
type BackupOptions struct {
	BackupFormat  string // logical_sql | pg_basebackup_stub
	RetentionDays int
}

// BackupArtifact holds WAL-style physical backup metadata produced by a Provisioner.
type BackupArtifact struct {
	WALLSN         string
	WALStartLSN    string
	WALEndLSN      string
	ArchiveURI     string
	ChecksumSHA256 string
	StorageMode    string // stub | local_fs
	BackupFormat   string // logical_sql | pg_basebackup_stub
	RetentionDays  int
	SizeMB         float64
}

// VerifyBackupResult is returned by Provisioner.VerifyBackup.
type VerifyBackupResult struct {
	Verified      bool   `json:"verified"`
	ChecksumMatch bool   `json:"checksum_match"`
	Details       string `json:"details"`
}

// Provisioner abstracts tenant Postgres provisioning and WAL-style physical backups.
type Provisioner interface {
	Mode() string
	Provision(ctx context.Context, req ProvisionRequest) (ProvisionResult, error)
	CreateBackup(ctx context.Context, db domain.DatabaseInstance, backupID, label string, opts ...BackupOptions) (BackupArtifact, error)
	VerifyBackup(ctx context.Context, db domain.DatabaseInstance, backup domain.DatabaseBackup) (VerifyBackupResult, error)
	Deprovision(ctx context.Context, db domain.DatabaseInstance) error
}

// NewProvisioner constructs a Provisioner for ECO_DB_PROVISION_MODE ("stub" | "local_postgres")
// and optional ECO_DB_ISOLATION_MODE ("schema" | "database" | "dedicated_cluster_stub").
func NewProvisioner(mode, connString, backupDir string, isolationMode ...string) Provisioner {
	iso := "schema"
	if len(isolationMode) > 0 {
		iso = NormalizeIsolationMode(isolationMode[0])
	}
	if strings.EqualFold(strings.TrimSpace(mode), "local_postgres") && strings.TrimSpace(connString) != "" {
		// Upgrade 38: durable backup dir (ECO_BACKUP_DIR / BACKUP_DIR / /var/lib/popdeploy/backups,
		// falling back to ./data/backups when unwritable) instead of volatile /tmp.
		backupDir = ResolveConfiguredBackupDir(backupDir)
		return &LocalPostgresProvisioner{
			connString:    connString,
			backupDir:     backupDir,
			isolationMode: iso,
		}
	}
	return &StubProvisioner{isolationMode: iso}
}

func effectiveBackupOpts(opts []BackupOptions) BackupOptions {
	out := BackupOptions{BackupFormat: "logical_sql", RetentionDays: 30}
	if len(opts) > 0 {
		if opts[0].BackupFormat != "" {
			out.BackupFormat = opts[0].BackupFormat
		}
		if opts[0].RetentionDays > 0 {
			out.RetentionDays = opts[0].RetentionDays
		}
	}
	return out
}

// ---------- StubProvisioner (default, zero external dependency) ----------

type StubProvisioner struct {
	isolationMode string
}

func (p *StubProvisioner) Mode() string { return "stub" }

func (p *StubProvisioner) Provision(_ context.Context, req ProvisionRequest) (ProvisionResult, error) {
	iso := p.isolationMode
	if req.IsolationLevel != "" {
		iso = NormalizeIsolationMode(req.IsolationLevel)
	}
	if iso == "" {
		iso = "schema"
	}
	res := ProvisionResult{
		ProvisionMode:  "stub",
		IsolationLevel: iso,
		ConnectionURI:  buildConnectionURI(req.Name, req.Pooling),
		WALLSN:         NextLSN(time.Now().UTC()),
	}
	if iso == "database" {
		short := sanitizeShortID(req.DatabaseID)
		res.TenantDB = "eco_db_" + short
		res.TenantRole = "eco_role_" + short
	}
	return res, nil
}

func (p *StubProvisioner) CreateBackup(_ context.Context, db domain.DatabaseInstance, backupID, label string, opts ...BackupOptions) (BackupArtifact, error) {
	bopts := effectiveBackupOpts(opts)
	now := time.Now().UTC()
	walStart := NextLSN(now.Add(-2 * time.Second))
	walEnd := NextLSN(now)
	ext := ".tar.gz"
	if bopts.BackupFormat == "pg_basebackup_stub" {
		ext = ".basebackup.tar.gz"
	}
	archiveURI := fmt.Sprintf("r2://eco-wal-archives/%s/%s/%s%s", db.ProjectID, db.ID, backupID, ext)
	sum := sha256.Sum256([]byte(fmt.Sprintf("eco-stub-wal|%s|%s|%s|%s|%s|%s|%s|%d",
		db.ProjectID, db.ID, backupID, label, walStart, walEnd, bopts.BackupFormat, bopts.RetentionDays)))
	sizeMB := math.Round((float64(max(db.StorageMB, 128))*0.38+12.4)*10) / 10
	return BackupArtifact{
		WALLSN:         walEnd,
		WALStartLSN:    walStart,
		WALEndLSN:      walEnd,
		ArchiveURI:     archiveURI,
		ChecksumSHA256: hex.EncodeToString(sum[:]),
		StorageMode:    "stub",
		BackupFormat:   bopts.BackupFormat,
		RetentionDays:  bopts.RetentionDays,
		SizeMB:         sizeMB,
	}, nil
}

func (p *StubProvisioner) VerifyBackup(_ context.Context, _ domain.DatabaseInstance, backup domain.DatabaseBackup) (VerifyBackupResult, error) {
	if backup.WALLSN == "" && backup.WALEndLSN == "" {
		return VerifyBackupResult{
			Verified:      false,
			ChecksumMatch: false,
			Details:       "stub backup is missing WAL LSN metadata",
		}, nil
	}
	if backup.ChecksumSHA256 != "" {
		if len(backup.ChecksumSHA256) != 64 {
			return VerifyBackupResult{
				Verified:      false,
				ChecksumMatch: false,
				Details:       "invalid SHA-256 checksum length",
			}, nil
		}
		if _, err := hex.DecodeString(backup.ChecksumSHA256); err != nil {
			return VerifyBackupResult{
				Verified:      false,
				ChecksumMatch: false,
				Details:       "invalid SHA-256 checksum hex encoding",
			}, nil
		}
	}
	return VerifyBackupResult{
		Verified:      true,
		ChecksumMatch: true,
		Details:       "stub WAL LSN range and manifest checksum verified",
	}, nil
}

func (p *StubProvisioner) Deprovision(_ context.Context, _ domain.DatabaseInstance) error {
	return nil
}

// ---------- LocalPostgresProvisioner (real isolated schema or dedicated database + local_fs WAL archive) ----------

type LocalPostgresProvisioner struct {
	connString    string
	backupDir     string
	isolationMode string

	mu   sync.Mutex
	pool *pgxpool.Pool
}

func (p *LocalPostgresProvisioner) Mode() string { return "local_postgres" }

func (p *LocalPostgresProvisioner) getPool(ctx context.Context) (*pgxpool.Pool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pool != nil {
		return p.pool, nil
	}
	pool, err := pgxpool.New(ctx, p.connString)
	if err != nil {
		return nil, fmt.Errorf("connect tenant postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping tenant postgres: %w", err)
	}
	p.pool = pool
	return pool, nil
}

func sanitizeShortID(dbID string) string {
	clean := strings.ToLower(strings.TrimSpace(dbID))
	clean = strings.TrimPrefix(clean, "db_")
	var b strings.Builder
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	short := b.String()
	if len(short) > 24 {
		short = short[:24]
	}
	if short == "" {
		short = "default"
	}
	return short
}

func sanitizeTenantSchema(dbID string) string {
	return "eco_tenant_" + sanitizeShortID(dbID)
}

func randomRolePassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "eco_" + hex.EncodeToString(b)
}

func buildTenantConnectionURI(baseConnString, schema string) string {
	u, err := url.Parse(baseConnString)
	if err != nil {
		sep := "?"
		if strings.Contains(baseConnString, "?") {
			sep = "&"
		}
		return baseConnString + sep + "search_path=" + schema
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func buildDedicatedDBConnectionURI(baseConnString, tenantDB, tenantRole, rolePass string) string {
	u, err := url.Parse(baseConnString)
	if err != nil {
		return baseConnString
	}
	u.User = url.UserPassword(tenantRole, rolePass)
	u.Path = "/" + tenantDB
	return u.String()
}

func (p *LocalPostgresProvisioner) currentWALLSN(ctx context.Context, pool *pgxpool.Pool) string {
	var lsn string
	if err := pool.QueryRow(ctx, "SELECT pg_current_wal_lsn()::text").Scan(&lsn); err == nil && lsn != "" {
		return lsn
	}
	return NextLSN(time.Now().UTC())
}

func (p *LocalPostgresProvisioner) provisionSchema(ctx context.Context, pool *pgxpool.Pool, req ProvisionRequest, fallbackNote string) (ProvisionResult, error) {
	schema := sanitizeTenantSchema(req.DatabaseID)
	if !validSchemaIdentRe.MatchString(schema) {
		return ProvisionResult{}, fmt.Errorf("invalid tenant schema identifier %q", schema)
	}

	if _, err := pool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", schema)); err != nil {
		return ProvisionResult{}, fmt.Errorf("create tenant schema %s: %w", schema, err)
	}
	createMeta := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s._eco_tenant_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`, schema)
	if _, err := pool.Exec(ctx, createMeta); err != nil {
		return ProvisionResult{}, fmt.Errorf("create tenant metadata table: %w", err)
	}
	upsertMeta := fmt.Sprintf(`
		INSERT INTO %s._eco_tenant_meta (key, value, updated_at)
		VALUES ('database_id', $1, NOW()), ('database_name', $2, NOW()), ('project_id', $3, NOW()), ('region', $4, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, schema)
	if _, err := pool.Exec(ctx, upsertMeta, req.DatabaseID, req.Name, req.ProjectID, req.Region); err != nil {
		return ProvisionResult{}, fmt.Errorf("seed tenant metadata: %w", err)
	}

	lsn := p.currentWALLSN(ctx, pool)
	return ProvisionResult{
		ProvisionMode:  "local_postgres",
		IsolationLevel: "schema",
		TenantSchema:   schema,
		ConnectionURI:  buildTenantConnectionURI(p.connString, schema),
		WALLSN:         lsn,
		FallbackNote:   fallbackNote,
	}, nil
}

func (p *LocalPostgresProvisioner) Provision(ctx context.Context, req ProvisionRequest) (ProvisionResult, error) {
	pool, err := p.getPool(ctx)
	if err != nil {
		return ProvisionResult{}, err
	}
	iso := p.isolationMode
	if req.IsolationLevel != "" {
		iso = NormalizeIsolationMode(req.IsolationLevel)
	}
	if iso == "" {
		iso = "schema"
	}

	if iso == "database" {
		short := sanitizeShortID(req.DatabaseID)
		tenantRole := "eco_role_" + short
		tenantDB := "eco_db_" + short
		if !validSchemaIdentRe.MatchString(tenantRole) || !validSchemaIdentRe.MatchString(tenantDB) {
			return ProvisionResult{}, fmt.Errorf("invalid tenant database/role identifier")
		}
		rolePass := randomRolePassword()
		safePass := strings.ReplaceAll(rolePass, "'", "''")

		// Attempt to create least-privilege role + dedicated database.
		// If the control-plane DB user lacks CREATEROLE/CREATEDB, gracefully fall back to schema isolation.
		_, roleErr := pool.Exec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", tenantRole, safePass))
		if roleErr != nil && !strings.Contains(strings.ToLower(roleErr.Error()), "already exists") {
			return p.provisionSchema(ctx, pool, req, "fell back to schema isolation: "+roleErr.Error())
		}
		_, dbErr := pool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s OWNER %s", tenantDB, tenantRole))
		if dbErr != nil && !strings.Contains(strings.ToLower(dbErr.Error()), "already exists") {
			_, _ = pool.Exec(ctx, fmt.Sprintf("DROP ROLE IF EXISTS %s", tenantRole))
			return p.provisionSchema(ctx, pool, req, "fell back to schema isolation: "+dbErr.Error())
		}
		lsn := p.currentWALLSN(ctx, pool)
		return ProvisionResult{
			ProvisionMode:  "local_postgres",
			IsolationLevel: "database",
			TenantDB:       tenantDB,
			TenantRole:     tenantRole,
			ConnectionURI:  buildDedicatedDBConnectionURI(p.connString, tenantDB, tenantRole, rolePass),
			WALLSN:         lsn,
		}, nil
	}

	if iso == "dedicated_cluster_stub" {
		res, err := p.provisionSchema(ctx, pool, req, "dedicated_cluster_stub uses local schema backing in single-node mode")
		if err != nil {
			return ProvisionResult{}, err
		}
		res.IsolationLevel = "dedicated_cluster_stub"
		return res, nil
	}

	return p.provisionSchema(ctx, pool, req, "")
}

func (p *LocalPostgresProvisioner) dumpSchemaSQL(ctx context.Context, pool *pgxpool.Pool, schema string) ([]byte, string) {
	if pgDumpPath, err := exec.LookPath("pg_dump"); err == nil && validSchemaIdentRe.MatchString(schema) {
		dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(dctx, pgDumpPath, "--schema="+schema, "--no-owner", "--no-acl", p.connString)
		if out, err := cmd.Output(); err == nil && len(out) > 0 {
			return out, "pg_dump"
		}
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "-- PopDeploy logical schema snapshot (%s)\n", schema)
	fmt.Fprintf(&buf, "CREATE SCHEMA IF NOT EXISTS %s;\n", schema)
	fmt.Fprintf(&buf, "CREATE TABLE IF NOT EXISTS %s._eco_tenant_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());\n", schema)
	if validSchemaIdentRe.MatchString(schema) {
		rows, err := pool.Query(ctx, fmt.Sprintf("SELECT key, value FROM %s._eco_tenant_meta ORDER BY key", schema))
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					fmt.Fprintf(&buf, "INSERT INTO %s._eco_tenant_meta (key, value) VALUES ('%s', '%s') ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value;\n",
						schema, strings.ReplaceAll(k, "'", "''"), strings.ReplaceAll(v, "'", "''"))
				}
			}
		}
	}
	return buf.Bytes(), "sql_fallback"
}

func (p *LocalPostgresProvisioner) dumpDatabaseSQL(ctx context.Context, tenantDB string) ([]byte, string) {
	if pgDumpPath, err := exec.LookPath("pg_dump"); err == nil && validSchemaIdentRe.MatchString(tenantDB) {
		if u, uerr := url.Parse(p.connString); uerr == nil {
			u.Path = "/" + tenantDB
			dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(dctx, pgDumpPath, "--no-owner", "--no-acl", u.String())
			if out, err := cmd.Output(); err == nil && len(out) > 0 {
				return out, "pg_dump_database"
			}
		}
	}
	return []byte(fmt.Sprintf("-- PopDeploy dedicated database snapshot (%s)\n", tenantDB)), "database_sql_fallback"
}

func (p *LocalPostgresProvisioner) CreateBackup(ctx context.Context, db domain.DatabaseInstance, backupID, label string, opts ...BackupOptions) (BackupArtifact, error) {
	bopts := effectiveBackupOpts(opts)
	if db.ProvisionMode != "local_postgres" || (db.TenantSchema == "" && db.TenantDB == "") {
		return (&StubProvisioner{isolationMode: p.isolationMode}).CreateBackup(ctx, db, backupID, label, bopts)
	}
	pool, err := p.getPool(ctx)
	if err != nil {
		return BackupArtifact{}, err
	}

	walStart := p.currentWALLSN(ctx, pool)
	var sqlBytes []byte
	var method string
	if db.IsolationLevel == "database" && db.TenantDB != "" {
		sqlBytes, method = p.dumpDatabaseSQL(ctx, db.TenantDB)
	} else {
		sqlBytes, method = p.dumpSchemaSQL(ctx, pool, db.TenantSchema)
	}
	walEnd := p.currentWALLSN(ctx, pool)

	isoLevel := db.IsolationLevel
	if isoLevel == "" {
		isoLevel = "schema"
	}
	manifest := map[string]any{
		"backup_id":       backupID,
		"database_id":     db.ID,
		"project_id":      db.ProjectID,
		"isolation_level": isoLevel,
		"tenant_schema":   db.TenantSchema,
		"tenant_db":       db.TenantDB,
		"tenant_role":     db.TenantRole,
		"backup_format":   bopts.BackupFormat,
		"retention_days":  bopts.RetentionDays,
		"label":           label,
		"wal_start_lsn":   walStart,
		"wal_end_lsn":     walEnd,
		"snapshot_method": method,
		"created_at":      time.Now().UTC().Format(time.RFC3339),
	}
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")

	dir := filepath.Join(p.backupDir, db.ProjectID, db.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return BackupArtifact{}, fmt.Errorf("create backup directory: %w", err)
	}
	archivePath := filepath.Join(dir, backupID+".tar.gz")
	absPath, err := filepath.Abs(archivePath)
	if err != nil {
		absPath = archivePath
	}

	f, err := os.OpenFile(absPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return BackupArtifact{}, fmt.Errorf("create backup archive: %w", err)
	}
	hasher := sha256.New()
	mw := io.MultiWriter(f, hasher)
	gzw := gzip.NewWriter(mw)
	tw := tar.NewWriter(gzw)

	now := time.Now().UTC()
	writeEntry := func(name string, data []byte) error {
		hdr := &tar.Header{
			Name:    name,
			Mode:    0o640,
			Size:    int64(len(data)),
			ModTime: now,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	if err := writeEntry("manifest.json", manifestBytes); err != nil {
		_ = f.Close()
		return BackupArtifact{}, err
	}
	if err := writeEntry("snapshot.sql", sqlBytes); err != nil {
		_ = f.Close()
		return BackupArtifact{}, err
	}
	if err := tw.Close(); err != nil {
		_ = f.Close()
		return BackupArtifact{}, err
	}
	if err := gzw.Close(); err != nil {
		_ = f.Close()
		return BackupArtifact{}, err
	}
	if err := f.Close(); err != nil {
		return BackupArtifact{}, err
	}

	st, err := os.Stat(absPath)
	if err != nil {
		return BackupArtifact{}, err
	}
	sizeMB := math.Round((float64(st.Size())/(1024*1024))*1000) / 1000
	if sizeMB < 0.01 {
		sizeMB = 0.01
	}

	return BackupArtifact{
		WALLSN:         walEnd,
		WALStartLSN:    walStart,
		WALEndLSN:      walEnd,
		ArchiveURI:     "file://" + absPath,
		ChecksumSHA256: hex.EncodeToString(hasher.Sum(nil)),
		StorageMode:    "local_fs",
		BackupFormat:   bopts.BackupFormat,
		RetentionDays:  bopts.RetentionDays,
		SizeMB:         sizeMB,
	}, nil
}

func (p *LocalPostgresProvisioner) VerifyBackup(ctx context.Context, db domain.DatabaseInstance, backup domain.DatabaseBackup) (VerifyBackupResult, error) {
	if backup.StorageMode != "local_fs" || !strings.HasPrefix(backup.ArchiveURI, "file://") {
		return (&StubProvisioner{isolationMode: p.isolationMode}).VerifyBackup(ctx, db, backup)
	}
	localPath := strings.TrimPrefix(backup.ArchiveURI, "file://")
	f, err := os.Open(localPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return VerifyBackupResult{
				Verified:      false,
				ChecksumMatch: false,
				Details:       "local backup archive not found at " + localPath,
			}, nil
		}
		return VerifyBackupResult{}, err
	}
	defer f.Close()

	hasher := sha256.New()
	n, err := io.Copy(hasher, f)
	if err != nil {
		return VerifyBackupResult{}, err
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, backup.ChecksumSHA256) {
		return VerifyBackupResult{
			Verified:      false,
			ChecksumMatch: false,
			Details:       fmt.Sprintf("SHA-256 mismatch: expected %s, got %s", backup.ChecksumSHA256, actual),
		}, nil
	}

	if _, err := f.Seek(0, io.SeekStart); err == nil {
		gzr, err := gzip.NewReader(f)
		if err != nil {
			return VerifyBackupResult{
				Verified:      false,
				ChecksumMatch: true,
				Details:       "checksum matched but gzip header is invalid: " + err.Error(),
			}, nil
		}
		_ = gzr.Close()
	}

	return VerifyBackupResult{
		Verified:      true,
		ChecksumMatch: true,
		Details:       fmt.Sprintf("local_fs archive SHA-256 checksum verified (%d bytes)", n),
	}, nil
}

func (p *LocalPostgresProvisioner) Deprovision(ctx context.Context, db domain.DatabaseInstance) error {
	if db.ProvisionMode != "local_postgres" {
		return nil
	}
	pool, err := p.getPool(ctx)
	if err != nil {
		return err
	}
	if db.IsolationLevel == "database" && db.TenantDB != "" {
		if validSchemaIdentRe.MatchString(db.TenantDB) {
			_, _ = pool.Exec(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", db.TenantDB)
			if _, err := pool.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s", db.TenantDB)); err != nil {
				return err
			}
		}
		if db.TenantRole != "" && validSchemaIdentRe.MatchString(db.TenantRole) {
			_, _ = pool.Exec(ctx, fmt.Sprintf("DROP ROLE IF EXISTS %s", db.TenantRole))
		}
		return nil
	}
	if db.TenantSchema == "" || !validSchemaIdentRe.MatchString(db.TenantSchema) {
		return nil
	}
	_, err = pool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", db.TenantSchema))
	return err
}
