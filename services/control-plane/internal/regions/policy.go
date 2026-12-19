package regions

import (
	"fmt"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ResidencyError is returned when a requested region or jurisdiction violates a project's data_residency policy.
type ResidencyError struct {
	Residency string
	Location  string
	Reason    string
}

func (e *ResidencyError) Error() string {
	return e.Reason
}

// ValidResidency reports whether a data_residency value is supported.
func ValidResidency(r string) bool {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "any", "us", "eu", "af", "apac":
		return true
	default:
		return false
	}
}

// NormalizeResidency normalizes empty or mixed-case residency values to a canonical lowercase string.
func NormalizeResidency(r string) string {
	v := strings.ToLower(strings.TrimSpace(r))
	if v == "" {
		return "any"
	}
	return v
}

// RegionSatisfiesResidency checks whether a Region satisfies a project's data_residency policy.
func RegionSatisfiesResidency(reg domain.Region, residency string) bool {
	res := NormalizeResidency(residency)
	if res == "any" {
		return true
	}
	return strings.EqualFold(reg.Jurisdiction, res)
}

// InferJurisdiction maps region codes and legacy location names (e.g. iad-us-east, fra-eu-west, fedramp)
// to a canonical jurisdiction (GLOBAL, US, EU, AF, APAC).
func InferJurisdiction(location string) string {
	loc := strings.ToLower(strings.TrimSpace(location))
	switch {
	case loc == "" || loc == "auto" || loc == "global" || loc == "global-edge":
		return "GLOBAL"
	case loc == "eu" || loc == "eu-west" || strings.Contains(loc, "-eu-") || strings.HasPrefix(loc, "eu-") || strings.HasPrefix(loc, "fra-") || strings.HasPrefix(loc, "ams-") || strings.HasPrefix(loc, "cdg-"):
		return "EU"
	case loc == "us" || loc == "us-east" || loc == "us-west" || loc == "fedramp" || strings.Contains(loc, "-us-") || strings.HasPrefix(loc, "us-") || strings.HasPrefix(loc, "iad-") || strings.HasPrefix(loc, "sjc-") || strings.HasPrefix(loc, "ord-"):
		return "US"
	case loc == "af" || loc == "af-south" || strings.Contains(loc, "-af-") || strings.HasPrefix(loc, "af-") || strings.HasPrefix(loc, "jnb-") || strings.HasPrefix(loc, "cpt-") || strings.HasPrefix(loc, "dar-"):
		return "AF"
	case loc == "apac" || loc == "ap-south" || loc == "ap-east" || strings.Contains(loc, "-ap-") || strings.HasPrefix(loc, "ap-") || strings.HasPrefix(loc, "sin-") || strings.HasPrefix(loc, "nrt-") || strings.HasPrefix(loc, "syd-"):
		return "APAC"
	default:
		return "UNKNOWN"
	}
}

// DefaultDatabaseRegionForPolicy selects a compliant default database region for a project.
func DefaultDatabaseRegionForPolicy(primaryRegion, residency string) string {
	res := NormalizeResidency(residency)
	switch res {
	case "eu":
		return "eu-west"
	case "us":
		return "us-east"
	case "af":
		return "af-south"
	case "apac":
		return "ap-south"
	}
	if primaryRegion != "" && primaryRegion != "global-edge" {
		return primaryRegion
	}
	return "iad-us-east"
}

// ValidateDatabaseRegion validates a requested database region against the project's residency policy,
// returning a compliant region (defaulted if requested is empty) or a *ResidencyError.
func ValidateDatabaseRegion(primaryRegion, residency, requested string) (string, error) {
	res := NormalizeResidency(residency)
	loc := strings.TrimSpace(requested)
	if loc == "" {
		return DefaultDatabaseRegionForPolicy(primaryRegion, res), nil
	}
	if res == "any" {
		return loc, nil
	}
	jur := InferJurisdiction(loc)
	if !strings.EqualFold(jur, res) {
		return "", &ResidencyError{
			Residency: res,
			Location:  loc,
			Reason:    fmt.Sprintf("database region %q (jurisdiction %s) violates project data_residency policy %q", loc, jur, res),
		}
	}
	return loc, nil
}

// ValidateBucketJurisdiction validates a requested R2 bucket jurisdiction and optional location hint
// against the project's residency policy, returning a compliant jurisdiction or a *ResidencyError.
func ValidateBucketJurisdiction(residency, requestedJurisdiction, locationHint string) (string, error) {
	res := NormalizeResidency(residency)
	jur := strings.ToLower(strings.TrimSpace(requestedJurisdiction))
	hint := strings.TrimSpace(locationHint)

	if hint != "" && res != "any" {
		hintJur := InferJurisdiction(hint)
		if !strings.EqualFold(hintJur, res) {
			return "", &ResidencyError{
				Residency: res,
				Location:  hint,
				Reason:    fmt.Sprintf("bucket location %q (jurisdiction %s) violates project data_residency policy %q", hint, hintJur, res),
			}
		}
	}

	if jur == "" {
		if res == "eu" {
			return "eu", nil
		}
		return "auto", nil
	}
	if jur != "auto" && jur != "eu" && jur != "fedramp" {
		return "", fmt.Errorf("invalid_jurisdiction")
	}
	if res == "any" {
		return jur, nil
	}
	if res == "eu" && jur != "eu" {
		return "", &ResidencyError{
			Residency: res,
			Location:  jur,
			Reason:    fmt.Sprintf("bucket jurisdiction %q violates project data_residency policy %q (must be 'eu')", jur, res),
		}
	}
	if res == "us" && jur == "eu" {
		return "", &ResidencyError{
			Residency: res,
			Location:  jur,
			Reason:    fmt.Sprintf("bucket jurisdiction %q violates project data_residency policy %q", jur, res),
		}
	}
	if (res == "af" || res == "apac") && (jur == "eu" || jur == "fedramp") {
		return "", &ResidencyError{
			Residency: res,
			Location:  jur,
			Reason:    fmt.Sprintf("bucket jurisdiction %q violates project data_residency policy %q", jur, res),
		}
	}
	return jur, nil
}
