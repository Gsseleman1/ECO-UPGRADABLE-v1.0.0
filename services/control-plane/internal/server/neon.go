package server

import (
	"log/slog"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/databases"
	"github.com/eco-upgradable/control-plane/internal/envvars"
)

// configureNeonDatabases enables live Neon provisioning when DATABASE_PROVISIONER_MODE=live and
// NEON_API_KEY is set. Otherwise the existing stub/local_postgres behaviour is preserved.
func configureNeonDatabases(cfg config.Config, dbH *databases.Handler, ring *envvars.KeyRing, logger *slog.Logger) {
	mode := strings.ToLower(strings.TrimSpace(cfg.DatabaseProvisionerMode))
	if mode == "" {
		mode = "stub"
	}
	opts := databases.NeonOptions{
		Mode:          mode,
		DefaultRegion: cfg.NeonDefaultRegion,
		OrgID:         cfg.NeonOrgID,
		APIKeySet:     cfg.NeonAPIKey != "",
	}
	if mode != "live" {
		dbH.ConfigureNeon(nil, ring, opts)
		return
	}
	if cfg.NeonAPIKey == "" {
		opts.FallbackNote = "DATABASE_PROVISIONER_MODE=live but NEON_API_KEY is empty; falling back to stub provisioning"
		if logger != nil {
			logger.Warn(opts.FallbackNote)
		}
		dbH.ConfigureNeon(nil, ring, opts)
		return
	}
	client := databases.NewNeonClient(cfg.NeonAPIBaseURL, cfg.NeonAPIKey, cfg.NeonOrgID)
	dbH.Provisioner = databases.NewNeonProvisioner(client)
	dbH.ConfigureNeon(client, ring, opts)
	if logger != nil {
		logger.Info("live Neon database provisioning enabled", "default_region", cfg.NeonDefaultRegion, "org_id_set", cfg.NeonOrgID != "")
	}
}
