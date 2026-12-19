package regions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	// ErrInvalidWorkloadType is returned when workload_type is not postgres, r2, or workers.
	ErrInvalidWorkloadType = errors.New("workload_type must be one of: postgres, r2, workers")
	// ErrNoEligibleRegion is returned when no region satisfies residency + capability constraints.
	ErrNoEligibleRegion = errors.New("no eligible region satisfies project data_residency and workload capability")
)

// NormalizeWorkloadType validates and canonicalizes a workload type.
func NormalizeWorkloadType(w string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(w)) {
	case "postgres", "db", "database":
		return "postgres", nil
	case "r2", "storage":
		return "r2", nil
	case "workers", "pages", "edge":
		return "workers", nil
	default:
		return "", ErrInvalidWorkloadType
	}
}

// CanonicalRegionCode maps legacy location aliases (e.g. iad-us-east) to catalog region codes.
func CanonicalRegionCode(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	switch c {
	case "", "auto":
		return ""
	case "global", "global-edge":
		return "global-edge"
	case "iad-us-east", "us-east", "us":
		return "us-east"
	case "fra-eu-west", "eu-west", "eu":
		return "eu-west"
	case "jnb-af-south", "af-south", "af":
		return "af-south"
	case "sin-ap-south", "ap-south", "apac":
		return "ap-south"
	default:
		return c
	}
}

func hasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if strings.EqualFold(c, want) {
			return true
		}
	}
	return false
}

// RecommendPlacement evaluates all catalog regions against the project's data_residency policy,
// required workload capability, preferred region / primary_region affinity, latency_tier, and status.
func RecommendPlacement(
	ctx context.Context,
	st store.Store,
	project domain.Project,
	workloadType string,
	preferredRegion string,
) (domain.PlacementDecision, error) {
	wt, err := NormalizeWorkloadType(workloadType)
	if err != nil {
		return domain.PlacementDecision{}, err
	}

	res := NormalizeResidency(project.DataResidency)
	primary := project.PrimaryRegion
	if primary == "" {
		primary = "global-edge"
	}
	prefRaw := strings.TrimSpace(preferredRegion)
	pref := CanonicalRegionCode(prefRaw)

	// Enforce hard residency constraint on an explicit preferred region.
	if prefRaw != "" && res != "any" {
		jur := InferJurisdiction(prefRaw)
		if !strings.EqualFold(jur, res) {
			return domain.PlacementDecision{}, &ResidencyError{
				Residency: res,
				Location:  prefRaw,
				Reason:    fmt.Sprintf("preferred region %q (jurisdiction %s) violates project data_residency policy %q", prefRaw, jur, res),
			}
		}
	}

	allRegions, err := st.ListRegions(ctx, "", "")
	if err != nil {
		return domain.PlacementDecision{}, err
	}

	candidates := make([]domain.PlacementCandidate, 0, len(allRegions))
	for _, reg := range allRegions {
		cand := domain.PlacementCandidate{
			RegionCode:   reg.Code,
			DisplayName:  reg.DisplayName,
			Provider:     reg.Provider,
			Jurisdiction: reg.Jurisdiction,
			Status:       reg.Status,
			LatencyTier:  reg.LatencyTier,
			Capabilities: reg.Capabilities,
		}

		if !RegionSatisfiesResidency(reg, res) {
			cand.Eligible = false
			cand.Score = 0
			cand.Reason = fmt.Sprintf("excluded: jurisdiction %s violates data_residency %q", reg.Jurisdiction, res)
			candidates = append(candidates, cand)
			continue
		}
		if !hasCapability(reg.Capabilities, wt) {
			cand.Eligible = false
			cand.Score = 0
			cand.Reason = fmt.Sprintf("excluded: does not support %s capability", wt)
			candidates = append(candidates, cand)
			continue
		}

		cand.Eligible = true
		score := 50
		reasons := []string{fmt.Sprintf("supports %s", wt)}

		// Status weight: active strongly preferred over degraded/planned.
		switch strings.ToLower(reg.Status) {
		case "active":
			score += 20
			reasons = append(reasons, "active")
		case "degraded":
			score += 5
			reasons = append(reasons, "degraded")
		case "planned":
			score -= 25
			reasons = append(reasons, "planned")
		}

		// Latency tier weight.
		switch strings.ToLower(reg.LatencyTier) {
		case "ultra-low":
			score += 15
			reasons = append(reasons, "ultra-low latency")
		case "low":
			score += 12
			reasons = append(reasons, "low latency")
		case "standard":
			score += 8
			reasons = append(reasons, "standard latency")
		default:
			score += 5
		}

		// Preferred region & project primary_region affinity.
		if pref != "" && strings.EqualFold(reg.Code, pref) {
			score += 15
			reasons = append(reasons, "matches preferred region")
		} else if strings.EqualFold(reg.Code, primary) {
			score += 12
			reasons = append(reasons, "matches project primary_region")
		}

		if score > 100 {
			score = 100
		}
		if score < 0 {
			score = 0
		}
		cand.Score = score
		cand.Reason = strings.Join(reasons, ", ")
		candidates = append(candidates, cand)
	}

	// Sort: eligible first, then highest score, then active before non-active, then region code asc.
	slices.SortFunc(candidates, func(a, b domain.PlacementCandidate) int {
		if a.Eligible != b.Eligible {
			if a.Eligible {
				return -1
			}
			return 1
		}
		if a.Score != b.Score {
			if a.Score > b.Score {
				return -1
			}
			return 1
		}
		if a.Status != b.Status {
			if a.Status == "active" {
				return -1
			}
			if b.Status == "active" {
				return 1
			}
		}
		return strings.Compare(a.RegionCode, b.RegionCode)
	})

	decision := domain.PlacementDecision{
		ProjectID:     project.ID,
		WorkloadType:  wt,
		DataResidency: res,
		PrimaryRegion: primary,
		Candidates:    candidates,
	}

	for _, c := range candidates {
		if !c.Eligible {
			continue
		}
		if decision.SelectedRegion == "" {
			decision.SelectedRegion = c.RegionCode
			decision.Score = c.Score
			decision.Reason = fmt.Sprintf("selected %s (score %d/100): %s; residency=%s", c.RegionCode, c.Score, c.Reason, res)
			continue
		}
		if decision.FailoverRegion == "" && c.RegionCode != decision.SelectedRegion && strings.EqualFold(c.Status, "active") {
			decision.FailoverRegion = c.RegionCode
			break
		}
	}

	if decision.SelectedRegion == "" {
		return decision, ErrNoEligibleRegion
	}
	if decision.FailoverRegion != "" {
		decision.Reason += fmt.Sprintf("; failover=%s", decision.FailoverRegion)
	} else {
		decision.Reason += "; failover=none (single compliant region)"
	}

	return decision, nil
}
