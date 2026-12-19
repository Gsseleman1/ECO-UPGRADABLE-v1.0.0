package upgrades

import (
	"sort"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

type releaseMeta struct {
	changelog    []string
	migrations   []string
	compatDate   string
	deprecations []string
}

// catalogMeta holds richer release-catalog metadata keyed by version. It is kept in the
// engine (rather than the release table) so both the memory and Postgres stores expose it.
var catalogMeta = map[string]releaseMeta{
	"2.4.0": {
		changelog: []string{
			"R2 jurisdiction routing (auto / eu / fedramp) enforced at the binding layer",
			"PgBouncer transaction pooling enabled by default for new Postgres 17.2 instances",
			"Zero-downtime Worker binding updates during blue-green cutover",
		},
		migrations: []string{
			"004_storage_r2: r2_buckets.jurisdiction column + index",
			"Runtime: R2 binding manifest v2 (backward compatible)",
		},
		compatDate:   "2026-08-01",
		deprecations: []string{},
	},
	"2.5.0": {
		changelog: []string{
			"Workers Smart Placement v2 reduces edge-to-database p95 latency by ~28%",
			"Automated pre-upgrade Postgres WAL snapshots",
			"Canary traffic shifting with operator gates (10% -> 50% -> 100%)",
		},
		migrations: []string{
			"006_jobs_and_staged_rollouts: upgrade_runs rollout columns, jobs table",
			"Runtime: snapshot manifest records WAL LSN for rollback",
		},
		compatDate:   "2026-09-15",
		deprecations: []string{"Manual snapshot step is deprecated; snapshots are now automatic"},
	},
	"3.0.0-canary.1": {
		changelog: []string{
			"Native Cloudflare Hyperdrive SQL multiplexing",
			"Strict RBAC v2 with project-scoped roles",
			"Drops legacy v1 session token format",
		},
		migrations: []string{
			"Contract-phase: remove legacy v1 token columns (irreversible after 24h window)",
			"Expand-phase: RBAC v2 role grants table",
			"Runtime: Hyperdrive connection string rewrite",
		},
		compatDate: "2026-12-01",
		deprecations: []string{
			"Legacy v1 token format removed; clients must re-authenticate",
			"Direct (unpooled) database connections from Workers are discouraged",
		},
	},
}

// EnrichRelease attaches catalog metadata and normalizes the channel name
// (stored "canary" is exposed as "candidate").
func EnrichRelease(r domain.UpgradeRelease) domain.UpgradeRelease {
	if r.Channel == "canary" {
		r.Channel = "candidate"
	}
	m, ok := catalogMeta[r.Version]
	if !ok {
		m = releaseMeta{
			changelog:    []string{r.Summary},
			migrations:   []string{"No schema migrations declared for this release"},
			compatDate:   "2026-09-15",
			deprecations: []string{},
		}
		if r.ReleaseNotes != "" && r.ReleaseNotes != r.Summary {
			m.changelog = append(m.changelog, r.ReleaseNotes)
		}
	}
	r.Changelog = append([]string{}, m.changelog...)
	r.MigrationsIncluded = append([]string{}, m.migrations...)
	r.DeprecationNotes = append([]string{}, m.deprecations...)
	r.WorkerCompatDate = m.compatDate
	r.MinFromVersion = r.MinCompatibleVersion
	return r
}

// EnrichReleases enriches and sorts releases newest-first by released_at.
func EnrichReleases(in []domain.UpgradeRelease) []domain.UpgradeRelease {
	out := make([]domain.UpgradeRelease, 0, len(in))
	for _, r := range in {
		out = append(out, EnrichRelease(r))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ReleasedAt.After(out[j].ReleasedAt) })
	return out
}
