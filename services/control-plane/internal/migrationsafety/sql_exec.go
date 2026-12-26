package migrationsafety

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Upgrade 38: real migration rehearsal (transactional dry-run) and guarded cutover execution.
//
// When a target Postgres URL is configured and SQL DDL is supplied, rehearsal executes
//   BEGIN; SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='15s'; <SQL>; ROLLBACK;
// and records the real duration and any Postgres error. Cutover executes the same guarded DDL in a
// transaction and commits only on success; any error fails the cutover instead of recording success.
// Without SQL or a target database the previous metadata-only behaviour is preserved.

// ErrCutoverExecutionFailed is returned when guarded DDL fails during cutover.
var ErrCutoverExecutionFailed = errors.New("migration cutover DDL execution failed")

// SQLExecutor runs guarded DDL against the target Postgres.
type SQLExecutor struct {
	DatabaseURL string
}

var txControlRe = regexp.MustCompile(`(?im)(^|;)\s*(BEGIN|START\s+TRANSACTION|COMMIT|END|ROLLBACK|ABORT|PREPARE\s+TRANSACTION|VACUUM|CREATE\s+DATABASE|DROP\s+DATABASE|CREATE\s+TABLESPACE|ALTER\s+SYSTEM)\b`)
var psqlMetaRe = regexp.MustCompile(`(?m)^\s*\\`)
var schemaIdentRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// ValidateMigrationSQL rejects statements that would break transactional dry-run guarantees
// (transaction control, VACUUM, database-level DDL) and psql meta-commands.
func ValidateMigrationSQL(sqlText string) error {
	if strings.TrimSpace(sqlText) == "" {
		return errors.New("sql is empty")
	}
	if len(sqlText) > 1<<20 {
		return errors.New("sql exceeds 1 MiB limit")
	}
	if txControlRe.MatchString(sqlText) {
		return errors.New("sql must not contain transaction control (BEGIN/COMMIT/ROLLBACK), VACUUM, or database-level DDL")
	}
	if psqlMetaRe.MatchString(sqlText) {
		return errors.New("sql must not contain psql meta-commands")
	}
	return nil
}

// SQLExecutionReport is recorded in rehearsal_report / plan.
type SQLExecutionReport struct {
	Executed   bool   `json:"executed"`
	Mode       string `json:"mode"` // dry_run_rollback | committed | skipped
	Passed     bool   `json:"passed"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
	SQLState   string `json:"sqlstate,omitempty"`
	Schema     string `json:"schema,omitempty"`
}

func pgErrInfo(err error) (string, string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return err.Error(), pgErr.Code
	}
	return err.Error(), ""
}

// run executes sqlText inside a transaction with lock/statement timeouts. commit=false rolls back.
func (e *SQLExecutor) run(ctx context.Context, sqlText, schema string, commit bool) SQLExecutionReport {
	mode := "dry_run_rollback"
	if commit {
		mode = "committed"
	}
	rep := SQLExecutionReport{Executed: true, Mode: mode, Schema: schema}
	start := time.Now()
	defer func() { rep.DurationMs = time.Since(start).Milliseconds() }()

	if err := ValidateMigrationSQL(sqlText); err != nil {
		rep.Error = err.Error()
		return rep
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := pgx.ParseConfig(e.DatabaseURL)
	if err != nil {
		rep.Error = "invalid target database url"
		return rep
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(cctx, cfg)
	if err != nil {
		rep.Error = "connect target database: " + err.Error()
		return rep
	}
	defer conn.Close(context.Background())

	tx, err := conn.Begin(cctx)
	if err != nil {
		rep.Error = "begin: " + err.Error()
		return rep
	}
	defer tx.Rollback(context.Background())

	if _, err := tx.Exec(cctx, "SET LOCAL lock_timeout = '5s'; SET LOCAL statement_timeout = '15s'"); err != nil {
		rep.Error, rep.SQLState = pgErrInfo(err)
		return rep
	}
	if schema != "" {
		if !schemaIdentRe.MatchString(schema) {
			rep.Error = "invalid target schema identifier"
			return rep
		}
		// Ensure the tenant schema exists so unqualified DDL can never land in public.
		if _, err := tx.Exec(cctx, fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", pgx.Identifier{schema}.Sanitize())); err != nil {
			rep.Error, rep.SQLState = pgErrInfo(err)
			return rep
		}
		if _, err := tx.Exec(cctx, fmt.Sprintf("SET LOCAL search_path = %s, public", pgx.Identifier{schema}.Sanitize())); err != nil {
			rep.Error, rep.SQLState = pgErrInfo(err)
			return rep
		}
	}
	if _, err := tx.Exec(cctx, sqlText); err != nil {
		rep.Error, rep.SQLState = pgErrInfo(err)
		return rep
	}
	if commit {
		if err := tx.Commit(cctx); err != nil {
			rep.Error, rep.SQLState = pgErrInfo(err)
			return rep
		}
	} else if err := tx.Rollback(cctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		rep.Error, rep.SQLState = pgErrInfo(err)
		return rep
	}
	rep.Passed = true
	return rep
}
