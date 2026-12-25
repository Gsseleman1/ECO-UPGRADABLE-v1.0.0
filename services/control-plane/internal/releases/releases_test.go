package releases

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestReleasePreflightGatePromoteAndRollback(t *testing.T) {
	st := store.NewMemoryStore()
	svc := &Service{Store: st}
	ctx := context.Background()

	// Seed an env var to verify digest never leaks plaintext secret
	_, err := st.CreateEnvVar(ctx, domain.EnvVar{
		ID: "env_1", ProjectID: "prj_edge_01", Environment: "production",
		Key: "DATABASE_URL", EncryptedValue: "enc:super-secret-value", UpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create env var: %v", err)
	}

	digest1 := strings.Repeat("a", 64)
	r1, err := svc.CreateRelease(ctx, CreateReleaseInput{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01", Environment: "production",
		ArtifactDigest: digest1, CommitSHA: "abc1234", SchemaVersion: "043",
		CreatedBy: "gidion@acmecloud.dev",
	})
	if err != nil {
		t.Fatalf("create release 1: %v", err)
	}
	if r1.VersionNumber != 1 {
		t.Fatalf("expected version 1, got %d", r1.VersionNumber)
	}
	if len(r1.EnvConfigDigest) != 64 || strings.Contains(r1.EnvConfigDigest, "super-secret") {
		t.Fatalf("unexpected env_config_digest: %q", r1.EnvConfigDigest)
	}

	// Gate: cannot promote before preflight passes
	if _, err := svc.PromoteRelease(ctx, "prj_edge_01", r1.ID, PromoteInput{RolloutPercent: 100}); !errors.Is(err, ErrPreflightNotPassed) {
		t.Fatalf("expected ErrPreflightNotPassed, got %v", err)
	}

	// Destructive SQL must fail preflight
	r1Failed, err := svc.RunPreflight(ctx, "prj_edge_01", r1.ID, PreflightInput{
		MigrationSQL: "DROP TABLE users;",
	})
	if err != nil {
		t.Fatalf("run preflight destructive: %v", err)
	}
	if r1Failed.PreflightStatus != domain.PreflightStatusFailed {
		t.Fatalf("expected preflight failed, got %s", r1Failed.PreflightStatus)
	}
	if _, err := svc.PromoteRelease(ctx, "prj_edge_01", r1.ID, PromoteInput{RolloutPercent: 100}); !errors.Is(err, ErrPreflightNotPassed) {
		t.Fatalf("expected ErrPreflightNotPassed after destructive preflight, got %v", err)
	}

	// Safe preflight passes -> promote 100% live
	r1Passed, err := svc.RunPreflight(ctx, "prj_edge_01", r1.ID, PreflightInput{
		RequiredEnvKeys: []string{"DATABASE_URL"},
		MigrationSQL:    "ALTER TABLE posts ADD COLUMN IF NOT EXISTS summary TEXT;",
	})
	if err != nil || r1Passed.PreflightStatus != domain.PreflightStatusPassed {
		t.Fatalf("expected preflight passed, err=%v status=%s", err, r1Passed.PreflightStatus)
	}
	r1Live, err := svc.PromoteRelease(ctx, "prj_edge_01", r1.ID, PromoteInput{RolloutPercent: 100, ActorID: "usr_owner_01"})
	if err != nil || r1Live.Status != domain.ReleaseStatusLive {
		t.Fatalf("promote r1 live: err=%v status=%s", err, r1Live.Status)
	}

	// Create release v2 -> canary 25% -> live 100% -> rollback restores v1
	digest2 := strings.Repeat("b", 64)
	r2, err := svc.CreateRelease(ctx, CreateReleaseInput{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01", Environment: "production",
		ArtifactDigest: digest2, CommitSHA: "def5678", SchemaVersion: "043",
	})
	if err != nil || r2.VersionNumber != 2 {
		t.Fatalf("create release 2: err=%v ver=%d", err, r2.VersionNumber)
	}
	if _, err := svc.RunPreflight(ctx, "prj_edge_01", r2.ID, PreflightInput{}); err != nil {
		t.Fatalf("preflight r2: %v", err)
	}
	r2Canary, err := svc.PromoteRelease(ctx, "prj_edge_01", r2.ID, PromoteInput{RolloutPercent: 25})
	if err != nil || r2Canary.Status != domain.ReleaseStatusCanary || r2Canary.RolloutPercent != 25 {
		t.Fatalf("canary r2: err=%v status=%s pct=%d", err, r2Canary.Status, r2Canary.RolloutPercent)
	}
	r2Live, err := svc.PromoteRelease(ctx, "prj_edge_01", r2.ID, PromoteInput{RolloutPercent: 100})
	if err != nil || r2Live.Status != domain.ReleaseStatusLive || r2Live.PreviousReleaseID != r1.ID {
		t.Fatalf("promote r2 live: err=%v status=%s prev=%s", err, r2Live.Status, r2Live.PreviousReleaseID)
	}

	rolledBack, restored, err := svc.RollbackRelease(ctx, "prj_edge_01", r2.ID, RollbackInput{ActorID: "usr_owner_01"})
	if err != nil {
		t.Fatalf("rollback r2: %v", err)
	}
	if rolledBack.Status != domain.ReleaseStatusRolledBack || rolledBack.RollbackDurationMs < 1 {
		t.Fatalf("unexpected rolled back state: %+v", rolledBack)
	}
	if restored.ID != r1.ID || restored.Status != domain.ReleaseStatusLive || restored.RolloutPercent != 100 {
		t.Fatalf("expected v1 restored live, got %+v", restored)
	}
}

func TestIdempotentOperationCrashResumeAndLocking(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()

	// Worker 1 acquires operation with short lease
	res1, err := st.AcquireIdempotentOperation(ctx, domain.IdempotentOperation{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01",
		IdempotencyKey: "deploy-v1-key", OperationType: "deploy_worker",
		ResourceKey: "cf_worker:prj_edge_01", LeaseOwner: "worker-1",
	}, 40*time.Millisecond)
	if err != nil || !res1.Acquired {
		t.Fatalf("worker 1 acquire failed: err=%v res=%+v", err, res1)
	}

	// Worker 2 with DIFFERENT idempotency key on SAME resource_key must be blocked
	resLock, err := st.AcquireIdempotentOperation(ctx, domain.IdempotentOperation{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01",
		IdempotencyKey: "deploy-v2-key", OperationType: "deploy_worker",
		ResourceKey: "cf_worker:prj_edge_01", LeaseOwner: "worker-2",
	}, 30*time.Second)
	if err != nil || !resLock.LockedByOther {
		t.Fatalf("expected resource lock for worker-2, err=%v res=%+v", err, resLock)
	}

	// Worker 1 creates provider resource once and writes checkpoint, then crashes!
	createCount := 0
	if res1.Operation.ProviderRef == "" {
		createCount++
		_, err = st.SaveOperationCheckpoint(ctx, res1.Operation.ID, "worker-1", "cf_worker_abc123",
			map[string]any{"step": "worker_uploaded"}, 30*time.Millisecond)
		if err != nil {
			t.Fatalf("save checkpoint: %v", err)
		}
	}

	// Simulate crash (lease expires)
	time.Sleep(50 * time.Millisecond)

	// Worker 3 resumes with same Idempotency-Key -> gets existing provider_ref, zero duplicate creation!
	res3, err := st.AcquireIdempotentOperation(ctx, domain.IdempotentOperation{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01",
		IdempotencyKey: "deploy-v1-key", OperationType: "deploy_worker",
		ResourceKey: "cf_worker:prj_edge_01", LeaseOwner: "worker-3",
	}, 30*time.Second)
	if err != nil || !res3.Acquired || !res3.Existing {
		t.Fatalf("worker 3 resume failed: err=%v res=%+v", err, res3)
	}
	if res3.Operation.ProviderRef != "cf_worker_abc123" || res3.Operation.Attempts != 2 {
		t.Fatalf("checkpoint not preserved: %+v", res3.Operation)
	}
	if res3.Operation.ProviderRef == "" {
		createCount++
	}
	if createCount != 1 {
		t.Fatalf("expected exactly 1 provider creation, got %d", createCount)
	}
	done, err := st.CompleteIdempotentOperation(ctx, res3.Operation.ID, "worker-3", res3.Operation.ProviderRef,
		map[string]any{"step": "completed"})
	if err != nil || done.State != domain.OperationStateSucceeded {
		t.Fatalf("complete failed: err=%v state=%s", err, done.State)
	}

	// Replay after completion returns succeeded operation without re-acquiring
	replay, err := st.AcquireIdempotentOperation(ctx, domain.IdempotentOperation{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01",
		IdempotencyKey: "deploy-v1-key", OperationType: "deploy_worker",
		ResourceKey: "cf_worker:prj_edge_01", LeaseOwner: "worker-4",
	}, 30*time.Second)
	if err != nil || replay.Acquired || !replay.Existing || replay.Operation.State != domain.OperationStateSucceeded {
		t.Fatalf("expected idempotent replay, err=%v res=%+v", err, replay)
	}
}
