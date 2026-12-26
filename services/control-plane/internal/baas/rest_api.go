package baas

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/jackc/pgx/v5"
)

// HandleREST serves GET, POST, PATCH, and DELETE on /api/v1/baas/{projectId}/rest/{table}.
func (h *Handler) HandleREST(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	table := strings.TrimSpace(r.PathValue("table"))
	if !identRe.MatchString(table) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_table", "table name must match ^[a-zA-Z_][a-zA-Z0-9_]{0,62}$", nil)
		return
	}

	apiKey, err := h.authenticateAPIKey(r, projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_api_key", err.Error(), nil)
		return
	}
	if apiKey.Role != "service_role" && isBlockedAnonTable(table) {
		httputil.WriteError(w, r, http.StatusForbidden, "table_forbidden", "access to internal platform table is forbidden for anon keys", nil)
		return
	}
	// Upgrade 36: catalog / migration bookkeeping tables are forbidden for BOTH anon and service_role.
	// service_role bypasses the anon blocklist, but without an isolated tenant database/schema the
	// request can only reach the project-scoped memory store; still refuse internal platform names.
	if apiKey.Role == "service_role" && isControlPlaneTable(table) {
		if _, isolated := h.resolveTenantRESTTarget(r.Context(), projectID); !isolated {
			httputil.WriteError(w, r, http.StatusForbidden, "table_forbidden", "access to internal platform table is forbidden", nil)
			return
		}
	}
	if isForbiddenRESTTable(table) {
		httputil.WriteError(w, r, http.StatusForbidden, "table_forbidden", "access to system catalog tables is forbidden", nil)
		return
	}

	// Upgrade 36: a presented but invalid/expired/revoked end-user token is rejected with 401.
	// Only requests that present no token at all continue as anon.
	var userPtr *EndUserClaims
	if claims, ok, err := h.optionalEndUserWithErr(r, projectID); err != nil {
		code := "invalid_token"
		if errors.Is(err, errTokenRevoked) {
			code = "token_revoked"
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, code, err.Error(), nil)
		return
	} else if ok {
		userPtr = &claims
	}

	spec, err := parseRESTQuery(r)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_query", err.Error(), nil)
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.handleRESTSelect(w, r, projectID, table, apiKey.Role, userPtr, spec)
	case http.MethodPost:
		h.handleRESTInsert(w, r, projectID, table, apiKey.Role, userPtr)
	case http.MethodPatch:
		h.handleRESTUpdate(w, r, projectID, table, apiKey.Role, userPtr, spec)
	case http.MethodDelete:
		h.handleRESTDelete(w, r, projectID, table, apiKey.Role, userPtr, spec)
	default:
		httputil.WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
	}
}

func (h *Handler) handleRESTSelect(w http.ResponseWriter, r *http.Request, projectID, table, keyRole string, user *EndUserClaims, spec restQuerySpec) {
	// Preliminary table-level check when no row context is needed
	if target, ok := h.resolveTenantRESTTarget(r.Context(), projectID); ok {
		uri := target.URI
		rows, err := h.pgQueryRows(r.Context(), uri, pgRLSContext(projectID, keyRole, user), func() (string, []any) {
			return buildSelectSQL(target.Schema, table, spec)
		})
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "query_error", err.Error(), nil)
			return
		}
		filtered, denied := h.filterRowsByRLS(r.Context(), projectID, table, "SELECT", keyRole, user, rows)
		if denied && len(rows) == 0 {
			httputil.WriteError(w, r, http.StatusForbidden, "rls_denied", "row-level security policy denies SELECT on table", nil)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"table": table, "mode": "live", "count": len(filtered), "data": filtered,
		})
		return
	}

	rows := h.memSelect(projectID, table, spec)
	filtered, denied := h.filterRowsByRLS(r.Context(), projectID, table, "SELECT", keyRole, user, rows)
	if denied && len(rows) == 0 {
		httputil.WriteError(w, r, http.StatusForbidden, "rls_denied", "row-level security policy denies SELECT on table", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"table": table, "mode": "memory", "count": len(filtered), "data": filtered,
	})
}

func (h *Handler) handleRESTInsert(w http.ResponseWriter, r *http.Request, projectID, table, keyRole string, user *EndUserClaims) {
	var payload map[string]any
	if err := httputil.DecodeJSON(r, &payload); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if ok, reason := h.checkTableRLS(r.Context(), projectID, table, "INSERT", keyRole, user, payload); !ok {
		httputil.WriteError(w, r, http.StatusForbidden, "rls_denied", reason, nil)
		return
	}

	actorID := ""
	if user != nil {
		actorID = user.Sub
	}

	if target, ok := h.resolveTenantRESTTarget(r.Context(), projectID); ok {
		uri := target.URI
		sqlStr, args, err := buildInsertSQL(target.Schema, table, payload)
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_payload", err.Error(), nil)
			return
		}
		rows, err := h.pgQueryRows(r.Context(), uri, pgRLSContext(projectID, keyRole, user), func() (string, []any) { return sqlStr, args })
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "insert_error", err.Error(), nil)
			return
		}
		for _, row := range rows {
			h.emitRealtimeEvent(r.Context(), projectID, table, "INSERT", row, nil, actorID)
		}
		httputil.WriteJSON(w, http.StatusCreated, map[string]any{
			"table": table, "mode": "live", "count": len(rows), "data": rows,
		})
		return
	}

	row, err := h.memInsert(projectID, table, payload)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_payload", err.Error(), nil)
		return
	}
	h.emitRealtimeEvent(r.Context(), projectID, table, "INSERT", row, nil, actorID)
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"table": table, "mode": "memory", "count": 1, "data": []map[string]any{row},
	})
}

func (h *Handler) handleRESTUpdate(w http.ResponseWriter, r *http.Request, projectID, table, keyRole string, user *EndUserClaims, spec restQuerySpec) {
	var payload map[string]any
	if err := httputil.DecodeJSON(r, &payload); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if ok, reason := h.checkTableRLS(r.Context(), projectID, table, "UPDATE", keyRole, user, payload); !ok {
		httputil.WriteError(w, r, http.StatusForbidden, "rls_denied", reason, nil)
		return
	}
	actorID := ""
	if user != nil {
		actorID = user.Sub
	}

	if target, ok := h.resolveTenantRESTTarget(r.Context(), projectID); ok {
		uri := target.URI
		sqlStr, args, err := buildUpdateSQL(target.Schema, table, payload, spec.Filters)
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_update", err.Error(), nil)
			return
		}
		rows, err := h.pgQueryRows(r.Context(), uri, pgRLSContext(projectID, keyRole, user), func() (string, []any) { return sqlStr, args })
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "update_error", err.Error(), nil)
			return
		}
		for _, row := range rows {
			h.emitRealtimeEvent(r.Context(), projectID, table, "UPDATE", row, nil, actorID)
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"table": table, "mode": "live", "count": len(rows), "data": rows,
		})
		return
	}

	updated, olds, err := h.memUpdate(projectID, table, payload, spec.Filters)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_update", err.Error(), nil)
		return
	}
	for i, row := range updated {
		h.emitRealtimeEvent(r.Context(), projectID, table, "UPDATE", row, olds[i], actorID)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"table": table, "mode": "memory", "count": len(updated), "data": updated,
	})
}

func (h *Handler) handleRESTDelete(w http.ResponseWriter, r *http.Request, projectID, table, keyRole string, user *EndUserClaims, spec restQuerySpec) {
	if ok, reason := h.checkTableRLS(r.Context(), projectID, table, "DELETE", keyRole, user, nil); !ok {
		httputil.WriteError(w, r, http.StatusForbidden, "rls_denied", reason, nil)
		return
	}
	actorID := ""
	if user != nil {
		actorID = user.Sub
	}

	if target, ok := h.resolveTenantRESTTarget(r.Context(), projectID); ok {
		uri := target.URI
		sqlStr, args, err := buildDeleteSQL(target.Schema, table, spec.Filters)
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_delete", err.Error(), nil)
			return
		}
		rows, err := h.pgQueryRows(r.Context(), uri, pgRLSContext(projectID, keyRole, user), func() (string, []any) { return sqlStr, args })
		if err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "delete_error", err.Error(), nil)
			return
		}
		for _, row := range rows {
			h.emitRealtimeEvent(r.Context(), projectID, table, "DELETE", nil, row, actorID)
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"table": table, "mode": "live", "count": len(rows), "data": rows,
		})
		return
	}

	deleted, err := h.memDelete(projectID, table, spec.Filters)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_delete", err.Error(), nil)
		return
	}
	for _, row := range deleted {
		h.emitRealtimeEvent(r.Context(), projectID, table, "DELETE", nil, row, actorID)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"table": table, "mode": "memory", "count": len(deleted), "data": deleted,
	})
}

func (h *Handler) filterRowsByRLS(ctx context.Context, projectID, table, cmd, keyRole string, user *EndUserClaims, rows []map[string]any) ([]map[string]any, bool) {
	if keyRole == "service_role" {
		return rows, false
	}
	if len(rows) == 0 {
		ok, _ := h.checkTableRLS(ctx, projectID, table, cmd, keyRole, user, nil)
		return rows, !ok
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if ok, _ := h.checkTableRLS(ctx, projectID, table, cmd, keyRole, user, row); ok {
			out = append(out, row)
		}
	}
	return out, len(out) == 0
}

func (h *Handler) emitRealtimeEvent(ctx context.Context, projectID, table, eventType string, record, oldRecord map[string]any, actorID string) {
	if record == nil {
		record = map[string]any{}
	}
	if oldRecord == nil {
		oldRecord = map[string]any{}
	}
	ev := domain.ProjectRealtimeEvent{
		ProjectID:   projectID,
		SchemaName:  "public",
		TableName:   table,
		EventType:   eventType,
		Record:      record,
		OldRecord:   oldRecord,
		ActorUserID: actorID,
		CreatedAt:   time.Now().UTC(),
	}
	if saved, err := h.Store.InsertProjectRealtimeEvent(ctx, ev); err == nil {
		ev = saved
	}
	h.broker().Publish(projectID, ev)
	if h.OnDBEvent != nil {
		h.OnDBEvent(ctx, projectID, table, eventType, record, oldRecord)
	}
}

type rlsSessionContext struct {
	ProjectID string
	UserID    string
	UserRole  string
}

func pgRLSContext(projectID, keyRole string, user *EndUserClaims) rlsSessionContext {
	role := keyRole
	if role == "" {
		role = "anon"
	}
	uid := ""
	if user != nil && user.Sub != "" {
		uid = user.Sub
		if user.Role != "" {
			role = user.Role
		} else if role == "anon" {
			role = "authenticated"
		}
	}
	return rlsSessionContext{ProjectID: projectID, UserID: uid, UserRole: role}
}

func (h *Handler) pgQueryRows(ctx context.Context, uri string, rls rlsSessionContext, build func() (string, []any)) ([]map[string]any, error) {
	conn, err := h.connectProjectPostgres(ctx, rls.ProjectID, uri)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)

	sqlStr, args := build()
	qCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	tx, err := conn.Begin(qCtx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(qCtx)

	// Transaction-scoped SET LOCAL (is_local = true) so pooled Postgres/Neon connections never leak identity.
	if _, err := tx.Exec(qCtx,
		`SELECT set_config('popdeploy.user_id', $1, true), set_config('popdeploy.user_role', $2, true), set_config('popdeploy.project_id', $3, true)`,
		rls.UserID, rls.UserRole, rls.ProjectID,
	); err != nil {
		return nil, err
	}

	rows, err := tx.Query(qCtx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	out, scanErr := scanPGXRows(rows)
	rows.Close()
	if scanErr != nil {
		return nil, scanErr
	}
	if err := tx.Commit(qCtx); err != nil {
		return nil, err
	}
	return out, nil
}

func scanPGXRows(rows pgx.Rows) ([]map[string]any, error) {
	fds := rows.FieldDescriptions()
	out := make([]map[string]any, 0)
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		m := make(map[string]any, len(fds))
		for i, fd := range fds {
			m[string(fd.Name)] = formatPGValue(vals[i])
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---------- In-Memory Fallback Table Store (Unit Tests & Memory Mode) ----------

func cloneRow(m map[string]any) map[string]any {
	c := make(map[string]any, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

func rowMatchesFilters(row map[string]any, filters []restFilter) bool {
	for _, f := range filters {
		raw, exists := row[f.Column]
		if !exists || raw == nil {
			return false
		}
		s := fmt.Sprint(raw)
		switch f.Op {
		case "eq":
			if s != f.Value {
				return false
			}
		case "neq":
			if s == f.Value {
				return false
			}
		case "ilike":
			pattern := strings.ReplaceAll(strings.ToLower(f.Value), "%", "")
			if !strings.Contains(strings.ToLower(s), pattern) {
				return false
			}
		case "gt", "lt":
			a, errA := strconv.ParseFloat(s, 64)
			b, errB := strconv.ParseFloat(f.Value, 64)
			if errA == nil && errB == nil {
				if f.Op == "gt" && !(a > b) {
					return false
				}
				if f.Op == "lt" && !(a < b) {
					return false
				}
			} else {
				if f.Op == "gt" && !(s > f.Value) {
					return false
				}
				if f.Op == "lt" && !(s < f.Value) {
					return false
				}
			}
		}
	}
	return true
}

func (h *Handler) memSelect(projectID, table string, spec restQuerySpec) []map[string]any {
	h.memMu.RLock()
	defer h.memMu.RUnlock()
	src := h.memTables[projectID][table]
	out := make([]map[string]any, 0)
	for _, r := range src {
		if rowMatchesFilters(r, spec.Filters) {
			out = append(out, cloneRow(r))
		}
	}
	if spec.OrderCol != "" {
		sort.SliceStable(out, func(i, j int) bool {
			a := fmt.Sprint(out[i][spec.OrderCol])
			b := fmt.Sprint(out[j][spec.OrderCol])
			if spec.OrderDir == "DESC" {
				return a > b
			}
			return a < b
		})
	}
	if spec.Offset >= len(out) {
		return []map[string]any{}
	}
	out = out[spec.Offset:]
	if len(out) > spec.Limit {
		out = out[:spec.Limit]
	}
	if len(spec.Columns) > 0 {
		projected := make([]map[string]any, len(out))
		for i, r := range out {
			p := make(map[string]any, len(spec.Columns))
			for _, col := range spec.Columns {
				p[col] = r[col]
			}
			projected[i] = p
		}
		return projected
	}
	return out
}

func (h *Handler) memInsert(projectID, table string, payload map[string]any) (map[string]any, error) {
	if len(payload) == 0 {
		return nil, fmt.Errorf("insert body must be a non-empty JSON object")
	}
	for k := range payload {
		if !identRe.MatchString(k) {
			return nil, fmt.Errorf("invalid column name %q", k)
		}
	}
	h.memMu.Lock()
	defer h.memMu.Unlock()
	if h.memTables == nil {
		h.memTables = make(map[string]map[string][]map[string]any)
	}
	if h.memTables[projectID] == nil {
		h.memTables[projectID] = make(map[string][]map[string]any)
	}
	row := cloneRow(payload)
	if _, ok := row["id"]; !ok {
		h.memSeq++
		row["id"] = h.memSeq
	}
	if _, ok := row["created_at"]; !ok {
		row["created_at"] = time.Now().UTC().Format(time.RFC3339)
	}
	h.memTables[projectID][table] = append(h.memTables[projectID][table], row)
	return cloneRow(row), nil
}

func (h *Handler) memUpdate(projectID, table string, payload map[string]any, filters []restFilter) ([]map[string]any, []map[string]any, error) {
	if len(payload) == 0 {
		return nil, nil, fmt.Errorf("update body must be a non-empty JSON object")
	}
	if len(filters) == 0 {
		return nil, nil, fmt.Errorf("PATCH requires at least one filter query parameter")
	}
	h.memMu.Lock()
	defer h.memMu.Unlock()
	rows := h.memTables[projectID][table]
	var updated, olds []map[string]any
	for i, r := range rows {
		if rowMatchesFilters(r, filters) {
			olds = append(olds, cloneRow(r))
			for k, v := range payload {
				if identRe.MatchString(k) {
					rows[i][k] = v
				}
			}
			updated = append(updated, cloneRow(rows[i]))
		}
	}
	return updated, olds, nil
}

func (h *Handler) memDelete(projectID, table string, filters []restFilter) ([]map[string]any, error) {
	if len(filters) == 0 {
		return nil, fmt.Errorf("DELETE requires at least one filter query parameter")
	}
	h.memMu.Lock()
	defer h.memMu.Unlock()
	rows := h.memTables[projectID][table]
	kept := make([]map[string]any, 0, len(rows))
	var deleted []map[string]any
	for _, r := range rows {
		if rowMatchesFilters(r, filters) {
			deleted = append(deleted, cloneRow(r))
		} else {
			kept = append(kept, r)
		}
	}
	if h.memTables[projectID] != nil {
		h.memTables[projectID][table] = kept
	}
	return deleted, nil
}
