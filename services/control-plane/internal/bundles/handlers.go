package bundles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store     store.Store
	Jobs      deployments.JobEnqueuer
	Obs       *observability.Hub
	Events    deployments.EventEmitter
	Adapter   deployments.DeployAdapter
	BundleDir string
	// Upgrade 1: optional per-plan quota guardrails (nil = disabled)
	Quotas *billing.QuotaGuard
}

func (h *Handler) adapterMode() string {
	if h.Adapter == nil {
		return "none"
	}
	return h.Adapter.Mode()
}

type jsonBundleRequest struct {
	Filename      string         `json:"filename"`
	BundleB64     string         `json:"bundle_b64"`
	Manifest      map[string]any `json:"manifest"`
	Environment   string         `json:"environment"`
	GitBranch     string         `json:"git_branch"`
	GitSHA        string         `json:"git_sha"`
	CommitMessage string         `json:"commit_message"`
}

func randomSHA() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:7]
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		return "bundle.tar.gz"
	}
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (h *Handler) UploadAndDeploy(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	var (
		payload       []byte
		filename      string
		contentType   string
		environment   string
		gitBranch     string
		gitSHA        string
		commitMessage string
	)

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(MaxBundleBytes); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_multipart", "failed to parse multipart upload: "+err.Error(), nil)
			return
		}
		environment = strings.TrimSpace(r.FormValue("environment"))
		gitBranch = strings.TrimSpace(r.FormValue("git_branch"))
		gitSHA = strings.TrimSpace(r.FormValue("git_sha"))
		commitMessage = strings.TrimSpace(r.FormValue("commit_message"))

		file, hdr, err := r.FormFile("bundle")
		if err != nil {
			// Also accept "manifest" file field as convenience
			file, hdr, err = r.FormFile("manifest")
		}
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "missing_bundle", "multipart field 'bundle' (or 'manifest') is required", nil)
			return
		}
		defer file.Close()
		filename = hdr.Filename
		payload, err = io.ReadAll(io.LimitReader(file, MaxBundleBytes+1))
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "read_failed", "failed to read uploaded bundle", nil)
			return
		}
		if len(payload) > MaxBundleBytes {
			httputil.WriteError(w, r, http.StatusRequestEntityTooLarge, "bundle_too_large", "bundle exceeds 25 MiB limit", nil)
			return
		}
	} else {
		var req jsonBundleRequest
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
			return
		}
		environment = strings.TrimSpace(req.Environment)
		gitBranch = strings.TrimSpace(req.GitBranch)
		gitSHA = strings.TrimSpace(req.GitSHA)
		commitMessage = strings.TrimSpace(req.CommitMessage)
		filename = strings.TrimSpace(req.Filename)

		if strings.TrimSpace(req.BundleB64) != "" {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.BundleB64))
			if err != nil {
				httputil.WriteError(w, r, http.StatusBadRequest, "invalid_base64", "bundle_b64 is not valid base64", nil)
				return
			}
			payload = raw
			if filename == "" {
				filename = "bundle.tar.gz"
			}
		} else if len(req.Manifest) > 0 {
			raw, err := json.Marshal(req.Manifest)
			if err != nil {
				httputil.WriteError(w, r, http.StatusBadRequest, "invalid_manifest", "failed to encode manifest", nil)
				return
			}
			payload = raw
			if filename == "" {
				filename = "eco.json"
			}
		} else {
			httputil.WriteError(w, r, http.StatusBadRequest, "missing_bundle", "provide multipart 'bundle', JSON 'bundle_b64', or inline 'manifest'", nil)
			return
		}
	}

	ecoBytes, detectedCT, err := ExtractEcoJSON(filename, payload)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_bundle", err.Error(), nil)
		return
	}
	contentType = detectedCT
	manifest, manifestMap, err := ParseAndValidateManifest(ecoBytes)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_manifest", err.Error(), nil)
		return
	}

	canonicalTarget, err := NormalizeTarget(manifest.Target)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target", err.Error(), nil)
		return
	}
	if environment == "" {
		environment = "production"
	}
	if environment != "production" && environment != "preview" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_environment", "environment must be production or preview", nil)
		return
	}
	if gitBranch == "" {
		gitBranch = "main"
	}
	if gitSHA == "" {
		gitSHA = randomSHA()
	}
	if commitMessage == "" {
		commitMessage = fmt.Sprintf("Bundle deploy: %s (%s)", manifest.Name, manifest.Entry)
	}

	// Non-blocking check for env_required keys on the project
	warnings := make([]string, 0)
	if len(manifest.EnvRequired) > 0 {
		existingVars, _ := h.Store.ListEnvVars(r.Context(), project.ID, environment)
		present := map[string]bool{}
		for _, v := range existingVars {
			present[v.Key] = true
		}
		for _, reqKey := range manifest.EnvRequired {
			if k := strings.TrimSpace(reqKey); k != "" && !present[k] {
				warnings = append(warnings, fmt.Sprintf("missing required env var %q for environment %q", k, environment))
			}
		}
	}

	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])
	bundleID := store.NewID("bnd")
	safeName := sanitizeFilename(filename)

	storagePath := ""
	bundleDir := strings.TrimSpace(h.BundleDir)
	if bundleDir == "" {
		bundleDir = "/tmp/eco-bundles"
	}
	projDir := filepath.Join(bundleDir, sanitizeFilename(project.ID))
	if err := os.MkdirAll(projDir, 0o750); err == nil {
		dest := filepath.Join(projDir, bundleID+"-"+safeName)
		if werr := os.WriteFile(dest, payload, 0o640); werr == nil {
			storagePath = dest
		}
	}

	var previewURL string
	if canonicalTarget == "cloudflare-pages" {
		previewURL = fmt.Sprintf("https://%s.%s.pages.dev", strings.ReplaceAll(gitBranch, "/", "-"), project.Slug)
	} else if environment == "production" {
		previewURL = fmt.Sprintf("https://%s.eco.workers.dev", project.Slug)
	} else {
		previewURL = fmt.Sprintf("https://%s-%s.eco.workers.dev", gitSHA, project.Slug)
	}

	if !h.Quotas.CheckProject(w, r, project, billing.ResourceDeploymentsToday) {
		return
	}
	now := time.Now().UTC()
	dep, err := h.Store.CreateDeployment(r.Context(), domain.Deployment{
		ProjectID:     project.ID,
		Target:        canonicalTarget,
		Environment:   environment,
		Branch:        gitBranch,
		CommitSHA:     gitSHA,
		CommitMessage: commitMessage,
		PreviewURL:    previewURL,
		Status:        "queued",
		CreatedBy:     actor.ID,
		CreatedAt:     now,
		BundleID:      bundleID,
		ManifestJSON:  manifestMap,
		BundleSHA256:  shaHex,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create bundle deployment", nil)
		return
	}

	bundleRec, err := h.Store.CreateDeploymentBundle(r.Context(), domain.DeploymentBundle{
		ID:             bundleID,
		DeploymentID:   dep.ID,
		ProjectID:      project.ID,
		Filename:       safeName,
		ContentType:    contentType,
		SizeBytes:      int64(len(payload)),
		SHA256Checksum: shaHex,
		StoragePath:    storagePath,
		ManifestJSON:   manifestMap,
		Warnings:       warnings,
		CreatedBy:      actor.ID,
		CreatedAt:      now,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist bundle metadata", nil)
		return
	}

	_, _ = h.Store.RecordUsageEvent(r.Context(), domain.UsageEvent{
		OrgID:     project.OrgID,
		ProjectID: project.ID,
		Meter:     "deployment.bundle_uploaded",
		Quantity:  1,
		Unit:      "bundle",
		Metadata: map[string]any{
			"deployment_id": dep.ID,
			"bundle_id":     bundleRec.ID,
			"size_bytes":    bundleRec.SizeBytes,
			"target":        canonicalTarget,
		},
	})

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ActorID:      actor.ID,
		Action:       "deployment.bundle_uploaded",
		ResourceType: "deployment_bundle",
		ResourceID:   bundleRec.ID,
		Metadata: map[string]any{
			"deployment_id": dep.ID,
			"filename":      bundleRec.Filename,
			"size_bytes":    bundleRec.SizeBytes,
			"sha256":        bundleRec.SHA256Checksum,
			"target":        canonicalTarget,
			"entry":         manifest.Entry,
		},
	})

	if h.Obs != nil {
		h.Obs.Log("info", "deployments", project.ID, httputil.RequestID(r.Context()),
			fmt.Sprintf("bundle deployment %s queued (%s, %d bytes, sha256=%s)", dep.ID, manifest.Name, bundleRec.SizeBytes, shaHex[:12]),
			map[string]any{"deployment_id": dep.ID, "bundle_id": bundleRec.ID})
	}
	if h.Events != nil {
		h.Events.Emit(project.ID, "deployment.queued", map[string]any{
			"deployment_id": dep.ID, "status": dep.Status, "target": dep.Target, "environment": dep.Environment,
			"branch": dep.Branch, "commit_sha": dep.CommitSHA, "preview_url": dep.PreviewURL,
			"bundle_id": bundleRec.ID, "bundle_sha256": shaHex,
		})
	}

	jobID := ""
	statusCode := http.StatusCreated
	if h.Jobs != nil {
		jobID, _ = h.Jobs.Enqueue(r.Context(), project.ID, "eco.jobs.deployments", "deployment.build", dep.ID, map[string]any{
			"target":       canonicalTarget,
			"branch":       gitBranch,
			"bundle_id":    bundleRec.ID,
			"adapter_mode": h.adapterMode(),
		})
		statusCode = http.StatusAccepted
	}

	httputil.WriteJSON(w, statusCode, map[string]any{
		"id":             dep.ID,
		"project_id":     dep.ProjectID,
		"target":         dep.Target,
		"environment":    dep.Environment,
		"branch":         dep.Branch,
		"commit_sha":     dep.CommitSHA,
		"commit_message": dep.CommitMessage,
		"preview_url":    dep.PreviewURL,
		"status":         dep.Status,
		"created_by":     dep.CreatedBy,
		"created_at":     dep.CreatedAt,
		"bundle_id":      bundleRec.ID,
		"bundle_sha256":  bundleRec.SHA256Checksum,
		"manifest_json":  bundleRec.ManifestJSON,
		"adapter_mode":   h.adapterMode(),
		"job_id":         jobID,
		"deployment":     dep,
		"bundle":         bundleRec,
		"warnings":       warnings,
	})
}

func (h *Handler) GetBundle(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	depID := r.PathValue("deploymentId")
	bundleRec, err := h.Store.GetDeploymentBundleByDeployment(r.Context(), project.ID, depID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bundle_not_found", "no bundle attached to this deployment", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load deployment bundle", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"id":              bundleRec.ID,
		"deployment_id":   bundleRec.DeploymentID,
		"project_id":      bundleRec.ProjectID,
		"filename":        bundleRec.Filename,
		"content_type":    bundleRec.ContentType,
		"size_bytes":      bundleRec.SizeBytes,
		"sha256_checksum": bundleRec.SHA256Checksum,
		"manifest_json":   bundleRec.ManifestJSON,
		"warnings":        bundleRec.Warnings,
		"created_by":      bundleRec.CreatedBy,
		"created_at":      bundleRec.CreatedAt,
		"bundle":          bundleRec,
	})
}

// Keep context import used cleanly for future extensions.
var _ context.Context
