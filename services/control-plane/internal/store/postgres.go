package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 15
	ApplyPoolTuning(cfg, PoolTuningFromEnv())
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &PostgresStore{pool: pool}, nil
}

func (s *PostgresStore) Close()                         { s.pool.Close() }
func (s *PostgresStore) BackendName() string            { return "postgres" }
func (s *PostgresStore) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func mapPGError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}

func (s *PostgresStore) FindOrCreateUser(ctx context.Context, email, name string) (domain.User, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if u, err := s.GetUserByEmail(ctx, norm); err == nil {
		return u, nil
	}
	if strings.TrimSpace(name) == "" {
		name = strings.Split(norm, "@")[0]
	}
	u := domain.User{ID: NewID("usr"), Email: norm, Name: strings.TrimSpace(name), CreatedAt: time.Now().UTC()}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (id, email, name, avatar_url, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$5)`,
		u.ID, u.Email, u.Name, u.AvatarURL, u.CreatedAt,
	)
	return u, mapPGError(err)
}

func (s *PostgresStore) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	var u domain.User
	err := s.pool.QueryRow(ctx, `SELECT id, email, name, avatar_url, COALESCE(password_hash, ''), created_at, email_verified, email_verified_at, sessions_valid_after FROM users WHERE id=$1`, id).
		Scan(&u.ID, &u.Email, &u.Name, &u.AvatarURL, &u.PasswordHash, &u.CreatedAt, &u.EmailVerified, &u.EmailVerifiedAt, &u.SessionsValidAfter)
	u.HasPassword = u.PasswordHash != ""
	return u, mapPGError(err)
}

func (s *PostgresStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	var u domain.User
	err := s.pool.QueryRow(ctx, `SELECT id, email, name, avatar_url, COALESCE(password_hash, ''), created_at, email_verified, email_verified_at, sessions_valid_after FROM users WHERE LOWER(email)=LOWER($1)`, email).
		Scan(&u.ID, &u.Email, &u.Name, &u.AvatarURL, &u.PasswordHash, &u.CreatedAt, &u.EmailVerified, &u.EmailVerifiedAt, &u.SessionsValidAfter)
	u.HasPassword = u.PasswordHash != ""
	return u, mapPGError(err)
}

func (s *PostgresStore) ListUserMemberships(ctx context.Context, userID string) ([]domain.OrgMembership, error) {
	rows, err := s.pool.Query(ctx, `SELECT o.id, o.name, o.slug, m.role, m.joined_at FROM organization_members m JOIN organizations o ON o.id = m.org_id WHERE m.user_id=$1 ORDER BY o.name`, userID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.OrgMembership, 0)
	for rows.Next() {
		var m domain.OrgMembership
		if err := rows.Scan(&m.OrgID, &m.OrgName, &m.OrgSlug, &m.Role, &m.JoinedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetOrgMemberRole(ctx context.Context, orgID, userID string) (domain.OrgRole, error) {
	var role domain.OrgRole
	err := s.pool.QueryRow(ctx, `SELECT role FROM organization_members WHERE org_id=$1 AND user_id=$2`, orgID, userID).Scan(&role)
	return role, mapPGError(err)
}

func (s *PostgresStore) ListOrgMembers(ctx context.Context, orgID string) ([]domain.MemberRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT m.org_id, m.user_id, u.email, u.name, m.role, m.joined_at FROM organization_members m JOIN users u ON u.id = m.user_id WHERE m.org_id=$1 ORDER BY u.email`, orgID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.MemberRecord, 0)
	for rows.Next() {
		var m domain.MemberRecord
		if err := rows.Scan(&m.OrgID, &m.UserID, &m.Email, &m.Name, &m.Role, &m.JoinedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpsertOrgMember(ctx context.Context, orgID, userID string, role domain.OrgRole) (domain.MemberRecord, error) {
	_, err := s.pool.Exec(ctx, `INSERT INTO organization_members (org_id, user_id, role) VALUES ($1,$2,$3) ON CONFLICT (org_id, user_id) DO UPDATE SET role=EXCLUDED.role`, orgID, userID, role)
	if err != nil {
		return domain.MemberRecord{}, mapPGError(err)
	}
	var m domain.MemberRecord
	err = s.pool.QueryRow(ctx, `SELECT m.org_id, m.user_id, u.email, u.name, m.role, m.joined_at FROM organization_members m JOIN users u ON u.id = m.user_id WHERE m.org_id=$1 AND m.user_id=$2`, orgID, userID).
		Scan(&m.OrgID, &m.UserID, &m.Email, &m.Name, &m.Role, &m.JoinedAt)
	return m, mapPGError(err)
}

func (s *PostgresStore) RemoveOrgMember(ctx context.Context, orgID, userID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM organization_members WHERE org_id=$1 AND user_id=$2`, orgID, userID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) CountOrgOwners(ctx context.Context, orgID string) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM organization_members WHERE org_id=$1 AND role='owner'`, orgID).Scan(&count)
	return count, mapPGError(err)
}

func (s *PostgresStore) ListOrgsForUser(ctx context.Context, userID string) ([]domain.Organization, error) {
	rows, err := s.pool.Query(ctx, `SELECT o.id, o.name, o.slug, o.plan, m.role, o.created_at, o.updated_at FROM organizations o JOIN organization_members m ON m.org_id = o.id WHERE m.user_id=$1 ORDER BY o.name`, userID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.Organization, 0)
	for rows.Next() {
		var o domain.Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.Plan, &o.Role, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetOrg(ctx context.Context, orgID string) (domain.Organization, error) {
	var o domain.Organization
	err := s.pool.QueryRow(ctx, `SELECT id, name, slug, plan, created_at, updated_at FROM organizations WHERE id=$1`, orgID).
		Scan(&o.ID, &o.Name, &o.Slug, &o.Plan, &o.CreatedAt, &o.UpdatedAt)
	return o, mapPGError(err)
}

func (s *PostgresStore) CreateOrg(ctx context.Context, org domain.Organization, ownerUserID string) (domain.Organization, error) {
	if org.ID == "" {
		org.ID = NewID("org")
	}
	if org.Plan == "" {
		org.Plan = "pro"
	}
	now := time.Now().UTC()
	org.CreatedAt, org.UpdatedAt, org.Role = now, now, domain.RoleOwner
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Organization{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO organizations (id, name, slug, plan, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$5)`, org.ID, org.Name, org.Slug, org.Plan, now); err != nil {
		return domain.Organization{}, mapPGError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO organization_members (org_id, user_id, role, joined_at) VALUES ($1,$2,'owner',$3)`, org.ID, ownerUserID, now); err != nil {
		return domain.Organization{}, mapPGError(err)
	}
	return org, tx.Commit(ctx)
}

func (s *PostgresStore) UpdateOrg(ctx context.Context, org domain.Organization) (domain.Organization, error) {
	var out domain.Organization
	err := s.pool.QueryRow(ctx, `UPDATE organizations SET name=COALESCE(NULLIF($2,''),name), plan=COALESCE(NULLIF($3,''),plan), slug=COALESCE(NULLIF($4,''),slug), updated_at=NOW() WHERE id=$1 RETURNING id, name, slug, plan, created_at, updated_at`,
		org.ID, org.Name, org.Plan, org.Slug).Scan(&out.ID, &out.Name, &out.Slug, &out.Plan, &out.CreatedAt, &out.UpdatedAt)
	return out, mapPGError(err)
}

func (s *PostgresStore) DeleteOrg(ctx context.Context, orgID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM organizations WHERE id=$1`, orgID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListProjectsByOrg(ctx context.Context, orgID string) ([]domain.Project, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+projectCols+` FROM projects WHERE org_id=$1 ORDER BY name`, orgID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetProject(ctx context.Context, projectID string) (domain.Project, error) {
	p, err := scanProject(s.pool.QueryRow(ctx, `SELECT `+projectCols+` FROM projects WHERE id=$1`, projectID))
	return p, mapPGError(err)
}

func (s *PostgresStore) CreateProject(ctx context.Context, p domain.Project) (domain.Project, error) {
	if p.ID == "" {
		p.ID = NewID("prj")
	}
	if p.Region == "" {
		p.Region = "auto"
	}
	if p.PlatformVersion == "" {
		p.PlatformVersion = "2.4.0"
	}
	if p.Status == "" {
		p.Status = "active"
	}
	if p.PrimaryRegion == "" {
		p.PrimaryRegion = "global-edge"
	}
	if p.DataResidency == "" {
		p.DataResidency = "any"
	}
	now := time.Now().UTC()
	p.CreatedAt, p.UpdatedAt = now, now
	_, err := s.pool.Exec(ctx, `INSERT INTO projects (id, org_id, name, slug, region, platform_version, status, primary_region, data_residency, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10)`,
		p.ID, p.OrgID, p.Name, p.Slug, p.Region, p.PlatformVersion, p.Status, p.PrimaryRegion, p.DataResidency, now)
	return p, mapPGError(err)
}

func (s *PostgresStore) UpdateProject(ctx context.Context, p domain.Project) (domain.Project, error) {
	var out domain.Project
	var metaArg any
	if p.Metadata != nil {
		metaArg, _ = json.Marshal(p.Metadata)
	}
	out, err := scanProject(s.pool.QueryRow(ctx, `UPDATE projects SET name=COALESCE(NULLIF($2,''),name), region=COALESCE(NULLIF($3,''),region), platform_version=COALESCE(NULLIF($4,''),platform_version), status=COALESCE(NULLIF($5,''),status), slug=COALESCE(NULLIF($6,''),slug), metadata=COALESCE($7::jsonb, metadata), updated_at=NOW() WHERE id=$1 RETURNING `+projectCols,
		p.ID, p.Name, p.Region, p.PlatformVersion, p.Status, p.Slug, metaArg))
	return out, mapPGError(err)
}

func (s *PostgresStore) DeleteProject(ctx context.Context, projectID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, projectID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListDeployments(ctx context.Context, projectID string) ([]domain.Deployment, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, project_id, target, environment, branch, commit_sha, commit_message, preview_url, status, created_by, created_at, finished_at, pr_number, is_preview, archived_at, COALESCE(bundle_id, ''), manifest_json, COALESCE(bundle_sha256, ''), COALESCE(placed_region, ''), COALESCE(placement_reason, ''), COALESCE(git_branch, ''), COALESCE(git_commit_sha, ''), COALESCE(git_commit_message, ''), COALESCE(trigger_source, 'manual') FROM deployments WHERE project_id=$1 ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.Deployment, 0)
	for rows.Next() {
		var d domain.Deployment
		var manifestRaw []byte
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Target, &d.Environment, &d.Branch, &d.CommitSHA, &d.CommitMessage, &d.PreviewURL, &d.Status, &d.CreatedBy, &d.CreatedAt, &d.FinishedAt, &d.PRNumber, &d.IsPreview, &d.ArchivedAt, &d.BundleID, &manifestRaw, &d.BundleSHA256, &d.PlacedRegion, &d.PlacementReason, &d.GitBranch, &d.GitCommitSHA, &d.GitCommitMessage, &d.TriggerSource); err != nil {
			return nil, err
		}
		if len(manifestRaw) > 0 && string(manifestRaw) != "null" {
			_ = json.Unmarshal(manifestRaw, &d.ManifestJSON)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetDeployment(ctx context.Context, projectID, deploymentID string) (domain.Deployment, error) {
	var d domain.Deployment
	var manifestRaw []byte
	err := s.pool.QueryRow(ctx, `SELECT id, project_id, target, environment, branch, commit_sha, commit_message, preview_url, status, created_by, created_at, finished_at, pr_number, is_preview, archived_at, COALESCE(bundle_id, ''), manifest_json, COALESCE(bundle_sha256, ''), COALESCE(placed_region, ''), COALESCE(placement_reason, ''), COALESCE(git_branch, ''), COALESCE(git_commit_sha, ''), COALESCE(git_commit_message, ''), COALESCE(trigger_source, 'manual') FROM deployments WHERE project_id=$1 AND id=$2`, projectID, deploymentID).
		Scan(&d.ID, &d.ProjectID, &d.Target, &d.Environment, &d.Branch, &d.CommitSHA, &d.CommitMessage, &d.PreviewURL, &d.Status, &d.CreatedBy, &d.CreatedAt, &d.FinishedAt, &d.PRNumber, &d.IsPreview, &d.ArchivedAt, &d.BundleID, &manifestRaw, &d.BundleSHA256, &d.PlacedRegion, &d.PlacementReason, &d.GitBranch, &d.GitCommitSHA, &d.GitCommitMessage, &d.TriggerSource)
	if err == nil && len(manifestRaw) > 0 && string(manifestRaw) != "null" {
		_ = json.Unmarshal(manifestRaw, &d.ManifestJSON)
	}
	return d, mapPGError(err)
}

func (s *PostgresStore) CreateDeployment(ctx context.Context, d domain.Deployment) (domain.Deployment, error) {
	if d.ID == "" {
		d.ID = NewID("dep")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	var bundleID *string
	if d.BundleID != "" {
		v := d.BundleID
		bundleID = &v
	}
	var bundleSHA *string
	if d.BundleSHA256 != "" {
		v := d.BundleSHA256
		bundleSHA = &v
	}
	var manifestBytes []byte
	if len(d.ManifestJSON) > 0 {
		manifestBytes, _ = json.Marshal(d.ManifestJSON)
	}
	if d.TriggerSource == "" {
		d.TriggerSource = "manual"
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO deployments (id, project_id, target, environment, branch, commit_sha, commit_message, preview_url, status, created_by, created_at, finished_at, pr_number, is_preview, archived_at, bundle_id, manifest_json, bundle_sha256, placed_region, placement_reason, git_branch, git_commit_sha, git_commit_message, trigger_source) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)`,
		d.ID, d.ProjectID, d.Target, d.Environment, d.Branch, d.CommitSHA, d.CommitMessage, d.PreviewURL, d.Status, d.CreatedBy, d.CreatedAt, d.FinishedAt, d.PRNumber, d.IsPreview, d.ArchivedAt, bundleID, manifestBytes, bundleSHA, d.PlacedRegion, d.PlacementReason, d.GitBranch, d.GitCommitSHA, d.GitCommitMessage, d.TriggerSource)
	return d, mapPGError(err)
}

func (s *PostgresStore) UpdateDeployment(ctx context.Context, d domain.Deployment) (domain.Deployment, error) {
	var bundleID *string
	if d.BundleID != "" {
		v := d.BundleID
		bundleID = &v
	}
	var bundleSHA *string
	if d.BundleSHA256 != "" {
		v := d.BundleSHA256
		bundleSHA = &v
	}
	var manifestBytes []byte
	if len(d.ManifestJSON) > 0 {
		manifestBytes, _ = json.Marshal(d.ManifestJSON)
	}
	_, err := s.pool.Exec(ctx, `UPDATE deployments SET status=$2, finished_at=$3, archived_at=$4, bundle_id=COALESCE($5, bundle_id), manifest_json=COALESCE($6, manifest_json), bundle_sha256=COALESCE($7, bundle_sha256) WHERE id=$1`,
		d.ID, d.Status, d.FinishedAt, d.ArchivedAt, bundleID, manifestBytes, bundleSHA)
	return d, mapPGError(err)
}

func (s *PostgresStore) ListBuckets(ctx context.Context, projectID string) ([]domain.R2Bucket, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, project_id, name, jurisdiction, public_access, custom_domain, object_count, total_size_bytes, created_at, COALESCE(placed_region,''), COALESCE(placement_reason,'') FROM r2_buckets WHERE project_id=$1 ORDER BY name`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.R2Bucket, 0)
	for rows.Next() {
		var b domain.R2Bucket
		if err := rows.Scan(&b.ID, &b.ProjectID, &b.Name, &b.Jurisdiction, &b.PublicAccess, &b.CustomDomain, &b.ObjectCount, &b.TotalSizeBytes, &b.CreatedAt, &b.PlacedRegion, &b.PlacementReason); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetBucket(ctx context.Context, projectID, bucketID string) (domain.R2Bucket, error) {
	var b domain.R2Bucket
	err := s.pool.QueryRow(ctx, `SELECT id, project_id, name, jurisdiction, public_access, custom_domain, object_count, total_size_bytes, created_at, COALESCE(placed_region,''), COALESCE(placement_reason,'') FROM r2_buckets WHERE project_id=$1 AND id=$2`, projectID, bucketID).
		Scan(&b.ID, &b.ProjectID, &b.Name, &b.Jurisdiction, &b.PublicAccess, &b.CustomDomain, &b.ObjectCount, &b.TotalSizeBytes, &b.CreatedAt, &b.PlacedRegion, &b.PlacementReason)
	return b, mapPGError(err)
}

func (s *PostgresStore) CreateBucket(ctx context.Context, b domain.R2Bucket) (domain.R2Bucket, error) {
	if b.ID == "" {
		b.ID = NewID("bkt")
	}
	b.CreatedAt = time.Now().UTC()
	_, err := s.pool.Exec(ctx, `INSERT INTO r2_buckets (id, project_id, name, jurisdiction, public_access, custom_domain, object_count, total_size_bytes, created_at, placed_region, placement_reason) VALUES ($1,$2,$3,$4,$5,$6,0,0,$7,$8,$9)`,
		b.ID, b.ProjectID, b.Name, b.Jurisdiction, b.PublicAccess, b.CustomDomain, b.CreatedAt, b.PlacedRegion, b.PlacementReason)
	return b, mapPGError(err)
}

func (s *PostgresStore) DeleteBucket(ctx context.Context, projectID, bucketID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM r2_buckets WHERE project_id=$1 AND id=$2`, projectID, bucketID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListObjects(ctx context.Context, bucketID string) ([]domain.R2Object, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, bucket_id, object_key, content_type, size_bytes, etag, uploaded_by, uploaded_at FROM r2_objects WHERE bucket_id=$1 ORDER BY object_key`, bucketID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.R2Object, 0)
	for rows.Next() {
		var o domain.R2Object
		if err := rows.Scan(&o.ID, &o.BucketID, &o.ObjectKey, &o.ContentType, &o.SizeBytes, &o.ETag, &o.UploadedBy, &o.UploadedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpsertObject(ctx context.Context, obj domain.R2Object) (domain.R2Object, error) {
	if obj.ID == "" {
		obj.ID = NewID("obj")
	}
	if obj.UploadedAt.IsZero() {
		obj.UploadedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO r2_objects (id, bucket_id, object_key, content_type, size_bytes, etag, uploaded_by, uploaded_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (bucket_id, object_key) DO UPDATE SET content_type=EXCLUDED.content_type, size_bytes=EXCLUDED.size_bytes, etag=EXCLUDED.etag, uploaded_at=EXCLUDED.uploaded_at`,
		obj.ID, obj.BucketID, obj.ObjectKey, obj.ContentType, obj.SizeBytes, obj.ETag, obj.UploadedBy, obj.UploadedAt)
	if err != nil {
		return domain.R2Object{}, mapPGError(err)
	}
	_, _ = s.pool.Exec(ctx, `UPDATE r2_buckets SET object_count=(SELECT COUNT(*) FROM r2_objects WHERE bucket_id=$1), total_size_bytes=COALESCE((SELECT SUM(size_bytes) FROM r2_objects WHERE bucket_id=$1),0) WHERE id=$1`, obj.BucketID)
	return obj, nil
}

func (s *PostgresStore) DeleteObject(ctx context.Context, bucketID, objectKey string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM r2_objects WHERE bucket_id=$1 AND object_key=$2`, bucketID, objectKey)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, _ = s.pool.Exec(ctx, `UPDATE r2_buckets SET object_count=(SELECT COUNT(*) FROM r2_objects WHERE bucket_id=$1), total_size_bytes=COALESCE((SELECT SUM(size_bytes) FROM r2_objects WHERE bucket_id=$1),0) WHERE id=$1`, bucketID)
	return nil
}

func (s *PostgresStore) ListDatabases(ctx context.Context, projectID string) ([]domain.DatabaseInstance, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+dbCols+` FROM database_instances WHERE project_id=$1 ORDER BY name`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.DatabaseInstance, 0)
	for rows.Next() {
		db, err := scanDatabase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, db)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	ptrs := make([]*domain.DatabaseInstance, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	if err := s.attachNeonMeta(ctx, ptrs); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *PostgresStore) GetDatabase(ctx context.Context, projectID, dbID string) (domain.DatabaseInstance, error) {
	db, err := scanDatabase(s.pool.QueryRow(ctx, `SELECT `+dbCols+` FROM database_instances WHERE project_id=$1 AND id=$2`, projectID, dbID))
	if err != nil {
		return db, mapPGError(err)
	}
	if err := s.attachNeonMeta(ctx, []*domain.DatabaseInstance{&db}); err != nil {
		return db, err
	}
	return db, nil
}

func (s *PostgresStore) CreateDatabase(ctx context.Context, db domain.DatabaseInstance) (domain.DatabaseInstance, error) {
	if db.ID == "" {
		db.ID = NewID("db")
	}
	db.CreatedAt = time.Now().UTC()
	db.MaskedURI = MaskURI(db.ConnectionURI)
	if db.ParentID == "" {
		db.ParentID = db.ParentDBID
	}
	if db.ParentDBID == "" {
		db.ParentDBID = db.ParentID
	}
	if db.StorageMB == 0 {
		db.StorageMB = db.StorageGB * 1024
	}
	if db.ProvisionMode == "" {
		db.ProvisionMode = "stub"
	}
	if db.IsolationLevel == "" {
		db.IsolationLevel = "schema"
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO database_instances (id, project_id, name, engine, version, tier, region, status, pooling_enabled, storage_gb, parent_db_id, connection_uri, created_at, parent_id, branch_name, branch_point_lsn, branch_point_in_time, paused_at, resumed_at, storage_mb, last_backup_at, wal_lsn, provision_mode, tenant_schema, failover_region, placement_score, placement_reason, isolation_level, tenant_db, tenant_role) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30)`,
		db.ID, db.ProjectID, db.Name, db.Engine, db.Version, db.Tier, db.Region, db.Status, db.PoolingEnabled, db.StorageGB, db.ParentDBID, db.ConnectionURI, db.CreatedAt,
		db.ParentID, db.BranchName, db.BranchPointLSN, db.BranchPointInTime, db.PausedAt, db.ResumedAt, db.StorageMB, db.LastBackupAt, db.WALLSN,
		db.ProvisionMode, db.TenantSchema, db.FailoverRegion, db.PlacementScore, db.PlacementReason, db.IsolationLevel, db.TenantDB, db.TenantRole)
	if err != nil {
		return db, mapPGError(err)
	}
	NormalizeDatabaseProvider(&db)
	if err := s.SetDatabaseProviderMeta(ctx, db); err != nil {
		return db, err
	}
	return db, nil
}

func (s *PostgresStore) UpdateDatabase(ctx context.Context, db domain.DatabaseInstance) (domain.DatabaseInstance, error) {
	_, err := s.pool.Exec(ctx, `UPDATE database_instances SET status=$2, pooling_enabled=$3, tier=$4, paused_at=$5, resumed_at=$6, wal_lsn=$7, last_backup_at=$8, storage_mb=$9 WHERE id=$1`,
		db.ID, db.Status, db.PoolingEnabled, db.Tier, db.PausedAt, db.ResumedAt, db.WALLSN, db.LastBackupAt, db.StorageMB)
	db.MaskedURI = MaskURI(db.ConnectionURI)
	return db, mapPGError(err)
}

func (s *PostgresStore) DeleteDatabase(ctx context.Context, projectID, dbID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM database_instances WHERE project_id=$1 AND id=$2`, projectID, dbID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListUpgradeReleases(ctx context.Context) ([]domain.UpgradeRelease, error) {
	rows, err := s.pool.Query(ctx, `SELECT version, channel, min_compatible_version, breaking, summary, release_notes, released_at FROM upgrade_releases ORDER BY version DESC`)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.UpgradeRelease, 0)
	for rows.Next() {
		var r domain.UpgradeRelease
		if err := rows.Scan(&r.Version, &r.Channel, &r.MinCompatibleVersion, &r.Breaking, &r.Summary, &r.ReleaseNotes, &r.ReleasedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetUpgradeRelease(ctx context.Context, version string) (domain.UpgradeRelease, error) {
	var r domain.UpgradeRelease
	err := s.pool.QueryRow(ctx, `SELECT version, channel, min_compatible_version, breaking, summary, release_notes, released_at FROM upgrade_releases WHERE version=$1`, version).
		Scan(&r.Version, &r.Channel, &r.MinCompatibleVersion, &r.Breaking, &r.Summary, &r.ReleaseNotes, &r.ReleasedAt)
	return r, mapPGError(err)
}

func (s *PostgresStore) ListUpgradeRuns(ctx context.Context, projectID string) ([]domain.UpgradeRun, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, project_id, from_version, to_version, strategy, status, steps, initiated_by, started_at, completed_at, auto_advance, current_stage, traffic_percent, awaiting_advance, job_id, health, logs FROM upgrade_runs WHERE project_id=$1 ORDER BY started_at DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.UpgradeRun, 0)
	for rows.Next() {
		var r domain.UpgradeRun
		var stepsRaw, healthRaw, logsRaw []byte
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.FromVersion, &r.ToVersion, &r.Strategy, &r.Status, &stepsRaw, &r.InitiatedBy, &r.StartedAt, &r.CompletedAt, &r.AutoAdvance, &r.CurrentStage, &r.TrafficPercent, &r.AwaitingAdvance, &r.JobID, &healthRaw, &logsRaw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(stepsRaw, &r.Steps)
		decodeRunExtras(&r, healthRaw, logsRaw)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetUpgradeRun(ctx context.Context, projectID, runID string) (domain.UpgradeRun, error) {
	var r domain.UpgradeRun
	var stepsRaw, healthRaw, logsRaw []byte
	err := s.pool.QueryRow(ctx, `SELECT id, project_id, from_version, to_version, strategy, status, steps, initiated_by, started_at, completed_at, auto_advance, current_stage, traffic_percent, awaiting_advance, job_id, health, logs FROM upgrade_runs WHERE project_id=$1 AND id=$2`, projectID, runID).
		Scan(&r.ID, &r.ProjectID, &r.FromVersion, &r.ToVersion, &r.Strategy, &r.Status, &stepsRaw, &r.InitiatedBy, &r.StartedAt, &r.CompletedAt, &r.AutoAdvance, &r.CurrentStage, &r.TrafficPercent, &r.AwaitingAdvance, &r.JobID, &healthRaw, &logsRaw)
	if err != nil {
		return r, mapPGError(err)
	}
	_ = json.Unmarshal(stepsRaw, &r.Steps)
	decodeRunExtras(&r, healthRaw, logsRaw)
	return r, nil
}

func (s *PostgresStore) CreateUpgradeRun(ctx context.Context, run domain.UpgradeRun) (domain.UpgradeRun, error) {
	if run.ID == "" {
		run.ID = NewID("upg")
	}
	stepsRaw, _ := json.Marshal(run.Steps)
	healthRaw, logsRaw := encodeRunExtras(run)
	_, err := s.pool.Exec(ctx, `INSERT INTO upgrade_runs (id, project_id, from_version, to_version, strategy, status, steps, initiated_by, started_at, completed_at, auto_advance, current_stage, traffic_percent, awaiting_advance, job_id, health, logs) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		run.ID, run.ProjectID, run.FromVersion, run.ToVersion, run.Strategy, run.Status, stepsRaw, run.InitiatedBy, run.StartedAt, run.CompletedAt,
		run.AutoAdvance, run.CurrentStage, run.TrafficPercent, run.AwaitingAdvance, run.JobID, healthRaw, logsRaw)
	return run, mapPGError(err)
}

func (s *PostgresStore) UpdateUpgradeRun(ctx context.Context, run domain.UpgradeRun) (domain.UpgradeRun, error) {
	stepsRaw, _ := json.Marshal(run.Steps)
	healthRaw, logsRaw := encodeRunExtras(run)
	_, err := s.pool.Exec(ctx, `UPDATE upgrade_runs SET status=$2, steps=$3, completed_at=$4, auto_advance=$5, current_stage=$6, traffic_percent=$7, awaiting_advance=$8, job_id=$9, health=$10, logs=$11 WHERE id=$1`,
		run.ID, run.Status, stepsRaw, run.CompletedAt, run.AutoAdvance, run.CurrentStage, run.TrafficPercent, run.AwaitingAdvance, run.JobID, healthRaw, logsRaw)
	return run, mapPGError(err)
}

func (s *PostgresStore) AppendAuditLog(ctx context.Context, log domain.AuditLog) error {
	if log.ID == "" {
		log.ID = NewID("aud")
	}
	if log.RequestID == "" {
		log.RequestID = httputil.RequestID(ctx)
	}
	s.enrichAuditPG(ctx, &log)
	metaRaw, _ := json.Marshal(log.Metadata)
	if log.Metadata == nil {
		metaRaw = []byte("{}")
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO audit_logs (id, org_id, actor_id, action, resource_type, resource_id, metadata, project_id, actor_user_id, actor_email, summary, request_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		log.ID, log.OrgID, log.ActorID, log.Action, log.ResourceType, log.ResourceID, metaRaw, log.ProjectID, log.ActorUserID, log.ActorEmail, log.Summary, log.RequestID)
	return mapPGError(err)
}

func decodeRunExtras(r *domain.UpgradeRun, healthRaw, logsRaw []byte) {
	if len(healthRaw) > 0 && string(healthRaw) != "null" {
		var h domain.UpgradeHealth
		if err := json.Unmarshal(healthRaw, &h); err == nil {
			r.Health = &h
		}
	}
	if len(logsRaw) > 0 {
		_ = json.Unmarshal(logsRaw, &r.Logs)
	}
}

func encodeRunExtras(run domain.UpgradeRun) (health any, logs []byte) {
	if run.Health != nil {
		health, _ = json.Marshal(run.Health)
	}
	logs, _ = json.Marshal(run.Logs)
	if run.Logs == nil {
		logs = []byte("[]")
	}
	return health, logs
}

const projectCols = "id, org_id, name, slug, region, platform_version, status, created_at, updated_at, COALESCE(metadata,'{}'::jsonb), COALESCE(primary_region,'global-edge'), COALESCE(data_residency,'any')"

func scanProject(row pgx.Row) (domain.Project, error) {
	var p domain.Project
	var meta []byte
	err := row.Scan(&p.ID, &p.OrgID, &p.Name, &p.Slug, &p.Region, &p.PlatformVersion, &p.Status, &p.CreatedAt, &p.UpdatedAt, &meta, &p.PrimaryRegion, &p.DataResidency)
	if err != nil {
		return p, err
	}
	p.Metadata = map[string]any{}
	_ = json.Unmarshal(meta, &p.Metadata)
	if p.Metadata == nil {
		p.Metadata = map[string]any{}
	}
	return p, nil
}

const dbCols = "id, project_id, name, engine, version, tier, region, status, pooling_enabled, storage_gb, COALESCE(parent_db_id,''), connection_uri, created_at, " +
	"COALESCE(parent_id,''), COALESCE(branch_name,''), COALESCE(branch_point_lsn,''), branch_point_in_time, paused_at, resumed_at, COALESCE(storage_mb,0), last_backup_at, COALESCE(wal_lsn,''), " +
	"COALESCE(provision_mode,'stub'), COALESCE(tenant_schema,''), COALESCE(failover_region,''), COALESCE(placement_score,0), COALESCE(placement_reason,''), " +
	"COALESCE(isolation_level,'schema'), COALESCE(tenant_db,''), COALESCE(tenant_role,'')"

func scanDatabase(row pgx.Row) (domain.DatabaseInstance, error) {
	var db domain.DatabaseInstance
	err := row.Scan(&db.ID, &db.ProjectID, &db.Name, &db.Engine, &db.Version, &db.Tier, &db.Region, &db.Status, &db.PoolingEnabled, &db.StorageGB, &db.ParentDBID, &db.ConnectionURI, &db.CreatedAt,
		&db.ParentID, &db.BranchName, &db.BranchPointLSN, &db.BranchPointInTime, &db.PausedAt, &db.ResumedAt, &db.StorageMB, &db.LastBackupAt, &db.WALLSN,
		&db.ProvisionMode, &db.TenantSchema, &db.FailoverRegion, &db.PlacementScore, &db.PlacementReason,
		&db.IsolationLevel, &db.TenantDB, &db.TenantRole)
	if db.ParentID == "" {
		db.ParentID = db.ParentDBID
	}
	if db.ParentDBID == "" {
		db.ParentDBID = db.ParentID
	}
	db.MaskedURI = MaskURI(db.ConnectionURI)
	return db, err
}
