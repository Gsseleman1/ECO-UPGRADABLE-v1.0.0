package databases

import (
	"os"
	"path/filepath"
	"strings"
)

// Upgrade 38: durable backup directory resolution.
//
// Priority: ECO_BACKUP_DIR, then BACKUP_DIR, then the durable default
// /var/lib/popdeploy/backups. If the chosen directory cannot be created or written
// (typical for local dev / CI running as an unprivileged user), fall back to ./data/backups.
const (
	DefaultDurableBackupDir = "/var/lib/popdeploy/backups"
	FallbackBackupDir       = "./data/backups"
)

// DirWritable reports whether dir can be created and written to.
func DirWritable(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".popdeploy-write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// ResolveBackupDir picks the durable backup directory (see package comment above).
func ResolveBackupDir() string {
	for _, key := range []string{"ECO_BACKUP_DIR", "BACKUP_DIR"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			if DirWritable(v) {
				return v
			}
			if DirWritable(FallbackBackupDir) {
				return FallbackBackupDir
			}
			return v
		}
	}
	if DirWritable(DefaultDurableBackupDir) {
		return DefaultDurableBackupDir
	}
	return FallbackBackupDir
}

// ResolveConfiguredBackupDir resolves an explicitly configured directory, applying the same
// writability fallback. An empty value triggers full ResolveBackupDir resolution.
func ResolveConfiguredBackupDir(configured string) string {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		return ResolveBackupDir()
	}
	if DirWritable(configured) {
		return configured
	}
	if DirWritable(FallbackBackupDir) {
		abs, err := filepath.Abs(FallbackBackupDir)
		if err == nil {
			return abs
		}
		return FallbackBackupDir
	}
	return configured
}
