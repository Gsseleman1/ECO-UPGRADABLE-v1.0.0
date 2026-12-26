"use client";

import { useEffect } from "react";
import { ErrorFallback } from "@/components/ErrorBoundary";

/** Upgrade 39: route-level error UI for the Next.js App Router (Black/Red/White). */
export default function RouteError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  useEffect(() => {
    console.error("[PopDeploy] route error", error);
  }, [error]);

  return <ErrorFallback error={error} digest={error?.digest} onReset={reset} fullPage />;
}
