package databases

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	sqlMaxQueryBytes       = 64 * 1024
	sqlDefaultMaxRows      = 200
	sqlHardMaxRows         = 1000
	sqlDefaultTableLimit   = 50
	sqlHardTableLimit      = 200
	sqlConnectTimeout      = 10 * time.Second
	sqlMaxByteaDisplaySize = 2048
)

// ---------- Response / Request Types ----------

type SQLColumnInfo struct {
	Name          string `json:"name"`
	DataType      string `json:"data_type"`
	IsNullable    bool   `json:"is_nullable"`
	ColumnDefault string `json:"column_default,omitempty"`
	IsPrimaryKey  bool   `json:"is_primary_key"`
}

type SQLTableInfo struct {
	Schema      string          `json:"schema"`
	Name        string          `json:"name"`
	Type        string          `json:"type"` // BASE TABLE | VIEW
	RowEstimate int64           `json:"row_estimate"`
	Columns     []SQLColumnInfo `json:"columns"`
}

type SQLSchemaResponse struct {
	DatabaseID string         `json:"database_id"`
	Mode       string         `json:"mode"` // live | demo
	Schemas    []string       `json:"schemas"`
	Tables     []SQLTableInfo `json:"tables"`
}

type SQLTableRowsResponse struct {
	DatabaseID    string           `json:"database_id"`
	Schema        string           `json:"schema"`
	Table         string           `json:"table"`
	Columns       []string         `json:"columns"`
	Rows          []map[string]any `json:"rows"`
	RowCount      int              `json:"row_count"`
	TotalEstimate int64            `json:"total_estimate"`
	Limit         int              `json:"limit"`
	Offset        int              `json:"offset"`
	DurationMs    int              `json:"duration_ms"`
	Mode          string           `json:"mode"`
}

type SQLQueryRequest struct {
	SQL      string `json:"sql"`
	ReadOnly *bool  `json:"read_only,omitempty"`
	MaxRows  int    `json:"max_rows,omitempty"`
}

type SQLQueryResponse struct {
	DatabaseID         string           `json:"database_id"`
	Mode               string           `json:"mode"`
	ReadOnly           bool             `json:"read_only"`
	Columns            []string         `json:"columns"`
	Rows               []map[string]any `json:"rows"`
	RowCount           int              `json:"row_count"`
	RowsAffected       int64            `json:"rows_affected,omitempty"`
	StatementsExecuted int              `json:"statements_executed,omitempty"`
	Truncated          bool             `json:"truncated"`
	CommandTag         string           `json:"command_tag"`
	DurationMs         int              `json:"duration_ms"`
}

// ---------- Connection Resolution & Value Formatting ----------

func (h *Handler) resolveLivePostgresURI(db domain.DatabaseInstance) (string, bool, error) {
	if db.ConnectionURIDirectEnc != "" || db.ConnectionURIPooledEnc != "" {
		pooled, direct, err := h.decryptNeonURIs(db)
		if err != nil {
			return "", false, err
		}
		if strings.TrimSpace(direct) != "" {
			return strings.TrimSpace(direct), true, nil
		}
		if strings.TrimSpace(pooled) != "" {
			return strings.TrimSpace(pooled), true, nil
		}
	}
	raw := strings.TrimSpace(db.ConnectionURI)
	if raw == "" {
		return "", false, nil
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "postgres://") && !strings.HasPrefix(lower, "postgresql://") {
		return "", false, nil
	}
	if strings.Contains(lower, ".db.eco-upgradable.internal") || strings.Contains(raw, "••••") {
		return "", false, nil
	}
	return raw, true, nil
}

func (h *Handler) connectTargetPostgres(ctx context.Context, uri string) (*pgx.Conn, error) {
	if err := httputil.ValidatePublicPostgresURL(ctx, uri, h.AllowPrivateNetworkProbes); err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(uri)
	if err != nil {
		return nil, errors.New("invalid database connection configuration")
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	connCtx, cancel := context.WithTimeout(ctx, sqlConnectTimeout)
	defer cancel()
	conn, err := pgx.ConnectConfig(connCtx, cfg)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func formatUUIDBytes(b [16]byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func formatPGValue(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case time.Time:
		return val.UTC().Format(time.RFC3339Nano)
	case [16]byte:
		return formatUUIDBytes(val)
	case pgtype.UUID:
		if !val.Valid {
			return nil
		}
		return formatUUIDBytes(val.Bytes)
	case pgtype.Numeric:
		if !val.Valid {
			return nil
		}
		if dv, err := val.Value(); err == nil && dv != nil {
			return fmt.Sprint(dv)
		}
		if f, err := val.Float64Value(); err == nil && f.Valid && !math.IsNaN(f.Float64) && !math.IsInf(f.Float64, 0) {
			return f.Float64
		}
		return nil
	case pgtype.Interval:
		if !val.Valid {
			return nil
		}
		return fmt.Sprintf("%d mons %d days %d us", val.Months, val.Days, val.Microseconds)
	case []byte:
		truncated := false
		raw := val
		if len(raw) > sqlMaxByteaDisplaySize {
			raw = raw[:sqlMaxByteaDisplaySize]
			truncated = true
		}
		if utf8.Valid(raw) && !strings.ContainsRune(string(raw), '\x00') {
			s := string(raw)
			if truncated {
				return s + "… (truncated)"
			}
			return s
		}
		hx := "\\x" + hex.EncodeToString(raw)
		if truncated {
			return hx + "… (truncated)"
		}
		return hx
	case netip.Addr:
		return val.String()
	case netip.Prefix:
		return val.String()
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return fmt.Sprint(val)
		}
		return val
	case float32:
		if math.IsNaN(float64(val)) || math.IsInf(float64(val), 0) {
			return fmt.Sprint(val)
		}
		return val
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = formatPGValue(elem)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			out[k] = formatPGValue(elem)
		}
		return out
	case fmt.Stringer:
		return val.String()
	default:
		return val
	}
}

func writeSQLExecError(w http.ResponseWriter, status int, code, msg, sqlstate string, durationMs int) {
	httputil.WriteJSON(w, status, map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": msg,
			"details": map[string]any{
				"error_message": msg,
				"sqlstate":      sqlstate,
				"duration_ms":   durationMs,
			},
		},
		"error_message": msg,
		"sqlstate":      sqlstate,
		"duration_ms":   durationMs,
	})
}

func extractSQLError(err error) (msg string, sqlstate string) {
	if err == nil {
		return "", ""
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		m := pgErr.Message
		if pgErr.Detail != "" {
			m += " (" + pgErr.Detail + ")"
		}
		return m, pgErr.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "query timed out after 8000ms", "57014"
	}
	return "database query failed", ""
}

// ---------- Endpoint 1: GET .../sql/schema ----------

func (h *Handler) SQLSchema(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}

	uri, isLive, err := h.resolveLivePostgresURI(db)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cipher_error", "failed to load database credentials", nil)
		return
	}
	if !isLive {
		httputil.WriteJSON(w, http.StatusOK, demoSQLSchema(db.ID))
		return
	}

	conn, err := h.connectTargetPostgres(r.Context(), uri)
	if err != nil {
		if errors.Is(err, httputil.ErrPrivateHostBlocked) {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "database host is not allowed by network security policy", nil)
			return
		}
		writeSQLExecError(w, http.StatusUnprocessableEntity, "database_connect_error", "could not connect to target database", "", 0)
		return
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// 1. Schemas
	schemaRows, err := conn.Query(ctx, `
		SELECT schema_name
		FROM information_schema.schemata
		WHERE schema_name NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
		  AND schema_name NOT LIKE 'pg_temp_%'
		  AND schema_name NOT LIKE 'pg_toast_temp_%'
		ORDER BY CASE WHEN schema_name = 'public' THEN 0 ELSE 1 END, schema_name ASC`)
	if err != nil {
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, 0)
		return
	}
	schemas := make([]string, 0)
	for schemaRows.Next() {
		var s string
		if err := schemaRows.Scan(&s); err == nil {
			schemas = append(schemas, s)
		}
	}
	schemaRows.Close()

	// 2. Tables & Views + Estimated Row Counts
	tableRows, err := conn.Query(ctx, `
		SELECT t.table_schema, t.table_name, t.table_type,
		       COALESCE(s.n_live_tup, 0)::BIGINT AS row_estimate
		FROM information_schema.tables t
		LEFT JOIN pg_stat_user_tables s
		  ON s.schemaname = t.table_schema AND s.relname = t.table_name
		WHERE t.table_schema NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
		  AND t.table_schema NOT LIKE 'pg_temp_%'
		  AND t.table_schema NOT LIKE 'pg_toast_temp_%'
		  AND t.table_type IN ('BASE TABLE', 'VIEW')
		ORDER BY CASE WHEN t.table_schema = 'public' THEN 0 ELSE 1 END, t.table_schema ASC, t.table_name ASC`)
	if err != nil {
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, 0)
		return
	}
	tables := make([]SQLTableInfo, 0)
	tableIndex := make(map[string]int)
	for tableRows.Next() {
		var ti SQLTableInfo
		if err := tableRows.Scan(&ti.Schema, &ti.Name, &ti.Type, &ti.RowEstimate); err == nil {
			ti.Columns = make([]SQLColumnInfo, 0)
			tableIndex[ti.Schema+"."+ti.Name] = len(tables)
			tables = append(tables, ti)
		}
	}
	tableRows.Close()

	// 3. Primary Keys
	pkSet := make(map[string]bool)
	pkRows, err := conn.Query(ctx, `
		SELECT n.nspname, c.relname, a.attname
		FROM pg_index i
		JOIN pg_class c ON c.oid = i.indrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = ANY(i.indkey)
		WHERE i.indisprimary
		  AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')`)
	if err == nil {
		for pkRows.Next() {
			var sc, tb, col string
			if err := pkRows.Scan(&sc, &tb, &col); err == nil {
				pkSet[sc+"."+tb+"."+col] = true
			}
		}
		pkRows.Close()
	}

	// 4. Columns
	colRows, err := conn.Query(ctx, `
		SELECT table_schema, table_name, column_name, data_type, is_nullable, COALESCE(column_default, '')
		FROM information_schema.columns
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
		  AND table_schema NOT LIKE 'pg_temp_%'
		  AND table_schema NOT LIKE 'pg_toast_temp_%'
		ORDER BY table_schema ASC, table_name ASC, ordinal_position ASC`)
	if err == nil {
		for colRows.Next() {
			var sc, tb, colName, dataType, nullable, defVal string
			if err := colRows.Scan(&sc, &tb, &colName, &dataType, &nullable, &defVal); err == nil {
				if idx, ok := tableIndex[sc+"."+tb]; ok {
					tables[idx].Columns = append(tables[idx].Columns, SQLColumnInfo{
						Name:          colName,
						DataType:      dataType,
						IsNullable:    strings.EqualFold(nullable, "YES"),
						ColumnDefault: defVal,
						IsPrimaryKey:  pkSet[sc+"."+tb+"."+colName],
					})
				}
			}
		}
		colRows.Close()
	}

	httputil.WriteJSON(w, http.StatusOK, SQLSchemaResponse{
		DatabaseID: db.ID,
		Mode:       "live",
		Schemas:    schemas,
		Tables:     tables,
	})
}

// ---------- Endpoint 2: GET .../sql/tables/{schema}/{table}/rows ----------

func (h *Handler) SQLTableRows(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}

	schemaName := strings.TrimSpace(r.PathValue("schema"))
	tableName := strings.TrimSpace(r.PathValue("table"))
	if schemaName == "" || tableName == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_table", "schema and table are required", nil)
		return
	}
	if schemaName == "pg_catalog" || schemaName == "information_schema" || schemaName == "pg_toast" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_schema", "system schemas cannot be browsed via table rows endpoint", nil)
		return
	}

	limit := sqlDefaultTableLimit
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer", nil)
			return
		}
		if n > sqlHardTableLimit {
			n = sqlHardTableLimit
		}
		limit = n
	}

	offset := 0
	if v := strings.TrimSpace(r.URL.Query().Get("offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_offset", "offset must be a non-negative integer", nil)
			return
		}
		offset = n
	}

	orderBy := strings.TrimSpace(r.URL.Query().Get("order_by"))
	orderDir := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("order_dir")))
	if orderDir == "" {
		orderDir = "asc"
	}
	if orderDir != "asc" && orderDir != "desc" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_order_dir", "order_dir must be asc or desc", nil)
		return
	}

	uri, isLive, err := h.resolveLivePostgresURI(db)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cipher_error", "failed to load database credentials", nil)
		return
	}
	if !isLive {
		resp, status, errCode, errMsg := demoSQLTableRows(db.ID, schemaName, tableName, limit, offset, orderBy, orderDir)
		if status != http.StatusOK {
			httputil.WriteError(w, r, status, errCode, errMsg, nil)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, resp)
		return
	}

	conn, err := h.connectTargetPostgres(r.Context(), uri)
	if err != nil {
		if errors.Is(err, httputil.ErrPrivateHostBlocked) {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "database host is not allowed by network security policy", nil)
			return
		}
		writeSQLExecError(w, http.StatusUnprocessableEntity, "database_connect_error", "could not connect to target database", "", 0)
		return
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Validate table existence and fetch real columns
	colRows, err := conn.Query(ctx, `
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position ASC`, schemaName, tableName)
	if err != nil {
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, 0)
		return
	}
	realCols := make([]string, 0)
	colSet := make(map[string]bool)
	for colRows.Next() {
		var c string
		if err := colRows.Scan(&c); err == nil {
			realCols = append(realCols, c)
			colSet[c] = true
		}
	}
	colRows.Close()
	if len(realCols) == 0 {
		httputil.WriteError(w, r, http.StatusNotFound, "table_not_found", "table not found in schema", nil)
		return
	}

	if orderBy != "" && !colSet[orderBy] {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_order_by", "order_by must match an existing column on the table", nil)
		return
	}

	start := time.Now()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, 0)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '8000ms'"); err != nil {
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, 0)
		return
	}

	var totalEstimate int64
	_ = tx.QueryRow(ctx, `
		SELECT COALESCE(n_live_tup, 0)::BIGINT
		FROM pg_stat_user_tables
		WHERE schemaname = $1 AND relname = $2`, schemaName, tableName).Scan(&totalEstimate)

	safeTable := pgx.Identifier{schemaName, tableName}.Sanitize()
	query := "SELECT * FROM " + safeTable
	if orderBy != "" {
		dirSQL := "ASC"
		if orderDir == "desc" {
			dirSQL = "DESC"
		}
		query += " ORDER BY " + pgx.Identifier{orderBy}.Sanitize() + " " + dirSQL
	}
	query += " LIMIT $1 OFFSET $2"

	rows, err := tx.Query(ctx, query, limit, offset)
	if err != nil {
		dur := int(time.Since(start).Milliseconds())
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
		return
	}

	fields := rows.FieldDescriptions()
	columns := make([]string, len(fields))
	for i, f := range fields {
		columns[i] = string(f.Name)
	}
	if len(columns) == 0 {
		columns = realCols
	}

	resultRows := make([]map[string]any, 0)
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			rows.Close()
			dur := int(time.Since(start).Milliseconds())
			msg, code := extractSQLError(err)
			writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
			return
		}
		rowObj := make(map[string]any, len(columns))
		for i, col := range columns {
			if i < len(vals) {
				rowObj[col] = formatPGValue(vals[i])
			} else {
				rowObj[col] = nil
			}
		}
		resultRows = append(resultRows, rowObj)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		dur := int(time.Since(start).Milliseconds())
		msg, code := extractSQLError(err)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
		return
	}
	rows.Close()
	_ = tx.Commit(ctx)

	if totalEstimate < int64(offset+len(resultRows)) {
		totalEstimate = int64(offset + len(resultRows))
	}

	httputil.WriteJSON(w, http.StatusOK, SQLTableRowsResponse{
		DatabaseID:    db.ID,
		Schema:        schemaName,
		Table:         tableName,
		Columns:       columns,
		Rows:          resultRows,
		RowCount:      len(resultRows),
		TotalEstimate: totalEstimate,
		Limit:         limit,
		Offset:        offset,
		DurationMs:    int(time.Since(start).Milliseconds()),
		Mode:          "live",
	})
}

// ---------- Endpoint 3: POST .../sql/query ----------

func (h *Handler) SQLQuery(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())
	role, hasRole := identity.CurrentOrgRole(r.Context())

	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}

	var req SQLQueryRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request payload", nil)
		return
	}

	sqlText := strings.TrimSpace(req.SQL)
	if sqlText == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "empty_sql", "sql query is required", nil)
		return
	}
	if len(sqlText) > sqlMaxQueryBytes {
		httputil.WriteError(w, r, http.StatusBadRequest, "sql_too_large", "sql query exceeds 64 KB limit", nil)
		return
	}

	readOnly := true
	if req.ReadOnly != nil {
		readOnly = *req.ReadOnly
	}
	if !readOnly {
		if !hasRole || !role.AtLeast(domain.RoleDeveloper) {
			httputil.WriteError(w, r, http.StatusForbidden, "insufficient_role", "developer role or higher is required for write-mode SQL queries", nil)
			return
		}
	}

	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = sqlDefaultMaxRows
	}
	if maxRows > sqlHardMaxRows {
		maxRows = sqlHardMaxRows
	}

	recordHistory := func(status string, rowCount, durationMs int, errMsg string) {
		_, _ = h.Store.InsertSQLQueryHistory(r.Context(), domain.SQLQueryHistoryEntry{
			ProjectID:    project.ID,
			DatabaseID:   db.ID,
			UserID:       user.ID,
			UserEmail:    user.Email,
			QuerySQL:     sqlText,
			ReadOnly:     readOnly,
			RowCount:     rowCount,
			DurationMs:   durationMs,
			Status:       status,
			ErrorMessage: errMsg,
			CreatedAt:    time.Now().UTC(),
		})
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID:        project.OrgID,
			ProjectID:    project.ID,
			ActorID:      user.ID,
			ActorUserID:  user.ID,
			ActorEmail:   user.Email,
			Action:       "database.sql_executed",
			ResourceType: "database",
			ResourceID:   db.ID,
			Summary:      fmt.Sprintf("Executed SQL query on %s (%s)", db.Name, status),
			Metadata: map[string]any{
				"database_name": db.Name,
				"read_only":     readOnly,
				"status":        status,
				"row_count":     rowCount,
				"duration_ms":   durationMs,
			},
			CreatedAt: time.Now().UTC(),
		})
	}

	stmts := SplitSQLStatements(sqlText)
	if len(stmts) == 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "empty_sql", "sql query contains no executable statements", nil)
		return
	}
	if readOnly {
		if err := ValidateReadOnlyStatements(stmts); err != nil {
			recordHistory("error", 0, 0, err.Error())
			writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", err.Error(), "25006", 0)
			return
		}
	}

	uri, isLive, err := h.resolveLivePostgresURI(db)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cipher_error", "failed to load database credentials", nil)
		return
	}
	if !isLive {
		resp, errMsg, sqlstate := runDemoSQLQuery(db.ID, sqlText, readOnly, maxRows)
		if errMsg != "" {
			recordHistory("error", 0, resp.DurationMs, errMsg)
			writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", errMsg, sqlstate, resp.DurationMs)
			return
		}
		recordHistory("ok", resp.RowCount, resp.DurationMs, "")
		httputil.WriteJSON(w, http.StatusOK, resp)
		return
	}

	conn, err := h.connectTargetPostgres(r.Context(), uri)
	if err != nil {
		if errors.Is(err, httputil.ErrPrivateHostBlocked) {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "database host is not allowed by network security policy", nil)
			return
		}
		recordHistory("error", 0, 0, "could not connect to target database")
		writeSQLExecError(w, http.StatusUnprocessableEntity, "database_connect_error", "could not connect to target database", "", 0)
		return
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	accessMode := pgx.ReadOnly
	if !readOnly {
		accessMode = pgx.ReadWrite
	}

	start := time.Now()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: accessMode})
	if err != nil {
		dur := int(time.Since(start).Milliseconds())
		msg, code := extractSQLError(err)
		recordHistory("error", 0, dur, msg)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '8000ms'"); err != nil {
		dur := int(time.Since(start).Milliseconds())
		msg, code := extractSQLError(err)
		recordHistory("error", 0, dur, msg)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
		return
	}

	execRes, err := runMultiStatementSQL(ctx, tx, stmts, maxRows)
	if err != nil {
		dur := int(time.Since(start).Milliseconds())
		msg, code := extractSQLError(err)
		recordHistory("error", 0, dur, msg)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
		return
	}

	if err := tx.Commit(ctx); err != nil {
		dur := int(time.Since(start).Milliseconds())
		msg, code := extractSQLError(err)
		recordHistory("error", 0, dur, msg)
		writeSQLExecError(w, http.StatusUnprocessableEntity, "sql_execution_error", msg, code, dur)
		return
	}

	dur := int(time.Since(start).Milliseconds())
	recordHistory("ok", len(execRes.Rows), dur, "")

	httputil.WriteJSON(w, http.StatusOK, SQLQueryResponse{
		DatabaseID:         db.ID,
		Mode:               "live",
		ReadOnly:           readOnly,
		Columns:            execRes.Columns,
		Rows:               execRes.Rows,
		RowCount:           len(execRes.Rows),
		RowsAffected:       execRes.RowsAffected,
		StatementsExecuted: execRes.StatementsExecuted,
		Truncated:          execRes.Truncated,
		CommandTag:         execRes.CommandTag,
		DurationMs:         dur,
	})
}

// ---------- Endpoint 4: GET / POST / DELETE .../sql/saved ----------

func (h *Handler) ListSQLSavedQueries(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	items, err := h.Store.ListSQLSavedQueries(r.Context(), project.ID, db.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list saved queries", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"queries": items})
}

func (h *Handler) SaveSQLQuery(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}

	var req struct {
		ID       string `json:"id,omitempty"`
		Name     string `json:"name"`
		QuerySQL string `json:"query_sql"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request payload", nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.QuerySQL = strings.TrimSpace(req.QuerySQL)
	if req.Name == "" || len(req.Name) > 120 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_name", "name is required (max 120 characters)", nil)
		return
	}
	if req.QuerySQL == "" || len(req.QuerySQL) > sqlMaxQueryBytes {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_sql", "query_sql is required (max 64 KB)", nil)
		return
	}

	saved, err := h.Store.UpsertSQLSavedQuery(r.Context(), domain.SQLSavedQuery{
		ID:         strings.TrimSpace(req.ID),
		ProjectID:  project.ID,
		DatabaseID: db.ID,
		Name:       req.Name,
		QuerySQL:   req.QuerySQL,
		CreatedBy:  user.ID,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "query_not_found", "saved query not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save query", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"query": saved})
}

func (h *Handler) DeleteSQLSavedQuery(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	queryID := strings.TrimSpace(r.PathValue("queryId"))
	if queryID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_query_id", "queryId is required", nil)
		return
	}
	if err := h.Store.DeleteSQLSavedQuery(r.Context(), project.ID, db.ID, queryID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "query_not_found", "saved query not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete saved query", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": queryID})
}

// ---------- Endpoint 5: GET .../sql/history ----------

func (h *Handler) ListSQLHistory(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	items, err := h.Store.ListSQLQueryHistory(r.Context(), project.ID, db.ID, 50)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load query history", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"history": items})
}

// ---------- Built-in Demo SQL Engine (for stub / non-live databases) ----------

type demoTableDef struct {
	Info SQLTableInfo
	Rows []map[string]any
}

func demoCatalog() []demoTableDef {
	return []demoTableDef{
		{
			Info: SQLTableInfo{
				Schema:      "public",
				Name:        "users",
				Type:        "BASE TABLE",
				RowEstimate: 4,
				Columns: []SQLColumnInfo{
					{Name: "id", DataType: "text", IsNullable: false, IsPrimaryKey: true},
					{Name: "email", DataType: "text", IsNullable: false},
					{Name: "plan", DataType: "text", IsNullable: false, ColumnDefault: "'free'"},
					{Name: "country", DataType: "text", IsNullable: true},
					{Name: "created_at", DataType: "timestamp with time zone", IsNullable: false, ColumnDefault: "now()"},
				},
			},
			Rows: []map[string]any{
				{"id": "usr_01", "email": "asha@popdeploy.dev", "plan": "pro", "country": "TZ", "created_at": "2026-12-20T09:14:00Z"},
				{"id": "usr_02", "email": "juma@kilipay.co.tz", "plan": "enterprise", "country": "TZ", "created_at": "2026-12-21T11:30:00Z"},
				{"id": "usr_03", "email": "neema@edgeapps.io", "plan": "pro", "country": "KE", "created_at": "2026-12-22T15:45:00Z"},
				{"id": "usr_04", "email": "dev@swiftcart.dev", "plan": "free", "country": "UG", "created_at": "2026-12-24T08:10:00Z"},
			},
		},
		{
			Info: SQLTableInfo{
				Schema:      "public",
				Name:        "orders",
				Type:        "BASE TABLE",
				RowEstimate: 3,
				Columns: []SQLColumnInfo{
					{Name: "id", DataType: "text", IsNullable: false, IsPrimaryKey: true},
					{Name: "user_id", DataType: "text", IsNullable: false},
					{Name: "amount_cents", DataType: "integer", IsNullable: false},
					{Name: "currency", DataType: "text", IsNullable: false, ColumnDefault: "'USD'"},
					{Name: "status", DataType: "text", IsNullable: false},
					{Name: "created_at", DataType: "timestamp with time zone", IsNullable: false},
				},
			},
			Rows: []map[string]any{
				{"id": "ord_901", "user_id": "usr_01", "amount_cents": 2900, "currency": "USD", "status": "paid", "created_at": "2026-12-22T10:00:00Z"},
				{"id": "ord_902", "user_id": "usr_02", "amount_cents": 19900, "currency": "USD", "status": "paid", "created_at": "2026-12-23T14:22:00Z"},
				{"id": "ord_903", "user_id": "usr_03", "amount_cents": 2900, "currency": "USD", "status": "pending", "created_at": "2026-12-25T07:05:00Z"},
			},
		},
		{
			Info: SQLTableInfo{
				Schema:      "public",
				Name:        "events",
				Type:        "BASE TABLE",
				RowEstimate: 3,
				Columns: []SQLColumnInfo{
					{Name: "id", DataType: "bigint", IsNullable: false, IsPrimaryKey: true},
					{Name: "event_type", DataType: "text", IsNullable: false},
					{Name: "region", DataType: "text", IsNullable: false},
					{Name: "latency_ms", DataType: "integer", IsNullable: false},
					{Name: "created_at", DataType: "timestamp with time zone", IsNullable: false},
				},
			},
			Rows: []map[string]any{
				{"id": 1001, "event_type": "worker.deploy", "region": "jnb-af-south", "latency_ms": 42, "created_at": "2026-12-25T08:01:00Z"},
				{"id": 1002, "event_type": "db.query", "region": "fra-eu-central", "latency_ms": 9, "created_at": "2026-12-25T08:05:12Z"},
				{"id": 1003, "event_type": "r2.upload", "region": "iad-us-east", "latency_ms": 64, "created_at": "2026-12-25T08:11:40Z"},
			},
		},
	}
}

func demoSQLSchema(dbID string) SQLSchemaResponse {
	cat := demoCatalog()
	tables := make([]SQLTableInfo, 0, len(cat))
	for _, t := range cat {
		tables = append(tables, t.Info)
	}
	return SQLSchemaResponse{
		DatabaseID: dbID,
		Mode:       "demo",
		Schemas:    []string{"public"},
		Tables:     tables,
	}
}

func demoSQLTableRows(dbID, schema, table string, limit, offset int, orderBy, orderDir string) (SQLTableRowsResponse, int, string, string) {
	for _, t := range demoCatalog() {
		if t.Info.Schema == schema && t.Info.Name == table {
			cols := make([]string, len(t.Info.Columns))
			colSet := make(map[string]bool, len(t.Info.Columns))
			for i, c := range t.Info.Columns {
				cols[i] = c.Name
				colSet[c.Name] = true
			}
			if orderBy != "" && !colSet[orderBy] {
				return SQLTableRowsResponse{}, http.StatusBadRequest, "invalid_order_by", "order_by must match an existing column on the table"
			}
			rowsCopy := make([]map[string]any, len(t.Rows))
			copy(rowsCopy, t.Rows)
			if orderBy != "" {
				slices.SortFunc(rowsCopy, func(a, b map[string]any) int {
					sa := fmt.Sprint(a[orderBy])
					sb := fmt.Sprint(b[orderBy])
					cmp := strings.Compare(sa, sb)
					if orderDir == "desc" {
						return -cmp
					}
					return cmp
				})
			}
			total := int64(len(rowsCopy))
			if offset >= len(rowsCopy) {
				rowsCopy = []map[string]any{}
			} else {
				end := offset + limit
				if end > len(rowsCopy) {
					end = len(rowsCopy)
				}
				rowsCopy = rowsCopy[offset:end]
			}
			return SQLTableRowsResponse{
				DatabaseID:    dbID,
				Schema:        schema,
				Table:         table,
				Columns:       cols,
				Rows:          rowsCopy,
				RowCount:      len(rowsCopy),
				TotalEstimate: total,
				Limit:         limit,
				Offset:        offset,
				DurationMs:    3,
				Mode:          "demo",
			}, http.StatusOK, "", ""
		}
	}
	return SQLTableRowsResponse{}, http.StatusNotFound, "table_not_found", "table not found in schema"
}

func runDemoSQLQuery(dbID, sqlText string, readOnly bool, maxRows int) (SQLQueryResponse, string, string) {
	stmts := SplitSQLStatements(sqlText)
	if len(stmts) == 0 {
		return SQLQueryResponse{DatabaseID: dbID, Mode: "demo", ReadOnly: readOnly, DurationMs: 1}, "sql query contains no executable statements", "42601"
	}
	if readOnly {
		if err := ValidateReadOnlyStatements(stmts); err != nil {
			return SQLQueryResponse{DatabaseID: dbID, Mode: "demo", ReadOnly: true, DurationMs: 2}, err.Error(), "25006"
		}
	}
	var last SQLQueryResponse
	for _, stmt := range stmts {
		resp, errMsg, code := runSingleDemoSQLQuery(dbID, stmt, readOnly, maxRows)
		if errMsg != "" {
			return resp, errMsg, code
		}
		last = resp
	}
	last.StatementsExecuted = len(stmts)
	return last, "", ""
}

func runSingleDemoSQLQuery(dbID, sqlText string, readOnly bool, maxRows int) (SQLQueryResponse, string, string) {
	upper := strings.ToUpper(strings.TrimSpace(sqlText))
	// Strip leading SQL comments
	for strings.HasPrefix(upper, "--") {
		if idx := strings.Index(upper, "\n"); idx >= 0 {
			upper = strings.TrimSpace(upper[idx+1:])
		} else {
			upper = ""
		}
	}
	writePrefixes := []string{"INSERT", "UPDATE", "DELETE", "CREATE", "ALTER", "DROP", "TRUNCATE", "GRANT", "REVOKE"}
	isWrite := false
	for _, p := range writePrefixes {
		if strings.HasPrefix(upper, p+" ") || upper == p {
			isWrite = true
			break
		}
	}
	if isWrite && readOnly {
		return SQLQueryResponse{DatabaseID: dbID, Mode: "demo", ReadOnly: true, DurationMs: 2},
			"cannot execute write statement in a read-only transaction", "25006"
	}
	if isWrite && !readOnly {
		tag := strings.Fields(upper)[0] + " 1"
		return SQLQueryResponse{
			DatabaseID: dbID,
			Mode:       "demo",
			ReadOnly:   false,
			Columns:    []string{"status"},
			Rows:       []map[string]any{{"status": "ok (demo write simulated)"}},
			RowCount:   1,
			CommandTag: tag,
			DurationMs: 4,
		}, "", ""
	}
	if strings.HasPrefix(upper, "EXPLAIN") {
		return SQLQueryResponse{
			DatabaseID: dbID,
			Mode:       "demo",
			ReadOnly:   readOnly,
			Columns:    []string{"QUERY PLAN"},
			Rows: []map[string]any{
				{"QUERY PLAN": "Seq Scan on public.users  (cost=0.00..1.04 rows=4 width=96)"},
				{"QUERY PLAN": "Planning Time: 0.14 ms"},
				{"QUERY PLAN": "Execution Time: 0.21 ms"},
			},
			RowCount:   3,
			CommandTag: "EXPLAIN",
			DurationMs: 2,
		}, "", ""
	}
	if strings.HasPrefix(upper, "SHOW TABLES") || strings.Contains(upper, "INFORMATION_SCHEMA.TABLES") {
		cat := demoCatalog()
		rows := make([]map[string]any, 0, len(cat))
		for _, t := range cat {
			rows = append(rows, map[string]any{
				"table_schema": t.Info.Schema,
				"table_name":   t.Info.Name,
				"table_type":   t.Info.Type,
				"row_estimate": t.Info.RowEstimate,
			})
		}
		return SQLQueryResponse{
			DatabaseID: dbID,
			Mode:       "demo",
			ReadOnly:   readOnly,
			Columns:    []string{"table_schema", "table_name", "table_type", "row_estimate"},
			Rows:       rows,
			RowCount:   len(rows),
			CommandTag: fmt.Sprintf("SELECT %d", len(rows)),
			DurationMs: 3,
		}, "", ""
	}
	if strings.Contains(upper, "VERSION()") || strings.Contains(upper, "NOW()") {
		return SQLQueryResponse{
			DatabaseID: dbID,
			Mode:       "demo",
			ReadOnly:   readOnly,
			Columns:    []string{"now", "version"},
			Rows: []map[string]any{
				{"now": time.Now().UTC().Format(time.RFC3339), "version": "PostgreSQL 17.2 (PopDeploy SQL Studio Demo)"},
			},
			RowCount:   1,
			CommandTag: "SELECT 1",
			DurationMs: 2,
		}, "", ""
	}
	if strings.HasPrefix(upper, "SELECT") || strings.HasPrefix(upper, "WITH") {
		for _, t := range demoCatalog() {
			if strings.Contains(strings.ToLower(sqlText), t.Info.Name) {
				cols := make([]string, len(t.Info.Columns))
				for i, c := range t.Info.Columns {
					cols[i] = c.Name
				}
				rows := t.Rows
				truncated := false
				if len(rows) > maxRows {
					rows = rows[:maxRows]
					truncated = true
				}
				return SQLQueryResponse{
					DatabaseID: dbID,
					Mode:       "demo",
					ReadOnly:   readOnly,
					Columns:    cols,
					Rows:       rows,
					RowCount:   len(rows),
					Truncated:  truncated,
					CommandTag: fmt.Sprintf("SELECT %d", len(rows)),
					DurationMs: 3,
				}, "", ""
			}
		}
		return SQLQueryResponse{
			DatabaseID: dbID,
			Mode:       "demo",
			ReadOnly:   readOnly,
			Columns:    []string{"result"},
			Rows:       []map[string]any{{"result": 1}},
			RowCount:   1,
			CommandTag: "SELECT 1",
			DurationMs: 2,
		}, "", ""
	}

	// Ensure json package is referenced for any future structured diagnostics
	_ = json.Valid
	return SQLQueryResponse{DatabaseID: dbID, Mode: "demo", ReadOnly: readOnly, DurationMs: 2},
		"syntax error: unsupported statement in demo SQL engine (provision a live Postgres database for full SQL support)", "42601"
}
