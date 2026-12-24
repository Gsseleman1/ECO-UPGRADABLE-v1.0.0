package domains

import (
	"errors"
	"net"
	"regexp"
	"strings"
)

var labelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeHostname lowercases and trims a hostname and strips a single trailing dot.
func NormalizeHostname(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	return strings.TrimSuffix(h, ".")
}

// ValidateHostname checks that h is a bare, RFC 1123 compliant, fully-qualified DNS hostname.
// Protocols, paths, ports, spaces, wildcards, IP addresses, single-label names and localhost are rejected.
func ValidateHostname(h string) error {
	if h == "" {
		return errors.New("hostname is required")
	}
	if strings.Contains(h, "://") {
		return errors.New("hostname must not include a protocol (enter e.g. app.example.com)")
	}
	if strings.ContainsAny(h, " \t\r\n/?#@:") {
		return errors.New("hostname must not include spaces, paths, ports or credentials")
	}
	if len(h) > 253 {
		return errors.New("hostname is too long (max 253 characters)")
	}
	if strings.Contains(h, "*") {
		return errors.New("wildcard hostnames are not supported")
	}
	if net.ParseIP(h) != nil {
		return errors.New("IP addresses cannot be used as custom domains")
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return errors.New("localhost cannot be used as a custom domain")
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return errors.New("hostname must be a fully-qualified domain name (e.g. app.example.com)")
	}
	for _, l := range labels {
		if !labelRe.MatchString(l) {
			return errors.New("hostname contains an invalid label: " + l)
		}
	}
	tld := labels[len(labels)-1]
	if len(tld) < 2 || strings.Trim(tld, "0123456789") == "" {
		return errors.New("hostname must end with a valid top-level domain")
	}
	return nil
}

// TXTRecordName returns the verification TXT record name for a hostname.
func TXTRecordName(hostname string) string { return "_popdeploy-verify." + hostname }
