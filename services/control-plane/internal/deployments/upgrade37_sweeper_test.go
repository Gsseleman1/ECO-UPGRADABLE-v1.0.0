package deployments

import (
	"context"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade37_StuckSweeperFailsExpiredOnly(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	old := time.Now().UTC().Add(-30 * time.Minute)
	recent := time.Now().UTC().Add(-2 * time.Minute)
	mk := func(id, status string, at time.Time) {
		if _, err := st.CreateDeployment(ctx, domain.Deployment{ID: id, ProjectID: "prj_edge_01", Status: status, CommitSHA: "abc", PreviewURL: "https://x", CreatedBy: "u", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	mk("dep_old_building", "building", old)
	mk("dep_old_queued", "queued", old)
	mk("dep_recent_building", "building", recent)
	mk("dep_old_ready", "ready", old)

	sw := NewStuckSweeper(st, nil)
	sw.MaxAge = 15 * time.Minute
	n, err := sw.SweepOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("expected 2 stuck deployments failed, got %d", n)
	}
	want := map[string]string{
		"dep_old_building":    "failed",
		"dep_old_queued":      "failed",
		"dep_recent_building": "building",
		"dep_old_ready":       "ready",
	}
	for id, status := range want {
		d, err := st.GetDeployment(ctx, "prj_edge_01", id)
		if err != nil {
			t.Fatal(err)
		}
		if d.Status != status {
			t.Fatalf("%s: want %s, got %s", id, status, d.Status)
		}
		if status == "failed" && d.ManifestJSON["failure_reason"] != StuckFailureReason {
			t.Fatalf("%s: missing failure reason, manifest=%v", id, d.ManifestJSON)
		}
	}
	// Second sweep is a no-op.
	if n, _ := sw.SweepOnce(ctx); n != 0 {
		t.Fatalf("second sweep should change nothing, got %d", n)
	}
}
