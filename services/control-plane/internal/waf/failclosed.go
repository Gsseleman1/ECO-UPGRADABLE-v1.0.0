package waf

import (
	"net/http"
	"os"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/httputil"
)

// Upgrade 38: fail-closed WAF mode.
//
// WAF_FAIL_CLOSED=true|false overrides the default. Default: true in production
// (config.IsProductionEnv), false in dev/test. When enabled and WAF policy/rules cannot be
// loaded from the store, public evaluation and the edge manifest respond
// 503 waf_rules_unavailable instead of letting traffic bypass WAF rules.
func FailClosed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WAF_FAIL_CLOSED"))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return config.IsProductionEnv("")
}

func writeRulesUnavailable(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "5")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-PopDeploy-WAF-Action", "fail_closed")
	httputil.WriteError(w, r, http.StatusServiceUnavailable, "waf_rules_unavailable", "WAF rules could not be loaded; request blocked (fail closed)", nil)
}

// publicWAFRequest reports whether the request targets the public edge/SDK WAF endpoints.
func publicWAFRequest(r *http.Request) bool {
	return r != nil && strings.HasPrefix(r.URL.Path, "/api/v1/waf/")
}
