package domains

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Options configures custom domain behaviour.
type Options struct {
	Mode             string // stub | live
	AppDomain        string // POPDEPLOY_APP_DOMAIN (normalized)
	WorkersSubdomain string // CLOUDFLARE_WORKERS_SUBDOMAIN (normalized)
	ZoneID           string
	APIToken         string
	APIBase          string // optional override (tests)
}

// Handler serves project custom domain endpoints.
type Handler struct {
	Store    store.Store
	Resolver DNSResolver
	Provider HostnameProvider // nil => stub behaviour
	Logger   *slog.Logger
	opts     Options
	// Upgrade 1: optional per-plan quota guardrails (nil = disabled)
	Quotas *billing.QuotaGuard
}

// NewHandler builds a Handler. Live Cloudflare Custom Hostnames are only used when
// CUSTOM_DOMAIN_MODE=live and both CLOUDFLARE_ZONE_ID and CLOUDFLARE_API_TOKEN are set;
// otherwise the handler falls back to stub behaviour.
func NewHandler(st store.Store, opts Options, logger *slog.Logger) *Handler {
	opts.Mode = strings.ToLower(strings.TrimSpace(opts.Mode))
	opts.AppDomain = normalizeAppDomain(opts.AppDomain)
	opts.WorkersSubdomain = strings.TrimSuffix(strings.TrimPrefix(normalizeDNSName(opts.WorkersSubdomain), "https://"), ".workers.dev")
	if opts.Mode != "live" {
		opts.Mode = "stub"
	}
	h := &Handler{Store: st, Resolver: NetResolver{}, Logger: logger, opts: opts}
	if opts.Mode == "live" {
		if opts.ZoneID != "" && opts.APIToken != "" {
			c := NewCloudflareHostnamesClient(opts.ZoneID, opts.APIToken)
			if opts.APIBase != "" {
				c.APIBase = opts.APIBase
			}
			h.Provider = c
		} else if logger != nil {
			logger.Warn("CUSTOM_DOMAIN_MODE=live but CLOUDFLARE_ZONE_ID or CLOUDFLARE_API_TOKEN is unset; custom domains fall back to stub SSL handling")
		}
	}
	return h
}

// SetResolver overrides the DNS resolver (tests).
func (h *Handler) SetResolver(r DNSResolver) {
	if r != nil {
		h.Resolver = r
	}
}

// SetProvider overrides the Cloudflare custom hostname provider (tests).
func (h *Handler) SetProvider(p HostnameProvider) { h.Provider = p }

// Mode returns the effective mode: "live" only when a Cloudflare provider is active.
func (h *Handler) Mode() string {
	if h.opts.Mode == "live" && h.Provider != nil {
		return "live"
	}
	return "stub"
}

// DNSRecord describes one DNS record the customer must create.
type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DomainView is a custom domain plus the DNS records required to verify and route it.
type DomainView struct {
	domain.CustomDomain
	TXTRecord   DNSRecord `json:"txt_record"`
	CNAMERecord DNSRecord `json:"cname_record"`
}

func view(d domain.CustomDomain) DomainView {
	return DomainView{
		CustomDomain: d,
		TXTRecord:    DNSRecord{Type: "TXT", Name: TXTRecordName(d.Hostname), Value: d.VerificationToken},
		CNAMERecord:  DNSRecord{Type: "CNAME", Name: d.Hostname, Value: d.CNAMETarget},
	}
}

func scriptSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "app"
	}
	return out
}

func hostOf(raw string) string {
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
	return normalizeDNSName(u.Hostname())
}

// cnameTarget picks the CNAME target for a new domain:
//  1. POPDEPLOY_APP_DOMAIN set  -> edge.<app domain>
//  2. CLOUDFLARE_WORKERS_SUBDOMAIN set -> <project worker>.<subdomain>.workers.dev
//  3. edge.popdeploy.dev
//
// The project worker name is taken from the host of the latest ready production deployment
// (which already reflects CLOUDFLARE_WORKERS_SUBDOMAIN), falling back to the project slug.
func (h *Handler) cnameTarget(ctx context.Context, project domain.Project, targetType string) string {
	if h.opts.AppDomain != "" {
		return "edge." + h.opts.AppDomain
	}
	if h.opts.WorkersSubdomain != "" {
		name := scriptSlug(project.Slug)
		if targetType != "console" {
			if w := h.latestWorkerHost(ctx, project.ID); w != "" {
				if label, sub, ok := strings.Cut(w, "."); ok && label != "" && strings.HasSuffix(sub, ".workers.dev") {
					name = label
				}
			}
		}
		return name + "." + h.opts.WorkersSubdomain + ".workers.dev"
	}
	return "edge.popdeploy.dev"
}

func (h *Handler) latestWorkerHost(ctx context.Context, projectID string) string {
	deps, err := h.Store.ListDeployments(ctx, projectID)
	if err != nil {
		return ""
	}
	var best *domain.Deployment
	for i := range deps {
		d := &deps[i]
		if d.IsPreview || d.ArchivedAt != nil || d.Environment != "production" || d.Status != "ready" {
			continue
		}
		if !strings.HasSuffix(hostOf(d.PreviewURL), ".workers.dev") {
			continue
		}
		if best == nil || d.CreatedAt.After(best.CreatedAt) {
			best = d
		}
	}
	if best == nil {
		return ""
	}
	return hostOf(best.PreviewURL)
}

func normalizeAppDomain(v string) string {
	v = normalizeDNSName(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	if i := strings.IndexAny(v, "/?#"); i >= 0 {
		v = v[:i]
	}
	return strings.Trim(v, ".")
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "popdeploy-verify=" + hex.EncodeToString(b)
}

func (h *Handler) project(w http.ResponseWriter, r *http.Request) (domain.Project, bool) {
	p, err := h.Store.GetProject(r.Context(), r.PathValue("projectId"))
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
		return domain.Project{}, false
	}
	return p, true
}

func (h *Handler) audit(r *http.Request, project domain.Project, action string, d domain.CustomDomain, meta map[string]any) {
	actor, _ := identity.CurrentUser(r.Context())
	if meta == nil {
		meta = map[string]any{}
	}
	meta["hostname"] = d.Hostname
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: action, ResourceType: "custom_domain", ResourceID: d.ID, Metadata: meta,
	})
}

// List handles GET /api/v1/projects/{projectId}/domains.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	list, err := h.Store.ListCustomDomains(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not list custom domains", nil)
		return
	}
	views := make([]DomainView, 0, len(list))
	for _, d := range list {
		views = append(views, view(d))
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"domains": views, "custom_domain_mode": h.Mode(), "app_domain": h.opts.AppDomain,
		"default_cname_target": h.cnameTarget(r.Context(), project, "worker"),
	})
}

// Create handles POST /api/v1/projects/{projectId}/domains.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	var req struct {
		Hostname   string `json:"hostname"`
		TargetType string `json:"target_type"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	host := NormalizeHostname(req.Hostname)
	if err := ValidateHostname(host); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_hostname", err.Error(), nil)
		return
	}
	target := strings.ToLower(strings.TrimSpace(req.TargetType))
	if target == "" {
		target = "worker"
	}
	if target != "worker" && target != "console" && target != "r2" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target_type", "target_type must be one of worker, console, r2", nil)
		return
	}
	if _, err := h.Store.FindCustomDomainByHostname(r.Context(), host); err == nil {
		httputil.WriteError(w, r, http.StatusConflict, "domain_exists", "hostname "+host+" is already registered", nil)
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not check hostname uniqueness", nil)
		return
	}

	if !h.Quotas.CheckProject(w, r, project, billing.ResourceCustomDomains) {
		return
	}
	d := domain.CustomDomain{
		ProjectID: project.ID, Hostname: host, TargetType: target, VerificationToken: newToken(),
		CNAMETarget: h.cnameTarget(r.Context(), project, target), SSLStatus: "pending",
	}
	if h.Mode() == "live" {
		ch, err := h.Provider.Create(r.Context(), host)
		if err != nil {
			if c, ok := h.Provider.(interface {
				FindByHostname(context.Context, string) (CustomHostname, error)
			}); ok {
				if found, ferr := c.FindByHostname(r.Context(), host); ferr == nil {
					ch, err = found, nil
				}
			}
		}
		if err != nil {
			if h.Logger != nil {
				h.Logger.Warn("cloudflare custom hostname create failed", "hostname", host, "error", err.Error())
			}
			httputil.WriteError(w, r, http.StatusBadGateway, "cloudflare_custom_hostname_failed", err.Error(), nil)
			return
		}
		d.CloudflareHostnameID = ch.ID
		d.SSLStatus = MapSSLStatus(ch.SSLStatus)
	}
	created, err := h.Store.CreateCustomDomain(r.Context(), d)
	if err != nil {
		if d.CloudflareHostnameID != "" {
			_ = h.Provider.Delete(r.Context(), d.CloudflareHostnameID)
		}
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "domain_exists", "hostname "+host+" is already registered", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not save custom domain", nil)
		return
	}
	h.audit(r, project, "domain.created", created, map[string]any{"target_type": target, "cname_target": created.CNAMETarget})
	v := view(created)
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"domain": v, "txt_record": v.TXTRecord, "cname_record": v.CNAMERecord, "custom_domain_mode": h.Mode(),
	})
}

// VerifyResult is returned by the verify endpoint.
type VerifyResult struct {
	Domain        DomainView `json:"domain"`
	Verified      bool       `json:"verified"`
	TXTMatched    bool       `json:"txt_matched"`
	CNAMEMatched  bool       `json:"cname_matched"`
	ObservedTXT   []string   `json:"observed_txt"`
	ObservedCNAME string     `json:"observed_cname"`
	SSLStatus     string     `json:"ssl_status"`
	Message       string     `json:"message"`
	TXTRecord     DNSRecord  `json:"txt_record"`
	CNAMERecord   DNSRecord  `json:"cname_record"`
}

func (h *Handler) load(w http.ResponseWriter, r *http.Request, projectID string) (domain.CustomDomain, bool) {
	d, err := h.Store.GetCustomDomain(r.Context(), projectID, r.PathValue("domainId"))
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "domain_not_found", "custom domain not found", nil)
		return domain.CustomDomain{}, false
	}
	return d, true
}

// Verify handles POST /api/v1/projects/{projectId}/domains/{domainId}/verify.
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	d, ok := h.load(w, r, project.ID)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	observedTXT := []string{}
	txtMatched := false
	var lookupErrs []string
	txts, err := h.Resolver.LookupTXT(ctx, TXTRecordName(d.Hostname))
	if err != nil && !isDNSNotFound(err) {
		lookupErrs = append(lookupErrs, "TXT lookup failed: "+err.Error())
	}
	for _, t := range txts {
		t = strings.TrimSpace(t)
		observedTXT = append(observedTXT, t)
		if t == d.VerificationToken {
			txtMatched = true
		}
	}

	observedCNAME := ""
	cnameMatched := false
	cn, err := h.Resolver.LookupCNAME(ctx, d.Hostname)
	if err != nil && !isDNSNotFound(err) {
		lookupErrs = append(lookupErrs, "CNAME lookup failed: "+err.Error())
	}
	observedCNAME = normalizeDNSName(cn)
	target := normalizeDNSName(d.CNAMETarget)
	// net.LookupCNAME returns the host itself when no CNAME exists.
	if observedCNAME != "" && observedCNAME != normalizeDNSName(d.Hostname) && observedCNAME == target {
		cnameMatched = true
	}
	// Flattened / proxied records (Cloudflare CNAME flattening, ALIAS) hide the CNAME; accept a TXT match
	// plus identical resolved addresses as equivalent routing proof.
	flattened := false
	if !cnameMatched && txtMatched {
		var a, b []string
		errA, errB := errors.New("unsupported"), errors.New("unsupported")
		if hr, ok := h.Resolver.(hostResolver); ok {
			a, errA = hr.LookupHost(ctx, d.Hostname)
			b, errB = hr.LookupHost(ctx, target)
		}
		if errA == nil && errB == nil && overlaps(a, b) && (observedCNAME == "" || observedCNAME == normalizeDNSName(d.Hostname)) {
			cnameMatched, flattened = true, true
		}
	}

	now := time.Now().UTC()
	d.LastCheckedAt = &now
	verified := txtMatched && cnameMatched
	switch {
	case verified:
		d.DNSVerified = true
	case d.DNSVerified:
		// Keep a previously verified domain verified, but report the current observation.
	}
	problems := []string{}
	if !txtMatched {
		problems = append(problems, "TXT record "+TXTRecordName(d.Hostname)+" with value "+d.VerificationToken+" not found")
	}
	if !cnameMatched {
		problems = append(problems, "CNAME "+d.Hostname+" -> "+d.CNAMETarget+" not found")
	}
	problems = append(problems, lookupErrs...)

	if d.DNSVerified && h.Mode() == "live" {
		if d.CloudflareHostnameID == "" {
			if ch, err := h.Provider.Create(ctx, d.Hostname); err == nil {
				d.CloudflareHostnameID = ch.ID
				d.SSLStatus = MapSSLStatus(ch.SSLStatus)
			} else {
				problems = append(problems, "Cloudflare custom hostname: "+err.Error())
			}
		} else if ch, err := h.Provider.Get(ctx, d.CloudflareHostnameID); err == nil {
			d.SSLStatus = MapSSLStatus(ch.SSLStatus)
			if d.SSLStatus == "failed" && ch.SSLMessage != "" {
				problems = append(problems, "Cloudflare SSL: "+ch.SSLMessage)
			}
		} else {
			problems = append(problems, "Cloudflare custom hostname status: "+err.Error())
		}
	} else if d.DNSVerified {
		d.SSLStatus = "active"
	}
	if verified {
		d.LastError = ""
		if len(problems) > 0 {
			d.LastError = strings.Join(problems, "; ")
		}
	} else {
		d.LastError = strings.Join(problems, "; ")
	}
	updated, err := h.Store.UpdateCustomDomain(r.Context(), d)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not update custom domain", nil)
		return
	}
	msg := "DNS verified"
	if !verified {
		msg = "DNS not verified yet; DNS changes can take a few minutes to propagate"
	} else if flattened {
		msg = "DNS verified (CNAME flattened by DNS provider; resolved addresses match)"
	}
	h.audit(r, project, "domain.verified", updated, map[string]any{"verified": verified, "txt_matched": txtMatched, "cname_matched": cnameMatched, "ssl_status": updated.SSLStatus})
	v := view(updated)
	httputil.WriteJSON(w, http.StatusOK, VerifyResult{
		Domain: v, Verified: verified, TXTMatched: txtMatched, CNAMEMatched: cnameMatched,
		ObservedTXT: observedTXT, ObservedCNAME: observedCNAME, SSLStatus: updated.SSLStatus, Message: msg,
		TXTRecord: v.TXTRecord, CNAMERecord: v.CNAMERecord,
	})
}

func overlaps(a, b []string) bool {
	set := map[string]bool{}
	for _, x := range b {
		set[x] = true
	}
	for _, x := range a {
		if set[x] {
			return true
		}
	}
	return false
}

// Delete handles DELETE /api/v1/projects/{projectId}/domains/{domainId}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	d, ok := h.load(w, r, project.ID)
	if !ok {
		return
	}
	if d.CloudflareHostnameID != "" && h.Provider != nil {
		if err := h.Provider.Delete(r.Context(), d.CloudflareHostnameID); err != nil {
			httputil.WriteError(w, r, http.StatusBadGateway, "cloudflare_custom_hostname_failed", "could not delete Cloudflare custom hostname: "+err.Error(), nil)
			return
		}
	}
	if err := h.Store.DeleteCustomDomain(r.Context(), project.ID, d.ID); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not delete custom domain", nil)
		return
	}
	h.audit(r, project, "domain.deleted", d, nil)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": d.ID, "hostname": d.Hostname})
}
