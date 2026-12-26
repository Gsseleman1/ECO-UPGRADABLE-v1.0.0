"use client";

import React from "react";
import { AlertTriangle, RefreshCw, RotateCcw } from "lucide-react";

export interface ErrorBoundaryProps {
  children: React.ReactNode;
  /** Short label for the panel, shown in the fallback heading. */
  panelName?: string;
  /** Optional custom fallback renderer. */
  fallback?: (error: Error, reset: () => void) => React.ReactNode;
  onError?: (error: Error, info: React.ErrorInfo) => void;
}

interface ErrorBoundaryState {
  error: Error | null;
}

/**
 * Upgrade 39: reusable React error boundary styled in PopDeploy Black/Red/White.
 * Catches render errors in a console workspace panel so one broken panel cannot
 * blank the whole console shell.
 */
export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    if (this.props.onError) this.props.onError(error, info);
    if (typeof console !== "undefined") {
      console.error("[PopDeploy] panel render error" + (this.props.panelName ? " in " + this.props.panelName : ""), error, info?.componentStack);
    }
  }

  reset = () => {
    this.setState({ error: null });
  };

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    if (this.props.fallback) return this.props.fallback(error, this.reset);
    return <ErrorFallback error={error} onReset={this.reset} panelName={this.props.panelName} />;
  }
}

export function ErrorFallback({
  error,
  onReset,
  panelName,
  digest,
  fullPage = false,
}: {
  error?: (Error & { digest?: string }) | null;
  onReset?: () => void;
  panelName?: string;
  digest?: string;
  fullPage?: boolean;
}) {
  const ref = digest || error?.digest;
  return (
    <div
      role="alert"
      data-testid="error-boundary-fallback"
      className={
        (fullPage ? "flex min-h-screen items-center justify-center p-4 " : "my-4 ") +
        "w-full"
      }
    >
      <div className="mx-auto w-full max-w-xl rounded-2xl border border-red-600/40 bg-black p-6 text-white shadow-[0_0_40px_rgba(220,38,38,0.12)]">
        <div className="flex items-start gap-3">
          <div className="rounded-xl border border-red-600/40 bg-red-600/10 p-2">
            <AlertTriangle className="h-5 w-5 text-red-500" />
          </div>
          <div className="min-w-0 flex-1 space-y-2">
            <h2 className="text-base font-semibold text-white">
              {panelName ? panelName + " could not be displayed" : "Something went wrong in the PopDeploy console"}
            </h2>
            <p className="text-sm text-zinc-300">
              An unexpected error interrupted this view. Your projects, deployments and data are not affected.
              Try again, or reload the console if the problem continues.
            </p>
            {error?.message && (
              <p className="break-words rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-red-300">
                {error.message}
              </p>
            )}
            {ref && (
              <p className="text-[11px] text-zinc-500">
                Error reference: <code className="break-all text-zinc-300">{ref}</code>
              </p>
            )}
            <div className="flex flex-wrap gap-2 pt-2">
              {onReset && (
                <button
                  type="button"
                  onClick={onReset}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500"
                >
                  <RotateCcw className="h-3.5 w-3.5" /> Try again
                </button>
              )}
              <button
                type="button"
                onClick={() => {
                  if (typeof window !== "undefined") window.location.reload();
                }}
                className="inline-flex items-center gap-1.5 rounded-lg border border-white/20 bg-white/5 px-3 py-1.5 text-xs font-semibold text-white hover:bg-white/10"
              >
                <RefreshCw className="h-3.5 w-3.5" /> Reload
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

export default ErrorBoundary;
