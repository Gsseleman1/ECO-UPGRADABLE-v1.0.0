"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Bookmark,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clock,
  Code2,
  Database,
  Download,
  KeyRound,
  Play,
  RefreshCw,
  Save,
  Search,
  ShieldCheck,
  ShieldOff,
  Table2,
  Trash2,
} from "lucide-react";
import type {
  DatabaseInstance,
  SQLQueryHistoryEntry,
  SQLQueryResponse,
  SQLSavedQuery,
  SQLSchemaResponse,
  SQLTableInfo,
  SQLTableRowsResponse,
} from "@eco/shared-types";
import { apiClient, ApiClientError } from "@/lib/api";
import { ActionButton } from "@/components/ui";

interface SqlStudioPanelProps {
  projectId: string;
  databases: DatabaseInstance[];
  selectedDatabaseId: string;
  onSelectDatabase: (dbId: string) => void;
  onNotify: (title: string, kind?: "success" | "error" | "info", detail?: string) => void;
}

type WorkspaceMode = "editor" | "table";
type BottomTab = "saved" | "history";

const QUICK_CHIPS: { label: string; sql: string }[] = [
  {
    label: "Create table",
    sql: "CREATE TABLE IF NOT EXISTS public.notes (\n  id bigserial PRIMARY KEY,\n  body text NOT NULL,\n  created_at timestamptz NOT NULL DEFAULT now()\n);",
  },
  {
    label: "List tables",
    sql: "SELECT table_schema, table_name, table_type\nFROM information_schema.tables\nWHERE table_schema NOT IN ('pg_catalog', 'information_schema')\nORDER BY table_schema, table_name;",
  },
  {
    label: "Table sizes",
    sql: "SELECT schemaname AS schema, relname AS table_name, pg_size_pretty(pg_total_relation_size(relid)) AS total_size\nFROM pg_catalog.pg_statio_user_tables\nORDER BY pg_total_relation_size(relid) DESC\nLIMIT 25;",
  },
  {
    label: "Row counts",
    sql: "SELECT schemaname AS schema, relname AS table_name, n_live_tup AS estimated_rows\nFROM pg_stat_user_tables\nORDER BY n_live_tup DESC\nLIMIT 25;",
  },
  {
    label: "Current time & version",
    sql: "SELECT NOW() AS server_time, version() AS postgres_version;",
  },
];

function formatCell(val: unknown): string {
  if (val === null || val === undefined) return "NULL";
  if (typeof val === "object") {
    try {
      return JSON.stringify(val);
    } catch {
      return String(val);
    }
  }
  return String(val);
}

function downloadFile(filename: string, content: string, mime: string) {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

function exportRowsAsCSV(columns: string[], rows: Record<string, unknown>[], filename: string) {
  const escape = (v: unknown) => {
    const s = v === null || v === undefined ? "" : typeof v === "object" ? JSON.stringify(v) : String(v);
    if (s.includes(",") || s.includes('"') || s.includes("\n")) {
      return '"' + s.replace(/"/g, '""') + '"';
    }
    return s;
  };
  const header = columns.map(escape).join(",");
  const body = rows.map((r) => columns.map((c) => escape(r[c])).join(",")).join("\n");
  downloadFile(filename, header + "\n" + body, "text/csv;charset=utf-8");
}

function exportRowsAsJSON(rows: Record<string, unknown>[], filename: string) {
  downloadFile(filename, JSON.stringify(rows, null, 2), "application/json;charset=utf-8");
}

export function SqlStudioPanel({
  projectId,
  databases,
  selectedDatabaseId,
  onSelectDatabase,
  onNotify,
}: SqlStudioPanelProps) {
  const activeDb = useMemo(
    () => databases.find((d) => d.id === selectedDatabaseId) || databases[0] || null,
    [databases, selectedDatabaseId]
  );

  const [mode, setMode] = useState<WorkspaceMode>("editor");
  const [bottomTab, setBottomTab] = useState<BottomTab>("saved");

  // Schema explorer state
  const [schemaData, setSchemaData] = useState<SQLSchemaResponse | null>(null);
  const [schemaLoading, setSchemaLoading] = useState(false);
  const [schemaError, setSchemaError] = useState<string | null>(null);
  const [tableFilter, setTableFilter] = useState("");
  const [expandedTables, setExpandedTables] = useState<Record<string, boolean>>({});

  // SQL Editor state
  const [sqlText, setSqlText] = useState("SELECT NOW() AS server_time, version() AS postgres_version;");
  const [readOnly, setReadOnly] = useState(true);
  const [running, setRunning] = useState(false);
  const [queryResult, setQueryResult] = useState<SQLQueryResponse | null>(null);
  const [queryError, setQueryError] = useState<string | null>(null);

  // Save query inline state
  const [saveOpen, setSaveOpen] = useState(false);
  const [saveName, setSaveName] = useState("");
  const [savingQuery, setSavingQuery] = useState(false);

  // Table Browser state
  const [browseTarget, setBrowseTarget] = useState<{ schema: string; table: string } | null>(null);
  const [tableRows, setTableRows] = useState<SQLTableRowsResponse | null>(null);
  const [tableLoading, setTableLoading] = useState(false);
  const [tableError, setTableError] = useState<string | null>(null);
  const [pageLimit, setPageLimit] = useState(50);
  const [pageOffset, setPageOffset] = useState(0);
  const [orderBy, setOrderBy] = useState("");
  const [orderDir, setOrderDir] = useState<"asc" | "desc">("asc");

  // Saved Queries & History
  const [savedQueries, setSavedQueries] = useState<SQLSavedQuery[]>([]);
  const [history, setHistory] = useState<SQLQueryHistoryEntry[]>([]);

  const loadMetadata = useCallback(async () => {
    if (!projectId || !activeDb) return;
    setSchemaLoading(true);
    setSchemaError(null);
    try {
      const [schema, saved, hist] = await Promise.all([
        apiClient.getSQLSchema(projectId, activeDb.id),
        apiClient.listSQLSavedQueries(projectId, activeDb.id),
        apiClient.listSQLHistory(projectId, activeDb.id),
      ]);
      setSchemaData(schema);
      setSavedQueries(saved);
      setHistory(hist);
      if (schema.tables.length > 0) {
        const firstKey = schema.tables[0].schema + "." + schema.tables[0].name;
        setExpandedTables((prev) => (Object.keys(prev).length === 0 ? { [firstKey]: true } : prev));
      }
    } catch (err) {
      const msg = err instanceof ApiClientError ? err.message : "Failed to load database schema";
      setSchemaError(msg);
    } finally {
      setSchemaLoading(false);
    }
  }, [projectId, activeDb]);

  useEffect(() => {
    setQueryResult(null);
    setQueryError(null);
    setTableRows(null);
    setBrowseTarget(null);
    void loadMetadata();
  }, [loadMetadata]);

  const loadTableData = useCallback(
    async (schema: string, table: string, opts?: { limit?: number; offset?: number; order_by?: string; order_dir?: "asc" | "desc" }) => {
      if (!projectId || !activeDb) return;
      setTableLoading(true);
      setTableError(null);
      try {
        const res = await apiClient.getSQLTableRows(projectId, activeDb.id, schema, table, {
          limit: opts?.limit ?? pageLimit,
          offset: opts?.offset ?? pageOffset,
          order_by: opts?.order_by ?? orderBy,
          order_dir: opts?.order_dir ?? orderDir,
        });
        setTableRows(res);
      } catch (err) {
        const msg = err instanceof ApiClientError ? err.message : "Failed to load table rows";
        setTableError(msg);
      } finally {
        setTableLoading(false);
      }
    },
    [projectId, activeDb, pageLimit, pageOffset, orderBy, orderDir]
  );

  const openBrowseTable = (t: SQLTableInfo) => {
    setBrowseTarget({ schema: t.schema, table: t.name });
    setPageOffset(0);
    setOrderBy("");
    setOrderDir("asc");
    setMode("table");
    void loadTableData(t.schema, t.name, { limit: pageLimit, offset: 0, order_by: "", order_dir: "asc" });
  };

  const openQueryTable = (t: SQLTableInfo) => {
    const q = 'SELECT * FROM "' + t.schema + '"."' + t.name + '" LIMIT 50;';
    setSqlText(q);
    setMode("editor");
  };

  const handleRunQuery = async () => {
    if (!projectId || !activeDb) return;
    const trimmed = sqlText.trim();
    if (!trimmed) {
      setQueryError("Enter a SQL statement before running.");
      return;
    }
    setRunning(true);
    setQueryError(null);
    try {
      const res = await apiClient.runSQLQuery(projectId, activeDb.id, {
        sql: trimmed,
        read_only: readOnly,
        max_rows: 200,
      });
      setQueryResult(res);
      const hist = await apiClient.listSQLHistory(projectId, activeDb.id);
      setHistory(hist);
      if (!readOnly) {
        // Refresh schema in case DDL ran
        void apiClient.getSQLSchema(projectId, activeDb.id).then(setSchemaData).catch(() => {});
      }
    } catch (err) {
      const msg = err instanceof ApiClientError ? err.message : "SQL query execution failed";
      setQueryError(msg);
      void apiClient.listSQLHistory(projectId, activeDb.id).then(setHistory).catch(() => {});
    } finally {
      setRunning(false);
    }
  };

  const handleSaveQuery = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!projectId || !activeDb) return;
    const name = saveName.trim();
    const sql = sqlText.trim();
    if (!name || !sql) return;
    setSavingQuery(true);
    try {
      const saved = await apiClient.saveSQLQuery(projectId, activeDb.id, { name, query_sql: sql });
      setSavedQueries((prev) => [saved, ...prev.filter((q) => q.id !== saved.id)]);
      setSaveName("");
      setSaveOpen(false);
      setBottomTab("saved");
      onNotify("Query saved", "success", saved.name);
    } catch (err) {
      onNotify("Could not save query", "error", err instanceof ApiClientError ? err.message : undefined);
    } finally {
      setSavingQuery(false);
    }
  };

  const handleDeleteSaved = async (q: SQLSavedQuery) => {
    if (!projectId || !activeDb) return;
    try {
      await apiClient.deleteSQLSavedQuery(projectId, activeDb.id, q.id);
      setSavedQueries((prev) => prev.filter((item) => item.id !== q.id));
      onNotify("Saved query removed", "info", q.name);
    } catch (err) {
      onNotify("Delete failed", "error", err instanceof ApiClientError ? err.message : undefined);
    }
  };

  const handleSortColumn = (col: string) => {
    if (!browseTarget) return;
    const nextDir: "asc" | "desc" = orderBy === col && orderDir === "asc" ? "desc" : "asc";
    setOrderBy(col);
    setOrderDir(nextDir);
    setPageOffset(0);
    void loadTableData(browseTarget.schema, browseTarget.table, {
      limit: pageLimit,
      offset: 0,
      order_by: col,
      order_dir: nextDir,
    });
  };

  const handlePageChange = (nextOffset: number) => {
    if (!browseTarget) return;
    const safeOffset = Math.max(0, nextOffset);
    setPageOffset(safeOffset);
    void loadTableData(browseTarget.schema, browseTarget.table, {
      limit: pageLimit,
      offset: safeOffset,
      order_by: orderBy,
      order_dir: orderDir,
    });
  };

  const filteredTables = useMemo(() => {
    const list = schemaData?.tables || [];
    const q = tableFilter.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (t) =>
        t.name.toLowerCase().includes(q) ||
        t.schema.toLowerCase().includes(q) ||
        t.columns.some((c) => c.name.toLowerCase().includes(q))
    );
  }, [schemaData, tableFilter]);

  if (!activeDb) {
    return (
      <div className="rounded-xl border border-[#27272a] bg-[#0a0a0c] p-8 text-center">
        <Database className="mx-auto h-6 w-6 text-zinc-500" />
        <p className="mt-2 text-sm font-medium text-zinc-200">No database available for SQL Studio</p>
        <p className="mt-1 text-xs text-zinc-500">Provision a Postgres 17 instance first to explore tables and run SQL queries.</p>
      </div>
    );
  }

  return (
    <div data-testid="sql-studio-panel" className="space-y-4">
      {/* Top Studio Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[#27272a] bg-[#0a0a0c] px-4 py-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <Database className="h-4 w-4 text-red-500" />
            <span className="text-xs font-semibold uppercase tracking-wider text-zinc-400">SQL Studio</span>
          </div>
          <select
            aria-label="Select database"
            data-testid="sql-db-select"
            value={activeDb.id}
            onChange={(e) => onSelectDatabase(e.target.value)}
            className="rounded-lg border border-[#27272a] bg-[#050506] px-2.5 py-1.5 font-mono text-xs text-zinc-100 focus:border-red-500 focus:outline-none"
          >
            {databases.map((db) => (
              <option key={db.id} value={db.id}>
                {db.name} (PG {db.version})
              </option>
            ))}
          </select>
          {schemaData && (
            <span
              data-testid="sql-mode-badge"
              className={
                "rounded-full border px-2.5 py-0.5 font-mono text-[10px] font-semibold " +
                (schemaData.mode === "live"
                  ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
                  : "border-zinc-700 bg-zinc-900 text-zinc-300")
              }
            >
              {schemaData.mode === "live" ? "Live Postgres" : "Demo SQL Engine"}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-lg border border-[#27272a] bg-[#050506] p-0.5">
            <button
              type="button"
              data-testid="sql-mode-editor"
              onClick={() => setMode("editor")}
              className={
                "inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-xs font-medium transition-colors " +
                (mode === "editor" ? "bg-red-600 text-white" : "text-zinc-400 hover:text-zinc-100")
              }
            >
              <Code2 className="h-3.5 w-3.5" /> SQL Editor
            </button>
            <button
              type="button"
              data-testid="sql-mode-table"
              onClick={() => setMode("table")}
              className={
                "inline-flex items-center gap-1.5 rounded-md px-3 py-1 text-xs font-medium transition-colors " +
                (mode === "table" ? "bg-red-600 text-white" : "text-zinc-400 hover:text-zinc-100")
              }
            >
              <Table2 className="h-3.5 w-3.5" /> Table Data
              {browseTarget && <span className="font-mono text-[10px] opacity-80">({browseTarget.table})</span>}
            </button>
          </div>
          <ActionButton size="sm" variant="secondary" loading={schemaLoading} onClick={() => void loadMetadata()}>
            <RefreshCw className="h-3.5 w-3.5" /> Refresh
          </ActionButton>
        </div>
      </div>

      {/* Main Grid: Schema Explorer Sidebar + Workspace */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        {/* Left Sidebar: Schema Explorer */}
        <aside className="flex flex-col rounded-xl border border-[#27272a] bg-[#0a0a0c] lg:col-span-4 xl:col-span-3">
          <div className="border-b border-[#27272a] p-3">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-zinc-200">Schema Explorer</span>
              <span className="font-mono text-[10px] text-zinc-500">
                {schemaData ? schemaData.tables.length + " tables" : "—"}
              </span>
            </div>
            <div className="relative mt-2">
              <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-zinc-500" />
              <input
                type="text"
                value={tableFilter}
                onChange={(e) => setTableFilter(e.target.value)}
                placeholder="Filter tables or columns..."
                className="w-full rounded-lg border border-[#27272a] bg-[#050506] py-1.5 pl-8 pr-2.5 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-red-500 focus:outline-none"
              />
            </div>
          </div>

          <div data-testid="sql-schema-list" className="max-h-[560px] flex-1 overflow-y-auto p-2 space-y-1.5">
            {schemaError && (
              <div className="rounded-lg border border-red-500/30 bg-red-500/10 p-2.5 text-xs text-red-300">
                {schemaError}
              </div>
            )}
            {schemaLoading && !schemaData && (
              <div className="p-3 text-center font-mono text-xs text-zinc-500">Introspecting schema...</div>
            )}
            {!schemaLoading && filteredTables.length === 0 && !schemaError && (
              <div className="p-4 text-center text-xs text-zinc-500">No matching tables found.</div>
            )}
            {filteredTables.map((t) => {
              const key = t.schema + "." + t.name;
              const isOpen = Boolean(expandedTables[key]);
              return (
                <div key={key} className="rounded-lg border border-[#27272a]/80 bg-[#050506]">
                  <div className="flex items-center justify-between gap-1 px-2.5 py-2">
                    <button
                      type="button"
                      onClick={() => setExpandedTables((prev) => ({ ...prev, [key]: !prev[key] }))}
                      className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
                    >
                      {isOpen ? (
                        <ChevronDown className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                      ) : (
                        <ChevronRight className="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                      )}
                      <Table2 className="h-3.5 w-3.5 shrink-0 text-red-400" />
                      <span className="truncate font-mono text-xs font-medium text-zinc-100">
                        {t.schema !== "public" ? t.schema + "." : ""}
                        {t.name}
                      </span>
                    </button>
                    <span className="shrink-0 rounded bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                      ~{t.row_estimate}
                    </span>
                  </div>

                  <div className="flex items-center gap-1.5 border-t border-[#27272a]/60 px-2.5 py-1.5">
                    <button
                      type="button"
                      data-testid={"sql-browse-" + t.name}
                      onClick={() => openBrowseTable(t)}
                      className="rounded border border-[#27272a] bg-zinc-950 px-2 py-0.5 text-[10px] font-medium text-zinc-300 hover:border-red-500/50 hover:text-white"
                    >
                      Browse Rows
                    </button>
                    <button
                      type="button"
                      data-testid={"sql-query-" + t.name}
                      onClick={() => openQueryTable(t)}
                      className="rounded border border-[#27272a] bg-zinc-950 px-2 py-0.5 text-[10px] font-medium text-zinc-300 hover:border-red-500/50 hover:text-white"
                    >
                      Query
                    </button>
                  </div>

                  {isOpen && t.columns.length > 0 && (
                    <div className="border-t border-[#27272a]/60 px-2.5 py-2 space-y-1">
                      {t.columns.map((col) => (
                        <div key={col.name} className="flex items-center justify-between gap-2 font-mono text-[11px]">
                          <span className="flex items-center gap-1 truncate text-zinc-200">
                            {col.is_primary_key && (
                              <span title="Primary Key" className="inline-flex items-center gap-0.5 rounded bg-red-500/15 px-1 text-[9px] font-semibold text-red-300">
                                <KeyRound className="h-2.5 w-2.5" /> PK
                              </span>
                            )}
                            <span className="truncate">{col.name}</span>
                          </span>
                          <span className="shrink-0 text-[10px] text-zinc-500">
                            {col.data_type}
                            {col.is_nullable ? "?" : ""}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </aside>

        {/* Main Workspace */}
        <section className="space-y-4 lg:col-span-8 xl:col-span-9">
          {mode === "editor" ? (
            <div className="rounded-xl border border-[#27272a] bg-[#0a0a0c] p-4 space-y-3">
              {/* Quick Chips + Read-Only Guard */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  {QUICK_CHIPS.map((chip) => (
                    <button
                      key={chip.label}
                      type="button"
                      onClick={() => setSqlText(chip.sql)}
                      className="rounded-full border border-[#27272a] bg-[#050506] px-2.5 py-1 text-[11px] text-zinc-300 hover:border-red-500/50 hover:text-white"
                    >
                      {chip.label}
                    </button>
                  ))}
                </div>

                <button
                  type="button"
                  data-testid="sql-readonly-toggle"
                  onClick={() => setReadOnly((r) => !r)}
                  className={
                    "inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors " +
                    (readOnly
                      ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/15"
                      : "border-red-500/60 bg-red-500/15 text-red-300 hover:bg-red-500/20")
                  }
                >
                  {readOnly ? (
                    <>
                      <ShieldCheck className="h-3.5 w-3.5" /> Read-Only: ON (click to allow DDL/writes)
                    </>
                  ) : (
                    <>
                      <ShieldOff className="h-3.5 w-3.5" /> Read-Only: OFF (DDL/writes allowed)
                    </>
                  )}
                </button>
              </div>

              {!readOnly && (
                <div className="flex items-center gap-2 rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-xs text-red-200">
                  <AlertTriangle className="h-4 w-4 shrink-0 text-red-400" />
                  <span>
                    <strong>Write Mode enabled:</strong> DDL and DML statements (<code className="font-mono">INSERT</code>,{" "}
                    <code className="font-mono">UPDATE</code>, <code className="font-mono">DELETE</code>,{" "}
                    <code className="font-mono">ALTER</code>) will commit directly to <strong>{activeDb.name}</strong>.
                  </span>
                </div>
              )}

              {/* Monospace SQL Editor */}
              <textarea
                data-testid="sql-editor-textarea"
                value={sqlText}
                onChange={(e) => setSqlText(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                    e.preventDefault();
                    void handleRunQuery();
                  }
                }}
                rows={7}
                spellCheck={false}
                placeholder="Write a PostgreSQL query... (Cmd/Ctrl + Enter to run)"
                className="w-full resize-y rounded-lg border border-[#27272a] bg-[#050506] p-3 font-mono text-xs leading-relaxed text-zinc-100 placeholder:text-zinc-600 focus:border-red-500 focus:outline-none"
              />

              {/* Action Bar */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <ActionButton
                    data-testid="sql-run-btn"
                    loading={running}
                    onClick={() => void handleRunQuery()}
                  >
                    <Play className="h-3.5 w-3.5" /> Run Query
                  </ActionButton>
                  <button
                    type="button"
                    data-testid="sql-readonly-toggle-run"
                    onClick={() => setReadOnly((r) => !r)}
                    className={
                      "inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors " +
                      (readOnly
                        ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/15"
                        : "border-red-500/60 bg-red-500/15 text-red-300 hover:bg-red-500/20")
                    }
                  >
                    {readOnly ? "Read-Only: ON (click to allow DDL/writes)" : "Read-Only: OFF (DDL/writes allowed)"}
                  </button>
                  <ActionButton
                    size="sm"
                    variant="secondary"
                    data-testid="sql-save-toggle-btn"
                    onClick={() => setSaveOpen((o) => !o)}
                  >
                    <Save className="h-3.5 w-3.5" /> Save Query
                  </ActionButton>
                  <span className="hidden font-mono text-[10px] text-zinc-500 sm:inline">⌘/Ctrl + Enter</span>
                </div>

                {queryResult && (
                  <div className="flex flex-wrap items-center gap-2">
                    <span data-testid="sql-result-meta" className="font-mono text-[11px] text-zinc-400">
                      {queryResult.row_count} {queryResult.row_count === 1 ? "row" : "rows"} · {queryResult.duration_ms} ms
                      {queryResult.command_tag ? " · " + queryResult.command_tag : ""}
                    </span>
                    {queryResult.truncated && (
                      <span className="rounded border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 font-mono text-[10px] text-amber-300">
                        truncated
                      </span>
                    )}
                    {queryResult.rows.length > 0 && (
                      <>
                        <button
                          type="button"
                          onClick={() => exportRowsAsCSV(queryResult.columns, queryResult.rows, activeDb.name + "-query.csv")}
                          className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-[#050506] px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-500 hover:text-white"
                        >
                          <Download className="h-3 w-3" /> CSV
                        </button>
                        <button
                          type="button"
                          onClick={() => exportRowsAsJSON(queryResult.rows, activeDb.name + "-query.json")}
                          className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-[#050506] px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-500 hover:text-white"
                        >
                          <Download className="h-3 w-3" /> JSON
                        </button>
                      </>
                    )}
                  </div>
                )}
              </div>

              {/* Inline Save Query Form */}
              {saveOpen && (
                <form onSubmit={handleSaveQuery} className="flex flex-wrap items-center gap-2 rounded-lg border border-[#27272a] bg-[#050506] p-3">
                  <input
                    type="text"
                    required
                    data-testid="sql-save-name-input"
                    value={saveName}
                    onChange={(e) => setSaveName(e.target.value)}
                    placeholder="Query name (e.g. Monthly Active Users)"
                    className="min-w-[220px] flex-1 rounded-md border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 text-xs text-zinc-100 focus:border-red-500 focus:outline-none"
                  />
                  <ActionButton size="sm" type="submit" data-testid="sql-save-confirm-btn" loading={savingQuery}>
                    <Bookmark className="h-3 w-3" /> Save
                  </ActionButton>
                  <ActionButton size="sm" variant="secondary" onClick={() => setSaveOpen(false)}>
                    Cancel
                  </ActionButton>
                </form>
              )}

              {/* SQL Execution Error Banner */}
              {queryError && (
                <div
                  data-testid="sql-error-banner"
                  className="flex items-start gap-2 rounded-lg border border-red-500/50 bg-red-500/10 p-3 text-xs text-red-200"
                >
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-red-400" />
                  <div className="font-mono break-all">{queryError}</div>
                </div>
              )}

              {/* Results Grid */}
              {queryResult && (
                <div data-testid="sql-results-grid" className="overflow-x-auto rounded-lg border border-[#27272a] bg-[#050506]">
                  {queryResult.columns.length === 0 ? (
                    <div className="p-4 font-mono text-xs text-zinc-400">
                      Statement completed ({queryResult.command_tag || "OK"}) in {queryResult.duration_ms} ms.
                    </div>
                  ) : (
                    <table className="w-full border-collapse text-left font-mono text-xs">
                      <thead>
                        <tr className="border-b border-[#27272a] bg-[#111113] text-[11px] text-zinc-300">
                          {queryResult.columns.map((col) => (
                            <th key={col} className="whitespace-nowrap px-3 py-2 font-semibold">
                              {col}
                            </th>
                          ))}
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[#27272a]/70">
                        {queryResult.rows.length === 0 ? (
                          <tr>
                            <td colSpan={queryResult.columns.length} className="px-3 py-6 text-center text-zinc-500">
                              Query returned 0 rows.
                            </td>
                          </tr>
                        ) : (
                          queryResult.rows.map((row, idx) => (
                            <tr key={idx} className="hover:bg-zinc-900/60">
                              {queryResult.columns.map((col) => {
                                const v = row[col];
                                const isNull = v === null || v === undefined;
                                return (
                                  <td
                                    key={col}
                                    className={
                                      "max-w-[320px] truncate whitespace-nowrap px-3 py-1.5 " +
                                      (isNull ? "italic text-zinc-600" : "text-zinc-100")
                                    }
                                    title={formatCell(v)}
                                  >
                                    {formatCell(v)}
                                  </td>
                                );
                              })}
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  )}
                </div>
              )}
            </div>
          ) : (
            /* Table Data Browser Mode */
            <div className="rounded-xl border border-[#27272a] bg-[#0a0a0c] p-4 space-y-3">
              {!browseTarget ? (
                <div className="py-10 text-center">
                  <Table2 className="mx-auto h-6 w-6 text-zinc-500" />
                  <p className="mt-2 text-sm font-medium text-zinc-200">Select a table from the Schema Explorer</p>
                  <p className="mt-1 text-xs text-zinc-500">Click &ldquo;Browse Rows&rdquo; on any table to inspect paginated, sortable records.</p>
                </div>
              ) : (
                <>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <Table2 className="h-4 w-4 text-red-400" />
                      <span className="font-mono text-sm font-semibold text-zinc-100">
                        {browseTarget.schema}.{browseTarget.table}
                      </span>
                      {tableRows && (
                        <span className="font-mono text-[11px] text-zinc-400">
                          showing {tableRows.row_count} of ~{tableRows.total_estimate} · {tableRows.duration_ms} ms
                        </span>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        aria-label="Rows per page"
                        value={pageLimit}
                        onChange={(e) => {
                          const nextLim = Number(e.target.value);
                          setPageLimit(nextLim);
                          setPageOffset(0);
                          void loadTableData(browseTarget.schema, browseTarget.table, {
                            limit: nextLim,
                            offset: 0,
                            order_by: orderBy,
                            order_dir: orderDir,
                          });
                        }}
                        className="rounded border border-[#27272a] bg-[#050506] px-2 py-1 font-mono text-[11px] text-zinc-200"
                      >
                        <option value={25}>25 / page</option>
                        <option value={50}>50 / page</option>
                        <option value={100}>100 / page</option>
                      </select>
                      {tableRows && tableRows.rows.length > 0 && (
                        <>
                          <button
                            type="button"
                            onClick={() => exportRowsAsCSV(tableRows.columns, tableRows.rows, browseTarget.table + ".csv")}
                            className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-[#050506] px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-500 hover:text-white"
                          >
                            <Download className="h-3 w-3" /> CSV
                          </button>
                          <button
                            type="button"
                            onClick={() => exportRowsAsJSON(tableRows.rows, browseTarget.table + ".json")}
                            className="inline-flex items-center gap-1 rounded border border-[#27272a] bg-[#050506] px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-500 hover:text-white"
                          >
                            <Download className="h-3 w-3" /> JSON
                          </button>
                        </>
                      )}
                    </div>
                  </div>

                  {tableError && (
                    <div className="rounded-lg border border-red-500/50 bg-red-500/10 p-3 font-mono text-xs text-red-200">
                      {tableError}
                    </div>
                  )}

                  <div data-testid="sql-table-browser-grid" className="overflow-x-auto rounded-lg border border-[#27272a] bg-[#050506]">
                    {tableLoading ? (
                      <div className="p-6 text-center font-mono text-xs text-zinc-500">Loading rows...</div>
                    ) : tableRows ? (
                      <table className="w-full border-collapse text-left font-mono text-xs">
                        <thead>
                          <tr className="border-b border-[#27272a] bg-[#111113] text-[11px] text-zinc-300">
                            {tableRows.columns.map((col) => (
                              <th key={col} className="whitespace-nowrap px-3 py-2 font-semibold">
                                <button
                                  type="button"
                                  onClick={() => handleSortColumn(col)}
                                  className="inline-flex items-center gap-1 hover:text-white"
                                >
                                  {col}
                                  {orderBy === col && (
                                    <span className="text-red-400">{orderDir === "asc" ? "↑" : "↓"}</span>
                                  )}
                                </button>
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[#27272a]/70">
                          {tableRows.rows.length === 0 ? (
                            <tr>
                              <td colSpan={Math.max(1, tableRows.columns.length)} className="px-3 py-6 text-center text-zinc-500">
                                No rows on this page.
                              </td>
                            </tr>
                          ) : (
                            tableRows.rows.map((row, idx) => (
                              <tr key={idx} className="hover:bg-zinc-900/60">
                                {tableRows.columns.map((col) => {
                                  const v = row[col];
                                  const isNull = v === null || v === undefined;
                                  return (
                                    <td
                                      key={col}
                                      className={
                                        "max-w-[320px] truncate whitespace-nowrap px-3 py-1.5 " +
                                        (isNull ? "italic text-zinc-600" : "text-zinc-100")
                                      }
                                      title={formatCell(v)}
                                    >
                                      {formatCell(v)}
                                    </td>
                                  );
                                })}
                              </tr>
                            ))
                          )}
                        </tbody>
                      </table>
                    ) : null}
                  </div>

                  {/* Pagination Footer */}
                  {tableRows && (
                    <div className="flex items-center justify-between pt-1 text-xs text-zinc-400">
                      <span className="font-mono text-[11px]">
                        Offset {pageOffset} · Page {Math.floor(pageOffset / pageLimit) + 1}
                      </span>
                      <div className="flex items-center gap-2">
                        <ActionButton
                          size="sm"
                          variant="secondary"
                          disabled={pageOffset === 0 || tableLoading}
                          onClick={() => handlePageChange(pageOffset - pageLimit)}
                        >
                          <ChevronLeft className="h-3.5 w-3.5" /> Prev
                        </ActionButton>
                        <ActionButton
                          size="sm"
                          variant="secondary"
                          disabled={tableRows.row_count < pageLimit || tableLoading}
                          onClick={() => handlePageChange(pageOffset + pageLimit)}
                        >
                          Next <ChevronRight className="h-3.5 w-3.5" />
                        </ActionButton>
                      </div>
                    </div>
                  )}
                </>
              )}
            </div>
          )}

          {/* Bottom Panel: Saved Queries & Query History */}
          <div className="rounded-xl border border-[#27272a] bg-[#0a0a0c] p-4 space-y-3">
            <div className="flex items-center gap-2 border-b border-[#27272a] pb-2">
              <button
                type="button"
                data-testid="sql-tab-saved"
                onClick={() => setBottomTab("saved")}
                className={
                  "inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium " +
                  (bottomTab === "saved" ? "bg-red-500/15 text-red-300" : "text-zinc-400 hover:text-zinc-200")
                }
              >
                <Bookmark className="h-3.5 w-3.5" /> Saved Queries ({savedQueries.length})
              </button>
              <button
                type="button"
                data-testid="sql-tab-history"
                onClick={() => setBottomTab("history")}
                className={
                  "inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium " +
                  (bottomTab === "history" ? "bg-red-500/15 text-red-300" : "text-zinc-400 hover:text-zinc-200")
                }
              >
                <Clock className="h-3.5 w-3.5" /> Query History ({history.length})
              </button>
            </div>

            {bottomTab === "saved" ? (
              savedQueries.length === 0 ? (
                <p className="py-3 text-xs text-zinc-500">No saved queries yet. Click &ldquo;Save Query&rdquo; in the editor to bookmark reusable SQL.</p>
              ) : (
                <div data-testid="sql-saved-list" className="divide-y divide-[#27272a]/70">
                  {savedQueries.map((q) => (
                    <div key={q.id} className="flex items-center justify-between gap-3 py-2">
                      <button
                        type="button"
                        onClick={() => {
                          setSqlText(q.query_sql);
                          setMode("editor");
                        }}
                        className="min-w-0 flex-1 text-left group"
                      >
                        <div className="text-xs font-medium text-zinc-100 group-hover:text-red-300">{q.name}</div>
                        <div className="truncate font-mono text-[11px] text-zinc-500">{q.query_sql}</div>
                      </button>
                      <button
                        type="button"
                        aria-label={"Delete " + q.name}
                        onClick={() => void handleDeleteSaved(q)}
                        className="rounded p-1.5 text-zinc-500 hover:bg-red-500/10 hover:text-red-400"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              )
            ) : history.length === 0 ? (
              <p className="py-3 text-xs text-zinc-500">No query executions recorded yet.</p>
            ) : (
              <div data-testid="sql-history-list" className="max-h-[260px] overflow-y-auto divide-y divide-[#27272a]/70">
                {history.map((h) => (
                  <button
                    key={h.id}
                    type="button"
                    onClick={() => {
                      setSqlText(h.query_sql);
                      setMode("editor");
                    }}
                    className="flex w-full items-center justify-between gap-3 py-2 text-left hover:bg-zinc-900/40 px-1.5 rounded"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="truncate font-mono text-[11px] text-zinc-200">{h.query_sql}</div>
                      {h.error_message && <div className="truncate font-mono text-[10px] text-red-400">{h.error_message}</div>}
                    </div>
                    <div className="flex shrink-0 items-center gap-2 font-mono text-[10px]">
                      <span
                        className={
                          "rounded px-1.5 py-0.5 " +
                          (h.status === "ok"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : "bg-red-500/15 text-red-300")
                        }
                      >
                        {h.status}
                      </span>
                      <span className="text-zinc-400">{h.row_count} rows</span>
                      <span className="text-zinc-500">{h.duration_ms} ms</span>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
