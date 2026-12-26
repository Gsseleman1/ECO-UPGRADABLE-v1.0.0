package middleware

import (
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
)

// Upgrade 37: trusted-proxy aware client IP extraction.
//
// Forwarding headers (X-Forwarded-For, CF-Connecting-IP, X-Real-IP) are honored ONLY when the
// immediate TCP peer (RemoteAddr) is a trusted proxy. Otherwise a client could mint a fresh
// rate-limit bucket per request by sending a random X-Forwarded-For value.
//
// TRUSTED_PROXIES configures the trusted set:
//   - unset / "auto": trust loopback, RFC1918/ULA private, link-local and CGNAT (100.64.0.0/10)
//     peers, which is how Railway / Cloudflare edge sidecars reach the container.
//   - "none": never trust forwarding headers.
//   - comma-separated IPs/CIDRs (the keyword "private" expands to the auto set).
//
// When the peer is trusted, the client is the right-most X-Forwarded-For hop that is NOT itself a
// trusted proxy (the hop appended by our own edge). Client-supplied values sit to the left of it
// and are ignored.

type proxyTrust struct {
	mode  string // auto | none | list
	nets  []*net.IPNet
	specs string
}

var (
	proxyMu     sync.RWMutex
	proxyCached *proxyTrust
)

var privateProxyCIDRs = []string{
	"127.0.0.0/8", "::1/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"fc00::/7", "fe80::/10",
	"100.64.0.0/10",
}

func parseProxyTrust(spec string) *proxyTrust {
	spec = strings.TrimSpace(spec)
	pt := &proxyTrust{specs: spec}
	lower := strings.ToLower(spec)
	switch lower {
	case "", "auto", "private":
		pt.mode = "auto"
		spec = strings.Join(privateProxyCIDRs, ",")
	case "none", "off", "false", "0":
		pt.mode = "none"
		return pt
	default:
		pt.mode = "list"
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.EqualFold(part, "private") {
			for _, c := range privateProxyCIDRs {
				if _, n, err := net.ParseCIDR(c); err == nil {
					pt.nets = append(pt.nets, n)
				}
			}
			continue
		}
		if _, n, err := net.ParseCIDR(part); err == nil {
			pt.nets = append(pt.nets, n)
			continue
		}
		if ip := net.ParseIP(part); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			} else {
				ip = ip.To4()
			}
			pt.nets = append(pt.nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		}
	}
	return pt
}

func currentProxyTrust() *proxyTrust {
	spec := os.Getenv("TRUSTED_PROXIES")
	proxyMu.RLock()
	c := proxyCached
	proxyMu.RUnlock()
	if c != nil && c.specs == strings.TrimSpace(spec) {
		return c
	}
	pt := parseProxyTrust(spec)
	proxyMu.Lock()
	proxyCached = pt
	proxyMu.Unlock()
	return pt
}

// SetTrustedProxies overrides the trusted proxy set (mainly for tests). An empty string reloads
// from TRUSTED_PROXIES on next use.
func SetTrustedProxies(spec string) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	if strings.TrimSpace(spec) == "" && os.Getenv("TRUSTED_PROXIES") == "" {
		proxyCached = nil
		return
	}
	proxyCached = parseProxyTrust(spec)
}

func (pt *proxyTrust) trusted(ip net.IP) bool {
	if pt == nil || pt.mode == "none" || ip == nil {
		return false
	}
	for _, n := range pt.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func parseIPToken(tok string) net.IP {
	tok = strings.TrimSpace(tok)
	tok = strings.Trim(tok, "\"")
	if tok == "" {
		return nil
	}
	if ip := net.ParseIP(tok); ip != nil {
		return ip
	}
	if host, _, err := net.SplitHostPort(tok); err == nil {
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
			return ip
		}
	}
	return nil
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func canonicalIP(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// ResolveClientIP returns the client IP used for rate limiting and abuse controls, honoring
// forwarding headers only from trusted proxies.
func ResolveClientIP(r *http.Request) string {
	peer := remoteIP(r)
	peerIP := parseIPToken(peer)
	pt := currentProxyTrust()
	if !pt.trusted(peerIP) {
		return peer
	}
	if xff := r.Header.Get("X-Forwarded-For"); strings.TrimSpace(xff) != "" {
		hops := strings.Split(xff, ",")
		var leftmost net.IP
		for i := len(hops) - 1; i >= 0; i-- {
			ip := parseIPToken(hops[i])
			if ip == nil {
				continue
			}
			leftmost = ip
			if !pt.trusted(ip) {
				return canonicalIP(ip)
			}
		}
		if leftmost != nil {
			return canonicalIP(leftmost)
		}
	}
	for _, h := range []string{"CF-Connecting-IP", "True-Client-IP", "X-Real-IP"} {
		if ip := parseIPToken(r.Header.Get(h)); ip != nil {
			return canonicalIP(ip)
		}
	}
	return peer
}
