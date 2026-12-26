package observability

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpgrade37_SWRReturnsStaleImmediatelyAndSingleFlightRefresh(t *testing.T) {
	c := NewSWRCache[string](40*time.Millisecond, 2*time.Second)
	var loads atomic.Int32
	release := make(chan struct{})
	loader := func(_ context.Context) (string, error) {
		n := loads.Add(1)
		if n > 1 {
			<-release
		}
		return "v" + string(rune('0'+n)), nil
	}
	v, hit, err := c.GetOrLoad(context.Background(), "status:24h", loader)
	if err != nil || hit || v != "v1" {
		t.Fatalf("initial load: (%q, %v, %v)", v, hit, err)
	}
	time.Sleep(60 * time.Millisecond) // past fresh TTL, inside stale window

	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			v, hit, err := c.GetOrLoad(context.Background(), "status:24h", loader)
			if d := time.Since(start); d > 20*time.Millisecond {
				t.Errorf("stale read took %v, want < 20ms", d)
			}
			if err != nil || !hit || v != "v1" {
				t.Errorf("stale read: (%q, %v, %v)", v, hit, err)
			}
		}()
	}
	wg.Wait()
	time.Sleep(30 * time.Millisecond)
	if got := loads.Load(); got != 2 {
		t.Fatalf("expected exactly one background refresh (2 loads total), got %d", got)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		v, _, _ := c.GetOrLoad(context.Background(), "status:24h", loader)
		if v == "v2" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background refresh never stored new value, last %q", v)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestUpgrade37_SWRInvalidatePreventsStaleResurrection(t *testing.T) {
	c := NewSWRCache[string](20*time.Millisecond, time.Second)
	var loads atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	loader := func(_ context.Context) (string, error) {
		if loads.Add(1) == 2 {
			close(started)
			<-release
			return "old-refresh", nil
		}
		return "initial", nil
	}
	_, _, _ = c.GetOrLoad(context.Background(), "k", loader)
	time.Sleep(30 * time.Millisecond)
	v, hit, _ := c.GetOrLoad(context.Background(), "k", loader)
	if !hit || v != "initial" {
		t.Fatalf("expected stale initial, got %q hit=%v", v, hit)
	}
	<-started
	c.Invalidate("k")
	close(release)
	time.Sleep(30 * time.Millisecond)
	v, hit, _ = c.GetOrLoad(context.Background(), "k", func(_ context.Context) (string, error) { return "fresh-after-invalidate", nil })
	if hit || v != "fresh-after-invalidate" {
		t.Fatalf("Invalidate must clear fresh & stale and drop in-flight refresh, got %q hit=%v", v, hit)
	}

	// InvalidateAll behaves the same.
	c2 := NewSWRCache[string](time.Minute, time.Minute)
	_, _, _ = c2.GetOrLoad(context.Background(), "a", func(_ context.Context) (string, error) { return "x", nil })
	c2.InvalidateAll()
	v, hit, _ = c2.GetOrLoad(context.Background(), "a", func(_ context.Context) (string, error) { return "y", nil })
	if hit || v != "y" {
		t.Fatalf("InvalidateAll: got %q hit=%v", v, hit)
	}
}

func TestUpgrade37_SWRRefreshPanicRecovery(t *testing.T) {
	c := NewSWRCache[string](10*time.Millisecond, time.Second)
	var loads atomic.Int32
	loader := func(_ context.Context) (string, error) {
		if loads.Add(1) == 2 {
			panic("refresh boom")
		}
		return "ok", nil
	}
	_, _, _ = c.GetOrLoad(context.Background(), "k", loader)
	time.Sleep(20 * time.Millisecond)
	v, hit, err := c.GetOrLoad(context.Background(), "k", loader)
	if err != nil || !hit || v != "ok" {
		t.Fatalf("stale after panic: %q %v %v", v, hit, err)
	}
	time.Sleep(30 * time.Millisecond)
	v, hit, err = c.GetOrLoad(context.Background(), "k", loader)
	if err != nil || !hit || v != "ok" {
		t.Fatalf("cache unusable after refresh panic: %q %v %v", v, hit, err)
	}
}
