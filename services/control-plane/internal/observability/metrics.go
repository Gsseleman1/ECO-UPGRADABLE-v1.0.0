package observability

import (
	"github.com/eco-upgradable/control-plane/internal/domain"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Metrics is a thread-safe metrics collector.
type Metrics struct {
	mu sync.Mutex

	httpCounts  map[string]*httpCounter // key: method|route|status_class
	latencies   []float64               // milliseconds, bounded reservoir-ish ring
	latNext     int
	latFull     bool
	latSum      float64
	latCount    uint64
	httpTotal   uint64
	statusClass map[string]uint64
	startedAt   time.Time

	jobs      map[string]map[string]int64 // type -> status -> count (current state per job tracked in jobState)
	jobState  map[string][2]string        // job id -> [type, status]
	upgrades  map[string]int64            // status -> count
	runState  map[string]string           // run id -> status
	webhooks  map[string]uint64           // delivery status -> count
	component map[string]uint64           // log entries by component
}

type httpCounter struct {
	Method      string
	Route       string
	StatusClass string
	Count       uint64
	Errors      uint64
	SumMs       float64
}

const latencyWindow = 4096

func NewMetrics() *Metrics {
	return &Metrics{
		httpCounts:  map[string]*httpCounter{},
		latencies:   make([]float64, latencyWindow),
		statusClass: map[string]uint64{},
		startedAt:   time.Now(),
		jobs:        map[string]map[string]int64{},
		jobState:    map[string][2]string{},
		upgrades:    map[string]int64{},
		runState:    map[string]string{},
		webhooks:    map[string]uint64{},
		component:   map[string]uint64{},
	}
}

func statusClass(code int) string {
	switch {
	case code >= 500:
		return "5xx"
	case code >= 400:
		return "4xx"
	case code >= 300:
		return "3xx"
	case code >= 200:
		return "2xx"
	default:
		return "1xx"
	}
}

// ObserveHTTP records one HTTP request.
func (m *Metrics) ObserveHTTP(method, route string, status int, dur time.Duration) {
	if m == nil {
		return
	}
	if route == "" {
		route = "unmatched"
	}
	cls := statusClass(status)
	ms := float64(dur.Microseconds()) / 1000
	m.mu.Lock()
	defer m.mu.Unlock()
	key := method + "|" + route + "|" + cls
	c := m.httpCounts[key]
	if c == nil {
		c = &httpCounter{Method: method, Route: route, StatusClass: cls}
		m.httpCounts[key] = c
	}
	c.Count++
	c.SumMs += ms
	if status >= 500 {
		c.Errors++
	}
	m.httpTotal++
	m.statusClass[cls]++
	m.latSum += ms
	m.latCount++
	m.latencies[m.latNext] = ms
	m.latNext = (m.latNext + 1) % latencyWindow
	if m.latNext == 0 {
		m.latFull = true
	}
}

// SetJob records the current status of a job (queued|running|completed|failed).
func (m *Metrics) SetJob(jobID, jobType, status string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.jobState[jobID]; ok {
		if prev[1] == status {
			return
		}
		if mm := m.jobs[prev[0]]; mm != nil && mm[prev[1]] > 0 {
			mm[prev[1]]--
		}
	}
	if m.jobs[jobType] == nil {
		m.jobs[jobType] = map[string]int64{}
	}
	m.jobs[jobType][status]++
	m.jobState[jobID] = [2]string{jobType, status}
}

// SetUpgradeRun records the current status of an upgrade run.
func (m *Metrics) SetUpgradeRun(runID, status string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.runState[runID]; ok {
		if prev == status {
			return
		}
		if m.upgrades[prev] > 0 {
			m.upgrades[prev]--
		}
	}
	m.upgrades[status]++
	m.runState[runID] = status
}

// IncWebhookDelivery counts a webhook delivery outcome (stubbed|delivered|failed).
func (m *Metrics) IncWebhookDelivery(status string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.webhooks[status]++
	m.mu.Unlock()
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// HTTPRouteMetric is one row of request counts.
type HTTPRouteMetric struct {
	Method      string  `json:"method"`
	Route       string  `json:"route"`
	StatusClass string  `json:"status_class"`
	Count       uint64  `json:"count"`
	AvgMs       float64 `json:"avg_ms"`
}

// LatencySummary summarizes request latency in milliseconds.
type LatencySummary struct {
	Count uint64  `json:"count"`
	AvgMs float64 `json:"avg_ms"`
	P50Ms float64 `json:"p50_ms"`
	P95Ms float64 `json:"p95_ms"`
	MaxMs float64 `json:"max_ms"`
}

// RuntimeStats are Go runtime gauges.
type RuntimeStats struct {
	Goroutines  int     `json:"goroutines"`
	HeapAllocMB float64 `json:"heap_alloc_mb"`
	HeapSysMB   float64 `json:"heap_sys_mb"`
	GCCycles    uint32  `json:"gc_cycles"`
	GoVersion   string  `json:"go_version"`
	UptimeSec   float64 `json:"uptime_seconds"`
}

// Snapshot is the JSON metrics document.
type Snapshot struct {
	GeneratedAt time.Time `json:"generated_at"`
	HTTP        struct {
		Total         uint64            `json:"total"`
		ByStatusClass map[string]uint64 `json:"by_status_class"`
		Routes        []HTTPRouteMetric `json:"routes"`
	} `json:"http"`
	Latency     LatencySummary              `json:"latency"`
	Jobs        map[string]map[string]int64 `json:"jobs_by_type"`
	JobTotals   map[string]int64            `json:"jobs_by_status"`
	UpgradeRuns map[string]int64            `json:"upgrade_runs_by_status"`
	Webhooks    map[string]uint64           `json:"webhook_deliveries_by_status"`
	Runtime     RuntimeStats                `json:"runtime"`
}

// Snapshot returns the current metrics.
func (m *Metrics) Snapshot() Snapshot {
	var s Snapshot
	s.GeneratedAt = time.Now().UTC()
	s.HTTP.Routes = []HTTPRouteMetric{}
	s.HTTP.ByStatusClass = map[string]uint64{}
	s.Jobs = map[string]map[string]int64{}
	s.JobTotals = map[string]int64{}
	s.UpgradeRuns = map[string]int64{}
	s.Webhooks = map[string]uint64{}
	if m != nil {
		m.mu.Lock()
		s.HTTP.Total = m.httpTotal
		for k, v := range m.statusClass {
			s.HTTP.ByStatusClass[k] = v
		}
		for _, c := range m.httpCounts {
			avg := 0.0
			if c.Count > 0 {
				avg = c.SumMs / float64(c.Count)
			}
			s.HTTP.Routes = append(s.HTTP.Routes, HTTPRouteMetric{Method: c.Method, Route: c.Route, StatusClass: c.StatusClass, Count: c.Count, AvgMs: round3(avg)})
		}
		n := m.latNext
		if m.latFull {
			n = latencyWindow
		}
		vals := append([]float64{}, m.latencies[:n]...)
		sort.Float64s(vals)
		s.Latency.Count = m.latCount
		if m.latCount > 0 {
			s.Latency.AvgMs = round3(m.latSum / float64(m.latCount))
		}
		s.Latency.P50Ms = round3(percentile(vals, 0.50))
		s.Latency.P95Ms = round3(percentile(vals, 0.95))
		if len(vals) > 0 {
			s.Latency.MaxMs = round3(vals[len(vals)-1])
		}
		for t, mm := range m.jobs {
			cp := map[string]int64{}
			for st, v := range mm {
				cp[st] = v
				s.JobTotals[st] += v
			}
			s.Jobs[t] = cp
		}
		for k, v := range m.upgrades {
			s.UpgradeRuns[k] = v
		}
		for k, v := range m.webhooks {
			s.Webhooks[k] = v
		}
		s.Runtime.UptimeSec = round3(time.Since(m.startedAt).Seconds())
		m.mu.Unlock()
	}
	sort.Slice(s.HTTP.Routes, func(i, j int) bool {
		a, b := s.HTTP.Routes[i], s.HTTP.Routes[j]
		if a.Route != b.Route {
			return a.Route < b.Route
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		return a.StatusClass < b.StatusClass
	})
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	s.Runtime.Goroutines = runtime.NumGoroutine()
	s.Runtime.HeapAllocMB = round3(float64(ms.HeapAlloc) / 1024 / 1024)
	s.Runtime.HeapSysMB = round3(float64(ms.HeapSys) / 1024 / 1024)
	s.Runtime.GCCycles = ms.NumGC
	s.Runtime.GoVersion = runtime.Version()
	return s
}

func label(v string) string {
	v = strings.ReplaceAll(v, "\\", "\\\\")
	v = strings.ReplaceAll(v, "\"", "\\\"")
	v = strings.ReplaceAll(v, "\n", "\\n")
	return v
}

// Prometheus renders the snapshot in Prometheus text exposition format (version 0.0.4).
func (m *Metrics) Prometheus() string {
	s := m.Snapshot()
	var b strings.Builder
	b.WriteString("# HELP eco_http_requests_total Total HTTP requests by method, route and status class.\n")
	b.WriteString("# TYPE eco_http_requests_total counter\n")
	for _, r := range s.HTTP.Routes {
		fmt.Fprintf(&b, "eco_http_requests_total{method=\"%s\",route=\"%s\",status_class=\"%s\"} %d\n", label(r.Method), label(r.Route), label(r.StatusClass), r.Count)
	}
	b.WriteString("# HELP eco_http_request_duration_ms HTTP request latency summary in milliseconds.\n")
	b.WriteString("# TYPE eco_http_request_duration_ms summary\n")
	fmt.Fprintf(&b, "eco_http_request_duration_ms{quantile=\"0.5\"} %g\n", s.Latency.P50Ms)
	fmt.Fprintf(&b, "eco_http_request_duration_ms{quantile=\"0.95\"} %g\n", s.Latency.P95Ms)
	var sum float64
	if m != nil {
		m.mu.Lock()
		sum = m.latSum
		m.mu.Unlock()
	}
	fmt.Fprintf(&b, "eco_http_request_duration_ms_sum %g\n", round3(sum))
	fmt.Fprintf(&b, "eco_http_request_duration_ms_count %d\n", s.Latency.Count)

	b.WriteString("# HELP eco_jobs Background jobs by type and current status.\n")
	b.WriteString("# TYPE eco_jobs gauge\n")
	types := make([]string, 0, len(s.Jobs))
	for t := range s.Jobs {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		sts := make([]string, 0)
		for st := range s.Jobs[t] {
			sts = append(sts, st)
		}
		sort.Strings(sts)
		for _, st := range sts {
			fmt.Fprintf(&b, "eco_jobs{type=\"%s\",status=\"%s\"} %d\n", label(t), label(st), s.Jobs[t][st])
		}
	}
	b.WriteString("# HELP eco_upgrade_runs Upgrade runs by current status.\n")
	b.WriteString("# TYPE eco_upgrade_runs gauge\n")
	writeSortedInt(&b, "eco_upgrade_runs", "status", s.UpgradeRuns)
	b.WriteString("# HELP eco_webhook_deliveries_total Webhook deliveries by outcome.\n")
	b.WriteString("# TYPE eco_webhook_deliveries_total counter\n")
	wk := make([]string, 0, len(s.Webhooks))
	for k := range s.Webhooks {
		wk = append(wk, k)
	}
	sort.Strings(wk)
	for _, k := range wk {
		fmt.Fprintf(&b, "eco_webhook_deliveries_total{status=\"%s\"} %d\n", label(k), s.Webhooks[k])
	}
	b.WriteString("# HELP eco_runtime_goroutines Number of goroutines.\n# TYPE eco_runtime_goroutines gauge\n")
	fmt.Fprintf(&b, "eco_runtime_goroutines %d\n", s.Runtime.Goroutines)
	b.WriteString("# HELP eco_runtime_heap_alloc_bytes Heap bytes allocated and still in use.\n# TYPE eco_runtime_heap_alloc_bytes gauge\n")
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintf(&b, "eco_runtime_heap_alloc_bytes %d\n", ms.HeapAlloc)
	b.WriteString("# HELP eco_uptime_seconds Seconds since the control plane started.\n# TYPE eco_uptime_seconds gauge\n")
	fmt.Fprintf(&b, "eco_uptime_seconds %g\n", s.Runtime.UptimeSec)
	b.WriteString("# HELP eco_log_buffer_entries Structured log entries currently buffered.\n# TYPE eco_log_buffer_entries gauge\n")
	return b.String()
}

func writeSortedInt(b *strings.Builder, name, lbl string, m map[string]int64) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(b, "%s{%s=\"%s\"} %d\n", name, lbl, label(k), m[k])
	}
}

// SLOReport computes real-time availability, error-budget consumption, and burn rate against targetPct (e.g. 99.9).
func (m *Metrics) SLOReport(targetPct float64) domain.SLOReport {
	if targetPct <= 0 || targetPct >= 100 {
		targetPct = 99.9
	}
	rep := domain.SLOReport{
		GeneratedAt:         time.Now().UTC(),
		SLOTargetPct:        targetPct,
		AvailabilityPct:     100.0,
		ErrorBudgetTotalPct: round3(100.0 - targetPct),
		BurnStatus:          "healthy",
	}
	if m == nil {
		rep.ErrorBudgetRemainingPct = 100.0
		return rep
	}
	m.mu.Lock()
	total := m.httpTotal
	err5xx := m.statusClass["5xx"]
	n := m.latNext
	if m.latFull {
		n = latencyWindow
	}
	vals := append([]float64{}, m.latencies[:n]...)
	uptime := time.Since(m.startedAt).Seconds()
	m.mu.Unlock()

	sort.Float64s(vals)
	rep.TotalRequests = total
	rep.Error5xxRequests = err5xx
	rep.P50Ms = round3(percentile(vals, 0.50))
	rep.P95Ms = round3(percentile(vals, 0.95))
	rep.P99Ms = round3(percentile(vals, 0.99))
	rep.UptimeSeconds = round3(uptime)

	if total == 0 {
		rep.ErrorBudgetRemainingPct = 100.0
		return rep
	}
	errRatePct := (float64(err5xx) / float64(total)) * 100.0
	avail := 100.0 - errRatePct
	if avail < 0 {
		avail = 0
	}
	rep.AvailabilityPct = round3(avail)
	budgetPct := 100.0 - targetPct
	burn := errRatePct / budgetPct
	rep.BurnRate = round3(burn)
	rem := (1.0 - burn) * 100.0
	if rem < 0 {
		rem = 0
	}
	rep.ErrorBudgetRemainingPct = round3(rem)
	switch {
	case burn >= 14.4:
		rep.BurnStatus = "critical"
	case burn >= 2.0:
		rep.BurnStatus = "warning"
	default:
		rep.BurnStatus = "healthy"
	}
	return rep
}
