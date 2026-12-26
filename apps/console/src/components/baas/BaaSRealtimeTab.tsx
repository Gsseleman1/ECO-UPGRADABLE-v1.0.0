"use client";

import React, { useEffect, useRef, useState } from "react";
import { Play, Radio, RefreshCw } from "lucide-react";
import type { ProjectRealtimeEvent } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { baasApi } from "@/lib/baas-api";
import { getApiBaseUrl } from "@/lib/api";

interface Props {
  orgId: string;
  projectId: string;
  activeRawKey: string;
  endUserToken: string;
  events: ProjectRealtimeEvent[];
  onRefreshEvents: () => Promise<void>;
}

export function BaaSRealtimeTab({
  orgId,
  projectId,
  activeRawKey,
  endUserToken,
  events,
  onRefreshEvents,
}: Props) {
  const [method, setMethod] = useState<"GET" | "POST" | "DELETE">("POST");
  const [table, setTable] = useState("orders");
  const [query, setQuery] = useState("limit=20");
  const [bodyText, setBodyText] = useState(JSON.stringify({ item: "Edge Pro Pack", total: 45000, status: "paid" }, null, 2));
  const [result, setResult] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [liveEvents, setLiveEvents] = useState<ProjectRealtimeEvent[]>([]);
  const [streaming, setStreaming] = useState(false);
  const esRef = useRef<EventSource | null>(null);

  useEffect(() => {
    return () => {
      if (esRef.current) {
        esRef.current.close();
        esRef.current = null;
      }
    };
  }, []);

  const toggleStream = () => {
    if (streaming) {
      esRef.current?.close();
      esRef.current = null;
      setStreaming(false);
      return;
    }
    if (apiClient.isDemoMode()) {
      setStreaming(true);
      return;
    }
    const key = activeRawKey;
    if (!key) {
      setError("Generate or paste an API key in the API Keys tab first to open a live SSE stream.");
      return;
    }
    const url = `${getApiBaseUrl()}/api/v1/baas/${projectId}/realtime/stream?table=${encodeURIComponent(table)}&apikey=${encodeURIComponent(key)}`;
    const es = new EventSource(url);
    es.addEventListener("postgres_changes", (ev: MessageEvent) => {
      try {
        const parsed = JSON.parse(ev.data) as ProjectRealtimeEvent;
        setLiveEvents((prev) => [parsed, ...prev].slice(0, 30));
      } catch {
        // ignore malformed frame
      }
    });
    esRef.current = es;
    setStreaming(true);
    setError("");
  };

  const runRequest = async () => {
    setBusy(true);
    setError("");
    try {
      const key = activeRawKey || baasApi.getDemoRawKey(projectId);
      let parsedBody: Record<string, unknown> | undefined;
      if (method === "POST") {
        parsedBody = JSON.parse(bodyText || "{}") as Record<string, unknown>;
      }
      const res = await baasApi.runRestPlayground(
        projectId,
        key,
        method,
        table.trim() || "orders",
        query,
        parsedBody,
        endUserToken || undefined
      );
      setResult(JSON.stringify(res, null, 2));
      await onRefreshEvents();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Auto-REST request failed");
    } finally {
      setBusy(false);
    }
  };

  const allEvents = [...liveEvents, ...events].filter(
    (ev, idx, arr) => arr.findIndex((x) => x.id === ev.id) === idx
  );

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4">
        <div>
          <h3 className="text-base font-semibold text-white">Auto-REST API Playground</h3>
          <p className="text-xs text-zinc-400">
            Test <code className="text-zinc-200">/api/v1/baas/{projectId}/rest/{table}</code> — every INSERT/DELETE triggers a Realtime event.
          </p>
        </div>

        {error && (
          <div className="rounded-lg border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200">
            {error}
          </div>
        )}

        <div className="grid grid-cols-3 gap-2">
          <select
            value={method}
            onChange={(e) => setMethod(e.target.value as "GET" | "POST" | "DELETE")}
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          >
            <option value="GET">GET</option>
            <option value="POST">POST</option>
            <option value="DELETE">DELETE</option>
          </select>
          <input
            value={table}
            onChange={(e) => setTable(e.target.value)}
            placeholder="table"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="status=eq.paid"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white font-mono focus:border-red-500 focus:outline-none"
          />
        </div>

        {method === "POST" && (
          <textarea
            rows={5}
            value={bodyText}
            onChange={(e) => setBodyText(e.target.value)}
            className="w-full rounded-lg border border-zinc-800 bg-black p-3 text-xs text-zinc-100 font-mono focus:border-red-500 focus:outline-none"
          />
        )}

        <button
          type="button"
          disabled={busy}
          onClick={runRequest}
          className="inline-flex items-center gap-2 rounded-lg bg-red-600 px-4 py-2 text-sm font-medium text-white hover:bg-red-500 disabled:opacity-50"
        >
          <Play className="h-4 w-4" />
          Run {method} Request
        </button>

        {result && (
          <pre className="max-h-64 overflow-auto rounded-lg border border-zinc-800 bg-black p-3 text-xs text-emerald-300 font-mono">
            {result}
          </pre>
        )}
      </div>

      <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <Radio className={streaming ? "h-4 w-4 text-red-500 animate-pulse" : "h-4 w-4 text-zinc-400"} />
              Realtime Change Stream
            </h3>
            <p className="text-xs text-zinc-400">Live SSE <code>postgres_changes</code> feed for {orgId && projectId}.</p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={toggleStream}
              className={
                streaming
                  ? "rounded-lg border border-red-500/50 bg-red-950/50 px-3 py-1.5 text-xs font-medium text-red-200"
                  : "rounded-lg border border-zinc-700 bg-black px-3 py-1.5 text-xs font-medium text-white hover:border-red-500"
              }
            >
              {streaming ? "Stop Stream" : "Connect SSE"}
            </button>
            <button
              type="button"
              onClick={() => void onRefreshEvents()}
              className="rounded-lg border border-zinc-800 bg-black p-1.5 text-zinc-300 hover:text-white"
              title="Refresh persisted events"
            >
              <RefreshCw className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div className="space-y-2 max-h-96 overflow-y-auto">
          {allEvents.length === 0 ? (
            <div className="rounded-lg border border-zinc-800 bg-black p-4 text-xs text-zinc-400">
              No realtime events yet. Run a POST or DELETE request on the left to watch live <code>postgres_changes</code> stream in.
            </div>
          ) : (
            allEvents.map((ev) => (
              <div key={ev.id} className="rounded-lg border border-zinc-800 bg-black p-3 space-y-1">
                <div className="flex items-center justify-between text-xs">
                  <div className="flex items-center gap-2">
                    <span className="rounded bg-red-600/20 border border-red-500/40 px-1.5 py-0.5 font-mono text-[10px] text-red-300">
                      {ev.event_type}
                    </span>
                    <span className="font-mono text-white">
                      {ev.schema_name}.{ev.table_name}
                    </span>
                  </div>
                  <span className="text-zinc-500 font-mono">#{ev.id}</span>
                </div>
                <pre className="overflow-x-auto text-[11px] text-zinc-300 font-mono">
                  {JSON.stringify(ev.event_type === "DELETE" ? ev.old_record : ev.record)}
                </pre>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
