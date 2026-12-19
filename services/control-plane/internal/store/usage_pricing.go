package store

import (
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// MeterRow is one aggregated meter before pricing.
type MeterRow struct {
	Meter    string
	Events   int64
	Quantity float64
	Unit     string
}

// StubMeterPricesUSDCents maps meters to stub unit prices in USD cents.
// These are illustrative prices for the billing stub, not real Cloudflare pricing.
var StubMeterPricesUSDCents = map[string]float64{
	"deployment.bundle_uploaded": 0.50,
	"deployment.triggered":       0.5,
	"r2.bucket_created":          0.1,
	"r2.presign_put":             0.045,
	"r2.presign_get":             0.0036,
	"db.provisioned":             2.0,
	"db.branched":                1.0,
	"upgrade.applied":            1.0,
	"custom":                     0.0,

	// Batch 6 meters
	"deployment.rolled_back":   0.25,
	"r2.cors_updated":          0.01,
	"r2.public_access_updated": 0.01,
	"db.paused":                0.05,
	"db.resumed":               0.1,
	"upgrade.rolled_back":      0.5,
	"env.secret_revealed":      0.001,
	"env.keys_rotated":         0.05,
	"webhook.delivered":        0.002,

	// Batch 7 meters
	"db.backup_created":          0.5,
	"deployment.preview_created": 0.25,
}

// KnownMeters lists every meter with a stub price, sorted.
func KnownMeters() []string {
	out := make([]string, 0, len(StubMeterPricesUSDCents))
	for m := range StubMeterPricesUSDCents {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// MeterPrice returns the stub unit price for a meter (0 for unknown meters).
func MeterPrice(meter string) float64 { return StubMeterPricesUSDCents[meter] }

func normalizeUsage(ev domain.UsageEvent) domain.UsageEvent {
	if ev.ID == "" {
		ev.ID = NewID("use")
	}
	if ev.Quantity == 0 {
		ev.Quantity = 1
	}
	if ev.Unit == "" {
		ev.Unit = "count"
	}
	if ev.Metadata == nil {
		ev.Metadata = map[string]any{}
	}
	if ev.RecordedAt.IsZero() {
		ev.RecordedAt = time.Now().UTC()
	}
	return ev
}

// BuildUsageSummary prices aggregated meter rows with the stub price table.
func BuildUsageSummary(scope, scopeID string, rows []MeterRow) domain.UsageSummary {
	sort.Slice(rows, func(a, b int) bool { return rows[a].Meter < rows[b].Meter })
	out := domain.UsageSummary{Scope: scope, ScopeID: scopeID, Currency: "USD", Meters: []domain.UsageMeterTotal{}, GeneratedAt: time.Now().UTC()}
	for _, r := range rows {
		price := MeterPrice(r.Meter)
		cost := round4(price * r.Quantity)
		unit := r.Unit
		if unit == "" {
			unit = "count"
		}
		out.Meters = append(out.Meters, domain.UsageMeterTotal{
			Meter: r.Meter, Events: r.Events, Quantity: r.Quantity, Unit: unit,
			UnitPriceUSDCents: price, EstimatedUSDCents: cost,
		})
		out.TotalEvents += r.Events
		out.EstimatedTotalUSDCents += cost
	}
	out.EstimatedTotalUSDCents = round4(out.EstimatedTotalUSDCents)
	out.EstimatedTotalUSD = round4(out.EstimatedTotalUSDCents / 100)
	return out
}

func round4(v float64) float64 {
	return float64(int64(v*10000+0.5)) / 10000
}
