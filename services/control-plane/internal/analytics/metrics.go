package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// VitalThreshold defines official Google Core Web Vitals rating bounds.
type VitalThreshold struct {
	Good float64
	Poor float64
	Unit string
	Weight float64
}

var VitalThresholds = map[string]VitalThreshold{
	"LCP":  {Good: 2500, Poor: 4000, Unit: "ms", Weight: 0.25},
	"INP":  {Good: 200, Poor: 500, Unit: "ms", Weight: 0.25},
	"CLS":  {Good: 0.1, Poor: 0.25, Unit: "", Weight: 0.20},
	"FCP":  {Good: 1800, Poor: 3000, Unit: "ms", Weight: 0.15},
	"TTFB": {Good: 800, Poor: 1800, Unit: "ms", Weight: 0.15},
}

var VitalOrder = []string{"LCP", "INP", "CLS", "FCP", "TTFB"}

// RateVital computes the official Core Web Vitals rating: good | needs-improvement | poor.
func RateVital(metric string, value float64) (string, bool) {
	t, ok := VitalThresholds[strings.ToUpper(strings.TrimSpace(metric))]
	if !ok {
		return "", false
	}
	if value <= t.Good {
		return "good", true
	}
	if value <= t.Poor {
		return "needs-improvement", true
	}
	return "poor", true
}

// DailySessionHash produces a cookieless, non-reversible daily visitor hash.
// No raw IP is ever persisted; rotating the date breaks cross-day tracking.
func DailySessionHash(salt, projectID, clientIP, userAgent string, now time.Time) string {
	day := now.UTC().Format("2006-01-02")
	sum := sha256.Sum256([]byte(salt + "|" + projectID + "|" + day + "|" + clientIP + "|" + userAgent))
	return hex.EncodeToString(sum[:12])
}

// NormalizePath cleans a URL path for analytics aggregation (strips query/fragment).
func NormalizePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "/"
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if u, err := url.Parse(raw); err == nil && u.Path != "" {
			raw = u.Path
		}
	}
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		raw = raw[:idx]
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	if len(raw) > 256 {
		raw = raw[:256]
	}
	return raw
}

// NormalizeReferrerHost extracts the lowercase hostname from a referrer URL.
func NormalizeReferrerHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	if len(host) > 128 {
		host = host[:128]
	}
	return host
}

// ParseDeviceAndBrowser classifies User-Agent without storing the raw UA string.
func ParseDeviceAndBrowser(ua string) (string, string) {
	l := strings.ToLower(ua)
	device := "desktop"
	switch {
	case strings.Contains(l, "bot") || strings.Contains(l, "spider") || strings.Contains(l, "crawl"):
		device = "bot"
	case strings.Contains(l, "ipad") || strings.Contains(l, "tablet"):
		device = "tablet"
	case strings.Contains(l, "mobile") || strings.Contains(l, "iphone") || strings.Contains(l, "android"):
		device = "mobile"
	}

	browser := "Other"
	switch {
	case strings.Contains(l, "edg/"):
		browser = "Edge"
	case strings.Contains(l, "firefox/"):
		browser = "Firefox"
	case strings.Contains(l, "chrome/") || strings.Contains(l, "crios/"):
		browser = "Chrome"
	case strings.Contains(l, "safari/"):
		browser = "Safari"
	case strings.Contains(l, "curl/"):
		browser = "cURL"
	}
	return device, browser
}

// RangeDuration maps 24h | 7d | 30d into a normalized label, duration, and bucket step.
func RangeDuration(rangeStr string) (string, time.Duration, time.Duration, string) {
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "24h":
		return "24h", 24 * time.Hour, time.Hour, "15:00"
	case "30d":
		return "30d", 30 * 24 * time.Hour, 24 * time.Hour, "Jan 02"
	default:
		return "7d", 7 * 24 * time.Hour, 24 * time.Hour, "Jan 02"
	}
}

// ComputeSummary aggregates raw pageviews and Core Web Vitals into the dashboard payload.
func ComputeSummary(projectID, rangeStr string, now time.Time, pageviews []domain.AnalyticsPageview, vitals []domain.AnalyticsVital) domain.AnalyticsSummary {
	normRange, dur, step, labelFmt := RangeDuration(rangeStr)
	now = now.UTC()
	start := now.Add(-dur).Truncate(step)

	bucketMap := make(map[string]int)
	bucketVisitors := make(map[string]map[string]struct{})
	bucketOrder := make([]string, 0, int(dur/step)+2)
	for t := start; !t.After(now); t = t.Add(step) {
		k := t.Format(labelFmt)
		if _, exists := bucketMap[k]; !exists {
			bucketMap[k] = 0
			bucketVisitors[k] = make(map[string]struct{})
			bucketOrder = append(bucketOrder, k)
		}
	}

	uniqueSessions := make(map[string]struct{})
	pageCounts := make(map[string]int)
	pageVisitors := make(map[string]map[string]struct{})
	refCounts := make(map[string]int)
	deviceCounts := make(map[string]int)
	countryCounts := make(map[string]int)

	for _, pv := range pageviews {
		uniqueSessions[pv.SessionHash] = struct{}{}
		bk := pv.CreatedAt.UTC().Truncate(step).Format(labelFmt)
		if _, ok := bucketMap[bk]; ok {
			bucketMap[bk]++
			bucketVisitors[bk][pv.SessionHash] = struct{}{}
		}
		pageCounts[pv.Path]++
		if pageVisitors[pv.Path] == nil {
			pageVisitors[pv.Path] = make(map[string]struct{})
		}
		pageVisitors[pv.Path][pv.SessionHash] = struct{}{}
		ref := pv.ReferrerHost
		if ref == "" {
			ref = "Direct"
		}
		refCounts[ref]++
		dev := pv.DeviceType
		if dev == "" {
			dev = "desktop"
		}
		deviceCounts[dev]++
		cc := pv.Country
		if cc == "" {
			cc = "ZZ"
		}
		countryCounts[cc]++
	}

	series := make([]domain.AnalyticsTimeBucket, 0, len(bucketOrder))
	for _, k := range bucketOrder {
		series = append(series, domain.AnalyticsTimeBucket{
			Bucket:    k,
			Pageviews: bucketMap[k],
			Visitors:  len(bucketVisitors[k]),
		})
	}

	// Core Web Vitals p75 + Real Experience Score
	byMetric := make(map[string][]domain.AnalyticsVital)
	var totalGood, totalNeeds, totalPoor int
	for _, v := range vitals {
		m := strings.ToUpper(v.MetricName)
		byMetric[m] = append(byMetric[m], v)
		switch v.Rating {
		case "good":
			totalGood++
		case "needs-improvement":
			totalNeeds++
		default:
			totalPoor++
		}
	}

	vitalSummaries := make([]domain.AnalyticsVitalSummary, 0, len(VitalOrder))
	weightedScoreSum := 0.0
	weightSum := 0.0
	for _, m := range VitalOrder {
		th := VitalThresholds[m]
		samples := byMetric[m]
		if len(samples) == 0 {
			vitalSummaries = append(vitalSummaries, domain.AnalyticsVitalSummary{
				Metric: m,
				P75:    0,
				Unit:   th.Unit,
				Rating: "no-data",
			})
			continue
		}
		vals := make([]float64, len(samples))
		var g, n, p int
		for i, s := range samples {
			vals[i] = s.MetricValue
			switch s.Rating {
			case "good":
				g++
			case "needs-improvement":
				n++
			default:
				p++
			}
		}
		p75 := percentile(vals, 0.75)
		if m == "CLS" {
			p75 = math.Round(p75*1000) / 1000
		} else {
			p75 = math.Round(p75)
		}
		rating, _ := RateVital(m, p75)
		tot := float64(len(samples))
		goodPct := round1(float64(g) / tot * 100)
		needsPct := round1(float64(n) / tot * 100)
		poorPct := round1(float64(p) / tot * 100)
		vitalSummaries = append(vitalSummaries, domain.AnalyticsVitalSummary{
			Metric:              m,
			P75:                 p75,
			Unit:                th.Unit,
			Rating:              rating,
			GoodPct:             goodPct,
			NeedsImprovementPct: needsPct,
			PoorPct:             poorPct,
			Samples:             len(samples),
		})
		weightedScoreSum += metricScore(th, p75) * th.Weight
		weightSum += th.Weight
	}

	expScore := 0
	if weightSum > 0 {
		expScore = int(math.Round(weightedScoreSum / weightSum))
		if expScore < 0 {
			expScore = 0
		}
		if expScore > 100 {
			expScore = 100
		}
	}

	totVitals := totalGood + totalNeeds + totalPoor
	dist := domain.AnalyticsRatingDist{TotalSamples: totVitals}
	if totVitals > 0 {
		f := float64(totVitals)
		dist.GoodPct = round1(float64(totalGood) / f * 100)
		dist.NeedsImprovementPct = round1(float64(totalNeeds) / f * 100)
		dist.PoorPct = round1(float64(totalPoor) / f * 100)
	}

	return domain.AnalyticsSummary{
		ProjectID:          projectID,
		Range:              normRange,
		Pageviews:          len(pageviews),
		UniqueVisitors:     len(uniqueSessions),
		ExperienceScore:    expScore,
		TimeSeries:         series,
		TopPages:           topItemsWithVisitors(pageCounts, pageVisitors, 10),
		TopReferrers:       topItems(refCounts, 8),
		Devices:            topItems(deviceCounts, 6),
		Countries:          topItems(countryCounts, 8),
		Vitals:             vitalSummaries,
		RatingDistribution: dist,
	}
}

func metricScore(th VitalThreshold, p75 float64) float64 {
	if p75 <= th.Good {
		if th.Good <= 0 {
			return 100
		}
		ratio := p75 / th.Good
		return 100 - ratio*10 // 90..100
	}
	if p75 <= th.Poor {
		span := th.Poor - th.Good
		if span <= 0 {
			return 70
		}
		return 90 - ((p75-th.Good)/span)*40 // 50..90
	}
	over := (p75 - th.Poor) / math.Max(th.Poor, 0.01)
	return math.Max(0, 50-over*50)
}

func percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func topItems(counts map[string]int, limit int) []domain.AnalyticsTopItem {
	items := make([]domain.AnalyticsTopItem, 0, len(counts))
	for k, c := range counts {
		items = append(items, domain.AnalyticsTopItem{Key: k, Count: c})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Key < items[j].Key
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func topItemsWithVisitors(counts map[string]int, visitors map[string]map[string]struct{}, limit int) []domain.AnalyticsTopItem {
	items := make([]domain.AnalyticsTopItem, 0, len(counts))
	for k, c := range counts {
		items = append(items, domain.AnalyticsTopItem{
			Key:      k,
			Count:    c,
			Visitors: len(visitors[k]),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Key < items[j].Key
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}
