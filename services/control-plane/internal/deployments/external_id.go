package deployments

import "github.com/eco-upgradable/control-plane/internal/domain"

// ManifestKeyExternalID is the manifest_json key that stores the Cloudflare deployment /
// worker version identifier returned by the deploy adapter.
const ManifestKeyExternalID = "cloudflare_external_id"

// ManifestKeyScriptName stores the Cloudflare Worker script / Pages project name.
const ManifestKeyScriptName = "cloudflare_script_name"

// RecordExternalDeployment stamps the Cloudflare external ID (and script name) onto a deployment
// so that a later rollback can route traffic back to the correct artifact.
func RecordExternalDeployment(dep *domain.Deployment, externalID, scriptName string) {
	if dep == nil || externalID == "" {
		return
	}
	m := make(map[string]any, len(dep.ManifestJSON)+2)
	for k, v := range dep.ManifestJSON {
		m[k] = v
	}
	m[ManifestKeyExternalID] = externalID
	if scriptName != "" {
		m[ManifestKeyScriptName] = scriptName
	}
	dep.ManifestJSON = m
}

// ExternalDeploymentID returns the stored Cloudflare external ID for a deployment ("" if unknown).
func ExternalDeploymentID(dep domain.Deployment) string {
	if dep.ManifestJSON == nil {
		return ""
	}
	if v, ok := dep.ManifestJSON[ManifestKeyExternalID].(string); ok {
		return v
	}
	return ""
}
