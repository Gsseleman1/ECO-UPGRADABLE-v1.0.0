package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	ErrInvalidArtifactDigest = errors.New("artifact_digest must be a 64-character lowercase SHA-256 hex digest")
	ErrPreflightNotPassed    = errors.New("release cannot be promoted until preflight_status is passed")
	ErrInvalidRolloutPercent = errors.New("rollout_percent must be between 1 and 100")
	ErrNoRollbackTarget      = errors.New("no previous release available to roll back to")
	ErrResourceLocked        = errors.New("resource is currently locked by another active operation")

	sha256HexRe      = regexp.MustCompile(`^[a-f0-9]{64}$`)
	compatDateRe     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	destructiveSQLRe = regexp.MustCompile(`(?i)\b(DROP\s+TABLE|DROP\s+COLUMN|TRUNCATE\s+TABLE)\b`)
)

type Service struct {
	Store store.Store
}

type CreateReleaseInput struct {
	OrgID             string
	ProjectID         string
	Environment       string
	ArtifactDigest    string
	CommitSHA         string
	FrameworkAdapter  string
	RuntimeCompatDate string
	SchemaVersion     string
	CreatedBy         string
}

type PreflightInput struct {
	RequiredEnvKeys []string
	MigrationSQL    string
}

type PromoteInput struct {
	RolloutPercent int
	ActorID        string
	ActorEmail     string
}

type RollbackInput struct {
	TargetReleaseID string
	ActorID         string
	ActorEmail      string
}

func NormalizeSHA256Digest(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "sha256:")
	if !sha256HexRe.MatchString(s) {
		return "", ErrInvalidArtifactDigest
	}
	return s, nil
}

// ComputeEnvConfigDigest hashes ONLY env var keys and updated timestamps (never plaintext values).
func (s *Service) ComputeEnvConfigDigest(ctx context.Context, projectID, environment string) (string, error) {
	vars, err := s.Store.ListEnvVars(ctx, projectID, environment)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(vars))
	for _, v := range vars {
		parts = append(parts, fmt.Sprintf("%s|%s|%s", v.Environment, v.Key, v.UpdatedAt.UTC().Format(time.RFC3339Nano)))
	}
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

// ComputeFlagSnapshotDigest hashes project feature flags deterministically.
func (s *Service) ComputeFlagSnapshotDigest(ctx context.Context, projectID string) (string, error) {
	flags, err := s.Store.ListFeatureFlags(ctx, projectID)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(flags))
	for _, f := range flags {
		parts = append(parts, fmt.Sprintf("%s|%t|%t|%d|%s",
			f.Key, f.Enabled, f.KillSwitched, f.RolloutPercent, f.UpdatedAt.UTC().Format(time.RFC3339Nano)))
	}
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

func (s *Service) CreateRelease(ctx context.Context, in CreateReleaseInput) (domain.ReleaseManifest, error) {
	digest, err := NormalizeSHA256Digest(in.ArtifactDigest)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	env := strings.TrimSpace(in.Environment)
	if env == "" {
		env = "production"
	}
	adapter := strings.TrimSpace(in.FrameworkAdapter)
	if adapter == "" {
		adapter = "cloudflare-workers"
	}
	compat := strings.TrimSpace(in.RuntimeCompatDate)
	if compat == "" {
		compat = "2026-12-01"
	}
	envDigest, err := s.ComputeEnvConfigDigest(ctx, in.ProjectID, env)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	flagDigest, err := s.ComputeFlagSnapshotDigest(ctx, in.ProjectID)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	nextVer, err := s.Store.NextReleaseVersion(ctx, in.ProjectID, env)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	m := domain.ReleaseManifest{
		OrgID:              in.OrgID,
		ProjectID:          in.ProjectID,
		Environment:        env,
		VersionNumber:      nextVer,
		ArtifactDigest:     digest,
		CommitSHA:          strings.TrimSpace(in.CommitSHA),
		FrameworkAdapter:   adapter,
		RuntimeCompatDate:  compat,
		SchemaVersion:      strings.TrimSpace(in.SchemaVersion),
		EnvConfigDigest:    envDigest,
		FlagSnapshotDigest: flagDigest,
		PreflightStatus:    domain.PreflightStatusPending,
		PreflightReport:    domain.ReleasePreflightReport{},
		RolloutPercent:     0,
		Status:             domain.ReleaseStatusCandidate,
		CreatedBy:          in.CreatedBy,
		CreatedAt:          time.Now().UTC(),
	}
	return s.Store.CreateReleaseManifest(ctx, m)
}

func (s *Service) RunPreflight(ctx context.Context, projectID, releaseID string, in PreflightInput) (domain.ReleaseManifest, error) {
	m, err := s.Store.GetReleaseManifest(ctx, projectID, releaseID)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	checks := make([]domain.ReleasePreflightCheck, 0, 5)
	passed := true

	// 1. Artifact digest check
	if _, err := NormalizeSHA256Digest(m.ArtifactDigest); err != nil {
		passed = false
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "artifact_digest", Status: "failed", Blocking: true,
			Message: "artifact_digest is not a valid 64-char SHA-256 hex digest",
		})
	} else {
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "artifact_digest", Status: "passed", Blocking: true,
			Message: "immutable SHA-256 artifact digest verified",
		})
	}

	// 2. Non-destructive schema / expand-contract check
	if strings.TrimSpace(in.MigrationSQL) != "" && destructiveSQLRe.MatchString(in.MigrationSQL) {
		passed = false
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "schema_safety", Status: "failed", Blocking: true,
			Message: "destructive SQL detected (DROP TABLE/DROP COLUMN/TRUNCATE); use expand-contract migration before promotion",
		})
	} else {
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "schema_safety", Status: "passed", Blocking: true,
			Message: "schema migration check passed (no destructive DDL detected)",
		})
	}

	// 3. Required environment variable keys check
	if len(in.RequiredEnvKeys) > 0 {
		vars, _ := s.Store.ListEnvVars(ctx, projectID, m.Environment)
		present := make(map[string]bool, len(vars))
		for _, v := range vars {
			present[v.Key] = true
		}
		var missing []string
		for _, reqKey := range in.RequiredEnvKeys {
			k := strings.TrimSpace(reqKey)
			if k != "" && !present[k] {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			passed = false
			checks = append(checks, domain.ReleasePreflightCheck{
				Name: "required_env_keys", Status: "failed", Blocking: true,
				Message: "missing required environment keys: " + strings.Join(missing, ", "),
			})
		} else {
			checks = append(checks, domain.ReleasePreflightCheck{
				Name: "required_env_keys", Status: "passed", Blocking: true,
				Message: fmt.Sprintf("all %d required environment keys present", len(in.RequiredEnvKeys)),
			})
		}
	} else {
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "required_env_keys", Status: "passed", Blocking: true,
			Message: "environment configuration digest locked (" + shortDigest(m.EnvConfigDigest) + ")",
		})
	}

	// 4. Runtime compatibility date check
	if !compatDateRe.MatchString(m.RuntimeCompatDate) {
		passed = false
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "runtime_compat_date", Status: "failed", Blocking: true,
			Message: "runtime_compat_date must be YYYY-MM-DD",
		})
	} else {
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "runtime_compat_date", Status: "passed", Blocking: true,
			Message: "runtime compatibility date " + m.RuntimeCompatDate + " valid",
		})
	}

	// 5. WAF policy advisory check (non-blocking)
	wafPolicy, wErr := s.Store.GetWafPolicy(ctx, projectID)
	if wErr == nil && (wafPolicy.Mode == "enforce" || wafPolicy.Mode == "monitor") {
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "waf_policy", Status: "passed", Blocking: false,
			Message: "edge WAF policy active in " + wafPolicy.Mode + " mode",
		})
	} else {
		checks = append(checks, domain.ReleasePreflightCheck{
			Name: "waf_policy", Status: "warn", Blocking: false,
			Message: "no active WAF policy configured; consider enabling monitor or enforce mode",
		})
	}

	m.PreflightReport = domain.ReleasePreflightReport{
		EvaluatedAt: time.Now().UTC(),
		Passed:      passed,
		Checks:      checks,
	}
	if passed {
		m.PreflightStatus = domain.PreflightStatusPassed
	} else {
		m.PreflightStatus = domain.PreflightStatusFailed
	}
	return s.Store.UpdateReleaseManifest(ctx, m)
}

// releaseAtomicStore is implemented by stores that can serialize release state transitions
// (Postgres: single transaction + advisory lock + SELECT ... FOR UPDATE; memory: store mutex).
type releaseAtomicStore interface {
	ApplyReleaseTransition(ctx context.Context, projectID, releaseID string, fn store.ReleaseTransition) error
}

func findLocked(locked []domain.ReleaseManifest, id string) (domain.ReleaseManifest, bool) {
	for _, m := range locked {
		if m.ID == id {
			return m, true
		}
	}
	return domain.ReleaseManifest{}, false
}

func liveLocked(locked []domain.ReleaseManifest, exceptID string) (domain.ReleaseManifest, bool) {
	var best domain.ReleaseManifest
	found := false
	for _, m := range locked {
		if m.ID != exceptID && m.Status == domain.ReleaseStatusLive {
			if !found || m.VersionNumber > best.VersionNumber {
				best = m
				found = true
			}
		}
	}
	return best, found
}

func (s *Service) PromoteRelease(ctx context.Context, projectID, releaseID string, in PromoteInput) (domain.ReleaseManifest, error) {
	pct := in.RolloutPercent
	if pct == 0 {
		pct = 100
	}
	if pct < 1 || pct > 100 {
		return domain.ReleaseManifest{}, ErrInvalidRolloutPercent
	}
	atomic, ok := s.Store.(releaseAtomicStore)
	if !ok {
		return s.promoteReleaseLegacy(ctx, projectID, releaseID, in)
	}
	var result domain.ReleaseManifest
	err := atomic.ApplyReleaseTransition(ctx, projectID, releaseID, func(locked []domain.ReleaseManifest) ([]domain.ReleaseManifest, *domain.AuditLog, error) {
		m, found := findLocked(locked, releaseID)
		if !found {
			return nil, nil, store.ErrNotFound
		}
		if m.PreflightStatus != domain.PreflightStatusPassed {
			return nil, nil, ErrPreflightNotPassed
		}
		now := time.Now().UTC()
		if pct < 100 {
			m.Status = domain.ReleaseStatusCanary
			m.RolloutPercent = pct
			m.PromotedAt = &now
			result = m
			return []domain.ReleaseManifest{m}, &domain.AuditLog{
				OrgID: m.OrgID, ProjectID: m.ProjectID, ActorID: in.ActorID, ActorEmail: in.ActorEmail,
				Action: "release.canary", ResourceType: "release_manifest", ResourceID: m.ID,
				Metadata:  map[string]any{"version_number": m.VersionNumber, "rollout_percent": pct},
				CreatedAt: now,
			}, nil
		}
		updates := make([]domain.ReleaseManifest, 0, 3)
		if prev, hasPrev := liveLocked(locked, m.ID); hasPrev {
			m.PreviousReleaseID = prev.ID
		}
		// Demote every other live release so exactly one live release remains.
		for _, other := range locked {
			if other.ID != m.ID && other.Status == domain.ReleaseStatusLive {
				other.Status = domain.ReleaseStatusSuperseded
				other.RolloutPercent = 0
				updates = append(updates, other)
			}
		}
		m.Status = domain.ReleaseStatusLive
		m.RolloutPercent = 100
		m.PromotedAt = &now
		updates = append(updates, m)
		result = m
		return updates, &domain.AuditLog{
			OrgID: m.OrgID, ProjectID: m.ProjectID, ActorID: in.ActorID, ActorEmail: in.ActorEmail,
			Action: "release.promote", ResourceType: "release_manifest", ResourceID: m.ID,
			Metadata: map[string]any{
				"version_number":      m.VersionNumber,
				"previous_release_id": m.PreviousReleaseID,
				"artifact_digest":     m.ArtifactDigest,
			},
			CreatedAt: now,
		}, nil
	})
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	return result, nil
}

func (s *Service) RollbackRelease(ctx context.Context, projectID, releaseID string, in RollbackInput) (current domain.ReleaseManifest, restored domain.ReleaseManifest, err error) {
	atomic, ok := s.Store.(releaseAtomicStore)
	if !ok {
		return s.rollbackReleaseLegacy(ctx, projectID, releaseID, in)
	}
	started := time.Now()
	err = atomic.ApplyReleaseTransition(ctx, projectID, releaseID, func(locked []domain.ReleaseManifest) ([]domain.ReleaseManifest, *domain.AuditLog, error) {
		cur, found := findLocked(locked, releaseID)
		if !found {
			return nil, nil, store.ErrNotFound
		}
		targetID := strings.TrimSpace(in.TargetReleaseID)
		if targetID == "" {
			targetID = cur.PreviousReleaseID
		}
		if targetID == "" || targetID == cur.ID {
			return nil, nil, ErrNoRollbackTarget
		}
		target, found := findLocked(locked, targetID)
		if !found {
			return nil, nil, store.ErrNotFound
		}
		now := time.Now().UTC()
		elapsedMs := time.Since(started).Milliseconds()
		if elapsedMs < 1 {
			elapsedMs = 1
		}
		updates := make([]domain.ReleaseManifest, 0, 3)
		for _, other := range locked {
			if other.ID != target.ID && other.ID != cur.ID && other.Status == domain.ReleaseStatusLive {
				other.Status = domain.ReleaseStatusSuperseded
				other.RolloutPercent = 0
				updates = append(updates, other)
			}
		}
		cur.Status = domain.ReleaseStatusRolledBack
		cur.RolloutPercent = 0
		cur.RolledBackAt = &now
		cur.RollbackDurationMs = elapsedMs
		target.Status = domain.ReleaseStatusLive
		target.RolloutPercent = 100
		target.PromotedAt = &now
		updates = append(updates, cur, target)
		current, restored = cur, target
		return updates, &domain.AuditLog{
			OrgID: cur.OrgID, ProjectID: cur.ProjectID, ActorID: in.ActorID, ActorEmail: in.ActorEmail,
			Action: "release.rollback", ResourceType: "release_manifest", ResourceID: cur.ID,
			Metadata: map[string]any{
				"rolled_back_version":  cur.VersionNumber,
				"restored_release_id":  restored.ID,
				"restored_version":     restored.VersionNumber,
				"rollback_duration_ms": elapsedMs,
			},
			CreatedAt: now,
		}, nil
	})
	if err != nil {
		return domain.ReleaseManifest{}, domain.ReleaseManifest{}, err
	}
	return current, restored, nil
}

func (s *Service) promoteReleaseLegacy(ctx context.Context, projectID, releaseID string, in PromoteInput) (domain.ReleaseManifest, error) {
	m, err := s.Store.GetReleaseManifest(ctx, projectID, releaseID)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	if m.PreflightStatus != domain.PreflightStatusPassed {
		return domain.ReleaseManifest{}, ErrPreflightNotPassed
	}
	pct := in.RolloutPercent
	if pct == 0 {
		pct = 100
	}
	if pct != 5 && pct != 25 && pct != 100 {
		return domain.ReleaseManifest{}, ErrInvalidRolloutPercent
	}
	now := time.Now().UTC()
	if pct < 100 {
		m.Status = domain.ReleaseStatusCanary
		m.RolloutPercent = pct
		m.PromotedAt = &now
		updated, err := s.Store.UpdateReleaseManifest(ctx, m)
		if err != nil {
			return domain.ReleaseManifest{}, err
		}
		_ = s.Store.AppendAuditLog(ctx, domain.AuditLog{
			OrgID: m.OrgID, ProjectID: m.ProjectID, ActorID: in.ActorID, ActorEmail: in.ActorEmail,
			Action: "release.canary", ResourceType: "release_manifest", ResourceID: m.ID,
			Metadata:  map[string]any{"version_number": m.VersionNumber, "rollout_percent": pct},
			CreatedAt: now,
		})
		return updated, nil
	}

	// Full promotion (100%): atomically supersede previous live release and record previous_release_id.
	prev, prevErr := s.Store.GetLiveReleaseManifest(ctx, projectID, m.Environment)
	if prevErr == nil && prev.ID != m.ID {
		m.PreviousReleaseID = prev.ID
		prev.Status = domain.ReleaseStatusSuperseded
		prev.RolloutPercent = 0
		if _, err := s.Store.UpdateReleaseManifest(ctx, prev); err != nil {
			return domain.ReleaseManifest{}, err
		}
	} else if prevErr != nil && !errors.Is(prevErr, store.ErrNotFound) {
		return domain.ReleaseManifest{}, prevErr
	}

	m.Status = domain.ReleaseStatusLive
	m.RolloutPercent = 100
	m.PromotedAt = &now
	updated, err := s.Store.UpdateReleaseManifest(ctx, m)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	_ = s.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: m.OrgID, ProjectID: m.ProjectID, ActorID: in.ActorID, ActorEmail: in.ActorEmail,
		Action: "release.promote", ResourceType: "release_manifest", ResourceID: m.ID,
		Metadata: map[string]any{
			"version_number":      m.VersionNumber,
			"previous_release_id": m.PreviousReleaseID,
			"artifact_digest":     m.ArtifactDigest,
		},
		CreatedAt: now,
	})
	return updated, nil
}

func (s *Service) rollbackReleaseLegacy(ctx context.Context, projectID, releaseID string, in RollbackInput) (current domain.ReleaseManifest, restored domain.ReleaseManifest, err error) {
	started := time.Now()
	cur, err := s.Store.GetReleaseManifest(ctx, projectID, releaseID)
	if err != nil {
		return domain.ReleaseManifest{}, domain.ReleaseManifest{}, err
	}
	targetID := strings.TrimSpace(in.TargetReleaseID)
	if targetID == "" {
		targetID = cur.PreviousReleaseID
	}
	if targetID == "" || targetID == cur.ID {
		return domain.ReleaseManifest{}, domain.ReleaseManifest{}, ErrNoRollbackTarget
	}
	target, err := s.Store.GetReleaseManifest(ctx, projectID, targetID)
	if err != nil {
		return domain.ReleaseManifest{}, domain.ReleaseManifest{}, err
	}
	now := time.Now().UTC()
	target.Status = domain.ReleaseStatusLive
	target.RolloutPercent = 100
	target.PromotedAt = &now
	restored, err = s.Store.UpdateReleaseManifest(ctx, target)
	if err != nil {
		return domain.ReleaseManifest{}, domain.ReleaseManifest{}, err
	}

	elapsedMs := time.Since(started).Milliseconds()
	if elapsedMs < 1 {
		elapsedMs = 1
	}
	cur.Status = domain.ReleaseStatusRolledBack
	cur.RolloutPercent = 0
	cur.RolledBackAt = &now
	cur.RollbackDurationMs = elapsedMs
	current, err = s.Store.UpdateReleaseManifest(ctx, cur)
	if err != nil {
		return domain.ReleaseManifest{}, domain.ReleaseManifest{}, err
	}
	_ = s.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: cur.OrgID, ProjectID: cur.ProjectID, ActorID: in.ActorID, ActorEmail: in.ActorEmail,
		Action: "release.rollback", ResourceType: "release_manifest", ResourceID: cur.ID,
		Metadata: map[string]any{
			"rolled_back_version":  cur.VersionNumber,
			"restored_release_id":  restored.ID,
			"restored_version":     restored.VersionNumber,
			"rollback_duration_ms": elapsedMs,
		},
		CreatedAt: now,
	})
	return current, restored, nil
}

func shortDigest(d string) string {
	if len(d) > 12 {
		return d[:12]
	}
	return d
}
