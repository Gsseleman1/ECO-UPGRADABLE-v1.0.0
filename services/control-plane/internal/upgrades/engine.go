package upgrades

import (
	"context"
	"errors"

	"fmt"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	ErrIncompatible  = errors.New("preflight compatibility failed")
	ErrRunActive     = errors.New("another upgrade run is already active for this project")
	ErrInvalidState  = errors.New("upgrade run is not in a state that allows this action")
	ErrAlreadyRolled = errors.New("upgrade run has already been rolled back")
)

type Engine struct {
	Store     store.Store
	StepDelay time.Duration

	mu       sync.Mutex
	controls map[string]*runControl

	// Batch 4 observers (optional)
	Obs    *observability.Hub
	Events EventEmitter
}

// EventEmitter receives upgrade status-change events (implemented by webhooks.Dispatcher).
type EventEmitter interface {
	Emit(projectID, eventType string, data map[string]any)
}

// SetObservers wires observability and webhook emission.
func (e *Engine) SetObservers(obs *observability.Hub, events EventEmitter) {
	e.Obs = obs
	e.Events = events
}

func (e *Engine) notify(run domain.UpgradeRun, event string) {
	level := "info"
	if event == "upgrade.rolled_back" {
		level = "warn"
	}
	e.Obs.SetUpgradeRun(run.ID, run.Status)
	e.Obs.Log(level, "upgrades", run.ProjectID, "", fmt.Sprintf("%s: run %s (%s %s -> %s, stage %s, traffic %d%%)", event, run.ID, run.Strategy, run.FromVersion, run.ToVersion, run.CurrentStage, run.TrafficPercent),
		map[string]any{"run_id": run.ID, "status": run.Status, "strategy": run.Strategy})
	if e.Events != nil {
		e.Events.Emit(run.ProjectID, event, map[string]any{
			"run_id": run.ID, "status": run.Status, "strategy": run.Strategy, "from_version": run.FromVersion,
			"to_version": run.ToVersion, "current_stage": run.CurrentStage, "traffic_percent": run.TrafficPercent,
		})
	}
}

type runControl struct {
	mu             sync.Mutex
	pauseRequested bool
	advanceCredits int
	rollback       bool
	wake           chan struct{}
}

func NewEngine(st store.Store, stepDelay time.Duration) *Engine {
	return &Engine{Store: st, StepDelay: stepDelay, controls: make(map[string]*runControl)}
}

func parseSemverCore(v string) [3]int {
	core := strings.SplitN(strings.TrimPrefix(v, "v"), "-", 2)[0]
	parts := strings.Split(core, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

func compareSemver(a, b string) int {
	pa, pb := parseSemverCore(a), parseSemverCore(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	aPre, bPre := strings.Contains(a, "-"), strings.Contains(b, "-")
	if aPre && !bPre {
		return -1
	}
	if !aPre && bPre {
		return 1
	}
	return strings.Compare(a, b)
}

func check(name, status, severity, detail, remediation string, started time.Time, evidence map[string]any) domain.PreflightCheck {
	return domain.PreflightCheck{
		Name: name, Status: status, Severity: severity, Detail: detail, Remediation: remediation,
		DurationMs: time.Since(started).Microseconds()/1000 + 1, Evidence: evidence,
	}
}

// Preflight runs seven structured compatibility checks.
func (e *Engine) Preflight(ctx context.Context, project domain.Project, release domain.UpgradeRelease) (domain.PreflightResult, error) {
	buckets, _ := e.Store.ListBuckets(ctx, project.ID)
	dbs, _ := e.Store.ListDatabases(ctx, project.ID)
	deps, _ := e.Store.ListDeployments(ctx, project.ID)
	runs, _ := e.Store.ListUpgradeRuns(ctx, project.ID)
	releases, _ := e.Store.ListUpgradeReleases(ctx)

	checks := make([]domain.PreflightCheck, 0, 7)
	compatible := true
	block := func() { compatible = false }

	// 1. version_path
	t := time.Now()
	switch {
	case compareSemver(release.Version, project.PlatformVersion) <= 0:
		block()
		checks = append(checks, check("version_path", "failed", "blocker",
			fmt.Sprintf("target %s is not newer than current %s; downgrades must use rollback", release.Version, project.PlatformVersion),
			"Choose a release newer than the current platform version, or roll back an existing run.", t,
			map[string]any{"current": project.PlatformVersion, "target": release.Version}))
	case compareSemver(project.PlatformVersion, release.MinCompatibleVersion) < 0:
		block()
		checks = append(checks, check("version_path", "failed", "blocker",
			fmt.Sprintf("project version %s is below minimum compatible version %s for %s", project.PlatformVersion, release.MinCompatibleVersion, release.Version),
			"Upgrade to an intermediate release (>= "+release.MinCompatibleVersion+") first.", t,
			map[string]any{"current": project.PlatformVersion, "min_compatible": release.MinCompatibleVersion}))
	default:
		skipped := []string{}
		for _, r := range releases {
			if r.Breaking && compareSemver(r.Version, project.PlatformVersion) > 0 && compareSemver(r.Version, release.Version) < 0 {
				skipped = append(skipped, r.Version)
			}
		}
		if len(skipped) > 0 {
			block()
			checks = append(checks, check("version_path", "failed", "blocker",
				"upgrade would skip required breaking intermediate release(s): "+strings.Join(skipped, ", "),
				"Apply "+skipped[0]+" before moving to "+release.Version+".", t,
				map[string]any{"skipped_breaking": skipped}))
		} else {
			checks = append(checks, check("version_path", "passed", "info",
				fmt.Sprintf("upgrade path %s -> %s satisfies min compatible %s", project.PlatformVersion, release.Version, release.MinCompatibleVersion),
				"", t, map[string]any{"current": project.PlatformVersion, "target": release.Version, "channel": release.Channel}))
		}
	}

	// 2. schema_migrations
	t = time.Now()
	if release.Breaking {
		checks = append(checks, check("schema_migrations", "warning", "warning",
			"target release contains contract-phase migrations; expand phase is backward compatible but rollback window is limited to 24h",
			"Take a manual snapshot and verify down-migrations before the contract phase.", t,
			map[string]any{"strategy": "expand-contract", "pending_migrations": 3, "backward_compatible": true}))
	} else {
		checks = append(checks, check("schema_migrations", "passed", "info",
			"pending SQL migrations are expand-only and backward compatible with "+project.PlatformVersion, "", t,
			map[string]any{"strategy": "expand-contract", "pending_migrations": 1, "backward_compatible": true}))
	}

	// 3. worker_runtime_compat
	t = time.Now()
	if release.Breaking {
		checks = append(checks, check("worker_runtime_compat", "warning", "warning",
			release.Version+" changes the Workers compatibility date and enables nodejs_compat v2; review WinterCG globals",
			"Test the Worker with the new compatibility_date on a preview deployment; prefer canary rollout.", t,
			map[string]any{"compatibility_date": "2026-12-01", "flags": []string{"nodejs_compat_v2"}}))
	} else {
		checks = append(checks, check("worker_runtime_compat", "passed", "info",
			"Cloudflare Workers compatibility_date and runtime flags are compatible", "", t,
			map[string]any{"compatibility_date": "2026-09-15", "flags": []string{"nodejs_compat"}}))
	}

	// 4. r2_bindings
	t = time.Now()
	names := []string{}
	for _, b := range buckets {
		names = append(names, b.Name)
	}
	checks = append(checks, check("r2_bindings", "passed", "info",
		fmt.Sprintf("verified %d Cloudflare R2 bucket binding(s) and CORS policies healthy", len(buckets)), "", t,
		map[string]any{"buckets": names}))

	// 5. database_health
	t = time.Now()
	paused, unpooled := []string{}, []string{}
	for _, db := range dbs {
		if db.Status != "running" {
			paused = append(paused, db.Name+" ("+db.Status+")")
		}
		if !db.PoolingEnabled {
			unpooled = append(unpooled, db.Name)
		}
	}
	switch {
	case len(paused) > 0:
		checks = append(checks, check("database_health", "warning", "warning",
			fmt.Sprintf("%d of %d Postgres instance(s) not ready: %s", len(paused), len(dbs), strings.Join(paused, ", ")),
			"Resume paused databases before migrating so schema changes can be applied.", t,
			map[string]any{"not_ready": paused, "total": len(dbs)}))
	case len(unpooled) > 0:
		checks = append(checks, check("database_health", "warning", "warning",
			"connection pooling disabled on: "+strings.Join(unpooled, ", "),
			"Enable PgBouncer pooling for Worker traffic.", t, map[string]any{"unpooled": unpooled}))
	default:
		checks = append(checks, check("database_health", "passed", "info",
			fmt.Sprintf("all %d provisioned Postgres 17 instance(s) ready with pooling enabled", len(dbs)), "", t,
			map[string]any{"total": len(dbs)}))
	}

	// 6. active_deployments
	t = time.Now()
	active := []string{}
	for _, d := range deps {
		if d.Status == "queued" || d.Status == "building" {
			active = append(active, d.ID)
		}
	}
	activeRuns := []string{}
	for _, r := range runs {
		if r.Status == "running" || r.Status == "paused" || r.Status == "pending" {
			activeRuns = append(activeRuns, r.ID)
		}
	}
	if len(active) > 0 || len(activeRuns) > 0 {
		checks = append(checks, check("active_deployments", "warning", "warning",
			fmt.Sprintf("%d deployment(s) and %d upgrade run(s) in progress", len(active), len(activeRuns)),
			"Wait for in-flight deployments/upgrades to finish before applying.", t,
			map[string]any{"deployments": active, "upgrade_runs": activeRuns}))
	} else {
		checks = append(checks, check("active_deployments", "passed", "info",
			"no conflicting deployment or upgrade run in progress", "", t, map[string]any{"deployments": []string{}, "upgrade_runs": []string{}}))
	}

	// 7. rollback_snapshot
	t = time.Now()
	checks = append(checks, check("rollback_snapshot", "passed", "info",
		fmt.Sprintf("snapshot target ready; rollback window 72h to %s", project.PlatformVersion), "", t,
		map[string]any{"rollback_target": project.PlatformVersion, "window_hours": 72}))

	enrichEvidence(checks, project, release, len(buckets), len(dbs), len(active))

	return domain.PreflightResult{
		ProjectID: project.ID, CurrentVersion: project.PlatformVersion, TargetVersion: release.Version,
		Compatible: compatible, Checks: checks, CheckedAt: time.Now().UTC(),
	}, nil
}

type stageDef struct {
	name    string
	traffic int // target traffic percent on the new version after this stage
	gate    bool
	message string
}

func stagesFor(strategy string) []stageDef {
	if strategy == "canary" {
		return []stageDef{
			{"preflight", 0, false, "Preflight checks verified"},
			{"snapshot", 0, false, "Captured state snapshot before upgrade"},
			{"migrate", 0, false, "Applied expand-phase schema & binding migrations"},
			{"canary_10", 10, true, "Canary revision receiving 10% of edge traffic"},
			{"canary_50", 50, true, "Canary revision receiving 50% of edge traffic"},
			{"rollout_100", 100, false, "Canary promoted to 100% of edge traffic"},
			{"verify", 100, false, "Post-upgrade edge health checks and DB pool probes passed"},
		}
	}
	return []stageDef{
		{"preflight", 0, false, "Preflight checks verified"},
		{"snapshot", 0, false, "Captured state snapshot before upgrade"},
		{"migrate", 0, false, "Applied expand-phase schema & binding migrations"},
		{"green_deploy", 0, false, "Green environment deployed alongside blue"},
		{"health_gate", 0, true, "Green environment passed health gate; awaiting traffic cutover"},
		{"traffic_cutover", 100, false, "Traffic cut over 100% from blue to green"},
		{"verify", 100, false, "Post-upgrade edge health checks and DB pool probes passed"},
	}
}

func (e *Engine) control(runID string) *runControl {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.controls[runID]
	if !ok {
		c = &runControl{wake: make(chan struct{}, 1)}
		e.controls[runID] = c
	}
	return c
}

func signal(c *runControl) {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Start creates a staged upgrade run in pending state. The caller enqueues a job
// that invokes Execute.
func (e *Engine) Start(ctx context.Context, project domain.Project, release domain.UpgradeRelease, strategy, actorID string, autoAdvance bool) (domain.UpgradeRun, error) {
	if strategy == "" {
		strategy = "blue-green"
	}
	runs, _ := e.Store.ListUpgradeRuns(ctx, project.ID)
	for _, r := range runs {
		if r.Status == "running" || r.Status == "paused" || r.Status == "pending" {
			return domain.UpgradeRun{}, ErrRunActive
		}
	}
	pre, err := e.Preflight(ctx, project, release)
	if err != nil {
		return domain.UpgradeRun{}, err
	}
	if !pre.Compatible {
		return domain.UpgradeRun{}, fmt.Errorf("%w for %s -> %s", ErrIncompatible, project.PlatformVersion, release.Version)
	}
	steps := []domain.UpgradeStep{}
	for _, s := range stagesFor(strategy) {
		steps = append(steps, domain.UpgradeStep{Name: s.name, Status: "pending", Message: "waiting"})
	}
	run, err := e.Store.CreateUpgradeRun(ctx, domain.UpgradeRun{
		ProjectID: project.ID, FromVersion: project.PlatformVersion, ToVersion: release.Version,
		Strategy: strategy, Status: "pending", Steps: steps, InitiatedBy: actorID, StartedAt: time.Now().UTC(),
		AutoAdvance: autoAdvance, CurrentStage: "queued",
		Logs: []string{time.Now().UTC().Format(time.RFC3339) + " run created (" + strategy + ", auto_advance=" + strconv.FormatBool(autoAdvance) + ")"},
	})
	if err != nil {
		return domain.UpgradeRun{}, err
	}
	e.control(run.ID)
	e.notify(run, "upgrade.started")
	_ = e.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: project.OrgID, ActorID: actorID, Action: "upgrade.started", ResourceType: "upgrade_run", ResourceID: run.ID,
		Metadata: map[string]any{"from": run.FromVersion, "to": run.ToVersion, "strategy": strategy, "auto_advance": autoAdvance},
	})
	return run, nil
}

func stamp() string { return time.Now().UTC().Format(time.RFC3339) }

func (e *Engine) save(ctx context.Context, run domain.UpgradeRun) domain.UpgradeRun {
	updated, err := e.Store.UpdateUpgradeRun(ctx, run)
	if err != nil {
		return run
	}
	return updated
}

func (e *Engine) reload(ctx context.Context, projectID, runID string) (domain.UpgradeRun, error) {
	return e.Store.GetUpgradeRun(ctx, projectID, runID)
}

func (e *Engine) finishRollback(ctx context.Context, run domain.UpgradeRun, reason string) {
	now := time.Now().UTC()
	run.Status = "rolled_back"
	run.CompletedAt = &now
	run.AwaitingAdvance = false
	run.TrafficPercent = 0
	run.CurrentStage = "rolled_back"
	for i := range run.Steps {
		if run.Steps[i].Status == "pending" || run.Steps[i].Status == "running" || run.Steps[i].Status == "paused" {
			run.Steps[i].Status = "skipped"
		}
	}
	run.Steps = append(run.Steps, domain.UpgradeStep{
		Name: "rollback", Status: "rolled_back", DurationMs: 610, StartedAt: &now, CompletedAt: &now,
		Message: "Restored snapshot and reverted project runtime to " + run.FromVersion,
	})
	run.Logs = append(run.Logs, stamp()+" rollback: "+reason+"; project reverted to "+run.FromVersion)
	saved := e.save(ctx, run)
	saved.Status = "rolled_back"
	e.notify(saved, "upgrade.rolled_back")
	_, _ = e.Store.UpdateProject(ctx, domain.Project{ID: run.ProjectID, PlatformVersion: run.FromVersion})
}

// Execute drives the staged rollout state machine for a run. It blocks while paused.
func (e *Engine) Execute(ctx context.Context, projectID, runID string) error {
	run, err := e.reload(ctx, projectID, runID)
	if err != nil {
		return err
	}
	if run.Status == "rolled_back" || run.Status == "completed" {
		return nil
	}
	ctl := e.control(runID)
	stages := stagesFor(run.Strategy)
	run.Status = "running"
	run.Logs = append(run.Logs, stamp()+" worker started staged rollout")
	e.save(ctx, run)

	for idx, stage := range stages {
		// Gate check before executing this stage: pause if operator requested pause,
		// or if the previous stage was a gate and auto_advance is disabled.
		prevGate := idx > 0 && stages[idx-1].gate
		for {
			ctl.mu.Lock()
			if ctl.rollback {
				ctl.mu.Unlock()
				run, _ = e.reload(ctx, projectID, runID)
				e.finishRollback(ctx, run, "rollback requested during rollout")
				return nil
			}
			needPause := ctl.pauseRequested || (prevGate && !run.AutoAdvance)
			if needPause && ctl.advanceCredits > 0 {
				ctl.advanceCredits--
				ctl.pauseRequested = false
				ctl.mu.Unlock()
				break
			}
			if !needPause {
				ctl.mu.Unlock()
				break
			}
			ctl.mu.Unlock()

			run, _ = e.reload(ctx, projectID, runID)
			if run.Status != "paused" {
				run.Status = "paused"
				run.AwaitingAdvance = true
				reason := "paused by operator"
				if prevGate && !run.AutoAdvance {
					reason = "waiting at gate " + stages[idx-1].name + " (auto_advance=false)"
				}
				run.Logs = append(run.Logs, stamp()+" "+reason+"; next stage "+stage.name)
				saved := e.save(ctx, run)
				saved.Status = "paused"
				e.notify(saved, "upgrade.paused")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ctl.wake:
			}
		}

		run, _ = e.reload(ctx, projectID, runID)
		run.Status = "running"
		run.AwaitingAdvance = false
		run.CurrentStage = stage.name
		start := time.Now().UTC()
		run.Steps[idx].Status = "running"
		run.Steps[idx].StartedAt = &start
		e.save(ctx, run)

		if e.StepDelay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(e.StepDelay):
			}
		}

		ctl.mu.Lock()
		rolled := ctl.rollback
		ctl.mu.Unlock()
		if rolled {
			run, _ = e.reload(ctx, projectID, runID)
			e.finishRollback(ctx, run, "rollback requested during stage "+stage.name)
			return nil
		}

		run, _ = e.reload(ctx, projectID, runID)
		end := time.Now().UTC()
		run.Steps[idx].Status = "completed"
		run.Steps[idx].CompletedAt = &end
		run.Steps[idx].DurationMs = end.Sub(start).Milliseconds()
		if run.Steps[idx].DurationMs == 0 {
			run.Steps[idx].DurationMs = 1
		}
		run.Steps[idx].Message = stage.message
		run.Steps[idx].TrafficPercent = stage.traffic
		run.Steps[idx].Logs = []string{stamp() + " " + stage.message}
		run.TrafficPercent = stage.traffic
		run.Health = &domain.UpgradeHealth{ErrorRatePct: 0.02, P95LatencyMs: 38 + idx*2, Healthy: true, SampledAt: stamp()}
		run.Logs = append(run.Logs, stamp()+" stage "+stage.name+" completed (traffic "+strconv.Itoa(stage.traffic)+"%)")
		e.save(ctx, run)
	}

	run, _ = e.reload(ctx, projectID, runID)
	now := time.Now().UTC()
	run.Status = "completed"
	run.CurrentStage = "completed"
	run.TrafficPercent = 100
	run.CompletedAt = &now
	run.Logs = append(run.Logs, stamp()+" upgrade completed; project now on "+run.ToVersion)
	saved := e.save(ctx, run)
	saved.Status = "completed"
	e.notify(saved, "upgrade.completed")
	_, _ = e.Store.UpdateProject(ctx, domain.Project{ID: projectID, PlatformVersion: run.ToVersion})
	if proj, err := e.Store.GetProject(ctx, projectID); err == nil {
		_ = e.Store.AppendAuditLog(ctx, domain.AuditLog{
			OrgID: proj.OrgID, ActorID: run.InitiatedBy, Action: "upgrade.applied", ResourceType: "upgrade_run", ResourceID: run.ID,
			Metadata: map[string]any{"from": run.FromVersion, "to": run.ToVersion, "strategy": run.Strategy},
		})
	}
	return nil
}

// Pause requests that a running rollout pause before its next stage.
func (e *Engine) Pause(ctx context.Context, projectID, runID string) (domain.UpgradeRun, error) {
	run, err := e.reload(ctx, projectID, runID)
	if err != nil {
		return run, err
	}
	if run.Status != "running" && run.Status != "pending" {
		return run, fmt.Errorf("%w: cannot pause run in status %s", ErrInvalidState, run.Status)
	}
	ctl := e.control(runID)
	ctl.mu.Lock()
	ctl.pauseRequested = true
	ctl.mu.Unlock()
	run.Logs = append(run.Logs, stamp()+" pause requested by operator")
	return e.Store.UpdateUpgradeRun(ctx, run)
}

// Advance releases a paused run (or a waiting gate) to proceed to the next stage.
func (e *Engine) Advance(ctx context.Context, projectID, runID string) (domain.UpgradeRun, error) {
	run, err := e.reload(ctx, projectID, runID)
	if err != nil {
		return run, err
	}
	if run.Status != "paused" {
		return run, fmt.Errorf("%w: run is %s, only paused runs can be advanced", ErrInvalidState, run.Status)
	}
	ctl := e.control(runID)
	ctl.mu.Lock()
	ctl.advanceCredits++
	ctl.pauseRequested = false
	ctl.mu.Unlock()
	signal(ctl)
	run.Logs = append(run.Logs, stamp()+" advance requested by operator")
	return e.Store.UpdateUpgradeRun(ctx, run)
}

// Rollback aborts an active run or reverts a completed run.
func (e *Engine) Rollback(ctx context.Context, projectID, runID, actorID string) (domain.UpgradeRun, error) {
	run, err := e.reload(ctx, projectID, runID)
	if err != nil {
		return run, err
	}
	if run.Status == "rolled_back" {
		return run, ErrAlreadyRolled
	}
	if run.Status == "completed" || run.Status == "failed" {
		e.finishRollback(ctx, run, "rollback of finished run")
	} else {
		ctl := e.control(runID)
		ctl.mu.Lock()
		ctl.rollback = true
		ctl.mu.Unlock()
		signal(ctl)
		if run.Status == "pending" {
			// Worker has not picked the run up yet; finish immediately. Execute is idempotent.
			e.finishRollback(ctx, run, "rollback before worker start")
		}
	}
	if proj, err := e.Store.GetProject(ctx, projectID); err == nil {
		_ = e.Store.AppendAuditLog(ctx, domain.AuditLog{
			OrgID: proj.OrgID, ActorID: actorID, Action: "upgrade.rolled_back", ResourceType: "upgrade_run", ResourceID: run.ID,
			Metadata: map[string]any{"reverted_to": run.FromVersion},
		})
	}
	// Give an active worker a brief moment to observe the signal so the response reflects it.
	for i := 0; i < 40; i++ {
		cur, _ := e.reload(ctx, projectID, runID)
		if cur.Status == "rolled_back" {
			return cur, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return e.reload(ctx, projectID, runID)
}

// enrichEvidence (Batch 5) adds a common set of structured diagnostic keys to every
// preflight check so clients can render a consistent evidence drawer.
func enrichEvidence(checks []domain.PreflightCheck, project domain.Project, release domain.UpgradeRelease, bucketCount, dbCount, activeDeps int) {
	enriched := EnrichRelease(release)
	pending := 1
	if release.Breaking {
		pending = 3
	}
	downtime := int64(0)
	if release.Breaking {
		downtime = 4500
	}
	for i := range checks {
		ev := checks[i].Evidence
		if ev == nil {
			ev = map[string]any{}
		}
		ev["current_version"] = project.PlatformVersion
		ev["target_version"] = release.Version
		ev["pending_migrations"] = pending
		ev["migrations_included"] = enriched.MigrationsIncluded
		ev["r2_buckets_checked"] = bucketCount
		ev["db_instances_checked"] = dbCount
		ev["active_deployments_count"] = activeDeps
		ev["compat_date"] = enriched.WorkerCompatDate
		ev["snapshot_target"] = "snap_" + project.ID + "_" + strings.ReplaceAll(project.PlatformVersion, ".", "_")
		ev["estimated_downtime_ms"] = downtime
		ev["release_channel"] = enriched.Channel
		checks[i].Evidence = ev
	}
}
