package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) CreateDeploymentBundle(ctx context.Context, b domain.DeploymentBundle) (domain.DeploymentBundle, error) {
	if b.ID == "" {
		b.ID = NewID("bnd")
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if b.ManifestJSON == nil {
		b.ManifestJSON = map[string]any{}
	}
	manifestBytes, err := json.Marshal(b.ManifestJSON)
	if err != nil {
		return b, err
	}
	warnings := b.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	warningsBytes, err := json.Marshal(warnings)
	if err != nil {
		return b, err
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO deployment_bundles (id, deployment_id, project_id, filename, content_type, size_bytes, sha256_checksum, storage_path, manifest_json, warnings_json, created_by, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		b.ID, b.DeploymentID, b.ProjectID, b.Filename, b.ContentType, b.SizeBytes, b.SHA256Checksum, b.StoragePath, manifestBytes, warningsBytes, b.CreatedBy, b.CreatedAt,
	)
	return b, mapPGError(err)
}

func (s *PostgresStore) GetDeploymentBundleByDeployment(ctx context.Context, projectID, deploymentID string) (domain.DeploymentBundle, error) {
	var b domain.DeploymentBundle
	var manifestRaw, warningsRaw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT id, deployment_id, project_id, filename, content_type, size_bytes, sha256_checksum, storage_path, manifest_json, warnings_json, created_by, created_at
		 FROM deployment_bundles WHERE project_id=$1 AND deployment_id=$2 ORDER BY created_at DESC LIMIT 1`,
		projectID, deploymentID,
	).Scan(&b.ID, &b.DeploymentID, &b.ProjectID, &b.Filename, &b.ContentType, &b.SizeBytes, &b.SHA256Checksum, &b.StoragePath, &manifestRaw, &warningsRaw, &b.CreatedBy, &b.CreatedAt)
	if err != nil {
		return b, mapPGError(err)
	}
	if len(manifestRaw) > 0 {
		_ = json.Unmarshal(manifestRaw, &b.ManifestJSON)
	}
	if len(warningsRaw) > 0 {
		_ = json.Unmarshal(warningsRaw, &b.Warnings)
	}
	return b, nil
}

func (s *PostgresStore) GetDeploymentBundle(ctx context.Context, projectID, bundleID string) (domain.DeploymentBundle, error) {
	var b domain.DeploymentBundle
	var manifestRaw, warningsRaw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT id, deployment_id, project_id, filename, content_type, size_bytes, sha256_checksum, storage_path, manifest_json, warnings_json, created_by, created_at
		 FROM deployment_bundles WHERE project_id=$1 AND id=$2`,
		projectID, bundleID,
	).Scan(&b.ID, &b.DeploymentID, &b.ProjectID, &b.Filename, &b.ContentType, &b.SizeBytes, &b.SHA256Checksum, &b.StoragePath, &manifestRaw, &warningsRaw, &b.CreatedBy, &b.CreatedAt)
	if err != nil {
		return b, mapPGError(err)
	}
	if len(manifestRaw) > 0 {
		_ = json.Unmarshal(manifestRaw, &b.ManifestJSON)
	}
	if len(warningsRaw) > 0 {
		_ = json.Unmarshal(warningsRaw, &b.Warnings)
	}
	return b, nil
}
