package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/eco-upgradable/control-plane/internal/databases"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

// Manager owns the job registry, the bus, and the worker handlers.
type Manager struct {
	Registry  *Registry
	Bus       Bus
	Store     store.Store
	Upgrades  *upgrades.Engine
	StepDelay time.Duration
	Logger    *slog.Logger

	// AckHeartbeat is the JetStream in-progress heartbeat interval (default 20s).
	AckHeartbeat time.Duration

	// Batch 4
	Obs    *observability.Hub
	Events EventEmitter

	// Batch 6: Cloudflare Workers/Pages deployment adapter used by deployment jobs.
	Deployer deployments.DeployAdapter
	// EnvCipher decrypts project environment variables for live Worker bindings.
	EnvCipher EnvDecryptor
	// Usage receives metering events (webhook.delivered is recorded by the dispatcher;
	// deployment jobs record deployment.rolled_back through handlers).
}

// DeployAdapterMode reports the configured deployment adapter mode ("stub" when unset).
func (m *Manager) DeployAdapterMode() string {
	if m.Deployer == nil {
		return "none"
	}
	return m.Deployer.Mode()
}

// EnvDecryptor decrypts stored project environment variables (implemented by *envvars.KeyRing).
type EnvDecryptor interface {
	DecryptWithVersion(ciphertext, keyVersion string) (string, error)
}

// EventEmitter receives platform status-change events (implemented by webhooks.Dispatcher).
type EventEmitter interface {
	Emit(projectID, eventType string, data map[string]any)
}

func NewManager(bus Bus, st store.Store, eng *upgrades.Engine, stepDelay time.Duration, logger *slog.Logger) *Manager {
	return &Manager{Registry: NewRegistry(), Bus: bus, Store: st, Upgrades: eng, StepDelay: stepDelay, Logger: logger}
}

// Start subscribes workers for all job subjects.
func (m *Manager) Start(ctx context.Context) error {
	for _, subject := range Subjects {
		if err := m.Bus.Subscribe(ctx, subject, m.handle); err != nil {
			return err
		}
	}
	return nil
}

// Enqueue records a job and publishes it onto the bus. Implements upgrades.JobEnqueuer.
func (m *Manager) Enqueue(ctx context.Context, projectID, subject, jobType, resourceID string, payload map[string]any) (string, error) {
	env := Envelope{
		JobID: NewID("job"), ProjectID: projectID, Subject: subject, Type: jobType, ResourceID: resourceID,
		Payload: payload, MaxAttempts: 3, EnqueuedAt: time.Now().UTC(),
	}
	created := m.Registry.Create(env)
	m.Obs.SetJob(env.JobID, env.Type, "queued")
	m.Obs.Log("info", "jobs", env.ProjectID, "", "job queued: "+env.Type, map[string]any{"job_id": env.JobID, "subject": env.Subject, "resource_id": env.ResourceID})
	if _, err := m.Store.CreateJob(ctx, toDomainJob(created)); err != nil {
		m.logPersistErr(env.JobID, err)
	}
	if err := m.Bus.Publish(ctx, env); err != nil {
		m.Registry.MarkFailed(env.JobID, "publish failed: "+err.Error())
		m.persist(env.JobID)
		m.Obs.SetJob(env.JobID, env.Type, "failed")
		return env.JobID, err
	}
	return env.JobID, nil
}

func (m *Manager) sleep(ctx context.Context) error {
	if m.StepDelay <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(m.StepDelay):
		return nil
	}
}

func (m *Manager) handle(ctx context.Context, d Delivery) {
	env := d.Envelope()
	attempt := env.Attempt + 1
	m.Registry.MarkRunning(env.JobID, attempt)
	m.persist(env.JobID)
	m.Obs.SetJob(env.JobID, env.Type, "running")
	m.Obs.Log("info", "jobs", env.ProjectID, "", fmt.Sprintf("job running: %s (attempt %d)", env.Type, attempt), map[string]any{"job_id": env.JobID})

	// Upgrade 37: keep the JetStream ack deadline alive while long builds (> AckWait 60s) run,
	// so the message is never redelivered and double-executed.
	stopHeartbeat := StartAckHeartbeat(d, m.AckHeartbeat)
	defer stopHeartbeat()
	var err error
	switch env.Subject {
	case SubjectDeployments:
		err = m.runDeployment(ctx, env)
	case SubjectDatabases:
		err = m.runDatabase(ctx, env)
	case SubjectUpgrades:
		err = m.runUpgrade(ctx, env)
	default:
		err = fmt.Errorf("unknown subject %s", env.Subject)
	}

	stopHeartbeat()
	if err == nil {
		m.Registry.MarkCompleted(env.JobID)
		m.persist(env.JobID)
		m.Obs.SetJob(env.JobID, env.Type, "completed")
		m.Obs.Log("info", "jobs", env.ProjectID, "", "job completed: "+env.Type, map[string]any{"job_id": env.JobID})
		_ = d.Ack()
		return
	}
	maxAttempts := env.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	permanent := errors.Is(err, store.ErrNotFound) || errors.Is(err, deployments.ErrDeployCredentialsMissing) || errors.Is(err, deployments.ErrInvalidRepoURL) || errors.Is(err, deployments.ErrBuildFailed)
	if permanent || attempt >= maxAttempts {
		reason := err.Error()
		if permanent {
			reason = "permanent failure: " + reason
		} else {
			reason = fmt.Sprintf("max attempts (%d) exhausted: %s", maxAttempts, reason)
		}
		m.Registry.MarkDeadLetter(env.JobID, reason, attempt)
		m.persist(env.JobID)
		m.Obs.SetJob(env.JobID, env.Type, StatusDead)
		if pub, ok := m.Bus.(DeadLetterPublisher); ok {
			dl := DeadLetter{Envelope: env, Attempts: attempt, Reason: reason, DeadLetteredAt: time.Now().UTC()}
			if perr := pub.PublishDeadLetter(ctx, dl); perr != nil {
				m.logPersistErr(env.JobID, fmt.Errorf("dlq publish: %w", perr))
				m.Registry.Log(env.JobID, "error", "failed to publish to dead-letter subject: "+perr.Error())
				m.persist(env.JobID)
			} else {
				m.Registry.Log(env.JobID, "warn", "published to dead-letter subject "+SubjectDLQ)
				m.persist(env.JobID)
			}
		}
		m.Obs.Log("error", "jobs", env.ProjectID, "", "job dead-lettered: "+env.Type+": "+reason, map[string]any{"job_id": env.JobID, "attempts": attempt, "dlq_subject": SubjectDLQ})
		// Terminate the original message so it is never redelivered (no poison loop).
		if terr := d.Term(); terr != nil {
			_ = d.Ack()
		}
		return
	}
	delay := Backoff(attempt)
	m.Registry.MarkRetryScheduled(env.JobID, err.Error(), attempt, delay)
	m.persist(env.JobID)
	m.Obs.SetJob(env.JobID, env.Type, "queued")
	m.Obs.Log("warn", "jobs", env.ProjectID, "", "job retry scheduled: "+env.Type+": "+err.Error(), map[string]any{"job_id": env.JobID, "attempt": attempt, "retry_in": delay.String()})
	// JetStream: NakWithDelay schedules redelivery; in-memory bus: delayed requeue.
	_ = d.Nak(delay)
}

func payloadString(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	v, _ := payload[key].(string)
	return v
}

func (m *Manager) loadWorkerBindings(ctx context.Context, projectID, environment string) []deployments.WorkerBinding {
	if m.EnvCipher == nil {
		return nil
	}
	vars, err := m.Store.ListEnvVars(ctx, projectID, environment)
	if err != nil || len(vars) == 0 {
		return nil
	}
	bindings := make([]deployments.WorkerBinding, 0, len(vars))
	for _, ev := range vars {
		plain, derr := m.EnvCipher.DecryptWithVersion(ev.EncryptedValue, ev.KeyVersion)
		if derr != nil {
			continue
		}
		bindings = append(bindings, deployments.WorkerBinding{
			Name:     ev.Key,
			Value:    plain,
			IsSecret: ev.IsSecret,
		})
	}
	return bindings
}

func (m *Manager) runDeployment(ctx context.Context, env Envelope) error {
	dep, err := m.Store.GetDeployment(ctx, env.ProjectID, env.ResourceID)
	if err != nil {
		return err
	}
	if dep.Status == "rolled_back" {
		m.log(env.JobID, "warn", "deployment was rolled back before build started")
		return nil
	}
	dep.Status = "building"
	_, _ = m.Store.UpdateDeployment(ctx, dep)
	m.log(env.JobID, "info", "building "+dep.Target+" revision "+dep.CommitSHA+" from branch "+dep.Branch)
	if m.Deployer != nil {
		slug := env.ProjectID
		if p, perr := m.Store.GetProject(ctx, env.ProjectID); perr == nil && p.Slug != "" {
			slug = p.Slug
		}
		repoURL := payloadString(env.Payload, "repo_url")
		rootDir := payloadString(env.Payload, "root_dir")
		entrypoint := payloadString(env.Payload, "entrypoint")
		if repoURL == "" {
			if gc, gerr := m.Store.GetGitConnection(ctx, env.ProjectID); gerr == nil {
				repoURL = deployments.GitConnectionRepoURL(gc)
			}
		}
		bindings := m.loadWorkerBindings(ctx, env.ProjectID, dep.Environment)
		res, derr := m.Deployer.Deploy(ctx, deployments.DeployRequest{
			ProjectID: env.ProjectID, ProjectSlug: slug, DeploymentID: dep.ID, Target: dep.Target,
			Environment: dep.Environment, Branch: dep.Branch, CommitSHA: dep.CommitSHA, CommitMessage: dep.CommitMessage,
			RepoURL: repoURL, RootDir: rootDir, Entrypoint: entrypoint, EnvBindings: bindings,
		})
		if derr != nil {
			m.log(env.JobID, "error", "cloudflare deploy adapter ("+m.Deployer.Mode()+") failed: "+derr.Error())
			if fresh, gerr := m.Store.GetDeployment(ctx, env.ProjectID, env.ResourceID); gerr == nil && fresh.Status != "rolled_back" {
				now := time.Now().UTC()
				fresh.Status = "failed"
				fresh.FinishedAt = &now
				_, _ = m.Store.UpdateDeployment(ctx, fresh)
			}
			m.Obs.Log("error", "deployments", env.ProjectID, "", "deployment "+dep.ID+" failed: "+derr.Error(), map[string]any{"deployment_id": dep.ID})
			return derr
		}
		for _, line := range res.Logs {
			m.log(env.JobID, "info", line)
			m.Obs.Log("info", "deployments", env.ProjectID, "", line, map[string]any{"deployment_id": dep.ID})
		}
		m.log(env.JobID, "info", fmt.Sprintf("cloudflare %s adapter: %s deployed as %s -> %s (%d edge regions, bundle %d bytes)",
			res.Mode, dep.Target, res.ExternalID, res.URL, len(res.EdgeRegions), res.Bundle.SizeBytes))
		if fresh, gerr := m.Store.GetDeployment(ctx, env.ProjectID, env.ResourceID); gerr == nil {
			changed := false
			if res.URL != "" && res.URL != fresh.PreviewURL {
				fresh.PreviewURL = res.URL
				changed = true
			}
			if res.CommitSHA != "" && res.CommitSHA != fresh.CommitSHA {
				fresh.CommitSHA = res.CommitSHA
				changed = true
			}
			if res.CommitMessage != "" && res.CommitMessage != fresh.CommitMessage {
				fresh.CommitMessage = res.CommitMessage
				changed = true
			}
			if res.ExternalID != "" && deployments.ExternalDeploymentID(fresh) != res.ExternalID {
				deployments.RecordExternalDeployment(&fresh, res.ExternalID, res.ScriptName)
				changed = true
			}
			if changed {
				_, _ = m.Store.UpdateDeployment(ctx, fresh)
			}
		}
	}
	if err := m.sleep(ctx); err != nil {
		return err
	}
	m.log(env.JobID, "info", "uploading Worker bundle to Cloudflare edge (310 PoPs)")
	if err := m.sleep(ctx); err != nil {
		return err
	}
	dep, err = m.Store.GetDeployment(ctx, env.ProjectID, env.ResourceID)
	if err != nil {
		return err
	}
	if dep.Status == "rolled_back" {
		return nil
	}
	now := time.Now().UTC()
	dep.Status = "ready"
	dep.FinishedAt = &now
	_, err = m.Store.UpdateDeployment(ctx, dep)
	m.log(env.JobID, "info", "deployment ready at "+dep.PreviewURL)
	if err == nil && dep.Status == "ready" {
		m.Obs.Log("info", "deployments", env.ProjectID, "", "deployment "+dep.ID+" ready at "+dep.PreviewURL, map[string]any{"deployment_id": dep.ID})
		if m.Events != nil {
			m.Events.Emit(env.ProjectID, "deployment.ready", map[string]any{
				"deployment_id": dep.ID, "status": dep.Status, "target": dep.Target, "environment": dep.Environment,
				"branch": dep.Branch, "commit_sha": dep.CommitSHA, "preview_url": dep.PreviewURL,
			})
		}
	}
	return err
}

func (m *Manager) runDatabase(ctx context.Context, env Envelope) error {
	db, err := m.Store.GetDatabase(ctx, env.ProjectID, env.ResourceID)
	if err != nil {
		return err
	}
	switch env.Type {
	case "db.pause", "database.pause":
		m.log(env.JobID, "info", "db.pause: checkpointing and snapshotting WAL for "+db.Name)
		if err := m.sleep(ctx); err != nil {
			return err
		}
		db, err = m.Store.GetDatabase(ctx, env.ProjectID, env.ResourceID)
		if err != nil {
			return err
		}
		if db.Status != "pausing" {
			m.log(env.JobID, "warn", "db.pause: database is "+db.Status+", skipping")
			return nil
		}
		now := time.Now().UTC()
		db = databases.CompleteLifecycle(db, "pause", now)
		_, err = m.Store.UpdateDatabase(ctx, db)
		m.log(env.JobID, "info", "db.pause: compute suspended, WAL snapshot at LSN "+db.WALLSN+"; database paused")
		m.Obs.Log("info", "databases", env.ProjectID, "", "database "+db.Name+" paused at LSN "+db.WALLSN, map[string]any{"database_id": db.ID, "job_id": env.JobID})
		return err
	case "db.resume", "database.resume":
		m.log(env.JobID, "info", "db.resume: restoring compute for "+db.Name)
		if err := m.sleep(ctx); err != nil {
			return err
		}
		m.log(env.JobID, "info", "db.resume: replaying WAL and warming connection pooler")
		if err := m.sleep(ctx); err != nil {
			return err
		}
		db, err = m.Store.GetDatabase(ctx, env.ProjectID, env.ResourceID)
		if err != nil {
			return err
		}
		if db.Status != "resuming" {
			m.log(env.JobID, "warn", "db.resume: database is "+db.Status+", skipping")
			return nil
		}
		db = databases.CompleteLifecycle(db, "resume", time.Now().UTC())
		_, err = m.Store.UpdateDatabase(ctx, db)
		m.log(env.JobID, "info", "db.resume: database "+db.Name+" is running")
		m.Obs.Log("info", "databases", env.ProjectID, "", "database "+db.Name+" resumed", map[string]any{"database_id": db.ID, "job_id": env.JobID})
		return err
	case "db.branch", "database.branch":
		m.log(env.JobID, "info", "db.branch: creating copy-on-write branch "+db.Name+" from parent "+db.ParentID+" at LSN "+db.BranchPointLSN)
		if err := m.sleep(ctx); err != nil {
			return err
		}
		m.log(env.JobID, "info", "db.branch: attaching storage layer and starting Postgres "+db.Version+" ("+db.Tier+")")
		if err := m.sleep(ctx); err != nil {
			return err
		}
		db, err = m.Store.GetDatabase(ctx, env.ProjectID, env.ResourceID)
		if err != nil {
			return err
		}
		if db.Status == "provisioning" || db.Status == "branching" {
			db.Status = "running"
			db.WALLSN = db.BranchPointLSN
			_, err = m.Store.UpdateDatabase(ctx, db)
		}
		m.log(env.JobID, "info", "branch "+db.Name+" is "+db.Status)
		m.Obs.Log("info", "databases", env.ProjectID, "", "branch "+db.Name+" is "+db.Status, map[string]any{"database_id": db.ID, "parent_id": db.ParentID, "job_id": env.JobID})
		return err
	}
	m.log(env.JobID, "info", env.Type+": provisioning Postgres "+db.Version+" ("+db.Tier+") in "+db.Region)
	if err := m.sleep(ctx); err != nil {
		return err
	}
	m.log(env.JobID, "info", "initializing storage volume and connection pooler")
	if err := m.sleep(ctx); err != nil {
		return err
	}
	db, err = m.Store.GetDatabase(ctx, env.ProjectID, env.ResourceID)
	if err != nil {
		return err
	}
	if db.Status == "provisioning" || db.Status == "branching" {
		db.Status = "running"
		db.WALLSN = databases.NextLSN(time.Now().UTC())
		_, err = m.Store.UpdateDatabase(ctx, db)
	}
	m.log(env.JobID, "info", "database "+db.Name+" is "+db.Status)
	m.Obs.Log("info", "databases", env.ProjectID, "", "database "+db.Name+" is "+db.Status, map[string]any{"database_id": db.ID, "job_id": env.JobID})
	return err
}

func (m *Manager) runUpgrade(ctx context.Context, env Envelope) error {
	m.log(env.JobID, "info", "executing staged upgrade run "+env.ResourceID)
	if m.Upgrades == nil {
		return errors.New("upgrade engine unavailable")
	}
	err := m.Upgrades.Execute(ctx, env.ProjectID, env.ResourceID)
	if err == nil {
		if run, gerr := m.Store.GetUpgradeRun(ctx, env.ProjectID, env.ResourceID); gerr == nil {
			m.log(env.JobID, "info", "upgrade run finished with status "+run.Status)
		}
	}
	return err
}

// log appends a job log entry and persists the updated record.
func (m *Manager) log(id, level, msg string) {
	m.Registry.Log(id, level, msg)
	m.persist(id)
}

// persist writes the current registry state of a job to the Store (best effort).
func (m *Manager) persist(id string) {
	j, err := m.Registry.Get(id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dj := toDomainJob(j)
	if _, err := m.Store.UpdateJob(ctx, dj); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			if _, cerr := m.Store.CreateJob(ctx, dj); cerr == nil {
				return
			}
		}
		m.logPersistErr(id, err)
	}
}

func (m *Manager) logPersistErr(id string, err error) {
	if m.Logger != nil {
		m.Logger.Warn("job_persist_failed", "job_id", id, "error", err.Error())
	}
}

// GetJob reads a job from the Store (survives restarts), falling back to the in-process registry.
func (m *Manager) GetJob(ctx context.Context, id string) (Job, error) {
	if dj, err := m.Store.GetJob(ctx, id); err == nil {
		return fromDomainJob(dj), nil
	}
	return m.Registry.Get(id)
}

// ListJobs reads persisted jobs for a project, merging any registry-only records.
func (m *Manager) ListJobs(ctx context.Context, projectID string) []Job {
	stored, err := m.Store.ListJobsByProject(ctx, projectID)
	if err != nil {
		return m.Registry.ListByProject(projectID)
	}
	out := make([]Job, 0, len(stored))
	seen := map[string]bool{}
	for _, dj := range stored {
		out = append(out, fromDomainJob(dj))
		seen[dj.ID] = true
	}
	for _, j := range m.Registry.ListByProject(projectID) {
		if !seen[j.ID] {
			out = append(out, j)
		}
	}
	return out
}

func toDomainJob(j Job) domain.Job {
	logs := make([]domain.JobLogEntry, 0, len(j.Logs))
	for _, l := range j.Logs {
		logs = append(logs, domain.JobLogEntry{At: l.At, Level: l.Level, Message: l.Message})
	}
	return domain.Job{
		ID: j.ID, ProjectID: j.ProjectID, Subject: j.Subject, Type: j.Type, ResourceID: j.ResourceID,
		Status: j.Status, Attempts: j.Attempts, MaxAttempts: j.MaxAttempts, Payload: j.Payload, Logs: logs,
		LastError: j.LastError, CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
		NextRetryAt: j.NextRetryAt, DeadLetteredAt: j.DeadLetteredAt, DLQReason: j.DLQReason,
	}
}

func fromDomainJob(d domain.Job) Job {
	logs := make([]LogEntry, 0, len(d.Logs))
	for _, l := range d.Logs {
		logs = append(logs, LogEntry{At: l.At, Level: l.Level, Message: l.Message})
	}
	return Job{
		ID: d.ID, ProjectID: d.ProjectID, Subject: d.Subject, Type: d.Type, ResourceID: d.ResourceID,
		Status: d.Status, Attempts: d.Attempts, MaxAttempts: d.MaxAttempts, Payload: d.Payload, Logs: logs,
		LastError: d.LastError, CreatedAt: d.CreatedAt, StartedAt: d.StartedAt, FinishedAt: d.FinishedAt,
		NextRetryAt: d.NextRetryAt, DeadLetteredAt: d.DeadLetteredAt, DLQReason: d.DLQReason,
	}
}

var _ = domain.RoleAdmin
