package domains

import (
	"context"
	"errors"
	"net"
	"strings"
)

// DNSResolver abstracts DNS lookups so verification can be tested with a mock resolver.
type DNSResolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
}

// hostResolver is optionally implemented by resolvers that can compare addresses of
// flattened CNAMEs. NetResolver implements it via net.DefaultResolver.
type hostResolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
}

func (NetResolver) LookupHost(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

// NetResolver uses the system resolver (net.DefaultResolver).
type NetResolver struct{}

func (NetResolver) LookupTXT(ctx context.Context, name string) ([]string, error) {
	return net.DefaultResolver.LookupTXT(ctx, name)
}

func (NetResolver) LookupCNAME(ctx context.Context, host string) (string, error) {
	return net.DefaultResolver.LookupCNAME(ctx, host)
}

func normalizeDNSName(v string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), ".")
}

// isDNSNotFound reports NXDOMAIN / no records, which is a normal "not verified yet" outcome.
func isDNSNotFound(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsNotFound
}
