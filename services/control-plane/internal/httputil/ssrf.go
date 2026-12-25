package httputil

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrPrivateHostBlocked is returned when a URL or host resolves to a private, loopback, link-local, or cloud metadata IP.
	ErrPrivateHostBlocked = errors.New("target host resolves to a private, loopback, or reserved network address")
)

var reservedCIDRs []*net.IPNet

func init() {
	cidrs := []string{
		"0.0.0.0/8",       // RFC 1122 "this network"
		"10.0.0.0/8",      // RFC 1918 private
		"100.64.0.0/10",   // RFC 6598 CGNAT
		"127.0.0.0/8",     // IPv4 loopback
		"169.254.0.0/16",  // IPv4 link-local / cloud metadata (AWS/GCP/Azure)
		"172.16.0.0/12",   // RFC 1918 private
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // TEST-NET-1
		"192.168.0.0/16",  // RFC 1918 private
		"198.18.0.0/15",   // Benchmarking
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"224.0.0.0/4",     // Multicast
		"240.0.0.0/4",     // Reserved / broadcast
		"::/128",          // IPv6 unspecified
		"::1/128",         // IPv6 loopback
		"100::/64",        // Discard-only
		"2001:db8::/32",   // Documentation
		"fc00::/7",        // IPv6 unique local
		"fe80::/10",       // IPv6 link-local
		"ff00::/8",        // IPv6 multicast
	}
	for _, c := range cidrs {
		_, ipnet, err := net.ParseCIDR(c)
		if err == nil {
			reservedCIDRs = append(reservedCIDRs, ipnet)
		}
	}
}

// IsPrivateOrReservedIP reports whether ip is loopback, private (RFC1918/ULA),
// link-local / cloud metadata (169.254.0.0/16, fe80::/10), CGNAT, multicast, or unspecified.
func IsPrivateOrReservedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, cidr := range reservedCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// ValidatePublicHost rejects loopback, link-local, RFC1918, CGNAT, cloud metadata hostnames,
// and any host that resolves to a private/reserved IP address unless allowPrivate is true.
func ValidatePublicHost(ctx context.Context, host string, allowPrivate bool) error {
	h := strings.TrimSpace(host)
	if h == "" {
		return errors.New("host is required")
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	h = strings.Trim(strings.ToLower(strings.TrimSpace(h)), "[]")
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return errors.New("host is required")
	}
	if allowPrivate {
		return nil
	}

	if h == "localhost" ||
		strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".internal") ||
		h == "metadata" ||
		h == "metadata.google.internal" ||
		h == "instance-data" {
		return fmt.Errorf("%w: %s", ErrPrivateHostBlocked, h)
	}

	if ip := net.ParseIP(h); ip != nil {
		if IsPrivateOrReservedIP(ip) {
			return fmt.Errorf("%w", ErrPrivateHostBlocked)
		}
		return nil
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, h)
	if err == nil {
		for _, addr := range addrs {
			if IsPrivateOrReservedIP(addr.IP) {
				return fmt.Errorf("%w", ErrPrivateHostBlocked)
			}
		}
	}
	return nil
}

// ValidatePublicURL verifies rawURL is a valid http(s) URL pointing to a public host.
func ValidatePublicURL(ctx context.Context, rawURL string, allowPrivate bool) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return errors.New("URL is required")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("invalid URL syntax")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("URL must use http or https scheme")
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("URL must include a hostname")
	}
	if u.User != nil {
		return errors.New("URL must not contain embedded credentials")
	}
	return ValidatePublicHost(ctx, u.Hostname(), allowPrivate)
}

// ValidatePublicPostgresURL verifies rawURL is a valid postgres(ql):// URL whose host is public unless allowPrivate is true.
func ValidatePublicPostgresURL(ctx context.Context, rawURL string, allowPrivate bool) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("invalid postgres connection URL syntax")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "postgres" && scheme != "postgresql" {
		return errors.New("connection URL must start with postgres:// or postgresql://")
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("connection URL must include a host")
	}
	return ValidatePublicHost(ctx, u.Hostname(), allowPrivate)
}

// NewSafeTransport returns an *http.Transport that validates resolved IPs at dial time
// to prevent SSRF and DNS-rebinding attacks against internal networks or cloud metadata endpoints.
func NewSafeTransport(allowPrivate bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy:                 nil, // never honor untrusted ambient proxies for user-supplied URLs
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivate {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("invalid dial address: %w", err)
			}
			if err := ValidatePublicHost(ctx, host, false); err != nil {
				return nil, err
			}
			if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
				if IsPrivateOrReservedIP(ip) {
					return nil, ErrPrivateHostBlocked
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(addrs) == 0 {
				return nil, errors.New("no IP addresses found for host")
			}
			for _, a := range addrs {
				if IsPrivateOrReservedIP(a.IP) {
					return nil, ErrPrivateHostBlocked
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(addrs[0].IP.String(), port))
		},
	}
}

// NewSafeHTTPClient returns an *http.Client hardened against SSRF and unsafe redirects.
func NewSafeHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: NewSafeTransport(allowPrivate),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if err := ValidatePublicURL(req.Context(), req.URL.String(), allowPrivate); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}
