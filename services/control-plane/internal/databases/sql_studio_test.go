package databases

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestDemoSQLStudioEngine(t *testing.T) {
	schema := demoSQLSchema("db_demo_1")
	if schema.Mode != "demo" || len(schema.Schemas) == 0 || len(schema.Tables) < 3 {
		t.Fatalf("unexpected demo schema: %+v", schema)
	}

	// Valid table rows + sort
	rowsResp, status, _, _ := demoSQLTableRows("db_demo_1", "public", "users", 2, 0, "email", "desc")
	if status != http.StatusOK || rowsResp.RowCount != 2 || rowsResp.Mode != "demo" {
		t.Fatalf("unexpected demo table rows: status=%d resp=%+v", status, rowsResp)
	}

	// Invalid / SQL-injected order_by must be rejected with 400
	_, status, code, _ := demoSQLTableRows("db_demo_1", "public", "users", 10, 0, "id; DROP TABLE users;--", "asc")
	if status != http.StatusBadRequest || code != "invalid_order_by" {
		t.Fatalf("expected 400 invalid_order_by, got status=%d code=%s", status, code)
	}

	// Read-only SELECT succeeds
	qResp, errMsg, _ := runDemoSQLQuery("db_demo_1", "SELECT * FROM public.users LIMIT 10;", true, 50)
	if errMsg != "" || qResp.RowCount == 0 || qResp.Mode != "demo" {
		t.Fatalf("expected demo SELECT to succeed, err=%q resp=%+v", errMsg, qResp)
	}

	// SHOW TABLES succeeds
	qShow, errMsg, _ := runDemoSQLQuery("db_demo_1", "SHOW TABLES;", true, 50)
	if errMsg != "" || qShow.RowCount < 3 {
		t.Fatalf("expected SHOW TABLES to succeed, err=%q resp=%+v", errMsg, qShow)
	}

	// EXPLAIN succeeds
	qExp, errMsg, _ := runDemoSQLQuery("db_demo_1", "EXPLAIN SELECT * FROM users;", true, 50)
	if errMsg != "" || qExp.RowCount == 0 {
		t.Fatalf("expected EXPLAIN to succeed, err=%q resp=%+v", errMsg, qExp)
	}

	// Write in read-only mode fails cleanly with 25006
	_, errMsg, sqlstate := runDemoSQLQuery("db_demo_1", "INSERT INTO users VALUES ('x');", true, 50)
	if errMsg == "" || sqlstate != "25006" {
		t.Fatalf("expected read-only rejection (25006), got err=%q sqlstate=%q", errMsg, sqlstate)
	}

	// Write in write mode succeeds
	qWrite, errMsg, _ := runDemoSQLQuery("db_demo_1", "INSERT INTO users VALUES ('x');", false, 50)
	if errMsg != "" || qWrite.ReadOnly {
		t.Fatalf("expected demo write to succeed, err=%q resp=%+v", errMsg, qWrite)
	}
}

func TestFormatPGValue(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	if got := formatPGValue(now); got != "2026-12-25T10:00:00Z" {
		t.Fatalf("unexpected time format: %v", got)
	}

	var uuid [16]byte
	uuid[0] = 0xab
	uuid[15] = 0x01
	if got := formatPGValue(uuid); got != "ab000000-0000-0000-0000-000000000001" {
		t.Fatalf("unexpected uuid format: %v", got)
	}

	pgUUID := pgtype.UUID{Bytes: uuid, Valid: true}
	if got := formatPGValue(pgUUID); got != "ab000000-0000-0000-0000-000000000001" {
		t.Fatalf("unexpected pgtype.UUID format: %v", got)
	}

	bigBytes := make([]byte, 3000)
	for i := range bigBytes {
		bigBytes[i] = 'a'
	}
	gotStr, ok := formatPGValue(bigBytes).(string)
	if !ok || !strings.HasSuffix(gotStr, "(truncated)") || len(gotStr) > 2100 {
		t.Fatalf("expected truncated bytea string, got len=%d", len(gotStr))
	}
}
