package server

import (
	"strings"

	"github.com/eco-upgradable/control-plane/internal/identity"
)

// newSharedLoginLockout builds a login lockout guard that uses shared Redis counters when
// REDIS_URL is configured (distributed across replicas) and in-memory counters otherwise.
func newSharedLoginLockout(redisURL string) *identity.LoginLockout {
	l := identity.NewLoginLockout(identity.DefaultLoginLockoutThreshold, identity.DefaultLoginLockoutWindow)
	if strings.TrimSpace(redisURL) != "" {
		l.UseRedis(redisURL)
	}
	return l
}
