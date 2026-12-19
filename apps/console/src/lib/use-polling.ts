"use client";

import { useCallback, useEffect, useRef, useState } from "react";

export interface UsePollingOptions {
  /** Poll interval in ms while active (default 2500). */
  intervalMs?: number;
  /** Slower interval used when `active` is false (default 15000). Set 0 to stop polling while idle. */
  idleIntervalMs?: number;
  /** Whether there is active work (runs/jobs) that justifies fast polling. */
  active?: boolean;
  /** Disable polling entirely (e.g. while the page has no project). */
  enabled?: boolean;
  /** Run the callback immediately on mount / when deps change (default true). */
  immediate?: boolean;
}

export interface PollingState {
  lastUpdated: Date | null;
  /** Seconds since the last successful poll (null before the first). */
  secondsAgo: number | null;
  isPolling: boolean;
  paused: boolean;
  refreshing: boolean;
  error: string | null;
  refreshNow: () => Promise<void>;
  setPaused: (paused: boolean) => void;
  togglePaused: () => void;
}

/**
 * Reusable polling hook: configurable interval (fast while active, slow when idle),
 * manual refresh, pause/resume toggle, and a ticking "last updated Xs ago" counter.
 */
export function usePolling(callback: () => Promise<unknown> | unknown, options: UsePollingOptions = {}): PollingState {
  const { intervalMs = 2500, idleIntervalMs = 15000, active = true, enabled = true, immediate = true } = options;
  const cbRef = useRef(callback);
  cbRef.current = callback;

  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [secondsAgo, setSecondsAgo] = useState<number | null>(null);
  const [paused, setPaused] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inFlight = useRef(false);

  const refreshNow = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    setRefreshing(true);
    try {
      await cbRef.current();
      setLastUpdated(new Date());
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Refresh failed");
    } finally {
      inFlight.current = false;
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    if (!enabled || !immediate) return;
    void refreshNow();
  }, [enabled, immediate, refreshNow]);

  const effectiveInterval = active ? intervalMs : idleIntervalMs;

  useEffect(() => {
    if (!enabled || paused || effectiveInterval <= 0) return;
    const id = setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return;
      void refreshNow();
    }, effectiveInterval);
    return () => clearInterval(id);
  }, [enabled, paused, effectiveInterval, refreshNow]);

  useEffect(() => {
    if (!lastUpdated) {
      setSecondsAgo(null);
      return;
    }
    const tick = () => setSecondsAgo(Math.max(0, Math.round((Date.now() - lastUpdated.getTime()) / 1000)));
    tick();
    const id = setInterval(tick, 1000);
    return () => clearInterval(id);
  }, [lastUpdated]);

  return {
    lastUpdated,
    secondsAgo,
    isPolling: enabled && !paused && effectiveInterval > 0,
    paused,
    refreshing,
    error,
    refreshNow,
    setPaused,
    togglePaused: () => setPaused((p) => !p),
  };
}

export function formatLastUpdated(secondsAgo: number | null): string {
  if (secondsAgo === null) return "Not updated yet";
  if (secondsAgo < 1) return "Last updated just now";
  return "Last updated " + secondsAgo + "s ago";
}
