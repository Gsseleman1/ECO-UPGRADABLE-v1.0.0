package databases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Upgrade 41: safe PostgreSQL multi-statement SQL splitter, read-only validator,
// and transactional executor for SQL Studio.

var errReadOnlySQL = errors.New("cannot execute write or administrative statement in read-only mode")

// SplitSQLStatements splits a PostgreSQL SQL script into individual non-empty
// statements while respecting single-quoted strings ('...' with '' and E'...'
// backslash escapes), double-quoted identifiers ("..." with "" escapes),
// dollar-quoted strings ($$...$$ and $tag$...$tag$), line comments (-- ...),
// and nested block comments (/* ... */).
func SplitSQLStatements(sql string) []string {
	var stmts []string
	var buf strings.Builder
	n := len(sql)
	i := 0

	for i < n {
		ch := sql[i]

		// Line comment: -- ...\n
		if ch == '-' && i+1 < n && sql[i+1] == '-' {
			start := i
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			buf.WriteString(sql[start:i])
			continue
		}

		// Block comment: /* ... */ (PostgreSQL supports nested block comments)
		if ch == '/' && i+1 < n && sql[i+1] == '*' {
			start := i
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if sql[i] == '/' && i+1 < n && sql[i+1] == '*' {
					depth++
					i += 2
				} else if sql[i] == '*' && i+1 < n && sql[i+1] == '/' {
					depth--
					i += 2
				} else {
					i++
				}
			}
			buf.WriteString(sql[start:i])
			continue
		}

		// Single-quoted string (including E'...' escape strings)
		if ch == '\'' {
			isEscape := i > 0 && (sql[i-1] == 'E' || sql[i-1] == 'e') &&
				(i == 1 || !isIdentPart(rune(sql[i-2])))
			start := i
			i++
			for i < n {
				if isEscape && sql[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sql[i] == '\'' {
					i++
					if i < n && sql[i] == '\'' {
						i++
						continue
					}
					break
				}
				i++
			}
			buf.WriteString(sql[start:i])
			continue
		}

		// Double-quoted identifier
		if ch == '"' {
			start := i
			i++
			for i < n {
				if sql[i] == '"' {
					i++
					if i < n && sql[i] == '"' {
						i++
						continue
					}
					break
				}
				i++
			}
			buf.WriteString(sql[start:i])
			continue
		}

		// Dollar-quoted string: $$...$$ or $tag$...$tag$
		if ch == '$' {
			if tag, tagLen, ok := parseDollarTag(sql[i:]); ok {
				start := i
				i += tagLen
				if endIdx := strings.Index(sql[i:], tag); endIdx >= 0 {
					i += endIdx + tagLen
				} else {
					i = n
				}
				buf.WriteString(sql[start:i])
				continue
			}
		}

		// Statement terminator
		if ch == ';' {
			if trimmed := strings.TrimSpace(buf.String()); hasExecutableSQL(trimmed) {
				stmts = append(stmts, trimmed)
			}
			buf.Reset()
			i++
			continue
		}

		buf.WriteByte(ch)
		i++
	}

	if trimmed := strings.TrimSpace(buf.String()); hasExecutableSQL(trimmed) {
		stmts = append(stmts, trimmed)
	}
	return stmts
}

func parseDollarTag(s string) (tag string, length int, ok bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", 0, false
	}
	if s[1] == '$' {
		return "$$", 2, true
	}
	if !isIdentStart(rune(s[1])) {
		return "", 0, false
	}
	j := 2
	for j < len(s) && isIdentPart(rune(s[j])) {
		j++
	}
	if j < len(s) && s[j] == '$' {
		return s[:j+1], j + 1, true
	}
	return "", 0, false
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// stripLeadingSQLComments removes leading whitespace, -- line comments, and /* ... */ block comments.
func stripLeadingSQLComments(s string) string {
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		if i+1 < n && s[i] == '-' && s[i+1] == '-' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		if i+1 < n && s[i] == '/' && s[i+1] == '*' {
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if i+1 < n && s[i] == '/' && s[i+1] == '*' {
					depth++
					i += 2
				} else if i+1 < n && s[i] == '*' && s[i+1] == '/' {
					depth--
					i += 2
				} else {
					i++
				}
			}
			continue
		}
		break
	}
	return s[i:]
}

func hasExecutableSQL(stmt string) bool {
	return strings.TrimSpace(stripLeadingSQLComments(stmt)) != ""
}

func leadingSQLKeyword(stmt string) string {
	s := stripLeadingSQLComments(stmt)
	i := 0
	for i < len(s) && (unicode.IsLetter(rune(s[i])) || s[i] == '_') {
		i++
	}
	return strings.ToUpper(s[:i])
}

var readOnlyAllowedKeywords = map[string]bool{
	"SELECT":  true,
	"VALUES":  true,
	"TABLE":   true,
	"SHOW":    true,
	"EXPLAIN": true,
	"WITH":    true,
}

var writeKeywordsInCTE = map[string]bool{
	"INSERT": true,
	"UPDATE": true,
	"DELETE": true,
	"MERGE":  true,
}

// ValidateReadOnlyStatements ensures every statement in a read-only SQL request
// is a safe read-only query, preventing multi-statement write smuggling such as
// "SELECT 1; DROP TABLE foo;" or data-modifying CTEs.
func ValidateReadOnlyStatements(stmts []string) error {
	for idx, stmt := range stmts {
		kw := leadingSQLKeyword(stmt)
		if !readOnlyAllowedKeywords[kw] {
			if kw == "" {
				return fmt.Errorf("%w (statement %d)", errReadOnlySQL, idx+1)
			}
			return fmt.Errorf("%w: %s is not permitted in read-only mode (statement %d)", errReadOnlySQL, kw, idx+1)
		}
		if kw == "WITH" && containsUnquotedWriteKeyword(stmt) {
			return fmt.Errorf("%w: data-modifying CTE is not permitted in read-only mode (statement %d)", errReadOnlySQL, idx+1)
		}
	}
	return nil
}

// containsUnquotedWriteKeyword scans outside quotes and comments for INSERT/UPDATE/DELETE/MERGE.
func containsUnquotedWriteKeyword(sql string) bool {
	n := len(sql)
	i := 0
	for i < n {
		ch := sql[i]
		if ch == '-' && i+1 < n && sql[i+1] == '-' {
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < n && sql[i+1] == '*' {
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if i+1 < n && sql[i] == '/' && sql[i+1] == '*' {
					depth++
					i += 2
				} else if i+1 < n && sql[i] == '*' && sql[i+1] == '/' {
					depth--
					i += 2
				} else {
					i++
				}
			}
			continue
		}
		if ch == '\'' {
			i++
			for i < n {
				if sql[i] == '\'' {
					i++
					if i < n && sql[i] == '\'' {
						i++
						continue
					}
					break
				}
				i++
			}
			continue
		}
		if ch == '"' {
			i++
			for i < n {
				if sql[i] == '"' {
					i++
					if i < n && sql[i] == '"' {
						i++
						continue
					}
					break
				}
				i++
			}
			continue
		}
		if ch == '$' {
			if tag, tagLen, ok := parseDollarTag(sql[i:]); ok {
				i += tagLen
				if endIdx := strings.Index(sql[i:], tag); endIdx >= 0 {
					i += endIdx + tagLen
				} else {
					i = n
				}
				continue
			}
		}
		if isIdentStart(rune(ch)) {
			start := i
			for i < n && isIdentPart(rune(sql[i])) {
				i++
			}
			if writeKeywordsInCTE[strings.ToUpper(sql[start:i])] {
				return true
			}
			continue
		}
		i++
	}
	return false
}

type stmtExecResult struct {
	Columns      []string
	Rows         []map[string]any
	Truncated    bool
	CommandTag   string
	RowsAffected int64
}

type multiStmtResult struct {
	Columns            []string
	Rows               []map[string]any
	Truncated          bool
	CommandTag         string
	RowsAffected       int64
	StatementsExecuted int
}

func execSQLStatement(ctx context.Context, tx pgx.Tx, stmt string, maxRows int) (stmtExecResult, error) {
	rows, err := tx.Query(ctx, stmt)
	if err != nil {
		return stmtExecResult{}, err
	}

	fields := rows.FieldDescriptions()
	columns := make([]string, len(fields))
	seenCols := make(map[string]int, len(fields))
	for i, f := range fields {
		name := string(f.Name)
		if name == "" {
			name = fmt.Sprintf("col_%d", i+1)
		}
		if count, exists := seenCols[name]; exists {
			seenCols[name] = count + 1
			name = fmt.Sprintf("%s_%d", name, count+1)
		} else {
			seenCols[name] = 1
		}
		columns[i] = name
	}

	resultRows := make([]map[string]any, 0)
	truncated := false
	for rows.Next() {
		if len(resultRows) >= maxRows {
			truncated = true
			break
		}
		vals, err := rows.Values()
		if err != nil {
			rows.Close()
			return stmtExecResult{}, err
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
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		return stmtExecResult{}, rowsErr
	}

	tag := rows.CommandTag()
	return stmtExecResult{
		Columns:      columns,
		Rows:         resultRows,
		Truncated:    truncated,
		CommandTag:   tag.String(),
		RowsAffected: tag.RowsAffected(),
	}, nil
}

// runMultiStatementSQL executes one or more SQL statements sequentially inside tx.
// Returns the last statement's result (preferring the last statement that produced
// columns when the final statement has no columns), total rows affected, and count.
func runMultiStatementSQL(ctx context.Context, tx pgx.Tx, stmts []string, maxRows int) (multiStmtResult, error) {
	var lastRes stmtExecResult
	var lastWithCols stmtExecResult
	hasColsResult := false
	var totalAffected int64

	for _, stmt := range stmts {
		res, err := execSQLStatement(ctx, tx, stmt, maxRows)
		if err != nil {
			return multiStmtResult{}, err
		}
		lastRes = res
		totalAffected += res.RowsAffected
		if len(res.Columns) > 0 {
			lastWithCols = res
			hasColsResult = true
		}
	}

	chosen := lastRes
	if len(lastRes.Columns) == 0 && hasColsResult {
		chosen = lastWithCols
	}
	if chosen.Columns == nil {
		chosen.Columns = []string{}
	}
	if chosen.Rows == nil {
		chosen.Rows = []map[string]any{}
	}

	return multiStmtResult{
		Columns:            chosen.Columns,
		Rows:               chosen.Rows,
		Truncated:          chosen.Truncated,
		CommandTag:         lastRes.CommandTag,
		RowsAffected:       totalAffected,
		StatementsExecuted: len(stmts),
	}, nil
}
