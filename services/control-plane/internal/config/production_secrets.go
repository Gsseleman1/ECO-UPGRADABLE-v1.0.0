package config

import (
	"fmt"
	"os"
	"strings"
)

// knownDevSecrets are development defaults that must never be used in production.
var knownDevSecrets = map[string]bool{
	"eco-dev-hmac-secret-change-in-production":            true,
	"popdeploy-baas-dev-secret":                           true,
	"popdeploy-signed-r2-default-dev-secret":              true,
	"eco-upgradable-local-dev-placeholder-encryption-key": true,
	"whsec_eco_dev_payment_placeholder":                   true,
	"changeme":                                            true,
	"secret":                                              true,
	"dev-secret":                                          true,
}

const minProductionSecretLen = 32

// IsProductionEnv reports whether any supported environment flag selects production.
func IsProductionEnv(cfgEnv string) bool {
	vals := []string{cfgEnv, os.Getenv("ENVIRONMENT"), os.Getenv("APP_ENV"), os.Getenv("ECO_ENV"), os.Getenv("ENV"), os.Getenv("GO_ENV")}
	for _, v := range vals {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "production" || v == "prod" {
			return true
		}
	}
	return false
}

func checkSecret(name, value string, problems *[]string) {
	v := strings.TrimSpace(value)
	switch {
	case v == "":
		*problems = append(*problems, name+" is empty")
	case knownDevSecrets[strings.ToLower(v)] || strings.Contains(strings.ToLower(v), "change-in-production") || strings.Contains(strings.ToLower(v), "placeholder"):
		*problems = append(*problems, name+" is set to a known development default")
	case len(v) < minProductionSecretLen:
		*problems = append(*problems, fmt.Sprintf("%s is too short (%d chars, minimum %d)", name, len(v), minProductionSecretLen))
	}
}

// ValidateProductionSecrets fails fast in production when critical secrets are missing,
// too short, or equal to development defaults. Outside production it is a no-op.
func (c Config) ValidateProductionSecrets() error {
	if !IsProductionEnv(c.Env) {
		return nil
	}
	var problems []string
	checkSecret("JWT_SECRET", c.JWTSecret, &problems)
	enc := strings.TrimSpace(c.EncryptionKeys)
	if enc == "" {
		enc = strings.TrimSpace(c.EncryptionKey)
	}
	if enc == "" {
		problems = append(problems, "ECO_ENCRYPTION_KEY (or ECO_ENCRYPTION_KEYS) is empty")
	} else {
		// ECO_ENCRYPTION_KEYS may be "v1:key,v2:key"; validate each key component.
		for _, part := range strings.Split(enc, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if i := strings.Index(part, ":"); i > 0 && i < 32 {
				part = part[i+1:]
			}
			checkSecret("ECO_ENCRYPTION_KEY", part, &problems)
		}
	}
	// Storage signed URLs and BaaS end-user JWTs are signed with JWT_SECRET; an optional
	// dedicated storage signing secret must also be strong when provided.
	if s := strings.TrimSpace(os.Getenv("STORAGE_SIGNING_SECRET")); s != "" {
		checkSecret("STORAGE_SIGNING_SECRET", s, &problems)
	}
	if s := strings.TrimSpace(os.Getenv("ECO_STORAGE_SIGNING_SECRET")); s != "" {
		checkSecret("ECO_STORAGE_SIGNING_SECRET", s, &problems)
	}
	if len(problems) > 0 {
		return fmt.Errorf("refusing to start in production with insecure secrets: %s", strings.Join(problems, "; "))
	}
	return nil
}
