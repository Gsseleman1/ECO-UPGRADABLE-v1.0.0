package databases

import (
	"fmt"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func TestStateMachineTransitions(t *testing.T) {
	cases := []struct {
		action string
		status string
		ok     bool
	}{
		{"pause", "running", true}, {"pause", "ready", true}, {"pause", "paused", false},
		{"pause", "provisioning", false}, {"pause", "pausing", false}, {"pause", "resuming", false}, {"pause", "branching", false},
		{"resume", "paused", true}, {"resume", "running", false}, {"resume", "ready", false},
		{"resume", "provisioning", false}, {"resume", "pausing", false}, {"resume", "resuming", false},
		{"branch", "running", true}, {"branch", "ready", true}, {"branch", "paused", false},
		{"branch", "provisioning", false}, {"branch", "pausing", false}, {"branch", "resuming", false}, {"branch", "branching", false},
	}
	for _, c := range cases {
		var err error
		switch c.action {
		case "pause":
			err = ValidatePause(c.status)
		case "resume":
			err = ValidateResume(c.status)
		case "branch":
			err = ValidateBranch(c.status)
		}
		if (err == nil) != c.ok {
			t.Errorf("%s from %s: err=%v, want ok=%v", c.action, c.status, err, c.ok)
		}
		if err != nil {
			if _, isTE := err.(*TransitionError); !isTE {
				t.Errorf("expected TransitionError, got %T", err)
			}
		}
	}
}

func TestLifecycleCompletionAndLSN(t *testing.T) {
	now := time.Now().UTC()
	db := CompleteLifecycle(domain.DatabaseInstance{Status: "pausing"}, "pause", now)
	if db.Status != "paused" || db.PausedAt == nil || db.WALLSN == "" {
		t.Fatalf("pause completion: %+v", db)
	}
	db = CompleteLifecycle(db, "resume", now.Add(time.Second))
	if db.Status != "running" || db.ResumedAt == nil {
		t.Fatalf("resume completion: %+v", db)
	}
	lsn := BranchLSN(domain.DatabaseInstance{ID: "db_x"}, now)
	var hi, lo uint64
	if _, err := parseLSN(lsn, &hi, &lo); err != nil {
		t.Fatalf("branch lsn %q not parseable: %v", lsn, err)
	}
	if NextLSN(now.Add(time.Hour)) == NextLSN(now) {
		t.Fatal("LSN should advance with time")
	}
}

func parseLSN(s string, hi, lo *uint64) (int, error) {
	var a, b uint64
	n, err := fmt.Sscanf(s, "%X/%X", &a, &b)
	*hi, *lo = a, b
	return n, err
}
