package observability

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func TestUpgrade35_LosslessTelemetryFlushRequeueAndRetry(t *testing.T) {
	hub := NewHub()
	hub.Region = "eu-west"

	var attempts atomic.Int32
	var persistedMu sync.Mutex
	persisted := make(map[string]domain.TelemetryRouteBucket)

	hub.SetTelemetryFlushHook(func(_ context.Context, buckets []domain.TelemetryRouteBucket) error {
		n := attempts.Add(1)
		if n <= 2 {
			return errors.New("simulated transient neon timeout")
		}
		persistedMu.Lock()
		defer persistedMu.Unlock()
		for _, b := range buckets {
			cur := persisted[b.Route]
			cur.Route = b.Route
			cur.TotalRequests += b.TotalRequests
			cur.Status2xx += b.Status2xx
			cur.Status4xx += b.Status4xx
			cur.Status5xx += b.Status5xx
			cur.CacheHits += b.CacheHits
			cur.CacheMisses += b.CacheMisses
			persisted[b.Route] = cur
		}
		return nil
	})

	// Wave 1: 120 requests before first failing flush
	for i := 0; i < 100; i++ {
		hub.RecordRouteTelemetry("GET", "/healthz", 200, 2*time.Millisecond, "")
	}
	for i := 0; i < 20; i++ {
		hub.RecordRouteTelemetry("GET", "/api/v1/platform/status", 200, 5*time.Millisecond, "HIT")
	}
	if err := hub.FlushTelemetry(context.Background()); err == nil {
		t.Fatal("expected first flush to fail")
	}
	if got := hub.PendingTelemetryCount(); got != 120 {
		t.Fatalf("expected 120 pending requests re-queued after failure #1, got %d", got)
	}

	// Wave 2: 80 concurrent requests while DB is still failing
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				hub.RecordRouteTelemetry("GET", "/healthz", 200, 3*time.Millisecond, "")
			}
		}()
	}
	wg.Wait()
	if err := hub.FlushTelemetry(context.Background()); err == nil {
		t.Fatal("expected second flush to fail")
	}
	if got := hub.PendingTelemetryCount(); got != 200 {
		t.Fatalf("expected 200 pending requests merged after failure #2, got %d", got)
	}

	// Wave 3: 50 more requests (including 429 & 413) then DB recovers
	for i := 0; i < 40; i++ {
		hub.RecordRouteTelemetry("GET", "/api/v1/platform/status", 429, 1*time.Millisecond, "")
	}
	for i := 0; i < 10; i++ {
		hub.RecordRouteTelemetry("POST", "/api/v1/orgs", 413, 1*time.Millisecond, "")
	}
	if err := hub.FlushTelemetry(context.Background()); err != nil {
		t.Fatalf("expected third flush to succeed, got %v", err)
	}
	if got := hub.PendingTelemetryCount(); got != 0 {
		t.Fatalf("expected 0 pending requests after successful flush, got %d", got)
	}

	persistedMu.Lock()
	defer persistedMu.Unlock()
	if got := persisted["GET /healthz"].TotalRequests; got != 180 {
		t.Fatalf("expected exact 180 GET /healthz requests (0 dropped), got %d", got)
	}
	st := persisted["GET /api/v1/platform/status"]
	if st.TotalRequests != 60 || st.Status2xx != 20 || st.Status4xx != 40 || st.Status5xx != 0 || st.CacheHits != 20 {
		t.Fatalf("unexpected /platform/status totals: %+v", st)
	}
	orgs := persisted["POST /api/v1/orgs"]
	if orgs.TotalRequests != 10 || orgs.Status4xx != 10 || orgs.Status5xx != 0 {
		t.Fatalf("unexpected /orgs totals: %+v", orgs)
	}
}

func TestUpgrade35_SingleFlightTTLCacheCoalescingAndInvalidation(t *testing.T) {
	cache := NewTTLCache[string](5 * time.Second)
	var loads atomic.Int32

	const workers = 50
	var wg sync.WaitGroup
	results := make([]string, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			val, _, err := cache.GetOrLoad(context.Background(), "status:24h", func(_ context.Context) (string, error) {
				loads.Add(1)
				time.Sleep(40 * time.Millisecond)
				return "payload-v1", nil
			})
			results[idx] = val
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	if got := loads.Load(); got != 1 {
		t.Fatalf("expected single-flight coalescing to invoke loader exactly 1 time for %d concurrent misses, got %d", workers, got)
	}
	for i := 0; i < workers; i++ {
		if errs[i] != nil || results[i] != "payload-v1" {
			t.Fatalf("worker %d got (%q, %v)", i, results[i], errs[i])
		}
	}

	start := time.Now()
	val, hit, err := cache.GetOrLoad(context.Background(), "status:24h", func(_ context.Context) (string, error) {
		loads.Add(1)
		return "should-not-run", nil
	})
	dur := time.Since(start)
	if err != nil || !hit || val != "payload-v1" {
		t.Fatalf("expected warm cache hit returning payload-v1, got (%q, hit=%v, err=%v)", val, hit, err)
	}
	if dur > 5*time.Millisecond {
		t.Fatalf("expected warm cache hit < 5ms, took %v", dur)
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("expected loader count to remain 1 on warm hit, got %d", got)
	}

	cache.InvalidateAll()
	val2, hit2, err2 := cache.GetOrLoad(context.Background(), "status:24h", func(_ context.Context) (string, error) {
		loads.Add(1)
		return "payload-v2", nil
	})
	if err2 != nil || hit2 || val2 != "payload-v2" || loads.Load() != 2 {
		t.Fatalf("expected fresh load after InvalidateAll, got (%q, hit=%v, err=%v, loads=%d)", val2, hit2, err2, loads.Load())
	}
}

func TestUpgrade35_NormalizeShortCircuitRoute(t *testing.T) {
	cases := map[string]string{
		"/api/v1/platform/status":                 "/api/v1/platform/status",
		"/api/v1/projects/prj_abc123/deployments": "/api/v1/projects/{id}/deployments",
		"/api/v1/orgs/org_999/members":            "/api/v1/orgs/{id}/members",
		"/api/v1/platform/incidents/inc_42":       "/api/v1/platform/incidents/{id}",
		"/":                                       "unmatched",
	}
	for in, want := range cases {
		if got := NormalizeShortCircuitRoute(in); got != want {
			t.Errorf("NormalizeShortCircuitRoute(%q) = %q, want %q", in, got, want)
		}
	}
}
