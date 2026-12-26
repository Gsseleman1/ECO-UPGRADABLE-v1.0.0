"use client";

import React, { useEffect, useState } from "react";
import { ExternalLink, FileCode2, ShieldCheck } from "lucide-react";
import {
  type CompatibilityMatrix,
  FALLBACK_COMPATIBILITY,
  upgrade30Api,
} from "@/lib/upgrade30-api";

function statusTone(status: string): string {
  switch (status) {
    case "GA":
      return "border-emerald-500/40 bg-emerald-500/15 text-emerald-300";
    case "Beta":
      return "border-amber-500/40 bg-amber-500/15 text-amber-300";
    case "Experimental":
      return "border-red-500/40 bg-red-500/15 text-red-300";
    default:
      return "border-zinc-700 bg-zinc-900 text-zinc-400";
  }
}

export function CompatibilityMatrixPanel({
  compact = false,
  testId = "compatibility-matrix-panel",
}: {
  compact?: boolean;
  testId?: string;
}) {
  const [matrix, setMatrix] = useState<CompatibilityMatrix>(FALLBACK_COMPATIBILITY);

  useEffect(() => {
    void upgrade30Api.getCompatibilityMatrix().then(setMatrix);
  }, []);

  // Resolve after mount: the prerendered HTML is generated on the server (no browser
  // hostname), and React does not patch attribute mismatches on hydration, so computing
  // the href during render would leave the server-side value in the DOM on /welcome.
  const [specUrl, setSpecUrl] = useState<string>("");
  useEffect(() => {
    setSpecUrl(upgrade30Api.openApiSpecUrl());
  }, []);

  return (
    <section
      data-testid={testId}
      className="rounded-2xl border border-white/10 bg-[#0b0b0e] p-5 space-y-4"
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="inline-flex items-center gap-1.5 rounded-full border border-red-500/40 bg-red-500/10 px-2.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-red-400">
            <ShieldCheck className="h-3 w-3" /> Honest GA / Beta Compatibility Matrix
          </div>
          <h3 className="mt-2 text-base font-semibold text-white">
            Verified Capabilities &amp; Live OpenAPI 3.1 Contract
          </h3>
          <p className="mt-1 max-w-2xl text-xs text-zinc-400">{matrix.policy}</p>
        </div>
        <a
          href={specUrl || undefined}
          target="_blank"
          rel="noopener noreferrer"
          data-testid={testId + "-openapi-link"}
          className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/40 bg-red-600/15 px-3 py-1.5 font-mono text-xs font-semibold text-red-300 hover:bg-red-600/25"
        >
          <FileCode2 className="h-3.5 w-3.5" /> OpenAPI 3.1 JSON <ExternalLink className="h-3 w-3" />
        </a>
      </div>

      <div className={"grid grid-cols-1 gap-3 " + (compact ? "md:grid-cols-2" : "md:grid-cols-2 lg:grid-cols-3")}>
        {matrix.categories.map((cat) => (
          <div key={cat.category} className="rounded-xl border border-zinc-800 bg-black/70 p-3.5 space-y-2.5">
            <div className="font-mono text-[11px] font-semibold uppercase tracking-wider text-red-400">
              {cat.category}
            </div>
            {cat.items.map((item) => (
              <div key={item.id} className="space-y-1 border-t border-zinc-900 pt-2 first:border-t-0 first:pt-0">
                <div className="flex items-start justify-between gap-2">
                  <span className="text-xs font-semibold text-white">{item.name}</span>
                  <span className={"shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px] " + statusTone(item.status)}>
                    {item.status}
                  </span>
                </div>
                <div className="font-mono text-[10px] text-zinc-500">
                  vs {item.vercel_supabase_equivalent}
                </div>
                <p className="text-[11px] text-zinc-400">{item.honest_notes}</p>
              </div>
            ))}
          </div>
        ))}
      </div>
    </section>
  );
}
