package baas

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	restDefaultLimit = 100
	restMaxLimit     = 500
)

type restFilter struct {
	Column string
	Op     string // eq | neq | gt | lt | ilike
	Value  string
}

type restQuerySpec struct {
	Columns  []string // empty means *
	Filters  []restFilter
	OrderCol string
	OrderDir string // ASC | DESC
	Limit    int
	Offset   int
}

var reservedQueryKeys = map[string]bool{
	"select": true,
	"limit":  true,
	"offset": true,
	"order":  true,
	"apikey": true,
	"token":  true,
}

func parseRESTQuery(r *http.Request) (restQuerySpec, error) {
	q := r.URL.Query()
	spec := restQuerySpec{Limit: restDefaultLimit, Offset: 0}

	if sel := strings.TrimSpace(q.Get("select")); sel != "" && sel != "*" {
		for _, part := range strings.Split(sel, ",") {
			col := strings.TrimSpace(part)
			if col == "" {
				continue
			}
			if !identRe.MatchString(col) {
				return spec, fmt.Errorf("invalid select column %q", col)
			}
			spec.Columns = append(spec.Columns, col)
		}
	}

	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return spec, errors.New("limit must be a positive integer")
		}
		if n > restMaxLimit {
			n = restMaxLimit
		}
		spec.Limit = n
	}

	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return spec, errors.New("offset must be a non-negative integer")
		}
		spec.Offset = n
	}

	if ord := strings.TrimSpace(q.Get("order")); ord != "" {
		parts := strings.Split(ord, ".")
		col := strings.TrimSpace(parts[0])
		if !identRe.MatchString(col) {
			return spec, fmt.Errorf("invalid order column %q", col)
		}
		dir := "ASC"
		if len(parts) > 1 && strings.EqualFold(strings.TrimSpace(parts[1]), "desc") {
			dir = "DESC"
		}
		spec.OrderCol = col
		spec.OrderDir = dir
	}

	// Deterministic filter ordering
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		if reservedQueryKeys[strings.ToLower(k)] {
			continue
		}
		val := q.Get(k)
		col := k
		op := "eq"
		operand := val

		// Support ?eq.col=val shorthand
		if dot := strings.IndexByte(k, '.'); dot > 0 {
			prefix := strings.ToLower(k[:dot])
			if isValidFilterOp(prefix) {
				op = prefix
				col = k[dot+1:]
			}
		} else if dot := strings.IndexByte(val, '.'); dot > 0 {
			// Standard PostgREST syntax: ?col=eq.val
			prefix := strings.ToLower(val[:dot])
			if isValidFilterOp(prefix) {
				op = prefix
				operand = val[dot+1:]
			}
		}
		if !identRe.MatchString(col) {
			return spec, fmt.Errorf("invalid filter column %q", col)
		}
		spec.Filters = append(spec.Filters, restFilter{Column: col, Op: op, Value: operand})
	}
	return spec, nil
}

func isValidFilterOp(op string) bool {
	switch op {
	case "eq", "neq", "gt", "lt", "ilike":
		return true
	default:
		return false
	}
}

func sqlOp(op string) string {
	switch op {
	case "neq":
		return "<>"
	case "gt":
		return ">"
	case "lt":
		return "<"
	case "ilike":
		return "ILIKE"
	default:
		return "="
	}
}

func buildWhereClause(filters []restFilter, startIdx int) (string, []any) {
	if len(filters) == 0 {
		return "", nil
	}
	clauses := make([]string, 0, len(filters))
	args := make([]any, 0, len(filters))
	idx := startIdx
	for _, f := range filters {
		if f.Op == "ilike" {
			clauses = append(clauses, fmt.Sprintf(`"%s"::text ILIKE $%d`, f.Column, idx))
		} else {
			clauses = append(clauses, fmt.Sprintf(`"%s" %s $%d`, f.Column, sqlOp(f.Op), idx))
		}
		args = append(args, f.Value)
		idx++
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func buildSelectSQL(schema, table string, spec restQuerySpec) (string, []any) {
	cols := "*"
	if len(spec.Columns) > 0 {
		quoted := make([]string, len(spec.Columns))
		for i, c := range spec.Columns {
			quoted[i] = fmt.Sprintf(`"%s"`, c)
		}
		cols = strings.Join(quoted, ", ")
	}
	where, args := buildWhereClause(spec.Filters, 1)
	var b strings.Builder
	fmt.Fprintf(&b, `SELECT %s FROM "%s"."%s"%s`, cols, schema, table, where)
	if spec.OrderCol != "" {
		fmt.Fprintf(&b, ` ORDER BY "%s" %s`, spec.OrderCol, spec.OrderDir)
	}
	args = append(args, spec.Limit, spec.Offset)
	fmt.Fprintf(&b, " LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	return b.String(), args
}

func buildInsertSQL(schema, table string, payload map[string]any) (string, []any, error) {
	if len(payload) == 0 {
		return "", nil, errors.New("insert body must be a non-empty JSON object")
	}
	keys := make([]string, 0, len(payload))
	for k := range payload {
		if !identRe.MatchString(k) {
			return "", nil, fmt.Errorf("invalid column name %q", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	cols := make([]string, len(keys))
	phs := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		cols[i] = fmt.Sprintf(`"%s"`, k)
		phs[i] = fmt.Sprintf("$%d", i+1)
		args[i] = payload[k]
	}
	sql := fmt.Sprintf(`INSERT INTO "%s"."%s" (%s) VALUES (%s) RETURNING *`,
		schema, table, strings.Join(cols, ", "), strings.Join(phs, ", "))
	return sql, args, nil
}

func buildUpdateSQL(schema, table string, payload map[string]any, filters []restFilter) (string, []any, error) {
	if len(payload) == 0 {
		return "", nil, errors.New("update body must be a non-empty JSON object")
	}
	if len(filters) == 0 {
		return "", nil, errors.New("PATCH requires at least one filter query parameter (e.g. ?id=eq.1)")
	}
	keys := make([]string, 0, len(payload))
	for k := range payload {
		if !identRe.MatchString(k) {
			return "", nil, fmt.Errorf("invalid column name %q", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	sets := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		sets[i] = fmt.Sprintf(`"%s" = $%d`, k, i+1)
		args[i] = payload[k]
	}
	where, wArgs := buildWhereClause(filters, len(keys)+1)
	args = append(args, wArgs...)
	sql := fmt.Sprintf(`UPDATE "%s"."%s" SET %s%s RETURNING *`, schema, table, strings.Join(sets, ", "), where)
	return sql, args, nil
}

func buildDeleteSQL(schema, table string, filters []restFilter) (string, []any, error) {
	if len(filters) == 0 {
		return "", nil, errors.New("DELETE requires at least one filter query parameter (e.g. ?id=eq.1)")
	}
	where, args := buildWhereClause(filters, 1)
	sql := fmt.Sprintf(`DELETE FROM "%s"."%s"%s RETURNING *`, schema, table, where)
	return sql, args, nil
}

func formatPGValue(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case time.Time:
		return val.UTC().Format(time.RFC3339Nano)
	case [16]byte:
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", val[0:4], val[4:6], val[6:8], val[8:10], val[10:16])
	case pgtype.UUID:
		if !val.Valid {
			return nil
		}
		b := val.Bytes
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	case pgtype.Numeric:
		if !val.Valid {
			return nil
		}
		if dv, err := val.Value(); err == nil && dv != nil {
			return fmt.Sprint(dv)
		}
		return nil
	case []byte:
		if utf8.Valid(val) && !strings.ContainsRune(string(val), '\x00') {
			return string(val)
		}
		return "\\x" + hex.EncodeToString(val)
	case netip.Addr:
		return val.String()
	case netip.Prefix:
		return val.String()
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return nil
		}
		return val
	default:
		return val
	}
}
