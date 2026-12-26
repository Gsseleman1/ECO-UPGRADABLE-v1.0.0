package templates

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/databases"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Handler wires starter templates into the real project, database, storage, env var and
// deployment pipelines of the modular monolith.
type Handler struct {
	Store            store.Store
	Cipher           envvars.Cipher
	Quotas           *billing.QuotaGuard
	Databases        *databases.Handler
	Storage          *storage.Handler
	Adapter          deployments.DeployAdapter
	WorkersSubdomain string
	Obs              *observability.Hub
	Events           deployments.EventEmitter
}

var slugRe = regexp.MustCompile("[^a-z0-9-]+")

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.Trim(slugRe.ReplaceAllString(s, ""), "-")
	if len(s) > 50 {
		s = strings.TrimRight(s[:50], "-")
	}
	return s
}

// List handles GET /api/v1/templates (public catalog).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	list := Catalog()
	mode := "stub"
	if h.Adapter != nil {
		mode = h.Adapter.Mode()
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"templates": list, "count": len(list), "deploy_adapter_mode": mode,
		"categories": []string{"fullstack", "api", "storage", "automation"},
	})
}

// ListLaunches handles GET /api/v1/orgs/{orgId}/templates/launches.
func (h *Handler) ListLaunches(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	limit := 50
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	list, err := h.Store.ListTemplateLaunches(r.Context(), orgID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list template launches", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"launches": list, "count": len(list)})
}

type deployRequest struct {
	TemplateID  string `json:"template_id"`
	ProjectName string `json:"project_name"`
	ProjectSlug string `json:"project_slug"`
	Environment string `json:"environment"`
}

// Step is one entry of the provisioning checklist returned to the console.
type Step struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Status string `json:"status"` // completed | skipped | failed
	Detail string `json:"detail,omitempty"`
}

// EnvVarSummary is a safe (never plaintext secret) view of a created starter env var.
type EnvVarSummary struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Environment string `json:"environment"`
	IsSecret    bool   `json:"is_secret"`
	KeyVersion  string `json:"key_version"`
}

type deployResponse struct {
	Template       Template                 `json:"template"`
	Project        domain.Project           `json:"project"`
	Deployment     domain.Deployment        `json:"deployment"`
	Database       *domain.DatabaseInstance `json:"database"`
	Bucket         *domain.R2Bucket         `json:"bucket"`
	EnvVarsCreated []EnvVarSummary          `json:"env_vars_created"`
	LiveURL        string                   `json:"live_url"`
	Steps          []Step                   `json:"steps"`
	Launch         domain.TemplateLaunch    `json:"launch"`
	AdapterMode    string                   `json:"adapter_mode"`
	BuildLogs      []string                 `json:"build_logs"`
}

func (h *Handler) workersSubdomain() string {
	if sub := deployments.NormalizeWorkersSubdomain(h.WorkersSubdomain); sub != "" {
		return sub
	}
	return deployments.AdapterWorkersSubdomain(h.Adapter)
}

// uniqueSlug returns base if free in the org, otherwise base-2, base-3, ...
func (h *Handler) uniqueSlug(ctx context.Context, orgID, base string) (string, error) {
	projects, err := h.Store.ListProjectsByOrg(ctx, orgID)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for _, p := range projects {
		taken[strings.ToLower(p.Slug)] = true
	}
	if !taken[base] {
		return base, nil
	}
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if !taken[cand] {
			return cand, nil
		}
	}
	return base + "-" + strconv.FormatInt(time.Now().UnixNano()%100000, 10), nil
}

func bucketNameFor(slug, suffix string) string {
	name := deployments.WorkerScriptName(deployments.DeployRequest{ProjectSlug: slug}) + "-" + suffix
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	return name
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Deploy handles POST /api/v1/orgs/{orgId}/templates/deploy.
func (h *Handler) Deploy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(ctx)

	var req deployRequest
	if err := httputil.DecodeJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	tpl, ok := Find(strings.TrimSpace(req.TemplateID))
	if !ok {
		httputil.WriteError(w, r, http.StatusBadRequest, "unknown_template", "template_id must be one of edge-api-postgres, saas-starter, r2-media-uploader, webhook-worker", nil)
		return
	}
	env := strings.ToLower(strings.TrimSpace(req.Environment))
	if env == "" {
		env = "production"
	}
	if env != "production" && env != "preview" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_environment", "environment must be production or preview", nil)
		return
	}
	if _, err := h.Store.GetOrg(ctx, orgID); err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
		return
	}

	name := strings.TrimSpace(req.ProjectName)
	if len(name) > 80 {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "project_name must be at most 80 characters", nil)
		return
	}
	if name == "" {
		name = tpl.Name
	}
	base := slugify(req.ProjectSlug)
	if base == "" {
		base = slugify(name)
	}
	if base == "" {
		base = tpl.ID
	}

	// Up-front org quota checks: nothing is created if any required resource is over its plan limit.
	if !h.Quotas.CheckOrg(w, r, orgID, billing.ResourceProjects) {
		return
	}
	if !h.Quotas.CheckOrg(w, r, orgID, billing.ResourceDeploymentsToday) {
		return
	}
	if tpl.IncludesDatabase && !h.Quotas.CheckOrg(w, r, orgID, billing.ResourceDatabases) {
		return
	}
	if tpl.IncludesBucket && !h.Quotas.CheckOrg(w, r, orgID, billing.ResourceBuckets) {
		return
	}

	slug, err := h.uniqueSlug(ctx, orgID, base)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to allocate project slug", nil)
		return
	}
	var project domain.Project
	for attempt := 0; attempt < 5; attempt++ {
		project, err = h.Store.CreateProject(ctx, domain.Project{OrgID: orgID, Name: name, Slug: slug, Region: "auto",
			Metadata: map[string]any{"starter_template": tpl.ID}})
		if err == nil {
			break
		}
		if !errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create project", nil)
			return
		}
		slug = fmt.Sprintf("%s-%d", base, attempt+2)
		if s2, uerr := h.uniqueSlug(ctx, orgID, slug); uerr == nil {
			slug = s2
		}
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusConflict, "project_slug_exists", "could not allocate a unique project slug", nil)
		return
	}
	steps := []Step{{Key: "project", Label: "Project", Status: "completed", Detail: project.Name + " (" + project.Slug + ")"}}
	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: orgID, ProjectID: project.ID, ActorID: actor.ID, Action: "project.created", ResourceType: "project", ResourceID: project.ID,
		Metadata: map[string]any{"name": project.Name, "slug": project.Slug, "source": "starter_template", "template_id": tpl.ID},
	})

	var createdDB *domain.DatabaseInstance
	var createdBucket *domain.R2Bucket
	rollback := func() {
		if createdBucket != nil && h.Storage != nil {
			h.Storage.DeprovisionBucketForTemplate(context.Background(), project.ID, *createdBucket)
		}
		if createdDB != nil && h.Databases != nil {
			h.Databases.DeprovisionForTemplate(context.Background(), project.ID, *createdDB)
		}
		_ = h.Store.DeleteProject(context.Background(), project.ID)
	}

	dbURL := ""
	if tpl.IncludesDatabase {
		if h.Databases == nil {
			rollback()
			httputil.WriteError(w, r, http.StatusInternalServerError, "provision_error", "database provisioner unavailable", nil)
			return
		}
		db, plain, derr := h.Databases.ProvisionForTemplate(ctx, project, actor.ID, tpl.DatabaseName)
		if derr != nil {
			rollback()
			status, code, msg := http.StatusInternalServerError, "provision_error", derr.Error()
			var pe *databases.ProvisionError
			if errors.As(derr, &pe) {
				status, code, msg = pe.Status, pe.Code, pe.Message
			}
			httputil.WriteError(w, r, status, code, msg, nil)
			return
		}
		// Never echo plaintext credentials in the launch response.
		safeDB := db
		if safeDB.MaskedURI != "" {
			safeDB.ConnectionURI = safeDB.MaskedURI
		} else {
			safeDB.ConnectionURI = store.MaskURI(safeDB.ConnectionURI)
		}
		createdDB = &safeDB
		dbURL = plain
		provider := db.Provider
		if provider == "" {
			provider = db.ProvisionMode
		}
		steps = append(steps, Step{Key: "database", Label: "Postgres DB", Status: "completed", Detail: db.Name + " (" + provider + ", " + db.Status + ")"})
	} else {
		steps = append(steps, Step{Key: "database", Label: "Postgres DB", Status: "skipped", Detail: "not included in this template"})
	}

	bucketName := ""
	if tpl.IncludesBucket {
		if h.Storage == nil {
			rollback()
			httputil.WriteError(w, r, http.StatusInternalServerError, "provision_error", "storage provisioner unavailable", nil)
			return
		}
		b, berr := h.Storage.ProvisionBucketForTemplate(ctx, project, actor.ID, bucketNameFor(project.Slug, tpl.BucketName), tpl.BucketPublic)
		if berr != nil {
			rollback()
			status, code, msg := http.StatusInternalServerError, "provision_error", berr.Error()
			var be *storage.BucketProvisionError
			if errors.As(berr, &be) {
				status, code, msg = be.Status, be.Code, be.Message
			}
			httputil.WriteError(w, r, status, code, msg, nil)
			return
		}
		createdBucket = &b
		bucketName = b.Name
		steps = append(steps, Step{Key: "bucket", Label: "R2 Bucket", Status: "completed", Detail: b.Name + " (public)"})
	} else {
		steps = append(steps, Step{Key: "bucket", Label: "R2 Bucket", Status: "skipped", Detail: "not included in this template"})
	}

	// Encrypted starter env vars (+ Worker bindings).
	envSummaries := make([]EnvVarSummary, 0, len(tpl.EnvSpecs))
	bindings := make([]deployments.WorkerBinding, 0, len(tpl.EnvSpecs))
	for _, spec := range tpl.EnvSpecs {
		value := spec.Value
		switch spec.Source {
		case "project_name":
			value = project.Name
		case "database_url":
			value = dbURL
		case "bucket_name":
			value = bucketName
		case "random_secret":
			v, rerr := randomHex(32)
			if rerr != nil {
				rollback()
				httputil.WriteError(w, r, http.StatusInternalServerError, "random_error", "failed to generate secret", nil)
				return
			}
			value = v
		}
		if value == "" {
			continue // e.g. DATABASE_URL unavailable
		}
		enc, eerr := h.Cipher.Encrypt(value)
		if eerr != nil {
			rollback()
			httputil.WriteError(w, r, http.StatusInternalServerError, "encryption_error", "failed to encrypt starter env var "+spec.Key, nil)
			return
		}
		saved, serr := h.Store.CreateEnvVar(ctx, domain.EnvVar{
			ProjectID: project.ID, Key: spec.Key, EncryptedValue: enc, KeyVersion: h.Cipher.KeyVersion(), Environment: env,
			IsSecret: spec.IsSecret, Description: spec.Description, CreatedBy: actor.ID, UpdatedBy: actor.ID,
		})
		if serr != nil {
			rollback()
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to store starter env var "+spec.Key, nil)
			return
		}
		envSummaries = append(envSummaries, EnvVarSummary{ID: saved.ID, Key: saved.Key, Environment: saved.Environment, IsSecret: saved.IsSecret, KeyVersion: saved.KeyVersion})
		bindings = append(bindings, deployments.WorkerBinding{Name: saved.Key, Value: value, IsSecret: saved.IsSecret})
		_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
			OrgID: orgID, ProjectID: project.ID, ActorID: actor.ID, Action: "env_var.created", ResourceType: "env_var", ResourceID: saved.ID,
			Metadata: map[string]any{"key": saved.Key, "environment": saved.Environment, "is_secret": saved.IsSecret, "source": "starter_template"},
		})
	}
	keys := make([]string, 0, len(envSummaries))
	for _, e := range envSummaries {
		keys = append(keys, e.Key)
	}
	steps = append(steps, Step{Key: "env_vars", Label: "Encrypted Secrets", Status: "completed", Detail: fmt.Sprintf("%d variable(s) sealed with AES-256-GCM: %s", len(keys), strings.Join(keys, ", "))})

	// Real Cloudflare Worker deployment with the template's ES-module script.
	sha, _ := randomHex(4)
	if len(sha) > 7 {
		sha = sha[:7]
	}
	branch := "main"
	if env == "preview" {
		branch = "preview"
	}
	msg := "Starter template: " + tpl.Name
	pURL := fmt.Sprintf("https://%s.eco.workers.dev", project.Slug)
	if sub := h.workersSubdomain(); sub != "" {
		workerName := deployments.WorkerScriptName(deployments.DeployRequest{ProjectSlug: project.Slug, Environment: env, Branch: branch, CommitSHA: sha})
		pURL = fmt.Sprintf("https://%s.%s.workers.dev", workerName, sub)
	}
	now := time.Now().UTC()
	decision, _ := regions.RecommendPlacement(ctx, h.Store, project, "workers", "")
	depID := store.NewID("dep")
	dep := domain.Deployment{
		ID: depID, ProjectID: project.ID, Target: "cloudflare-workers", Environment: env, Branch: branch,
		CommitSHA: sha, CommitMessage: msg, PreviewURL: pURL, Status: "ready",
		CreatedBy: actor.ID, CreatedAt: now, TriggerSource: "starter_template",
		PlacedRegion: decision.SelectedRegion, PlacementReason: decision.Reason,
	}
	adapterMode := "none"
	adapterExternalID, adapterScriptName := "", ""
	logs := []string{fmt.Sprintf("[template] %s (%s): using bundled ES-module Worker script (%d bytes)", tpl.Name, tpl.ID, len(tpl.WorkerScript))}
	if h.Adapter != nil {
		adapterMode = h.Adapter.Mode()
		res, aerr := h.Adapter.Deploy(ctx, deployments.DeployRequest{
			ProjectID: project.ID, ProjectSlug: project.Slug, DeploymentID: depID, Target: "cloudflare-workers",
			Environment: env, Branch: branch, CommitSHA: sha, CommitMessage: msg,
			EnvBindings: bindings, BundleBytes: []byte(tpl.WorkerScript), MainModule: "worker.mjs",
		})
		if aerr != nil {
			status, code := http.StatusBadGateway, "cloudflare_deploy_failed"
			if errors.Is(aerr, deployments.ErrDeployCredentialsMissing) {
				status, code = http.StatusServiceUnavailable, "cloudflare_credentials_missing"
			}
			_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
				OrgID: orgID, ProjectID: project.ID, ActorID: actor.ID, Action: "template.deploy_failed", ResourceType: "template", ResourceID: tpl.ID,
				Metadata: map[string]any{"error": aerr.Error(), "project_id": project.ID},
			})
			rollback()
			httputil.WriteError(w, r, status, code, "Cloudflare Worker deployment failed: "+aerr.Error(), nil)
			return
		}
		if res.URL != "" {
			dep.PreviewURL = res.URL
		}
		adapterExternalID, adapterScriptName = res.ExternalID, res.ScriptName
		logs = append(logs, res.Logs...)
	}
	if adapterExternalID != "" {
		deployments.RecordExternalDeployment(&dep, adapterExternalID, adapterScriptName)
	}
	finished := time.Now().UTC()
	dep.FinishedAt = &finished
	// Insert the completed deployment so the live URL is persisted (deployment updates do not rewrite preview_url).
	dep, derr := h.Store.CreateDeployment(ctx, dep)
	if derr != nil {
		rollback()
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record deployment", nil)
		return
	}
	logs = append(logs, "[live] "+dep.PreviewURL)
	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: orgID, ProjectID: project.ID, ActorID: actor.ID, Action: "deployment.created", ResourceType: "deployment", ResourceID: dep.ID,
		Metadata: map[string]any{"target": dep.Target, "environment": env, "source": "starter_template", "template_id": tpl.ID, "adapter_mode": adapterMode},
	})
	if h.Events != nil {
		h.Events.Emit(project.ID, "deployment.ready", map[string]any{"deployment_id": dep.ID, "status": dep.Status, "preview_url": dep.PreviewURL})
	}
	steps = append(steps, Step{Key: "deployment", Label: "Edge Worker Deploy", Status: "completed", Detail: dep.PreviewURL})

	launch := domain.TemplateLaunch{
		OrgID: orgID, ProjectID: project.ID, TemplateID: tpl.ID, TemplateName: tpl.Name,
		DeploymentID: dep.ID, LiveURL: dep.PreviewURL, CreatedBy: actor.ID,
	}
	if createdDB != nil {
		launch.DatabaseID = createdDB.ID
	}
	if createdBucket != nil {
		launch.BucketID = createdBucket.ID
	}
	savedLaunch, lerr := h.Store.InsertTemplateLaunch(ctx, launch)
	if lerr != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record template launch", nil)
		return
	}
	_, _ = h.Store.RecordUsageEvent(ctx, domain.UsageEvent{
		OrgID: orgID, ProjectID: project.ID, Meter: "template.deployed", Quantity: 1, Unit: "launch",
		Metadata: map[string]any{"template_id": tpl.ID, "deployment_id": dep.ID},
	})
	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: orgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "template.deployed", ResourceType: "template", ResourceID: tpl.ID,
		Summary:  "starter template " + tpl.Name + " deployed as " + project.Slug + " by " + actor.Email,
		Metadata: map[string]any{"template_id": tpl.ID, "project_id": project.ID, "deployment_id": dep.ID, "database_id": launch.DatabaseID, "bucket_id": launch.BucketID, "live_url": dep.PreviewURL, "launch_id": savedLaunch.ID},
	})
	if h.Obs != nil {
		h.Obs.Log("info", "templates", project.ID, httputil.RequestID(ctx), "starter template "+tpl.ID+" deployed to "+dep.PreviewURL, map[string]any{"deployment_id": dep.ID})
	}

	tplOut := tpl
	httputil.WriteJSON(w, http.StatusCreated, deployResponse{
		Template: tplOut, Project: project, Deployment: dep, Database: createdDB, Bucket: createdBucket,
		EnvVarsCreated: envSummaries, LiveURL: dep.PreviewURL, Steps: steps, Launch: savedLaunch,
		AdapterMode: adapterMode, BuildLogs: logs,
	})
}
