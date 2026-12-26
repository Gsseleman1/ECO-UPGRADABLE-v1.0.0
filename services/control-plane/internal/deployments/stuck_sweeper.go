package deployments

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// StuckFailureReason is recorded on deployments/build runs abandoned by a crash or redeploy.
const StuckFailureReason = "build_timed_out_or_interrupted"

// StuckSweeper periodically fails deployments stuck in queued/building (and Git build runs stuck
// in queued/running) beyond MaxAge, e.g. after a container crash or Railway redeploy.
type StuckSweeper struct {
	Store    store.Store
	Logger   *slog.Logger
	Interval time.Duration
	MaxAge   time.Duration
	Now      func() time.Time
}

func envDurationSetting(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return fallback
}

// NewStuckSweeper builds a sweeper configured by STUCK_DEPLOYMENT_SWEEP_INTERVAL (default 1m)
// and STUCK_DEPLOYMENT_MAX_AGE (default 15m).
func NewStuckSweeper(st store.Store, logger *slog.Logger) *StuckSweeper {
	return &StuckSweeper{
		Store:    st,
		Logger:   logger,
		Interval: envDurationSetting("STUCK_DEPLOYMENT_SWEEP_INTERVAL", time.Minute),
		MaxAge:   envDurationSetting("STUCK_DEPLOYMENT_MAX_AGE", 15*time.Minute),
	}
}

func (s *StuckSweeper) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// SweepOnce fails abandoned work older than MaxAge and records an audit entry per record.
func (s *StuckSweeper) SweepOnce(ctx context.Context) (int, error) {
	ss, ok := s.Store.(store.StuckSweepStore)
	if !ok || ss == nil {
		return 0, nil
	}
	maxAge := s.MaxAge
	if maxAge <= 0 {
		maxAge = 15 * time.Minute
	}
	cutoff := s.now().Add(-maxAge)
	total := 0
	deps, err := ss.FailStuckDeployments(ctx, cutoff, StuckFailureReason)
	if err != nil {
		return 0, err
	}
	runs, berr := ss.FailStuckBuildRuns(ctx, cutoff, StuckFailureReason)
	for _, rec := range append(deps, runs...) {
		total++
		_ = s.Store.AppendAuditLog(ctx, domain.AuditLog{
			OrgID: rec.OrgID, ProjectID: rec.ProjectID,
			ActorID: "system:stuck-sweeper", ActorEmail: "system@popdeploy.dev",
			Action: rec.Kind + ".failed_stuck", ResourceType: rec.Kind, ResourceID: rec.ID,
			Summary:  rec.Kind + " " + rec.ID + " marked failed: " + StuckFailureReason,
			Metadata: map[string]any{"reason": StuckFailureReason, "max_age": maxAge.String(), "previous_status": rec.PrevState},
		})
		if s.Logger != nil {
			s.Logger.Warn("stuck_build_marked_failed", "kind", rec.Kind, "id", rec.ID, "project_id", rec.ProjectID, "reason", StuckFailureReason)
		}
	}
	return total, berr
}

// Start runs the sweeper until ctx is cancelled.
func (s *StuckSweeper) Start(ctx context.Context) {
	if s == nil || s.Store == nil {
		return
	}
	interval := s.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				if _, err := s.SweepOnce(sctx); err != nil && s.Logger != nil {
					s.Logger.Warn("stuck_sweep_failed", "error", err.Error())
				}
				cancel()
			}
		}
	}()
}
