package builds

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/sites"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	defaultBuildTimeout  = 5 * time.Minute
	defaultMaxConcurrent = 4
	maxWorkerBundleBytes = 5 * 1024 * 1024
)

var (
	// ErrInvalidBuildInput is returned when repo_url, branch, or root_directory fails safety validation.
	ErrInvalidBuildInput = errors.New("invalid build input")
	safeBranchRe         = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// TriggerRequest describes a build run request.
type TriggerRequest struct {
	Project       domain.Project
	ActorID       string
	ActorEmail    string
	RepoURL       string
	Branch        string
	CommitSHA     string
	PRNumber      int
	TriggerSource string
	InlineStarter bool
}

// PreviewBranchEnsurer provisions or reuses an isolated PR preview database branch during PR builds.
type PreviewBranchEnsurer interface {
	EnsureForPRBuild(ctx context.Context, project domain.Project, prNumber int, gitBranch string) (domain.PreviewDBBranch, bool, error)
}

// Runner executes Git-to-Build pipelines asynchronously in bounded, sandboxed workspaces.
type Runner struct {
	PreviewBranches           PreviewBranchEnsurer
	Store                     store.Store
	Broker                    *BuildLogBroker
	Obs                       *observability.Hub
	Adapter                   deployments.DeployAdapter
	WorkersSubdomain          string
	APIPublicURL              string
	GitHubToken               string
	GitHubAPIBaseURL          string
	AllowPrivateNetworkProbes bool
	AllowLocalRepoFixtures    bool
	BuildTimeout              time.Duration
	MaxConcurrent             int
	HTTPClient                *http.Client

	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	sem    chan struct{}
	wg     sync.WaitGroup
}

func (r *Runner) init() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Broker == nil {
		r.Broker = NewBuildLogBroker()
	}
	if r.ctx == nil {
		r.ctx, r.cancel = context.WithCancel(context.Background())
	}
	if r.sem == nil {
		maxC := r.MaxConcurrent
		if maxC <= 0 {
			maxC = defaultMaxConcurrent
		}
		r.sem = make(chan struct{}, maxC)
	}
}

// Start binds the runner lifecycle to parentCtx.
func (r *Runner) Start(parentCtx context.Context) {
	r.mu.Lock()
	if r.Broker == nil {
		r.Broker = NewBuildLogBroker()
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	r.ctx, r.cancel = context.WithCancel(parentCtx)
	maxC := r.MaxConcurrent
	if maxC <= 0 {
		maxC = defaultMaxConcurrent
	}
	r.sem = make(chan struct{}, maxC)
	r.mu.Unlock()
}

// Stop cancels all in-flight builds and waits for worker goroutines to exit cleanly.
func (r *Runner) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	r.wg.Wait()
}

// ValidateBranch rejects flag injection, whitespace, control characters, and shell metacharacters.
func ValidateBranch(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "main", nil
	}
	if strings.HasPrefix(s, "-") || strings.Contains(s, "..") {
		return "", fmt.Errorf("%w: unsafe branch name %q", ErrInvalidBuildInput, s)
	}
	if !safeBranchRe.MatchString(s) {
		return "", fmt.Errorf("%w: branch %q contains disallowed characters", ErrInvalidBuildInput, s)
	}
	return s, nil
}

// ValidateRootDirectory blocks absolute paths and ".." path traversal.
func ValidateRootDirectory(raw string) (string, error) {
	clean, err := deployments.SanitizeRelPath(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidBuildInput, err)
	}
	return clean, nil
}

func (r *Runner) loadConfig(ctx context.Context, projectID string) domain.ProjectBuildConfig {
	if r.Store != nil {
		if cfg, err := r.Store.GetBuildConfig(ctx, projectID); err == nil {
			return cfg
		}
	}
	return domain.DefaultBuildConfig(projectID)
}

func (r *Runner) resolveRepoURL(ctx context.Context, projectID, override string) (string, error) {
	raw := strings.TrimSpace(override)
	if raw == "" && r.Store != nil {
		if gc, err := r.Store.GetGitConnection(ctx, projectID); err == nil && gc.RepoOwner != "" && gc.RepoName != "" {
			host := "github.com"
			if gc.Provider == "gitlab" {
				host = "gitlab.com"
			}
			raw = fmt.Sprintf("https://%s/%s/%s.git", host, gc.RepoOwner, gc.RepoName)
		}
	}
	if raw == "" {
		return "", nil
	}
	valid, err := deployments.ValidateRepoURL(raw, r.AllowLocalRepoFixtures)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidBuildInput, err)
	}
	return valid, nil
}

// Trigger validates inputs, creates a queued BuildRun, and starts execution asynchronously.
func (r *Runner) Trigger(ctx context.Context, req TriggerRequest) (domain.BuildRun, error) {
	r.init()

	branch, err := ValidateBranch(req.Branch)
	if err != nil {
		return domain.BuildRun{}, err
	}
	var repoURL string
	if !req.InlineStarter {
		repoURL, err = r.resolveRepoURL(ctx, req.Project.ID, req.RepoURL)
	}
	if err != nil {
		return domain.BuildRun{}, err
	}
	cfg := r.loadConfig(ctx, req.Project.ID)
	if _, err := ValidateRootDirectory(cfg.RootDirectory); err != nil {
		return domain.BuildRun{}, err
	}
	triggerSource := strings.TrimSpace(req.TriggerSource)
	if triggerSource == "" {
		triggerSource = "manual"
	}

	run, err := r.Store.CreateBuildRun(ctx, domain.BuildRun{
		ProjectID:       req.Project.ID,
		RepoURL:         repoURL,
		Branch:          branch,
		CommitSHA:       strings.TrimSpace(req.CommitSHA),
		PRNumber:        req.PRNumber,
		TriggerSource:   triggerSource,
		Framework:       cfg.Framework,
		Status:          "queued",
		InstallCommand:  cfg.InstallCommand,
		BuildCommand:    cfg.BuildCommand,
		OutputDirectory: cfg.OutputDirectory,
		CreatedAt:       time.Now().UTC(),
	})
	if err != nil {
		return domain.BuildRun{}, err
	}

	_ = r.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: req.Project.OrgID, ProjectID: req.Project.ID,
		ActorID: req.ActorID, ActorEmail: req.ActorEmail,
		Action: "build.triggered", ResourceType: "build_run", ResourceID: run.ID,
		Summary: fmt.Sprintf("triggered build %s on branch %s (%s)", run.ID, run.Branch, run.TriggerSource),
		Metadata: map[string]any{
			"build_id":       run.ID,
			"branch":         run.Branch,
			"pr_number":      run.PRNumber,
			"trigger_source": run.TriggerSource,
			"repo_url":       run.RepoURL,
		},
	})

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.execute(run, req.Project, cfg, req.ActorID, req.ActorEmail)
	}()

	return run, nil
}

// TriggerFromWebhook satisfies gitint.BuildTrigger so GitHub push & PR webhooks run real builds.
func (r *Runner) TriggerFromWebhook(ctx context.Context, project domain.Project, repoURL, branch, commitSHA string, prNumber int, triggerSource string) (domain.BuildRun, error) {
	return r.Trigger(ctx, TriggerRequest{
		Project:       project,
		ActorID:       "git:github",
		ActorEmail:    "github-webhook@popdeploy.dev",
		RepoURL:       repoURL,
		Branch:        branch,
		CommitSHA:     commitSHA,
		PRNumber:      prNumber,
		TriggerSource: triggerSource,
	})
}

// ScrubbedBuildEnv builds a clean environment for user install/build commands so
// control-plane secrets (DATABASE_URL, JWT_SECRET, CLOUDFLARE_API_TOKEN, ENCRYPTION_KEY, etc.)
// are NEVER leaked into user build processes.
func ScrubbedBuildEnv(tmpHome, tmpDir, buildID, branch, nodeVersion string) []string {
	pathVal := os.Getenv("PATH")
	if pathVal == "" {
		pathVal = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	}
	if nodeVersion == "" {
		nodeVersion = "20"
	}
	return []string{
		"PATH=" + pathVal,
		"HOME=" + tmpHome,
		"TMPDIR=" + tmpDir,
		"CI=true",
		"NODE_ENV=production",
		"POPDEPLOY_BUILD_ID=" + buildID,
		"POPDEPLOY_BRANCH=" + branch,
		"POPDEPLOY_NODE_VERSION=" + nodeVersion,
	}
}

func (r *Runner) execute(run domain.BuildRun, project domain.Project, cfg domain.ProjectBuildConfig, actorID, actorEmail string) {
	r.mu.Lock()
	baseCtx := r.ctx
	sem := r.sem
	r.mu.Unlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	// Acquire bounded concurrency slot
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-baseCtx.Done():
		r.finishRun(context.Background(), run, project, actorID, actorEmail, "cancelled", "build cancelled before start", time.Now().UTC())
		return
	}

	timeout := r.BuildTimeout
	if timeout <= 0 {
		timeout = defaultBuildTimeout
	}
	ctx, cancel := context.WithTimeout(baseCtx, timeout)
	defer cancel()

	started := time.Now().UTC()
	run.Status = "running"
	run.StartedAt = &started
	if updated, err := r.Store.UpdateBuildRun(ctx, run); err == nil {
		run = updated
	}
	r.Broker.PublishStatus(run)

	var seq atomic.Int64
	logLine := func(step, stream, line string) {
		n := int(seq.Add(1))
		entry, err := r.Store.AppendBuildLog(context.Background(), domain.BuildRunLog{
			BuildID:   run.ID,
			Seq:       n,
			Step:      step,
			Stream:    stream,
			Line:      line,
			CreatedAt: time.Now().UTC(),
		})
		if err != nil {
			entry = domain.BuildRunLog{
				BuildID:   run.ID,
				Seq:       n,
				Step:      step,
				Stream:    stream,
				Line:      line,
				CreatedAt: time.Now().UTC(),
			}
		}
		r.Broker.PublishLog(entry)
		if r.Obs != nil && r.Obs.Broker != nil {
			lvl := "info"
			if stream == "stderr" {
				lvl = "warn"
			}
			r.Obs.Broker.Publish(project.ID, observability.LiveLogEvent{
				ID:        fmt.Sprintf("bld_%s_%d", run.ID, n),
				ProjectID: project.ID,
				Timestamp: entry.CreatedAt,
				Level:     lvl,
				Source:    "build",
				Message:   fmt.Sprintf("[%s] %s", step, line),
				Fields:    map[string]any{"build_id": run.ID, "step": step, "seq": n},
			})
		}
	}

	// Upgrade 21: For PR builds, automatically provision or reuse an isolated Postgres DB branch and log injected DATABASE_URL.
	if run.PRNumber > 0 && r.PreviewBranches != nil {
		if prBranch, created, bErr := r.PreviewBranches.EnsureForPRBuild(ctx, project, run.PRNumber, run.Branch); bErr == nil {
			verb := "Reused"
			if created {
				verb = "Provisioned"
			}
			logLine("db_branch", "stdout", fmt.Sprintf("%s isolated %s preview DB branch %s for PR #%d", verb, prBranch.Provider, prBranch.BranchName, run.PRNumber))
			logLine("db_branch", "stdout", fmt.Sprintf("Injected DATABASE_URL=%s into preview runtime", prBranch.ConnectionURIMasked))
		} else {
			logLine("db_branch", "stderr", fmt.Sprintf("Preview DB branch skipped: %v", bErr))
		}
	}

	tmpDir, err := os.MkdirTemp("", "popdeploy-build-*")
	if err != nil {
		logLine("clone", "stderr", "failed to allocate build workspace: "+err.Error())
		r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", err.Error(), started)
		return
	}
	defer os.RemoveAll(tmpDir)

	repoDir := filepath.Join(tmpDir, "repo")
	tmpHome := filepath.Join(tmpDir, "home")
	_ = os.MkdirAll(tmpHome, 0o755)
	env := ScrubbedBuildEnv(tmpHome, tmpDir, run.ID, run.Branch, cfg.NodeVersion)

	// Step 1: Clone (or inline starter workspace if no remote repo is connected)
	if run.RepoURL != "" {
		logLine("clone", "system", fmt.Sprintf("Cloning %s (branch %s)...", run.RepoURL, run.Branch))
		if err := r.runCommand(ctx, tmpDir, env, "clone", logLine, "git", "clone", "--depth", "1", "--branch", run.Branch, "--", run.RepoURL, repoDir); err != nil {
			logLine("clone", "stderr", "git clone failed: "+err.Error())
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", "git clone failed: "+err.Error(), started)
			return
		}
		if run.CommitSHA == "" {
			if out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--short=12", "HEAD").Output(); err == nil {
				run.CommitSHA = strings.TrimSpace(string(out))
			}
		}
		logLine("clone", "stdout", fmt.Sprintf("Checked out %s @ %s", run.Branch, firstNonEmpty(run.CommitSHA, "HEAD")))
	} else {
		logLine("clone", "system", "No remote Git repository connected; initializing PopDeploy inline starter workspace")
		if err := writeInlineStarterWorkspace(repoDir, project, run); err != nil {
			logLine("clone", "stderr", "failed to prepare starter workspace: "+err.Error())
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", err.Error(), started)
			return
		}
		if run.CommitSHA == "" {
			run.CommitSHA = "starter-" + run.ID[max(0, len(run.ID)-6):]
		}
		logLine("clone", "stdout", "Prepared inline starter workspace (index.html + src/index.js)")
	}

	// Validate root_directory containment inside repoDir
	cleanRoot, err := ValidateRootDirectory(cfg.RootDirectory)
	if err != nil {
		logLine("detect", "stderr", err.Error())
		r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", err.Error(), started)
		return
	}
	workDir := repoDir
	if cleanRoot != "" {
		workDir = filepath.Join(repoDir, cleanRoot)
		rel, relErr := filepath.Rel(repoDir, workDir)
		if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			errMsg := "root_directory escapes build workspace"
			logLine("detect", "stderr", errMsg)
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", errMsg, started)
			return
		}
		if info, statErr := os.Stat(workDir); statErr != nil || !info.IsDir() {
			errMsg := fmt.Sprintf("root_directory %q does not exist in repository", cleanRoot)
			logLine("detect", "stderr", errMsg)
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", errMsg, started)
			return
		}
	}

	// Step 2: Framework Auto-Detection
	detected := DetectFramework(workDir)
	framework := detected.Framework
	installCmd := detected.InstallCommand
	buildCmd := detected.BuildCommand
	outputDir := detected.OutputDirectory
	entryFile := detected.EntryFile

	if !cfg.AutoDetect {
		if cfg.Framework != "" && cfg.Framework != "auto" {
			framework = cfg.Framework
		}
		installCmd = strings.TrimSpace(cfg.InstallCommand)
		buildCmd = strings.TrimSpace(cfg.BuildCommand)
		if strings.TrimSpace(cfg.OutputDirectory) != "" {
			outputDir = strings.TrimSpace(cfg.OutputDirectory)
		}
		if strings.TrimSpace(cfg.EntryFile) != "" {
			entryFile = strings.TrimSpace(cfg.EntryFile)
		}
	} else {
		if cfg.Framework != "" && cfg.Framework != "auto" {
			framework = cfg.Framework
		}
		// Honor explicit non-default custom commands if user overrode them
		if strings.TrimSpace(cfg.InstallCommand) != "" && cfg.InstallCommand != "npm ci" {
			installCmd = strings.TrimSpace(cfg.InstallCommand)
		}
		if strings.TrimSpace(cfg.BuildCommand) != "" && cfg.BuildCommand != "npm run build" {
			buildCmd = strings.TrimSpace(cfg.BuildCommand)
		}
		if strings.TrimSpace(cfg.OutputDirectory) != "" && cfg.OutputDirectory != "dist" {
			outputDir = strings.TrimSpace(cfg.OutputDirectory)
		}
		if strings.TrimSpace(cfg.EntryFile) != "" {
			entryFile = strings.TrimSpace(cfg.EntryFile)
		}
	}

	run.Framework = framework
	run.InstallCommand = installCmd
	run.BuildCommand = buildCmd
	run.OutputDirectory = outputDir
	if updated, err := r.Store.UpdateBuildRun(ctx, run); err == nil {
		run = updated
	}
	r.Broker.PublishStatus(run)
	logLine("detect", "stdout", fmt.Sprintf("Framework: %s (%s)", framework, detected.Reason))
	logLine("detect", "stdout", fmt.Sprintf("Commands: install=%q build=%q output=%q", installCmd, buildCmd, outputDir))

	// Step 3: Install
	if installCmd != "" && fileExists(filepath.Join(workDir, "package.json")) {
		logLine("install", "system", "$ "+installCmd)
		if err := r.runShellStep(ctx, workDir, env, "install", installCmd, logLine); err != nil {
			logLine("install", "stderr", "install step failed: "+err.Error())
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", "install failed: "+err.Error(), started)
			return
		}
	} else {
		logLine("install", "system", "Skipping install step (no package.json or empty install_command)")
	}

	// Step 4: Build
	if buildCmd != "" {
		logLine("build", "system", "$ "+buildCmd)
		if err := r.runShellStep(ctx, workDir, env, "build", buildCmd, logLine); err != nil {
			logLine("build", "stderr", "build step failed: "+err.Error())
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", "build failed: "+err.Error(), started)
			return
		}
	} else {
		logLine("build", "system", "Skipping build step (no build_command configured)")
	}

	// Step 5: Package & Deploy via Cloudflare Worker Deployer (with Multi-File Edge Asset CDN support)
	isPreview := run.PRNumber > 0 || (run.Branch != "main" && run.Branch != "master")
	var pendingManifest *domain.SiteAssetManifest
	var scriptBytes []byte
	var bundleSource string

	if assetDir, ok := resolveStaticAssetDir(workDir, outputDir, entryFile, framework); ok {
		logLine("deploy", "system", fmt.Sprintf("Collecting multi-file Edge Asset CDN bundle from %s...", assetDir))
		collected, colErr := sites.CollectAssetBundle(assetDir)
		if colErr == nil && collected.FileCount > 0 {
			manID := store.NewID("man")
			spaFallback := framework == "vite" || framework == "static" || framework == "nextjs"
			man := domain.SiteAssetManifest{
				ID:          manID,
				ProjectID:   project.ID,
				BuildID:     run.ID,
				Framework:   framework,
				SPAFallback: spaFallback,
				FileCount:   collected.FileCount,
				TotalBytes:  collected.TotalBytes,
				R2Prefix:    fmt.Sprintf("sites/%s/%s", project.ID, manID),
				Files:       collected.Files,
				IsActive:    !isPreview,
				CreatedAt:   time.Now().UTC(),
			}
			var rules []domain.SiteRoutingRule
			if r.Store != nil {
				rules, _ = r.Store.ListSiteRoutingRules(ctx, project.ID)
			}
			// Upgrade 27: point the Edge Router Worker's flags/WAF/image upstream at the configured
			// control-plane URL (API_PUBLIC_URL), matching sites.Handler promote behavior.
			apiBase := strings.TrimRight(strings.TrimSpace(r.APIPublicURL), "/")
			if apiBase == "" {
				apiBase = "https://api.popdeploy.dev"
			}
			routerOpts := sites.EdgeRouterOptions{FlagsAPIBaseURL: apiBase}
			if r.Store != nil {
				if settings, sErr := r.Store.GetAnalyticsSettings(ctx, project.ID); sErr == nil && settings.Enabled && settings.AutoInjectBeacon {
					routerOpts.AnalyticsAutoInject = true
					routerOpts.AnalyticsCollectURL = apiBase + "/api/v1/projects/" + project.ID + "/analytics/collect"
					routerOpts.AnalyticsVitalsEnabled = settings.VitalsEnabled
					routerOpts.AnalyticsSampleRate = settings.SampleRate
				}
			}
			scriptBytes = sites.GenerateEdgeRouterWorkerWithOptions(man, rules, collected.InlineAssets, routerOpts)
			bundleSource = fmt.Sprintf("Edge Asset CDN bundle (%d files, %d bytes)", collected.FileCount, collected.TotalBytes)
			pendingManifest = &man
		}
	}

	if len(scriptBytes) == 0 {
		logLine("deploy", "system", "Packaging Worker bundle for Cloudflare Edge...")
		var pkgErr error
		scriptBytes, bundleSource, pkgErr = packageWorkerBundle(workDir, outputDir, entryFile, project, run)
		if pkgErr != nil {
			logLine("deploy", "stderr", "packaging failed: "+pkgErr.Error())
			r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", "packaging failed: "+pkgErr.Error(), started)
			return
		}
	}
	if len(scriptBytes) > maxWorkerBundleBytes {
		errMsg := fmt.Sprintf("bundle size %d exceeds 5 MB Worker limit", len(scriptBytes))
		logLine("deploy", "stderr", errMsg)
		r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", errMsg, started)
		return
	}
	logLine("deploy", "stdout", fmt.Sprintf("Packaged %d bytes from %s", len(scriptBytes), bundleSource))
	envName := "production"
	workerSlug := project.Slug
	if isPreview {
		envName = "preview"
		if run.PRNumber > 0 {
			workerSlug = fmt.Sprintf("%s-pr-%d", project.Slug, run.PRNumber)
		} else {
			workerSlug = fmt.Sprintf("%s-%s", project.Slug, sanitizeSlugPart(run.Branch))
		}
	}

	adapter := r.Adapter
	if adapter == nil {
		adapter = deployments.NewDeployAdapterWithSubdomain("stub", "", "", r.WorkersSubdomain)
	}
	depID := store.NewID("dep")
	deployRes, err := adapter.Deploy(ctx, deployments.DeployRequest{
		ProjectID:     project.ID,
		ProjectSlug:   workerSlug,
		DeploymentID:  depID,
		Target:        "cloudflare-workers",
		Environment:   envName,
		Branch:        run.Branch,
		CommitSHA:     run.CommitSHA,
		CommitMessage: fmt.Sprintf("Build %s (%s)", run.ID, run.Framework),
		BundleBytes:   scriptBytes,
		MainModule:    "worker.mjs",
	})
	if err != nil {
		logLine("deploy", "stderr", "Cloudflare Worker deploy failed: "+err.Error())
		r.finishRun(context.Background(), run, project, actorID, actorEmail, "failed", "deploy failed: "+err.Error(), started)
		return
	}

	now := time.Now().UTC()
	var prNumPtr *int
	if run.PRNumber > 0 {
		n := run.PRNumber
		prNumPtr = &n
	}
	dep, err := r.Store.CreateDeployment(context.Background(), domain.Deployment{
		ID:               depID,
		ProjectID:        project.ID,
		Target:           "cloudflare-workers",
		Environment:      envName,
		Branch:           run.Branch,
		CommitSHA:        run.CommitSHA,
		CommitMessage:    fmt.Sprintf("Git-to-Build %s (%s)", run.ID, run.Framework),
		GitBranch:        run.Branch,
		GitCommitSHA:     run.CommitSHA,
		GitCommitMessage: fmt.Sprintf("Git-to-Build %s (%s)", run.ID, run.Framework),
		TriggerSource:    run.TriggerSource,
		PreviewURL:       deployRes.URL,
		Status:           "ready",
		CreatedBy:        firstNonEmpty(actorID, "build-runner"),
		CreatedAt:        now,
		FinishedAt:       &now,
		IsPreview:        isPreview,
		PRNumber:         prNumPtr,
	})
	if err == nil && deployRes.ExternalID != "" {
		// Upgrade 36: persist the Cloudflare external ID so rollback can target the real artifact.
		deployments.RecordExternalDeployment(&dep, deployRes.ExternalID, deployRes.ScriptName)
		if updated, uerr := r.Store.UpdateDeployment(context.Background(), dep); uerr == nil {
			dep = updated
		}
	}
	if err == nil {
		run.DeploymentID = dep.ID
	} else {
		run.DeploymentID = depID
	}
	run.PreviewURL = deployRes.URL
	logLine("deploy", "stdout", fmt.Sprintf("Deployed to %s (mode=%s, deployment=%s)", deployRes.URL, deployRes.Mode, run.DeploymentID))

	if pendingManifest != nil && r.Store != nil {
		pendingManifest.DeploymentID = run.DeploymentID
		pendingManifest.PreviewURL = deployRes.URL
		if savedMan, mErr := r.Store.CreateSiteAssetManifest(context.Background(), *pendingManifest); mErr == nil {
			logLine("deploy", "stdout", fmt.Sprintf("Published Edge Asset Manifest %s (%d files, %d bytes, active=%v)", savedMan.ID, savedMan.FileCount, savedMan.TotalBytes, savedMan.IsActive))
		}
	}

	// Step 6: Optional GitHub PR Preview Comment
	if run.PRNumber > 0 && cfg.PRCommentsEnabled {
		commentURL, note, commentErr := r.postPRComment(ctx, project.ID, run)
		if commentErr != nil {
			logLine("pr-comment", "stderr", "failed to post PR preview comment: "+commentErr.Error())
		} else if commentURL != "" {
			run.PRCommentURL = commentURL
			logLine("pr-comment", "stdout", "Posted PopDeploy PR preview comment: "+commentURL)
		} else {
			logLine("pr-comment", "system", note)
		}
	} else if run.PRNumber > 0 {
		logLine("pr-comment", "system", "PR comments disabled in project build configuration")
	}

	r.finishRun(context.Background(), run, project, actorID, actorEmail, "succeeded", "", started)
}

func (r *Runner) finishRun(ctx context.Context, run domain.BuildRun, project domain.Project, actorID, actorEmail, status, errMsg string, started time.Time) {
	finished := time.Now().UTC()
	run.Status = status
	run.ErrorMessage = errMsg
	run.FinishedAt = &finished
	run.DurationMs = int(finished.Sub(started).Milliseconds())
	if run.DurationMs < 1 {
		run.DurationMs = 1
	}
	if updated, err := r.Store.UpdateBuildRun(ctx, run); err == nil {
		run = updated
	}

	action := "build.succeeded"
	if status != "succeeded" {
		action = "build.failed"
	}
	_ = r.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID,
		ActorID: actorID, ActorEmail: actorEmail,
		Action: action, ResourceType: "build_run", ResourceID: run.ID,
		Summary: fmt.Sprintf("build %s %s in %dms (%s)", run.ID, status, run.DurationMs, run.Framework),
		Metadata: map[string]any{
			"build_id":      run.ID,
			"deployment_id": run.DeploymentID,
			"framework":     run.Framework,
			"duration_ms":   run.DurationMs,
			"preview_url":   run.PreviewURL,
			"error":         run.ErrorMessage,
		},
	})

	r.Broker.PublishStatus(run)
	r.Broker.PublishDone(run)
}

func (r *Runner) runCommand(ctx context.Context, dir string, env []string, step string, logLine func(step, stream, line string), bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	return streamExec(cmd, step, logLine)
}

func (r *Runner) runShellStep(ctx context.Context, dir string, env []string, step, script string, logLine func(step, stream, line string)) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = env
	return streamExec(cmd, step, logLine)
}

func streamExec(cmd *exec.Cmd, step string, logLine func(step, stream, line string)) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	scan := func(rc io.ReadCloser, stream string) {
		defer wg.Done()
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			logLine(step, stream, sc.Text())
		}
	}
	wg.Add(2)
	go scan(stdout, "stdout")
	go scan(stderr, "stderr")
	wg.Wait()
	return cmd.Wait()
}

func writeInlineStarterWorkspace(repoDir string, project domain.Project, run domain.BuildRun) error {
	if err := os.MkdirAll(filepath.Join(repoDir, "src"), 0o755); err != nil {
		return err
	}
	html := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>%s — PopDeploy</title></head>
<body style="background:#050506;color:#fff;font-family:system-ui,sans-serif;padding:48px">
  <h1 style="color:#EF4444">%s</h1>
  <p>Built and deployed by PopDeploy Git-to-Build Pipeline (%s @ %s).</p>
</body>
</html>
`, project.Name, project.Name, run.Branch, run.ID)
	if err := os.WriteFile(filepath.Join(repoDir, "index.html"), []byte(html), 0o644); err != nil {
		return err
	}
	worker := fmt.Sprintf(`export default {
  async fetch(request) {
    const url = new URL(request.url);
    if (url.pathname === "/healthz") {
      return Response.json({ ok: true, project: %q, branch: %q, build_id: %q });
    }
    return new Response(%q, { headers: { "content-type": "text/html; charset=utf-8" } });
  }
};
`, project.Slug, run.Branch, run.ID, html)
	if err := os.WriteFile(filepath.Join(repoDir, "src", "index.js"), []byte(worker), 0o644); err != nil {
		return err
	}
	wrangler := fmt.Sprintf("name = %q\nmain = \"src/index.js\"\ncompatibility_date = \"2025-01-01\"\n", project.Slug)
	return os.WriteFile(filepath.Join(repoDir, "wrangler.toml"), []byte(wrangler), 0o644)
}

func packageWorkerBundle(workDir, outputDir, entryFile string, project domain.Project, run domain.BuildRun) ([]byte, string, error) {
	candidates := make([]string, 0, 10)
	if strings.TrimSpace(entryFile) != "" {
		candidates = append(candidates, entryFile)
	}
	if strings.TrimSpace(outputDir) != "" && outputDir != "." {
		candidates = append(candidates,
			filepath.Join(outputDir, "_worker.js"),
			filepath.Join(outputDir, "index.js"),
			filepath.Join(outputDir, "worker.js"),
		)
	}
	candidates = append(candidates,
		"_worker.js",
		"dist/index.js",
		"dist/worker.js",
		"src/index.js",
		"worker.js",
		"index.js",
	)
	for _, rel := range candidates {
		clean, err := ValidateRootDirectory(rel)
		if err != nil || clean == "" {
			continue
		}
		full := filepath.Join(workDir, clean)
		if fileExists(full) {
			raw, err := os.ReadFile(full)
			if err == nil && len(raw) > 0 {
				return raw, clean, nil
			}
		}
	}

	// Wrap built HTML from outputDir/index.html or index.html in an ES-module Worker
	htmlCandidates := []string{}
	if strings.TrimSpace(outputDir) != "" && outputDir != "." {
		htmlCandidates = append(htmlCandidates, filepath.Join(outputDir, "index.html"))
	}
	htmlCandidates = append(htmlCandidates, "dist/index.html", "out/index.html", "index.html")
	for _, rel := range htmlCandidates {
		clean, err := ValidateRootDirectory(rel)
		if err != nil || clean == "" {
			continue
		}
		full := filepath.Join(workDir, clean)
		if fileExists(full) {
			raw, err := os.ReadFile(full)
			if err == nil {
				wrapped := fmt.Sprintf(`const HTML = %s;
export default {
  async fetch(request) {
    const url = new URL(request.url);
    if (url.pathname === "/healthz") {
      return Response.json({ ok: true, project: %q, framework: %q, build_id: %q });
    }
    return new Response(HTML, { headers: { "content-type": "text/html; charset=utf-8" } });
  }
};
`, jsonQuote(string(raw)), project.Slug, run.Framework, run.ID)
				return []byte(wrapped), clean + " (wrapped ES Worker)", nil
			}
		}
	}

	// Fallback minimal Worker so valid builds with non-HTML output still deploy cleanly
	fallback := fmt.Sprintf(`export default {
  async fetch() {
    return Response.json({ ok: true, project: %q, framework: %q, branch: %q, build_id: %q });
  }
};
`, project.Slug, run.Framework, run.Branch, run.ID)
	return []byte(fallback), "generated fallback Worker", nil
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (r *Runner) postPRComment(ctx context.Context, projectID string, run domain.BuildRun) (commentURL, skipNote string, err error) {
	token := strings.TrimSpace(r.GitHubToken)
	if token == "" {
		return "", "Skipping PR preview comment (GITHUB_TOKEN is not configured)", nil
	}
	owner, repoName := parseGitHubOwnerRepo(run.RepoURL)
	if (owner == "" || repoName == "") && r.Store != nil {
		if gc, gErr := r.Store.GetGitConnection(ctx, projectID); gErr == nil {
			owner, repoName = gc.RepoOwner, gc.RepoName
		}
	}
	if owner == "" || repoName == "" {
		return "", "Skipping PR preview comment (no GitHub owner/repo resolved)", nil
	}

	baseURL := strings.TrimRight(strings.TrimSpace(r.GitHubAPIBaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments", baseURL, url.PathEscape(owner), url.PathEscape(repoName), run.PRNumber)

	bodyMarkdown := fmt.Sprintf(
		"### PopDeploy Preview Ready\n\n| Field | Value |\n|---|---|\n| **Status** | Succeeded |\n| **Framework** | `%s` |\n| **Branch** | `%s` |\n| **Preview URL** | %s |\n| **Build ID** | `%s` |\n",
		run.Framework, run.Branch, run.PreviewURL, run.ID,
	)
	payload, _ := json.Marshal(map[string]string{"body": bodyMarkdown})

	client := r.HTTPClient
	if client == nil {
		client = httputil.NewSafeHTTPClient(10*time.Second, r.AllowPrivateNetworkProbes)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PopDeploy-Control-Plane/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("GitHub API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		HTMLURL string `json:"html_url"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if parsed.HTMLURL == "" {
		parsed.HTMLURL = endpoint
	}
	return parsed.HTMLURL, "", nil
}

func parseGitHubOwnerRepo(rawURL string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.Contains(strings.ToLower(u.Host), "github.com") {
		return "", ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return "", ""
	}
	owner := parts[0]
	repoName := strings.TrimSuffix(parts[1], ".git")
	return owner, repoName
}

func sanitizeSlugPart(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 20 {
		out = strings.TrimRight(out[:20], "-")
	}
	if out == "" {
		return "preview"
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// resolveStaticAssetDir returns the output asset directory when a build produces a
// multi-file static/SPA/SSR bundle (Vite, Next.js static export, Astro, or static HTML)
// rather than a single custom Worker script.
func resolveStaticAssetDir(workDir, outputDir, entryFile, framework string) (string, bool) {
	if strings.TrimSpace(entryFile) != "" {
		return "", false
	}
	switch framework {
	case "cloudflare-worker", "hono", "node-api":
		return "", false
	}
	// If the project has an explicit Worker script in root/src, keep Worker packaging unless it's a static framework with built output
	candidates := make([]string, 0, 3)
	if cleanOut, err := ValidateRootDirectory(outputDir); err == nil && cleanOut != "" && cleanOut != "." {
		candidates = append(candidates, filepath.Join(workDir, cleanOut))
	}
	candidates = append(candidates, filepath.Join(workDir, "dist"), filepath.Join(workDir, "out"), workDir)
	for _, dir := range candidates {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		if fileExists(filepath.Join(dir, "_worker.js")) {
			return "", false
		}
		if fileExists(filepath.Join(dir, "index.html")) {
			// If it's the root dir and there's also a src/index.js Worker (like inline starter), let Worker script win unless framework is static/vite/astro/nextjs without src/index.js
			if dir == workDir && fileExists(filepath.Join(workDir, "src", "index.js")) && framework != "static" {
				continue
			}
			return dir, true
		}
	}
	return "", false
}
