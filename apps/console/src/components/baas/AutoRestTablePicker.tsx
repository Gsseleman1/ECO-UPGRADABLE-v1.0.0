"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { Database, RefreshCw } from "lucide-react";
import { apiClient } from "@/lib/api";

export function AutoRestTablePicker({
  projectId,
  value,
  onChange,
}: {
  projectId: string;
  value: string;
  onChange: (table: string) => void;
}) {
  const [tables, setTables] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [noDatabase, setNoDatabase] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const dbs = await apiClient.listDatabases(projectId);
      const db = dbs[0];
      if (!db) {
        setNoDatabase(true);
        setTables([]);
        onChange("");
        return;
      }
      setNoDatabase(false);
      const schema = await apiClient.getSQLSchema(projectId, db.id);
      const names = (schema.tables || [])
        .filter((t) => (t.schema || "public") === "public")
        .map((t) => t.name)
        .filter(Boolean);
      setTables(names);
      if (names.length === 0) onChange("");
      else if (!names.includes(value)) onChange(names.includes("orders") ? "orders" : names[0]);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load tables");
    } finally {
      setLoading(false);
    }
    // value is read only to preserve a still-valid selection
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, onChange]);

  useEffect(() => {
    void load();
  }, [load]);

  if (loading) {
    return (
      <p data-testid="autorest-tables-loading" className="text-xs text-zinc-500">
        Loading public tables…
      </p>
    );
  }

  if (error) {
    return (
      <div className="rounded-lg border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200">
        {error}
        <button type="button" onClick={() => void load()} className="ml-2 underline">
          Retry
        </button>
      </div>
    );
  }

  if (noDatabase || tables.length === 0) {
    return (
      <div
        data-testid="autorest-empty-tables"
        className="rounded-lg border border-zinc-800 bg-black px-3 py-3 text-xs text-zinc-300"
      >
        <p className="flex items-center gap-2">
          <Database className="h-3.5 w-3.5 text-red-400" />
          {noDatabase
            ? "No database yet — provision Postgres, then create your first table in SQL Studio."
            : "No tables yet — create your first table in SQL Studio"}
        </p>
        <Link
          href="/databases"
          data-testid="autorest-open-sql-studio"
          className="mt-2 inline-flex rounded-md bg-red-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-red-500"
        >
          Open SQL Studio
        </Link>
      </div>
    );
  }

  return (
    <div className="flex items-center gap-2">
      <label className="sr-only" htmlFor="autorest-table-picker">
        Public table
      </label>
      <select
        id="autorest-table-picker"
        data-testid="autorest-table-picker"
        value={tables.includes(value) ? value : tables[0]}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 flex-1 rounded-lg border border-zinc-800 bg-black px-3 py-2 font-mono text-sm text-white focus:border-red-500 focus:outline-none"
      >
        {tables.map((name) => (
          <option key={name} value={name}>
            public.{name}
          </option>
        ))}
      </select>
      <button
        type="button"
        onClick={() => void load()}
        className="rounded-lg border border-zinc-800 bg-black p-2 text-zinc-300 hover:text-white"
        title="Refresh tables"
      >
        <RefreshCw className="h-3.5 w-3.5" />
      </button>
    </div>
  );
}
