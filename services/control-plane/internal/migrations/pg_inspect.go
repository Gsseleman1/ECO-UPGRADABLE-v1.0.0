package migrations

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const pgInspectTimeout = 5 * time.Second

// TableStat represents one table in the public schema with an estimated row count.
type TableStat struct {
	Name          string `json:"name"`
	EstimatedRows int64  `json:"estimated_rows"`
}

// ExtensionInfo is an installed Postgres extension.
type ExtensionInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// DBInspection holds the read-only inspection result for a Postgres instance.
type DBInspection struct {
	Mode            string          `json:"mode"` // live | simulated
	Reachable       bool            `json:"reachable"`
	DatabaseName    string          `json:"database_name,omitempty"`
	ServerVersion   string          `json:"server_version,omitempty"`
	Tables          []TableStat     `json:"tables"`
	TableCount      int             `json:"table_count"`
	TotalEstRows    int64           `json:"total_estimated_rows"`
	Extensions      []ExtensionInfo `json:"extensions"`
	SupabaseSchemas []string        `json:"supabase_schemas,omitempty"`
	Warnings        []string        `json:"warnings,omitempty"`
	Note            string          `json:"note,omitempty"`
}

// TableParityRow compares one table between source Supabase DB and target PopDeploy DB.
type TableParityRow struct {
	Table      string `json:"table"`
	SourceRows int64  `json:"source_rows"`
	TargetRows int64  `json:"target_rows"`
	RowDelta   int64  `json:"row_delta"`
	ParityOK   bool   `json:"parity_ok"`
}

// TableParityDiff summarizes side-by-side schema/table parity.
type TableParityDiff struct {
	MatchedTables   []TableParityRow `json:"matched_tables"`
	MissingInTarget []string         `json:"missing_in_target"`
	ExtraInTarget   []string         `json:"extra_in_target"`
	ParityPercent   int              `json:"parity_percent"`
}

// ValidatePostgresURL ensures a user-supplied source connection URL uses postgres:// or postgresql://.
// Never includes the raw URL in error messages.
func ValidatePostgresURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("invalid postgres connection URL syntax")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "postgres" && scheme != "postgresql" {
		return fmt.Errorf("connection URL must start with postgres:// or postgresql://")
	}
	if u.Host == "" {
		return fmt.Errorf("connection URL must include a host")
	}
	return nil
}

// isSyntheticStubURL detects local dev/stub placeholder URIs that cannot be dialed over TCP.
func isSyntheticStubURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	host := strings.ToLower(u.Hostname())
	return host == "" ||
		strings.HasSuffix(host, ".eco-db.internal") ||
		strings.HasSuffix(host, ".stub.local") ||
		strings.HasSuffix(host, ".example.internal")
}

// InspectPostgres connects with a strict 5-second timeout and runs strictly READ ONLY queries.
// Credentials are NEVER logged, stored, or echoed in any returned field.
func InspectPostgres(ctx context.Context, connURL string, detectSupabase bool) DBInspection {
	out := DBInspection{
		Mode:       "simulated",
		Reachable:  false,
		Tables:     []TableStat{},
		Extensions: []ExtensionInfo{},
	}
	connURL = strings.TrimSpace(connURL)
	if connURL == "" || isSyntheticStubURL(connURL) {
		out.Note = "Target database uses a sandbox/stub URI; live schema inspection runs automatically when connected to a real Postgres / Neon URI."
		return out
	}

	inspectCtx, cancel := context.WithTimeout(ctx, pgInspectTimeout)
	defer cancel()

	cfg, err := pgx.ParseConfig(connURL)
	if err != nil {
		out.Note = "Could not parse Postgres connection configuration."
		return out
	}
	cfg.ConnectTimeout = pgInspectTimeout

	conn, err := pgx.ConnectConfig(inspectCtx, cfg)
	if err != nil {
		out.Note = "Database unreachable within 5s timeout (verify network access / SSL mode)."
		return out
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
		defer closeCancel()
		_ = conn.Close(closeCtx)
	}()

	// Enforce read-only transaction for safety
	tx, err := conn.BeginTx(inspectCtx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		out.Note = "Connected to Postgres, but failed to start read-only inspection transaction."
		return out
	}
	defer func() { _ = tx.Rollback(inspectCtx) }()

	out.Mode = "live"
	out.Reachable = true
	_ = tx.QueryRow(inspectCtx, "SELECT current_database(), current_setting('server_version')").Scan(&out.DatabaseName, &out.ServerVersion)

	// 1. Public tables + estimated live row counts
	rows, err := tx.Query(inspectCtx, `
		SELECT t.table_name,
		       COALESCE(s.n_live_tup, 0)::bigint AS est_rows
		FROM information_schema.tables t
		LEFT JOIN pg_stat_user_tables s
		  ON s.schemaname = t.table_schema AND s.relname = t.table_name
		WHERE t.table_schema = 'public' AND t.table_type = 'BASE TABLE'
		ORDER BY t.table_name ASC`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var ts TableStat
			if scanErr := rows.Scan(&ts.Name, &ts.EstimatedRows); scanErr == nil {
				out.Tables = append(out.Tables, ts)
				out.TotalEstRows += ts.EstimatedRows
			}
		}
	}
	out.TableCount = len(out.Tables)

	// 2. Installed extensions
	extRows, err := tx.Query(inspectCtx, `SELECT extname, extversion FROM pg_extension ORDER BY extname ASC`)
	if err == nil {
		defer extRows.Close()
		for extRows.Next() {
			var ex ExtensionInfo
			if scanErr := extRows.Scan(&ex.Name, &ex.Version); scanErr == nil {
				out.Extensions = append(out.Extensions, ex)
			}
		}
	}

	// 3. Detect Supabase-managed internal schemas
	if detectSupabase {
		sbRows, err := tx.Query(inspectCtx, `
			SELECT schema_name
			FROM information_schema.schemata
			WHERE schema_name IN ('auth', 'storage', 'realtime', 'supabase_functions', 'vault')
			ORDER BY schema_name ASC`)
		if err == nil {
			defer sbRows.Close()
			for sbRows.Next() {
				var sc string
				if scanErr := sbRows.Scan(&sc); scanErr == nil {
					out.SupabaseSchemas = append(out.SupabaseSchemas, sc)
				}
			}
		}
		if len(out.SupabaseSchemas) > 0 {
			out.Warnings = append(out.Warnings,
				fmt.Sprintf("Detected Supabase internal schemas (%s). Use --schema=public --no-owner --no-acl with pg_dump so internal Supabase roles/triggers are not copied into PopDeploy Postgres.", strings.Join(out.SupabaseSchemas, ", ")),
			)
		}
	}

	return out
}

// ComputeTableParityDiff compares public tables between source and target inspections.
func ComputeTableParityDiff(source, target DBInspection) TableParityDiff {
	diff := TableParityDiff{
		MatchedTables:   []TableParityRow{},
		MissingInTarget: []string{},
		ExtraInTarget:   []string{},
	}
	srcMap := make(map[string]int64, len(source.Tables))
	for _, t := range source.Tables {
		srcMap[t.Name] = t.EstimatedRows
	}
	tgtMap := make(map[string]int64, len(target.Tables))
	for _, t := range target.Tables {
		tgtMap[t.Name] = t.EstimatedRows
	}

	for _, t := range source.Tables {
		if tgtRows, ok := tgtMap[t.Name]; ok {
			delta := tgtRows - t.EstimatedRows
			diff.MatchedTables = append(diff.MatchedTables, TableParityRow{
				Table:      t.Name,
				SourceRows: t.EstimatedRows,
				TargetRows: tgtRows,
				RowDelta:   delta,
				ParityOK:   delta == 0,
			})
		} else {
			diff.MissingInTarget = append(diff.MissingInTarget, t.Name)
		}
	}
	for _, t := range target.Tables {
		if _, ok := srcMap[t.Name]; !ok {
			diff.ExtraInTarget = append(diff.ExtraInTarget, t.Name)
		}
	}
	slices.Sort(diff.MissingInTarget)
	slices.Sort(diff.ExtraInTarget)

	if len(source.Tables) > 0 {
		diff.ParityPercent = (len(diff.MatchedTables) * 100) / len(source.Tables)
	} else if len(target.Tables) > 0 {
		diff.ParityPercent = 100
	}
	return diff
}

// BuildPostgresMigrationCommands returns tailored pg_dump -> psql commands without leaking any real password.
func BuildPostgresMigrationCommands(targetMaskedURI, targetName string) map[string]string {
	targetPlaceholder := targetMaskedURI
	if strings.TrimSpace(targetPlaceholder) == "" {
		targetPlaceholder = "postgresql://user:PASSWORD@your-popdeploy-db.neon.tech/" + targetName + "?sslmode=require"
	}
	// Replace masked bullets with clear placeholder so users know where to paste password
	targetCmdURI := strings.ReplaceAll(targetPlaceholder, "••••••••", "<POPDEPLOY_DB_PASSWORD>")
	return map[string]string{
		"export_and_import": fmt.Sprintf(
			"pg_dump \"$SUPABASE_DIRECT_URL\" --schema=public --no-owner --no-acl --clean --if-exists | psql %q",
			targetCmdURI,
		),
		"export_to_file": "pg_dump \"$SUPABASE_DIRECT_URL\" --schema=public --no-owner --no-acl -F c -f supabase-public.dump",
		"restore_file": fmt.Sprintf(
			"pg_restore --no-owner --no-acl --clean --if-exists -d %q supabase-public.dump",
			targetCmdURI,
		),
	}
}
