"use client";

import { useEffect } from "react";

/**
 * Upgrade 39: global error UI. Replaces the root layout when it crashes, so it
 * renders its own <html>/<body> and uses inline styles (global CSS may be unavailable).
 */
export default function GlobalError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  useEffect(() => {
    console.error("[PopDeploy] global error", error);
  }, [error]);

  return (
    <html lang="en">
      <body style={{ margin: 0, minHeight: "100vh", background: "#050506", color: "#ffffff", fontFamily: "ui-sans-serif, system-ui, sans-serif" }}>
        <div role="alert" style={{ minHeight: "100vh", display: "flex", alignItems: "center", justifyContent: "center", padding: 16 }}>
          <div style={{ width: "100%", maxWidth: 560, borderRadius: 16, border: "1px solid rgba(220,38,38,0.4)", background: "#000000", padding: 24 }}>
            <div style={{ fontSize: 12, letterSpacing: 2, textTransform: "uppercase", color: "#ef4444", fontWeight: 700 }}>PopDeploy</div>
            <h1 style={{ fontSize: 20, margin: "8px 0", color: "#ffffff" }}>The console hit an unexpected error</h1>
            <p style={{ fontSize: 14, color: "#d4d4d8", lineHeight: 1.5 }}>
              Something went wrong while loading PopDeploy. Your projects and data are safe. Try again or reload the page.
            </p>
            {error?.digest && (
              <p style={{ fontSize: 11, color: "#71717a", wordBreak: "break-all" }}>
                Error reference: <code style={{ color: "#d4d4d8" }}>{error.digest}</code>
              </p>
            )}
            <div style={{ display: "flex", flexWrap: "wrap", gap: 8, marginTop: 16 }}>
              <button
                type="button"
                onClick={() => reset()}
                style={{ borderRadius: 8, border: 0, background: "#dc2626", color: "#ffffff", padding: "8px 14px", fontSize: 12, fontWeight: 600, cursor: "pointer" }}
              >
                Try again
              </button>
              <button
                type="button"
                onClick={() => window.location.reload()}
                style={{ borderRadius: 8, border: "1px solid rgba(255,255,255,0.2)", background: "rgba(255,255,255,0.05)", color: "#ffffff", padding: "8px 14px", fontSize: 12, fontWeight: 600, cursor: "pointer" }}
              >
                Reload
              </button>
            </div>
          </div>
        </div>
      </body>
    </html>
  );
}
