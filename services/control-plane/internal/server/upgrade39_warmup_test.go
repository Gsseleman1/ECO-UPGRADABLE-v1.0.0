package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/evidence"
	"github.com/eco-upgradable/control-plane/internal/platformstatus"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Upgrade 39: startup warm-up populates status, probes and evidence SWR entries so the
// first public request on a cold replica is served from cache (X-Cache: HIT).
func TestUpgrade39StartupWarmupPopulatesPublicCaches(t *testing.T) {
	st := store.NewMemoryStore()
	statusH := &platformstatus.Handler{Store: st, Region: "eu-west"}
	h := New(config.Load(), st, quietLogger(), Deps{StatusHandler: statusH})

	warm := LatestCacheWarmup()
	if warm == nil {
		t.Fatal("server.New did not register a cache warm-up")
	}
	if s, p := statusH.PublicCachesWarm(); s || p {
		t.Fatalf("caches should be cold before warm-up, got status=%v probes=%v", s, p)
	}

	warm.Start(context.Background(), 5*time.Second, quietLogger())
	select {
	case <-warm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("warm-up did not finish")
	}
	if s, p := statusH.PublicCachesWarm(); !s || !p {
		t.Fatalf("expected status and probes caches warm, got status=%v probes=%v", s, p)
	}

	for _, path := range []string{"/api/v1/platform/status", "/api/v1/platform/probes", "/api/v1/platform/evidence"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d: %s", path, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("X-Cache"); got != "HIT" {
			t.Fatalf("%s: expected X-Cache HIT after warm-up, got %q", path, got)
		}
	}
}

// Upgrade 39: warm-up respects context cancellation and leaves caches untouched.
func TestUpgrade39StartupWarmupRespectsCancellation(t *testing.T) {
	st := store.NewMemoryStore()
	statusH := &platformstatus.Handler{Store: st, Region: "eu-west"}
	evH := &evidence.Handler{Store: st}
	warm := newCacheWarmup(statusH, evH)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	warm.Start(ctx, 5*time.Second, quietLogger())
	select {
	case <-warm.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled warm-up should return promptly")
	}
	if s, p := statusH.PublicCachesWarm(); s || p {
		t.Fatalf("cancelled warm-up must not populate caches, got status=%v probes=%v", s, p)
	}
	if evH.PlatformEvidenceCacheWarm() {
		t.Fatal("cancelled warm-up must not populate evidence cache")
	}
	if n, err := warm.Run(ctx); err == nil || n != 0 {
		t.Fatalf("Run with cancelled ctx: expected error and 0 warmed, got n=%d err=%v", n, err)
	}
}

// Upgrade 39: Start never blocks, even when the timeout is tiny.
func TestUpgrade39StartupWarmupIsNonBlocking(t *testing.T) {
	st := store.NewMemoryStore()
	warm := newCacheWarmup(&platformstatus.Handler{Store: st}, &evidence.Handler{Store: st})
	started := time.Now()
	warm.Start(context.Background(), time.Millisecond, nil)
	if time.Since(started) > 500*time.Millisecond {
		t.Fatal("Start blocked the caller")
	}
	select {
	case <-warm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("warm-up goroutine did not finish")
	}
	n, err := newCacheWarmup(&platformstatus.Handler{Store: st}, &evidence.Handler{Store: st}).Run(context.Background())
	if err != nil || n != 3 {
		t.Fatalf("direct Run: expected 3 warmed entries, got n=%d err=%v", n, err)
	}
}
