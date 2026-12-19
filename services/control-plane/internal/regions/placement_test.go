package regions

import (
	"context"
	"errors"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestRecommendPlacement(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()

	// 1. Any residency, postgres workload -> active low-latency region + distinct failover
	projAny := domain.Project{ID: "prj_1", PrimaryRegion: "global-edge", DataResidency: "any"}
	dec, err := RecommendPlacement(ctx, st, projAny, "postgres", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dec.SelectedRegion == "" || dec.FailoverRegion == "" || dec.SelectedRegion == dec.FailoverRegion {
		t.Fatalf("expected distinct selected and failover regions, got %+v", dec)
	}
	if dec.Score < 70 || dec.Score > 100 {
		t.Fatalf("unexpected score: %d", dec.Score)
	}

	// 2. EU residency, postgres workload -> eu-west only, failover empty
	projEU := domain.Project{ID: "prj_eu", PrimaryRegion: "eu-west", DataResidency: "eu"}
	decEU, err := RecommendPlacement(ctx, st, projEU, "postgres", "")
	if err != nil {
		t.Fatalf("unexpected EU error: %v", err)
	}
	if decEU.SelectedRegion != "eu-west" || decEU.FailoverRegion != "" {
		t.Fatalf("expected eu-west with no failover, got %+v", decEU)
	}

	// 3. EU residency + violating preferred_region -> ResidencyError
	_, err = RecommendPlacement(ctx, st, projEU, "postgres", "us-east")
	var rerr *ResidencyError
	if !errors.As(err, &rerr) {
		t.Fatalf("expected ResidencyError, got %v", err)
	}

	// 4. Workers workload under any residency -> global-edge wins (ultra-low + primary match)
	decW, err := RecommendPlacement(ctx, st, projAny, "workers", "")
	if err != nil {
		t.Fatalf("unexpected workers error: %v", err)
	}
	if decW.SelectedRegion != "global-edge" || decW.FailoverRegion == "" {
		t.Fatalf("expected global-edge with failover, got %+v", decW)
	}

	// 5. Invalid workload
	if _, err := RecommendPlacement(ctx, st, projAny, "gpu-cluster", ""); !errors.Is(err, ErrInvalidWorkloadType) {
		t.Fatalf("expected ErrInvalidWorkloadType, got %v", err)
	}
}
