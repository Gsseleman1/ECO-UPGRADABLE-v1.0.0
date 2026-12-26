package databases

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestSplitSQLStatements(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want int
	}{
		{
			name: "single statement with trailing semicolon",
			sql:  "SELECT 1;",
			want: 1,
		},
		{
			name: "three statements",
			sql:  "CREATE TABLE t (id int); INSERT INTO t VALUES (1); SELECT * FROM t;",
			want: 3,
		},
		{
			name: "semicolons inside single quotes and escaped quotes",
			sql:  "SELECT 'a;b', 'it''s;ok'; SELECT 2;",
			want: 2,
		},
		{
			name: "semicolons inside double-quoted identifiers",
			sql:  "SELECT \"a;b\" FROM \"tbl;1\"; SELECT 1;",
			want: 2,
		},
		{
			name: "semicolons inside dollar-quoted blocks",
			sql:  "CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql; SELECT f();",
			want: 2,
		},
		{
			name: "tagged dollar-quoted block",
			sql:  "SELECT $tag$hello;world;$tag$; SELECT 2;",
			want: 2,
		},
		{
			name: "semicolons in line and nested block comments",
			sql:  "-- comment;\nSELECT 1 /* ; /* nested; */ ; */; -- trailing comment;\nSELECT 2; /* trailing only */",
			want: 2,
		},
		{
			name: "only comments and semicolons",
			sql:  "; ; -- nothing here\n/* empty */",
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitSQLStatements(tc.sql)
			if len(got) != tc.want {
				t.Fatalf("SplitSQLStatements(%q) = %d stmts (%#v), want %d", tc.sql, len(got), got, tc.want)
			}
		})
	}
}

func TestValidateReadOnlyStatements(t *testing.T) {
	rejected := []string{
		"SELECT 1; DROP TABLE users;",
		"SELECT 1; INSERT INTO users VALUES (1);",
		"/* sneaky */ DELETE FROM users;",
		"CREATE TABLE foo (id int);",
		"WITH d AS (DELETE FROM users RETURNING *) SELECT * FROM d;",
		"DO $$ BEGIN PERFORM 1; END $$;",
		"SET statement_timeout = 0;",
	}
	for _, q := range rejected {
		stmts := SplitSQLStatements(q)
		if err := ValidateReadOnlyStatements(stmts); err == nil {
			t.Fatalf("expected read-only rejection for %q, got nil", q)
		}
	}

	allowed := []string{
		"SELECT 1;",
		"SELECT 1; SELECT 2;",
		"-- leading comment\nWITH t AS (SELECT 'DELETE' AS word) SELECT * FROM t;",
		"EXPLAIN SELECT 1;",
		"SHOW TABLES;",
	}
	for _, q := range allowed {
		stmts := SplitSQLStatements(q)
		if err := ValidateReadOnlyStatements(stmts); err != nil {
			t.Fatalf("expected read-only allow for %q, got err=%v", q, err)
		}
	}
}

func TestMultiStatementDemoMode(t *testing.T) {
	// Smuggled write in read-only mode must be rejected before running.
	_, errMsg, sqlstate := runDemoSQLQuery("db_demo_1", "SELECT 1; DROP TABLE users;", true, 50)
	if errMsg == "" || sqlstate != "25006" {
		t.Fatalf("expected 25006 rejection for read-only smuggling, got err=%q sqlstate=%q", errMsg, sqlstate)
	}

	// Multi-statement write in write mode succeeds.
	resp, errMsg, _ := runDemoSQLQuery("db_demo_1", "CREATE TABLE u41 (id int); INSERT INTO u41 VALUES (1); SELECT * FROM users;", false, 50)
	if errMsg != "" {
		t.Fatalf("expected multi-statement demo query to succeed, got err=%q", errMsg)
	}
	if resp.StatementsExecuted != 3 {
		t.Fatalf("expected StatementsExecuted=3, got %d", resp.StatementsExecuted)
	}
}

func TestMultiStatementLivePostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping live Postgres multi-statement test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer conn.Close(ctx)

	script := "CREATE TEMP TABLE u41_multi_test (id serial primary key, name text);\n" +
		"INSERT INTO u41_multi_test (name) VALUES ('hello;u41'), ('second');\n" +
		"SELECT id, name FROM u41_multi_test ORDER BY id;"
	stmts := SplitSQLStatements(script)
	if len(stmts) != 3 {
		t.Fatalf("expected 3 statements, got %d", len(stmts))
	}

	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite})
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	res, err := runMultiStatementSQL(ctx, tx, stmts, 100)
	if err != nil {
		t.Fatalf("runMultiStatementSQL failed: %v", err)
	}
	if res.StatementsExecuted != 3 {
		t.Fatalf("expected 3 statements executed, got %d", res.StatementsExecuted)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d: %#v", len(res.Rows), res.Rows)
	}
	if res.Rows[0]["name"] != "hello;u41" || res.Rows[1]["name"] != "second" {
		t.Fatalf("unexpected row contents: %#v", res.Rows)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	// Verify read-only multi-statement works inside a ReadOnly transaction.
	roStmts := SplitSQLStatements("SELECT 1 AS a; SELECT 'ok;ro' AS status;")
	if err := ValidateReadOnlyStatements(roStmts); err != nil {
		t.Fatalf("expected read-only statements to pass validation: %v", err)
	}
	roTx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatalf("begin read-only tx: %v", err)
	}
	defer func() { _ = roTx.Rollback(ctx) }()
	roRes, err := runMultiStatementSQL(ctx, roTx, roStmts, 100)
	if err != nil {
		t.Fatalf("read-only multi-statement failed: %v", err)
	}
	if roRes.StatementsExecuted != 2 || len(roRes.Rows) != 1 || roRes.Rows[0]["status"] != "ok;ro" {
		t.Fatalf("unexpected read-only result: %#v", roRes)
	}
}
