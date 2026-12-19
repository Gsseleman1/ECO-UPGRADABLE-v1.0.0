package upgrades_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

func waitStatus(t *testing.T, st store.Store, projectID, runID string, want ...string) domain.UpgradeRun {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var run domain.UpgradeRun
	for time.Now().Before(deadline) {
		run, _ = st.GetUpgradeRun(context.Background(), projectID, runID)
		for _, w := range want {
			if run.Status == w {
				return run
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %v, last status %s (stage %s)", want, run.Status, run.CurrentStage)
	return run
}

func TestPreflightChecksAreStructured(t *testing.T) {
	st := store.NewMemoryStore()
	e := upgrades.NewEngine(st, 0)
	proj, _ := st.GetProject(context.Background(), "prj_edge_01")
	rel, _ := st.GetUpgradeRelease(context.Background(), "2.5.0")
	res, err := e.Preflight(context.Background(), proj, rel)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Checks) != 7 || !res.Compatible {
		t.Fatalf("expected 7 compatible checks, got %d compatible=%v", len(res.Checks), res.Compatible)
	}
	want := []string{"version_path", "schema_migrations", "worker_runtime_compat", "r2_bindings", "database_health", "active_deployments", "rollback_snapshot"}
	for i, c := range res.Checks {
		if c.Name != want[i] || c.Severity == "" || c.DurationMs <= 0 {
			t.Errorf("check %d unexpected: %+v", i, c)
		}
	}
	// downgrade is blocked
	cur, _ := st.GetUpgradeRelease(context.Background(), "2.4.0")
	down, _ := e.Preflight(context.Background(), domain.Project{ID: proj.ID, PlatformVersion: "2.5.0"}, cur)
	if down.Compatible || down.Checks[0].Status != "failed" || down.Checks[0].Severity != "blocker" {
		t.Fatalf("downgrade should be blocked: %+v", down.Checks[0])
	}
}

func TestCanaryManualGatesAdvanceAndRollback(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	e := upgrades.NewEngine(st, 2*time.Millisecond)
	proj, _ := st.GetProject(ctx, "prj_edge_01")
	rel, _ := st.GetUpgradeRelease(ctx, "2.5.0")

	run, err := e.Start(ctx, proj, rel, "canary", "usr_admin_02", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Start(ctx, proj, rel, "canary", "usr_admin_02", true); !errors.Is(err, upgrades.ErrRunActive) {
		t.Fatalf("expected ErrRunActive, got %v", err)
	}
	go func() { _ = e.Execute(ctx, proj.ID, run.ID) }()

	// Gate 1: after canary_10
	paused := waitStatus(t, st, proj.ID, run.ID, "paused")
	if paused.TrafficPercent != 10 || !paused.AwaitingAdvance {
		t.Fatalf("expected pause at 10%% traffic, got %+v", paused)
	}
	if _, err := e.Advance(ctx, proj.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	// Gate 2: after canary_50
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, _ := st.GetUpgradeRun(ctx, proj.ID, run.ID)
		if r.Status == "paused" && r.TrafficPercent == 50 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not pause at 50%%: %+v", r)
		}
		time.Sleep(3 * time.Millisecond)
	}
	if _, err := e.Advance(ctx, proj.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	done := waitStatus(t, st, proj.ID, run.ID, "completed")
	if done.TrafficPercent != 100 || len(done.Steps) != 7 || done.Health == nil {
		t.Fatalf("unexpected completed run: %+v", done)
	}
	names := []string{}
	for _, s := range done.Steps {
		names = append(names, s.Name)
		if s.Status != "completed" {
			t.Errorf("step %s status %s", s.Name, s.Status)
		}
	}
	p, _ := st.GetProject(ctx, proj.ID)
	if p.PlatformVersion != "2.5.0" {
		t.Fatalf("project not upgraded: %s", p.PlatformVersion)
	}
	rb, err := e.Rollback(ctx, proj.ID, run.ID, "usr_admin_02")
	if err != nil || rb.Status != "rolled_back" {
		t.Fatalf("rollback: %+v %v", rb, err)
	}
	p, _ = st.GetProject(ctx, proj.ID)
	if p.PlatformVersion != "2.4.0" {
		t.Fatalf("project not reverted: %s", p.PlatformVersion)
	}
	if _, err := e.Rollback(ctx, proj.ID, run.ID, "usr_admin_02"); !errors.Is(err, upgrades.ErrAlreadyRolled) {
		t.Fatalf("expected already rolled back, got %v", err)
	}
}

func TestPauseResumeAndBlueGreenGate(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	e := upgrades.NewEngine(st, 30*time.Millisecond)
	proj, _ := st.GetProject(ctx, "prj_edge_01")
	rel, _ := st.GetUpgradeRelease(ctx, "2.5.0")

	run, err := e.Start(ctx, proj, rel, "blue-green", "usr_admin_02", true)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = e.Execute(ctx, proj.ID, run.ID) }()
	waitStatus(t, st, proj.ID, run.ID, "running")
	if _, err := e.Pause(ctx, proj.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, st, proj.ID, run.ID, "paused")
	if _, err := e.Advance(ctx, proj.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	done := waitStatus(t, st, proj.ID, run.ID, "completed")
	found := false
	for _, s := range done.Steps {
		if s.Name == "traffic_cutover" && s.Status == "completed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("blue-green stages missing: %+v", done.Steps)
	}

	// auto_advance=false pauses at health_gate before cutover
	run2, err := e.Start(ctx, domain.Project{ID: proj.ID, OrgID: proj.OrgID, PlatformVersion: "2.5.0"}, domain.UpgradeRelease{Version: "3.0.0-canary.1", MinCompatibleVersion: "2.4.0"}, "blue-green", "usr_admin_02", false)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = e.Execute(ctx, proj.ID, run2.ID) }()
	paused := waitStatus(t, st, proj.ID, run2.ID, "paused")
	if paused.CurrentStage != "health_gate" {
		t.Fatalf("expected pause at health_gate, got %s", paused.CurrentStage)
	}
	rb, err := e.Rollback(ctx, proj.ID, run2.ID, "usr_admin_02")
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, st, proj.ID, run2.ID, "rolled_back")
	_ = rb
	if _, err := e.Advance(ctx, proj.ID, run2.ID); !errors.Is(err, upgrades.ErrInvalidState) {
		t.Fatalf("advancing rolled back run should fail, got %v", err)
	}
}
