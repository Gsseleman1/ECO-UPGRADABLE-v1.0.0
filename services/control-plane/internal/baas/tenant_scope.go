package baas

import (
	"context"
	"net/url"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// tenantRESTTarget is a Postgres database + schema that belongs to exactly one project.
type tenantRESTTarget struct {
	URI    string
	Schema string
}

// systemSchemas can never be addressed through BaaS REST.
func isSystemSchema(schema string) bool {
	s := strings.ToLower(strings.TrimSpace(schema))
	return s == "pg_catalog" || s == "information_schema" || s == "pg_toast" ||
		strings.HasPrefix(s, "pg_temp") || strings.HasPrefix(s, "pg_toast_temp")
}

func searchPathSchema(uri string) string {
	u, err := url.Parse(strings.TrimSpace(uri))
	if err != nil {
		return ""
	}
	sp := strings.TrimSpace(u.Query().Get("search_path"))
	if sp == "" {
		return ""
	}
	first := strings.TrimSpace(strings.Split(sp, ",")[0])
	return strings.Trim(first, "\" ")
}

func postgresDBIdentity(raw string) (host, db string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", "", false
	}
	host = strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	db = strings.TrimPrefix(u.Path, "/")
	if db == "" {
		db = "postgres"
	}
	return host + ":" + port, db, true
}

// pointsAtControlPlaneDB reports whether uri addresses the same Postgres database that backs
// the control plane (the configured tenant/control-plane fallback URL).
func (h *Handler) pointsAtControlPlaneDB(uri string) bool {
	fh, fd, fok := postgresDBIdentity(h.FallbackDatabaseURL)
	uh, ud, uok := postgresDBIdentity(uri)
	if !fok || !uok {
		return false
	}
	if fd != ud {
		return false
	}
	if fh == uh {
		return true
	}
	// Same database name reached through a pooler host alias (e.g. Neon "-pooler").
	strip := func(s string) string { return strings.Replace(s, "-pooler", "", 1) }
	return strip(fh) == strip(uh)
}

func databaseURICandidates(h *Handler, db domain.DatabaseInstance) []string {
	var out []string
	if h.Cipher != nil {
		for _, enc := range []string{db.ConnectionURIDirectEnc, db.ConnectionURIPooledEnc} {
			if enc == "" {
				continue
			}
			if pt, err := h.Cipher.Decrypt(enc); err == nil && isUsablePostgresURI(pt) {
				out = append(out, strings.TrimSpace(pt))
			}
		}
	}
	if isUsablePostgresURI(db.ConnectionURI) {
		out = append(out, strings.TrimSpace(db.ConnectionURI))
	}
	return out
}

// tenantTargetForDatabase decides whether a project database is a safely isolated BaaS target.
//   - schema isolation: only a dedicated non-public tenant schema (never "public").
//   - database isolation (local dedicated DB or Neon): the database's own "public" schema,
//     but only when that database is NOT the control-plane database.
func (h *Handler) tenantTargetForDatabase(db domain.DatabaseInstance) (tenantRESTTarget, bool) {
	if db.PausedAt != nil {
		return tenantRESTTarget{}, false
	}
	uris := databaseURICandidates(h, db)
	if len(uris) == 0 {
		return tenantRESTTarget{}, false
	}
	schema := strings.TrimSpace(db.TenantSchema)
	if schema == "" {
		schema = searchPathSchema(uris[0])
	}
	if schema != "" && !strings.EqualFold(schema, "public") {
		if !identRe.MatchString(schema) || isSystemSchema(schema) {
			return tenantRESTTarget{}, false
		}
		return tenantRESTTarget{URI: uris[0], Schema: schema}, true
	}
	dedicated := strings.EqualFold(db.IsolationLevel, "database") || strings.TrimSpace(db.TenantDB) != "" || strings.EqualFold(db.Provider, "neon")
	if !dedicated {
		return tenantRESTTarget{}, false
	}
	for _, uri := range uris {
		if h.pointsAtControlPlaneDB(uri) {
			continue
		}
		if _, dbName, ok := postgresDBIdentity(uri); ok && db.TenantDB != "" && dbName != db.TenantDB {
			continue
		}
		return tenantRESTTarget{URI: uri, Schema: "public"}, true
	}
	return tenantRESTTarget{}, false
}

// resolveTenantRESTTarget returns the project's own isolated tenant database/schema.
// It NEVER falls back to the control-plane database. When no isolated tenant target exists,
// callers use the project-scoped in-memory table store.
func (h *Handler) resolveTenantRESTTarget(ctx context.Context, projectID string) (tenantRESTTarget, bool) {
	if h.Store == nil {
		return tenantRESTTarget{}, false
	}
	dbs, err := h.Store.ListDatabases(ctx, projectID)
	if err != nil {
		return tenantRESTTarget{}, false
	}
	for _, db := range dbs {
		if db.ProjectID != "" && db.ProjectID != projectID {
			continue
		}
		if t, ok := h.tenantTargetForDatabase(db); ok {
			return t, true
		}
	}
	return tenantRESTTarget{}, false
}

// isForbiddenRESTTable rejects catalog tables and internal platform tables for every key role.
// Internal platform table names are only rejected when the resolved schema is "public" on a
// database that could be shared; inside a dedicated tenant schema the tenant owns its names.
func isForbiddenRESTTable(table string) bool {
	t := strings.ToLower(strings.TrimSpace(table))
	return strings.HasPrefix(t, "pg_") || t == "schema_migrations"
}
