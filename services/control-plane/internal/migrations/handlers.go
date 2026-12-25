package migrations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Handler serves Upgrade 7's deeply wired Vercel & Supabase Migration Engine endpoints.
type Handler struct {
	Store                     store.Store
	Cipher                    envvars.Cipher
	R2                        storage.R2Client
	HTTPClient                *http.Client
	Logger                    *slog.Logger
	WorkersSubdomain          string
	R2AccountID               string
	AllowPrivateNetworkProbes bool
}

func (h *Handler) httpClient() *http.Client {
	if h.HTTPClient != nil {
		return h.HTTPClient
	}
	return httputil.NewSafeHTTPClient(6*time.Second, h.AllowPrivateNetworkProbes)
}

func (h *Handler) scopedProject(w http.ResponseWriter, r *http.Request) (domain.Project, bool) {
	project, ok := identity.CurrentProject(r.Context())
	if !ok {
		httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
		return domain.Project{}, false
	}
	orgID := r.PathValue("orgId")
	if orgID != "" && project.OrgID != orgID {
		httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project does not belong to this organization", nil)
		return domain.Project{}, false
	}
	return project, true
}

func (h *Handler) loadOrInitRun(ctx context.Context, project domain.Project, actorID string) (domain.MigrationRun, error) {
	run, found, err := h.Store.GetLatestMigrationRun(ctx, project.OrgID, project.ID)
	if err != nil {
		return domain.MigrationRun{}, err
	}
	if found {
		if run.Steps == nil {
			run.Steps = map[string]any{}
		}
		return run, nil
	}
	return domain.MigrationRun{
		OrgID:          project.OrgID,
		ProjectID:      project.ID,
		SourcePlatform: "vercel_supabase",
		Status:         "in_progress",
		Steps:          map[string]any{},
		CreatedBy:      actorID,
	}, nil
}

func (h *Handler) audit(r *http.Request, project domain.Project, action, resourceID, summary string, meta map[string]any) {
	actor, _ := identity.CurrentUser(r.Context())
	if meta == nil {
		meta = map[string]any{}
	}
	meta["project_id"] = project.ID
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ProjectID:    project.ID,
		ActorID:      actor.ID,
		Action:       action,
		ResourceType: "migration_run",
		ResourceID:   resourceID,
		Summary:      summary,
		Metadata:     meta,
	})
}

func stepDone(steps map[string]any, key string) bool {
	if steps == nil {
		return false
	}
	v, ok := steps[key]
	if !ok {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case map[string]any:
		if b, ok := t["done"].(bool); ok {
			return b
		}
		return true
	default:
		return false
	}
}

// GetState: GET /api/v1/orgs/{orgId}/projects/{projectId}/migrations/state
func (h *Handler) GetState(w http.ResponseWriter, r *http.Request) {
	project, ok := h.scopedProject(w, r)
	if !ok {
		return
	}
	actor, _ := identity.CurrentUser(r.Context())
	ctx := r.Context()

	run, err := h.loadOrInitRun(ctx, project, actor.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load migration state", nil)
		return
	}

	// Pull live real-time snapshot from all PopDeploy subsystems
	gitConn, gitErr := h.Store.GetGitConnection(ctx, project.ID)
	gitConnected := gitErr == nil && gitConn.RepoOwner != "" && gitConn.RepoName != ""
	var gitSummary map[string]any
	if gitConnected {
		gitSummary = map[string]any{
			"connected":         true,
			"provider":          gitConn.Provider,
			"repo_owner":        gitConn.RepoOwner,
			"repo_name":         gitConn.RepoName,
			"default_branch":    gitConn.DefaultBranch,
			"production_branch": gitConn.ProductionBranch,
			"auto_deploy":       gitConn.AutoDeploy || gitConn.AutoDeployEnabled,
		}
	} else {
		gitSummary = map[string]any{"connected": false}
	}

	envVars, _ := h.Store.ListEnvVars(ctx, project.ID, "")
	envByStage := map[string]int{"production": 0, "preview": 0, "development": 0}
	for _, ev := range envVars {
		envByStage[ev.Environment]++
	}

	dbs, _ := h.Store.ListDatabases(ctx, project.ID)
	dbSummaries := make([]map[string]any, 0, len(dbs))
	for _, d := range dbs {
		dbSummaries = append(dbSummaries, map[string]any{
			"id":         d.ID,
			"name":       d.Name,
			"engine":     d.Engine,
			"version":    d.Version,
			"region":     d.Region,
			"status":     d.Status,
			"masked_uri": d.MaskedURI,
		})
	}

	buckets, _ := h.Store.ListBuckets(ctx, project.ID)
	bucketSummaries := make([]map[string]any, 0, len(buckets))
	for _, b := range buckets {
		bucketSummaries = append(bucketSummaries, map[string]any{
			"id":               b.ID,
			"name":             b.Name,
			"jurisdiction":     b.Jurisdiction,
			"public_access":    b.PublicAccess,
			"object_count":     b.ObjectCount,
			"total_size_bytes": b.TotalSizeBytes,
		})
	}

	deploys, _ := h.Store.ListDeployments(ctx, project.ID)
	var latestDeploy map[string]any
	if len(deploys) > 0 {
		d := deploys[0]
		latestDeploy = map[string]any{
			"id":          d.ID,
			"status":      d.Status,
			"environment": d.Environment,
			"preview_url": d.PreviewURL,
			"branch":      d.Branch,
			"created_at":  d.CreatedAt,
		}
	}

	domains, _ := h.Store.ListCustomDomains(ctx, project.ID)
	domainSummaries := make([]map[string]any, 0, len(domains))
	hasRoutedDomain := false
	for _, dom := range domains {
		if dom.DNSVerified && dom.WorkerRouteStatus == "active" {
			hasRoutedDomain = true
		}
		domainSummaries = append(domainSummaries, map[string]any{
			"id":                  dom.ID,
			"hostname":            dom.Hostname,
			"dns_verified":        dom.DNSVerified,
			"ssl_status":          dom.SSLStatus,
			"worker_route_status": dom.WorkerRouteStatus,
			"worker_script_name":  dom.WorkerScriptName,
		})
	}

	// Auto-detect step readiness from live subsystems + persisted migration run
	step1Ready := gitConnected && (len(envVars) > 0 || stepDone(run.Steps, "env_imported"))
	step2Ready := stepDone(run.Steps, "db_verified") || (len(dbs) > 0 && run.TargetDatabaseID != "")
	step3Ready := stepDone(run.Steps, "storage_verified") || (len(buckets) > 0 && run.TargetBucketID != "")
	step4Ready := stepDone(run.Steps, "cutover_verified") || (latestDeploy != nil && hasRoutedDomain)

	completedCount := 0
	for _, b := range []bool{step1Ready, step2Ready, step3Ready, step4Ready} {
		if b {
			completedCount++
		}
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"migration_run": run,
		"snapshot": map[string]any{
			"git_connection":          gitSummary,
			"env_var_count":           len(envVars),
			"env_vars_by_environment": envByStage,
			"databases":               dbSummaries,
			"buckets":                 bucketSummaries,
			"latest_deployment":       latestDeploy,
			"domains":                 domainSummaries,
		},
		"readiness": map[string]any{
			"git_connected":    gitConnected,
			"env_imported":     len(envVars) > 0 || stepDone(run.Steps, "env_imported"),
			"step1_ready":      step1Ready,
			"db_verified":      step2Ready,
			"storage_verified": step3Ready,
			"cutover_verified": step4Ready,
			"completed_steps":  completedCount,
			"total_steps":      4,
			"percent":          (completedCount * 100) / 4,
		},
	})
}

type envImportRequest struct {
	RawEnv      string `json:"raw_env"`
	Environment string `json:"environment"`
	Overwrite   *bool  `json:"overwrite"`
	DryRun      bool   `json:"dry_run"`
}

// ImportEnv: POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/env-import
func (h *Handler) ImportEnv(w http.ResponseWriter, r *http.Request) {
	project, ok := h.scopedProject(w, r)
	if !ok {
		return
	}
	actor, _ := identity.CurrentUser(r.Context())

	var req envImportRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if strings.TrimSpace(req.RawEnv) == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "empty_env", "raw_env payload is required", nil)
		return
	}
	env := strings.ToLower(strings.TrimSpace(req.Environment))
	if env == "" {
		env = "production"
	}
	if env != "production" && env != "preview" && env != "development" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_environment", "environment must be production, preview, or development", nil)
		return
	}
	overwrite := true
	if req.Overwrite != nil {
		overwrite = *req.Overwrite
	}

	parsed := ParseDotEnv(req.RawEnv)
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"dry_run":        true,
			"environment":    env,
			"items":          parsed.Items,
			"skipped":        parsed.Skipped,
			"remap_hints":    parsed.RemapHints,
			"duplicates":     parsed.Duplicates,
			"imported_count": 0,
			"updated_count":  0,
			"unchanged_keys": []string{},
		})
		return
	}

	if h.Cipher == nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cipher_missing", "encryption cipher is not configured", nil)
		return
	}

	importedCount := 0
	updatedCount := 0
	unchangedKeys := []string{}
	ctx := r.Context()

	for _, item := range parsed.Items {
		enc, err := h.Cipher.Encrypt(item.Value)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "encryption_error", "failed to encrypt variable "+item.Key, nil)
			return
		}
		existing, err := h.Store.FindEnvVar(ctx, project.ID, env, item.Key)
		if err == nil {
			if !overwrite {
				unchangedKeys = append(unchangedKeys, item.Key)
				continue
			}
			existing.EncryptedValue = enc
			existing.KeyVersion = h.Cipher.KeyVersion()
			existing.UpdatedBy = actor.ID
			existing.IsSecret = item.SuggestedSecret
			if existing.Description == "" {
				existing.Description = "Imported via Vercel & Supabase Migration Wizard"
			}
			if _, err := h.Store.UpdateEnvVar(ctx, existing); err != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update env var "+item.Key, nil)
				return
			}
			updatedCount++
			importedCount++
			continue
		}
		if !errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to check env var "+item.Key, nil)
			return
		}
		_, err = h.Store.CreateEnvVar(ctx, domain.EnvVar{
			ProjectID:      project.ID,
			Key:            item.Key,
			EncryptedValue: enc,
			KeyVersion:     h.Cipher.KeyVersion(),
			Environment:    env,
			IsSecret:       item.SuggestedSecret,
			Description:    "Imported via Vercel & Supabase Migration Wizard",
			CreatedBy:      actor.ID,
			UpdatedBy:      actor.ID,
		})
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create env var "+item.Key, nil)
			return
		}
		importedCount++
	}

	run, err := h.loadOrInitRun(ctx, project, actor.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load migration run", nil)
		return
	}
	run.ImportedEnvCount += importedCount
	run.Steps["env_imported"] = map[string]any{
		"done":           importedCount > 0,
		"environment":    env,
		"imported_count": importedCount,
		"updated_count":  updatedCount,
		"remap_hints":    len(parsed.RemapHints),
		"verified_at":    time.Now().UTC().Format(time.RFC3339),
	}
	savedRun, err := h.Store.UpsertMigrationRun(ctx, run)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist migration run", nil)
		return
	}

	h.audit(r, project, "migration.env_imported", savedRun.ID,
		fmt.Sprintf("Imported %d environment variables (%s) via Migration Wizard", importedCount, env),
		map[string]any{
			"environment":    env,
			"imported_count": importedCount,
			"updated_count":  updatedCount,
			"skipped_count":  len(parsed.Skipped),
			"remap_hints":    len(parsed.RemapHints),
		},
	)

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"dry_run":        false,
		"environment":    env,
		"items":          parsed.Items,
		"skipped":        parsed.Skipped,
		"remap_hints":    parsed.RemapHints,
		"duplicates":     parsed.Duplicates,
		"imported_count": importedCount,
		"updated_count":  updatedCount,
		"unchanged_keys": unchangedKeys,
		"migration_run":  savedRun,
	})
}

type verifyPostgresRequest struct {
	TargetDatabaseID    string `json:"target_database_id"`
	SourceConnectionURL string `json:"source_connection_url"`
}

// VerifyPostgres: POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/verify-postgres
func (h *Handler) VerifyPostgres(w http.ResponseWriter, r *http.Request) {
	project, ok := h.scopedProject(w, r)
	if !ok {
		return
	}
	actor, _ := identity.CurrentUser(r.Context())
	ctx := r.Context()

	var req verifyPostgresRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	req.TargetDatabaseID = strings.TrimSpace(req.TargetDatabaseID)
	if req.TargetDatabaseID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_database_id", "target_database_id is required", nil)
		return
	}
	if err := ValidatePostgresURL(req.SourceConnectionURL); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_source_url", err.Error(), nil)
		return
	}
	if strings.TrimSpace(req.SourceConnectionURL) != "" {
		if err := httputil.ValidatePublicPostgresURL(ctx, req.SourceConnectionURL, h.AllowPrivateNetworkProbes); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "source_connection_url blocked by SSRF guard: "+err.Error(), nil)
			return
		}
	}

	targetDB, err := h.Store.GetDatabase(ctx, project.ID, req.TargetDatabaseID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "database_not_found", "target database not found in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to look up target database", nil)
		return
	}

	// Never log, store, or echo req.SourceConnectionURL or targetDB.ConnectionURI!
	targetInspection := InspectPostgres(ctx, targetDB.ConnectionURI, false)

	var sourceInspection *DBInspection
	var parityDiff *TableParityDiff
	if strings.TrimSpace(req.SourceConnectionURL) != "" {
		src := InspectPostgres(ctx, req.SourceConnectionURL, true)
		sourceInspection = &src
		diff := ComputeTableParityDiff(src, targetInspection)
		parityDiff = &diff
	}

	commands := BuildPostgresMigrationCommands(targetDB.MaskedURI, targetDB.Name)

	run, err := h.loadOrInitRun(ctx, project, actor.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load migration run", nil)
		return
	}
	run.TargetDatabaseID = targetDB.ID
	run.VerifiedTableCount = targetInspection.TableCount
	stepInfo := map[string]any{
		"done":               true,
		"target_database_id": targetDB.ID,
		"target_name":        targetDB.Name,
		"mode":               targetInspection.Mode,
		"reachable":          targetInspection.Reachable,
		"table_count":        targetInspection.TableCount,
		"verified_at":        time.Now().UTC().Format(time.RFC3339),
	}
	if parityDiff != nil {
		stepInfo["parity_percent"] = parityDiff.ParityPercent
		stepInfo["missing_in_target"] = len(parityDiff.MissingInTarget)
	}
	run.Steps["db_verified"] = stepInfo
	savedRun, err := h.Store.UpsertMigrationRun(ctx, run)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist migration run", nil)
		return
	}

	h.audit(r, project, "migration.postgres_verified", savedRun.ID,
		fmt.Sprintf("Verified Postgres target %s (%s mode, %d public tables)", targetDB.Name, targetInspection.Mode, targetInspection.TableCount),
		map[string]any{
			"target_database_id": targetDB.ID,
			"mode":               targetInspection.Mode,
			"reachable":          targetInspection.Reachable,
			"table_count":        targetInspection.TableCount,
			"source_checked":     sourceInspection != nil,
		},
	)

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"target_database": map[string]any{
			"id":         targetDB.ID,
			"name":       targetDB.Name,
			"engine":     targetDB.Engine,
			"version":    targetDB.Version,
			"region":     targetDB.Region,
			"status":     targetDB.Status,
			"masked_uri": targetDB.MaskedURI,
		},
		"target_inspection": targetInspection,
		"source_inspection": sourceInspection,
		"parity_diff":       parityDiff,
		"commands":          commands,
		"migration_run":     savedRun,
	})
}

type verifyStorageRequest struct {
	TargetBucketID   string `json:"target_bucket_id"`
	SourceBucketName string `json:"source_bucket_name"`
}

// VerifyStorage: POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/verify-storage
func (h *Handler) VerifyStorage(w http.ResponseWriter, r *http.Request) {
	project, ok := h.scopedProject(w, r)
	if !ok {
		return
	}
	actor, _ := identity.CurrentUser(r.Context())
	ctx := r.Context()

	var req verifyStorageRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	req.TargetBucketID = strings.TrimSpace(req.TargetBucketID)
	if req.TargetBucketID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_bucket_id", "target_bucket_id is required", nil)
		return
	}

	bucket, err := h.Store.GetBucket(ctx, project.ID, req.TargetBucketID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "target R2 bucket not found in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to look up R2 bucket", nil)
		return
	}

	objectCount := bucket.ObjectCount
	totalBytes := bucket.TotalSizeBytes
	r2Mode := "stub"
	sampleKeys := []string{}

	if h.R2 != nil {
		r2Mode = h.R2.Mode()
		if usage, uerr := h.R2.GetBucketUsage(ctx, bucket.Name); uerr == nil {
			if usage.ObjectCount > 0 || objectCount == 0 {
				objectCount = usage.ObjectCount
			}
			if usage.PayloadBytes > 0 || totalBytes == 0 {
				totalBytes = usage.PayloadBytes
			}
		}
		if listed, lerr := h.R2.ListObjectsV2(ctx, bucket.Name, storage.ListObjectsInput{MaxKeys: 10}); lerr == nil {
			if int64(listed.KeyCount) > objectCount {
				objectCount = int64(listed.KeyCount)
			}
			for _, obj := range listed.Contents {
				sampleKeys = append(sampleKeys, obj.Key)
			}
		}
	}
	if objs, oerr := h.Store.ListObjects(ctx, bucket.ID); oerr == nil && len(objs) > 0 {
		if int64(len(objs)) > objectCount {
			objectCount = int64(len(objs))
		}
		var sum int64
		for _, o := range objs {
			sum += o.SizeBytes
			if len(sampleKeys) < 10 {
				sampleKeys = append(sampleKeys, o.ObjectKey)
			}
		}
		if sum > totalBytes {
			totalBytes = sum
		}
	}

	srcBucket := strings.TrimSpace(req.SourceBucketName)
	if srcBucket == "" {
		srcBucket = "avatars"
	}
	acct := strings.TrimSpace(h.R2AccountID)
	if acct == "" || acct == "demo-cf-account-001" {
		acct = "<CLOUDFLARE_ACCOUNT_ID>"
	}
	r2Endpoint := fmt.Sprintf("https://%s.r2.cloudflarestorage.com", acct)

	commands := map[string]string{
		"rclone_copy": fmt.Sprintf(
			"rclone copy supabase-s3:%s popdeploy-r2:%s --progress --transfers=16 --checkers=32",
			srcBucket, bucket.Name,
		),
		"aws_s3_sync": fmt.Sprintf(
			"aws s3 sync s3://%s ./supabase-mirror --endpoint-url https://<SUPABASE_PROJECT_REF>.supabase.co/storage/v1/s3 && aws s3 sync ./supabase-mirror s3://%s --endpoint-url %s",
			srcBucket, bucket.Name, r2Endpoint,
		),
	}

	run, err := h.loadOrInitRun(ctx, project, actor.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load migration run", nil)
		return
	}
	run.TargetBucketID = bucket.ID
	run.Steps["storage_verified"] = map[string]any{
		"done":             true,
		"target_bucket_id": bucket.ID,
		"bucket_name":      bucket.Name,
		"object_count":     objectCount,
		"total_size_bytes": totalBytes,
		"r2_mode":          r2Mode,
		"verified_at":      time.Now().UTC().Format(time.RFC3339),
	}
	savedRun, err := h.Store.UpsertMigrationRun(ctx, run)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist migration run", nil)
		return
	}

	h.audit(r, project, "migration.storage_verified", savedRun.ID,
		fmt.Sprintf("Verified R2 bucket %s (%d objects, %d bytes)", bucket.Name, objectCount, totalBytes),
		map[string]any{
			"target_bucket_id": bucket.ID,
			"bucket_name":      bucket.Name,
			"object_count":     objectCount,
			"total_size_bytes": totalBytes,
			"r2_mode":          r2Mode,
		},
	)

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"bucket": map[string]any{
			"id":               bucket.ID,
			"name":             bucket.Name,
			"jurisdiction":     bucket.Jurisdiction,
			"public_access":    bucket.PublicAccess,
			"object_count":     objectCount,
			"total_size_bytes": totalBytes,
		},
		"r2_mode":       r2Mode,
		"sample_keys":   sampleKeys,
		"commands":      commands,
		"migration_run": savedRun,
	})
}

type verifyCutoverRequest struct {
	TargetDomainID string `json:"target_domain_id"`
	RunProbe       *bool  `json:"run_probe"`
}

// VerifyCutover: POST /api/v1/orgs/{orgId}/projects/{projectId}/migrations/verify-cutover
func (h *Handler) VerifyCutover(w http.ResponseWriter, r *http.Request) {
	project, ok := h.scopedProject(w, r)
	if !ok {
		return
	}
	actor, _ := identity.CurrentUser(r.Context())
	ctx := r.Context()

	var req verifyCutoverRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	runProbe := true
	if req.RunProbe != nil {
		runProbe = *req.RunProbe
	}

	deploys, _ := h.Store.ListDeployments(ctx, project.ID)
	var latest *domain.Deployment
	if len(deploys) > 0 {
		latest = &deploys[0]
	}

	var previewURL string
	deploymentReady := false
	if latest != nil {
		previewURL = strings.TrimSpace(latest.PreviewURL)
		st := strings.ToLower(latest.Status)
		deploymentReady = st == "succeeded" || st == "live" || st == "ready" || st == "active"
	}

	var targetDomain *domain.CustomDomain
	domainReady := false
	req.TargetDomainID = strings.TrimSpace(req.TargetDomainID)
	if req.TargetDomainID != "" {
		dom, err := h.Store.GetCustomDomain(ctx, project.ID, req.TargetDomainID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				httputil.WriteError(w, r, http.StatusNotFound, "domain_not_found", "custom domain not found in this project", nil)
				return
			}
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to look up custom domain", nil)
			return
		}
		targetDomain = &dom
		domainReady = dom.DNSVerified && dom.WorkerRouteStatus == "active"
	}

	// Optional live HTTP health probe (safe 6s timeout, never crashes on unreachable preview URL)
	probeResult := map[string]any{
		"ran":         false,
		"url":         previewURL,
		"healthy":     false,
		"status_code": 0,
		"latency_ms":  0,
	}
	if runProbe && previewURL != "" && (strings.HasPrefix(previewURL, "http://") || strings.HasPrefix(previewURL, "https://")) {
		if ssrfErr := httputil.ValidatePublicURL(ctx, previewURL, h.AllowPrivateNetworkProbes); ssrfErr != nil {
			probeResult["ran"] = false
			probeResult["error"] = "Preview URL blocked by SSRF guard: " + ssrfErr.Error()
		} else {
			probeResult["ran"] = true
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			started := time.Now()
			httpReq, reqErr := http.NewRequestWithContext(probeCtx, http.MethodGet, previewURL, nil)
			if reqErr == nil {
				httpReq.Header.Set("User-Agent", "PopDeploy-Migration-Cutover-Probe/1.0")
				resp, err := h.httpClient().Do(httpReq)
				elapsed := time.Since(started).Milliseconds()
				probeResult["latency_ms"] = elapsed
				if err != nil {
					probeResult["error"] = "Preview URL did not respond within 5s (expected in local/stub mode until deployed to live Cloudflare Workers)."
				} else {
					_ = resp.Body.Close()
					probeResult["status_code"] = resp.StatusCode
					probeResult["healthy"] = resp.StatusCode >= 200 && resp.StatusCode < 400
				}
			}
		}
	}

	cutoverReady := deploymentReady && (targetDomain == nil || domainReady)

	run, err := h.loadOrInitRun(ctx, project, actor.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load migration run", nil)
		return
	}
	if targetDomain != nil {
		run.TargetDomainID = targetDomain.ID
	}
	run.Steps["cutover_verified"] = map[string]any{
		"done":             cutoverReady,
		"deployment_ready": deploymentReady,
		"domain_ready":     domainReady,
		"preview_url":      previewURL,
		"verified_at":      time.Now().UTC().Format(time.RFC3339),
	}
	if cutoverReady {
		run.Status = "completed"
	}
	savedRun, err := h.Store.UpsertMigrationRun(ctx, run)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist migration run", nil)
		return
	}

	h.audit(r, project, "migration.cutover_verified", savedRun.ID,
		fmt.Sprintf("Verified migration cutover readiness (ready=%v, deployment_ready=%v, domain_ready=%v)", cutoverReady, deploymentReady, domainReady),
		map[string]any{
			"cutover_ready":    cutoverReady,
			"deployment_ready": deploymentReady,
			"domain_ready":     domainReady,
			"target_domain_id": run.TargetDomainID,
		},
	)

	var domView any
	if targetDomain != nil {
		domView = map[string]any{
			"id":                  targetDomain.ID,
			"hostname":            targetDomain.Hostname,
			"dns_verified":        targetDomain.DNSVerified,
			"ssl_status":          targetDomain.SSLStatus,
			"worker_route_status": targetDomain.WorkerRouteStatus,
			"cname_target":        targetDomain.CNAMETarget,
		}
	}
	var depView any
	if latest != nil {
		depView = map[string]any{
			"id":          latest.ID,
			"status":      latest.Status,
			"environment": latest.Environment,
			"preview_url": latest.PreviewURL,
			"created_at":  latest.CreatedAt,
		}
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"cutover_ready":    cutoverReady,
		"deployment_ready": deploymentReady,
		"domain_ready":     domainReady,
		"deployment":       depView,
		"domain":           domView,
		"probe":            probeResult,
		"rollback_checklist": []string{
			"Keep your Vercel project and Supabase database running in read-only standby for 24-48 hours after DNS cutover.",
			"Lower your custom domain DNS TTL to 60 seconds before flipping the CNAME record to PopDeploy.",
			"If any issue appears, restore the previous Vercel CNAME target — DNS rollback takes under 60 seconds.",
			"Once traffic is steady on PopDeploy, revoke old Supabase service keys and pause the old Vercel deployment.",
		},
		"migration_run": savedRun,
	})
}
