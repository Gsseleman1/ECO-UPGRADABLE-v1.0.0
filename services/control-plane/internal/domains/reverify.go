package domains

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Upgrade 38: background custom-domain DNS re-verification.
//
// Periodically re-checks pending and verified custom domains' TXT/CNAME records:
//   - pending domains are auto-verified once DNS propagates;
//   - verified domains that lost their DNS records are flagged with dns_drift in last_error
//     (kept verified so routing is not torn down automatically; operators are alerted via audit log).

// AllCustomDomainLister is optionally implemented by stores that can enumerate every custom domain.
type AllCustomDomainLister interface {
	ListAllCustomDomains(ctx context.Context) ([]domain.CustomDomain, error)
}

// DNSDriftPrefix marks last_error values recorded when a verified domain lost its DNS records.
const DNSDriftPrefix = "dns_drift: "

// ReverifyWorker periodically re-verifies custom domains.
type ReverifyWorker struct {
	Handler  *Handler
	Interval time.Duration
	Logger   *slog.Logger
	// DriftThreshold is the number of consecutive failed checks before a verified domain is flagged.
	DriftThreshold int
	failures       map[string]int
}

func domainReverifyInterval() (time.Duration, bool) {
	v := strings.TrimSpace(os.Getenv("DOMAIN_REVERIFY_INTERVAL"))
	if v == "" {
		return 15 * time.Minute, true
	}
	if v == "0" || strings.EqualFold(v, "off") || strings.EqualFold(v, "false") {
		return 0, false
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d, true
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Minute, true
	}
	return 15 * time.Minute, true
}

// NewReverifyWorker builds a worker configured by DOMAIN_REVERIFY_INTERVAL (default 15m, "off" disables).
func NewReverifyWorker(h *Handler, logger *slog.Logger) *ReverifyWorker {
	iv, _ := domainReverifyInterval()
	return &ReverifyWorker{Handler: h, Interval: iv, Logger: logger, DriftThreshold: 2, failures: map[string]int{}}
}

// Start launches the worker until ctx is cancelled. No-op when DOMAIN_REVERIFY_INTERVAL disables it.
func (w *ReverifyWorker) Start(ctx context.Context) {
	if w == nil || w.Handler == nil {
		return
	}
	if _, enabled := domainReverifyInterval(); !enabled {
		if w.Logger != nil {
			w.Logger.Info("domain_reverify_disabled")
		}
		return
	}
	if w.Interval <= 0 {
		w.Interval = 15 * time.Minute
	}
	go func() {
		t := time.NewTicker(w.Interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := w.RunOnce(ctx); err != nil && w.Logger != nil && ctx.Err() == nil {
					w.Logger.Warn("domain_reverify_failed", "error", err.Error())
				}
			}
		}
	}()
}

type dnsObservation struct {
	txtMatched   bool
	cnameMatched bool
	lookupFailed bool
	problems     []string
}

func (h *Handler) observeDNS(ctx context.Context, d domain.CustomDomain) dnsObservation {
	obs := dnsObservation{}
	txts, err := h.Resolver.LookupTXT(ctx, TXTRecordName(d.Hostname))
	if err != nil && !isDNSNotFound(err) {
		obs.lookupFailed = true
	}
	for _, t := range txts {
		if strings.TrimSpace(t) == d.VerificationToken {
			obs.txtMatched = true
		}
	}
	cn, err := h.Resolver.LookupCNAME(ctx, d.Hostname)
	if err != nil && !isDNSNotFound(err) {
		obs.lookupFailed = true
	}
	observedCNAME := normalizeDNSName(cn)
	target := normalizeDNSName(d.CNAMETarget)
	if observedCNAME != "" && observedCNAME != normalizeDNSName(d.Hostname) && observedCNAME == target {
		obs.cnameMatched = true
	}
	if !obs.cnameMatched && obs.txtMatched {
		if hr, ok := h.Resolver.(hostResolver); ok {
			a, errA := hr.LookupHost(ctx, d.Hostname)
			b, errB := hr.LookupHost(ctx, target)
			if errA == nil && errB == nil && overlaps(a, b) && (observedCNAME == "" || observedCNAME == normalizeDNSName(d.Hostname)) {
				obs.cnameMatched = true
			}
		}
	}
	if !obs.txtMatched {
		obs.problems = append(obs.problems, "TXT record "+TXTRecordName(d.Hostname)+" not found")
	}
	if !obs.cnameMatched {
		obs.problems = append(obs.problems, "CNAME "+d.Hostname+" -> "+d.CNAMETarget+" not found")
	}
	return obs
}

// ReverifyStats summarizes one re-verification pass.
type ReverifyStats struct {
	Checked      int `json:"checked"`
	AutoVerified int `json:"auto_verified"`
	DriftFlagged int `json:"drift_flagged"`
}

// RunOnce re-checks every custom domain once.
func (w *ReverifyWorker) RunOnce(ctx context.Context) (ReverifyStats, error) {
	var stats ReverifyStats
	h := w.Handler
	lister, ok := h.Store.(AllCustomDomainLister)
	if !ok {
		return stats, nil
	}
	if w.failures == nil {
		w.failures = map[string]int{}
	}
	all, err := lister.ListAllCustomDomains(ctx)
	if err != nil {
		return stats, err
	}
	threshold := w.DriftThreshold
	if threshold <= 0 {
		threshold = 2
	}
	for _, d := range all {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		lctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		obs := h.observeDNS(lctx, d)
		cancel()
		stats.Checked++
		now := time.Now().UTC()
		d.LastCheckedAt = &now
		verifiedNow := obs.txtMatched && obs.cnameMatched
		switch {
		case verifiedNow:
			delete(w.failures, d.ID)
			if !d.DNSVerified {
				d.DNSVerified = true
				if h.Mode() != "live" {
					d.SSLStatus = "active"
				}
				stats.AutoVerified++
				_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
					ProjectID: d.ProjectID, Action: "domain.auto_verified", ResourceType: "custom_domain", ResourceID: d.ID,
					Summary: "background re-verification: DNS records found for " + d.Hostname,
				})
			}
			d.LastError = ""
		case obs.lookupFailed:
			// Transient resolver errors never change verification state.
		case d.DNSVerified:
			w.failures[d.ID]++
			if w.failures[d.ID] >= threshold {
				msg := DNSDriftPrefix + strings.Join(obs.problems, "; ")
				if d.LastError != msg {
					stats.DriftFlagged++
					_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
						ProjectID: d.ProjectID, Action: "domain.dns_drift", ResourceType: "custom_domain", ResourceID: d.ID,
						Summary: "background re-verification: verified domain " + d.Hostname + " lost its DNS records",
					})
				}
				d.LastError = msg
			}
		default:
			d.LastError = strings.Join(obs.problems, "; ")
		}
		if _, err := h.Store.UpdateCustomDomain(ctx, d); err != nil && !errors.Is(err, store.ErrNotFound) && w.Logger != nil {
			w.Logger.Warn("domain_reverify_update_failed", "domain_id", d.ID, "error", err.Error())
		}
	}
	return stats, nil
}

var (
	domainHandlersMu sync.Mutex
	domainHandlers   []*Handler
)

func registerDomainHandler(h *Handler) {
	domainHandlersMu.Lock()
	domainHandlers = append(domainHandlers, h)
	domainHandlersMu.Unlock()
}

// StartBackgroundReverification starts a re-verification worker for every domain handler created in
// this process (including the one built inside server.New). Workers stop when ctx is cancelled.
func StartBackgroundReverification(ctx context.Context, logger *slog.Logger) int {
	domainHandlersMu.Lock()
	hs := append([]*Handler(nil), domainHandlers...)
	domainHandlersMu.Unlock()
	for _, h := range hs {
		NewReverifyWorker(h, logger).Start(ctx)
	}
	return len(hs)
}
