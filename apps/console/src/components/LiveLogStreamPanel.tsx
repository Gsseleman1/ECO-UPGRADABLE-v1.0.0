"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { Pause, Play, Radio, Search, Terminal, Trash2, Zap } from "lucide-react";
import type { LiveLogEvent } from "@eco/shared-types";
import { apiClient } from "@/lib/api";

interface LiveLogStreamPanelProps {
  projectId: string;
  canWrite: boolean;
  onNotify: (msg: string, tone?: "success" | "info" | "error") => void;
  onError: (err: unknown, fallback?: string) => void;
}

const LEVELS: { value: "all" | "info" | "warn" | "error"; label: string }[] = [
  { value: "all", label: "All" },
  { value: "info", label: "Info" },
  { value: "warn", label: "Warn" },
  { value: "error", label: "Error" },
];

const DEMO_SAMPLE_EVENTS: Array<{ level: "info" | "warn" | "error"; source: string; message: string; status_code: number; path: string }> = [
  { level: "info", source: "cloudflare_edge", message: "GET /api/v1/health -> 200 OK (14.2ms)", status_code: 200, path: "/api/v1/health" },
  { level: "info", source: "uptime-monitor", message: "Uptime check OK: Edge API Health -> 200 (38ms)", status_code: 200, path: "/healthz" },
  { level: "warn", source: "runtime", message: "Cache miss on /api/products — origin revalidated (112.4ms)", status_code: 200, path: "/api/products" },
  { level: "info", source: "http", message: "POST /api/v1/webhooks/dispatch -> 202 Accepted (29.8ms)", status_code: 202, path: "/api/v1/webhooks/dispatch" },
];

function levelStyle(level: string): string {
  if (level === "error") return "border-red-500/40 bg-red-500/15 text-red-300";
  if (level === "warn") return "border-amber-500/40 bg-amber-500/15 text-amber-300";
  return "border-zinc-700 bg-zinc-900 text-zinc-300";
}

export function LiveLogStreamPanel({ projectId, canWrite, onNotify, onError }: LiveLogStreamPanelProps) {
  const [events, setEvents] = useState<LiveLogEvent[]>([]);
  const [paused, setPaused] = useState(false);
  const [connected, setConnected] = useState(false);
  const [autoScroll, setAutoScroll] = useState(true);
  const [level, setLevel] = useState<"all" | "info" | "warn" | "error">("all");
  const [search, setSearch] = useState("");
  const [emitting, setEmitting] = useState(false);

  const listRef = useRef<HTMLDivElement | null>(null);
  const pausedRef = useRef(paused);
  pausedRef.current = paused;

  useEffect(() => {
    setEvents([]);
    setConnected(false);

    if (apiClient.isDemoMode()) {
      setConnected(true);
      const initial: LiveLogEvent = {
        id: "demo_live_init_" + Date.now(),
        project_id: projectId,
        timestamp: new Date().toISOString(),
        level: "info",
        source: "cloudflare_edge",
        message: "Live log stream connected (Demo Mode) — streaming edge & monitor events",
        status_code: 200,
        path: "/logs/stream",
      };
      setEvents([initial]);
      let cursor = 0;
      const timer = setInterval(() => {
        if (pausedRef.current) return;
        const sample = DEMO_SAMPLE_EVENTS[cursor % DEMO_SAMPLE_EVENTS.length];
        cursor += 1;
        const ev: LiveLogEvent = {
          id: "demo_live_" + Date.now() + "_" + cursor,
          project_id: projectId,
          timestamp: new Date().toISOString(),
          level: sample.level,
          source: sample.source,
          message: sample.message,
          status_code: sample.status_code,
          duration_ms: Number((12 + Math.random() * 65).toFixed(1)),
          method: "GET",
          path: sample.path,
        };
        setEvents((prev) => [...prev.slice(-199), ev]);
      }, 3200);
      return () => clearInterval(timer);
    }

    const url = apiClient.getLiveLogStreamUrl(projectId);
    const es = new EventSource(url);

    es.addEventListener("connected", () => {
      setConnected(true);
    });

    es.addEventListener("log", (rawEvent) => {
      if (pausedRef.current) return;
      try {
        const parsed = JSON.parse((rawEvent as MessageEvent).data) as LiveLogEvent;
        setEvents((prev) => {
          if (prev.some((e) => e.id === parsed.id)) return prev;
          return [...prev.slice(-199), parsed];
        });
      } catch {
        // ignore malformed chunk
      }
    });

    es.onerror = () => {
      setConnected(false);
    };

    return () => {
      es.close();
    };
  }, [projectId]);

  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return events.filter((ev) => {
      if (level !== "all" && ev.level.toLowerCase() !== level) return false;
      if (needle) {
        const hay = [ev.message, ev.source, ev.path || "", ev.request_id || ""].join(" ").toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
  }, [events, level, search]);

  useEffect(() => {
    if (autoScroll && listRef.current) {
      listRef.current.scrollTop = listRef.current.scrollHeight;
    }
  }, [filtered, autoScroll]);

  const emitTestLog = async () => {
    if (!canWrite) return;
    setEmitting(true);
    try {
      const res = await apiClient.probeWorker(projectId, "/live-stream-probe");
      if (apiClient.isDemoMode()) {
        const ev: LiveLogEvent = {
          id: res.log.id || "probe_" + Date.now(),
          project_id: projectId,
          timestamp: res.log.created_at || new Date().toISOString(),
          level: res.log.level || "info",
          source: res.log.source || "runtime",
          message: res.log.message,
          status_code: res.log.status_code,
          duration_ms: res.log.duration_ms,
          method: res.log.method,
          path: res.log.path,
          request_id: res.log.ray_id,
        };
        setEvents((prev) => [...prev.slice(-199), ev]);
      }
      onNotify("Emitted live probe log event", "success");
    } catch (err) {
      onError(err, "Failed to emit live probe log");
    } finally {
      setEmitting(false);
    }
  };

  return (
    <div
      className="rounded-xl border border-[#27272a] bg-[#050506] p-5 space-y-4"
      data-testid="live-log-stream-panel"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <Terminal className="h-4 w-4 text-red-500" />
          <h2 className="text-sm font-semibold text-white">Live Log Stream (SSE)</h2>
          <span
            data-testid="live-stream-badge"
            className={
              "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[10px] font-semibold uppercase tracking-wider " +
              (!paused && connected
                ? "border-red-500/50 bg-red-500/15 text-red-400"
                : paused
                ? "border-zinc-700 bg-zinc-900 text-zinc-400"
                : "border-amber-500/40 bg-amber-500/10 text-amber-300")
            }
          >
            <span
              className={
                "h-1.5 w-1.5 rounded-full " +
                (!paused && connected ? "bg-red-500 animate-pulse" : paused ? "bg-zinc-500" : "bg-amber-400")
              }
            />
            {paused ? "PAUSED" : connected ? "LIVE" : "CONNECTING"}
          </span>
          <span className="font-mono text-[11px] text-zinc-500">{filtered.length} events</span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            data-testid="live-stream-pause-btn"
            onClick={() => setPaused((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 text-xs font-medium text-zinc-300 hover:border-zinc-600 hover:text-white"
          >
            {paused ? <Play className="h-3.5 w-3.5 text-red-400" /> : <Pause className="h-3.5 w-3.5" />}
            {paused ? "Resume" : "Pause"}
          </button>
          <button
            type="button"
            onClick={() => setAutoScroll((v) => !v)}
            className={
              "inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium " +
              (autoScroll
                ? "border-red-500/40 bg-red-500/10 text-red-300"
                : "border-[#27272a] bg-[#0a0a0c] text-zinc-400 hover:text-white")
            }
          >
            <Radio className="h-3.5 w-3.5" />
            Auto-scroll: {autoScroll ? "On" : "Off"}
          </button>
          <button
            type="button"
            onClick={() => setEvents([])}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#27272a] bg-[#0a0a0c] px-2.5 py-1.5 text-xs font-medium text-zinc-400 hover:border-zinc-600 hover:text-white"
          >
            <Trash2 className="h-3.5 w-3.5" />
            Clear
          </button>
          {canWrite && (
            <button
              type="button"
              data-testid="emit-test-log-btn"
              disabled={emitting}
              onClick={emitTestLog}
              className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              <Zap className="h-3.5 w-3.5" />
              {emitting ? "Probing..." : "Emit Test Log / Probe"}
            </button>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div className="flex items-center rounded-lg border border-[#27272a] bg-[#0a0a0c] p-0.5">
          {LEVELS.map((lv) => (
            <button
              key={lv.value}
              type="button"
              onClick={() => setLevel(lv.value)}
              className={
                "rounded-md px-2.5 py-1 text-xs font-medium transition-colors " +
                (level === lv.value ? "bg-red-600 text-white" : "text-zinc-400 hover:text-white")
              }
            >
              {lv.label}
            </button>
          ))}
        </div>
        <div className="relative flex-1 min-w-[200px]">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter live stream by message, path, or source..."
            className="w-full rounded-lg border border-[#27272a] bg-[#0a0a0c] py-1.5 pl-8 pr-3 text-xs text-white placeholder:text-zinc-500 focus:border-red-500 focus:outline-none"
          />
        </div>
      </div>

      <div
        ref={listRef}
        data-testid="live-log-stream-terminal"
        className="h-64 overflow-y-auto rounded-lg border border-[#1f1f23] bg-[#030304] p-3 font-mono text-[11px] leading-relaxed"
      >
        {filtered.length === 0 ? (
          <div className="flex h-full items-center justify-center text-zinc-500">
            Waiting for live log events... Click &ldquo;Emit Test Log / Probe&rdquo; to trigger an event.
          </div>
        ) : (
          <div className="space-y-1.5">
            {filtered.map((ev) => (
              <div
                key={ev.id}
                className="flex flex-wrap items-baseline gap-2 border-b border-zinc-900/70 pb-1 last:border-0"
              >
                <span className="shrink-0 text-zinc-500">
                  {new Date(ev.timestamp).toLocaleTimeString()}
                </span>
                <span className={"shrink-0 rounded border px-1.5 py-0.2 text-[10px] uppercase " + levelStyle(ev.level)}>
                  {ev.level}
                </span>
                <span className="shrink-0 rounded border border-zinc-800 bg-zinc-950 px-1.5 py-0.2 text-[10px] text-zinc-400">
                  {ev.source}
                </span>
                {ev.status_code ? (
                  <span className={ev.status_code >= 500 ? "text-red-400 font-semibold" : "text-zinc-400"}>
                    HTTP {ev.status_code}
                  </span>
                ) : null}
                <span className="break-all text-zinc-200">{ev.message}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
