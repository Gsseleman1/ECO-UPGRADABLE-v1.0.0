"use client";

import React from "react";
import { KeyRound } from "lucide-react";

interface AutoRestKeyBarProps {
  value: string;
  generating: boolean;
  disabled: boolean;
  onChange: (next: string) => void;
  onGenerateAnonKey: () => void;
}

export function AutoRestKeyBar({
  value,
  generating,
  disabled,
  onChange,
  onGenerateAnonKey,
}: AutoRestKeyBarProps) {
  return (
    <div className="space-y-1.5">
      <label className="text-[11px] font-medium text-zinc-400">
        Project API Key (<code className="text-zinc-300">apikey</code> header)
      </label>
      <div className="flex items-center gap-2">
        <input
          type="text"
          data-testid="autorest-api-key-input"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder="Paste anon/service_role key or click Generate Anon Key"
          className="min-w-0 flex-1 rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white font-mono focus:border-red-500 focus:outline-none"
        />
        <button
          type="button"
          data-testid="autorest-generate-anon-key"
          disabled={generating || disabled}
          onClick={onGenerateAnonKey}
          className="inline-flex shrink-0 items-center gap-1.5 rounded-lg border border-red-500/40 bg-red-600/15 px-3 py-2 text-xs font-medium text-red-200 hover:bg-red-600/25 disabled:opacity-50"
        >
          <KeyRound className="h-3.5 w-3.5" />
          {generating ? "Generating…" : "Generate Anon Key"}
        </button>
      </div>
    </div>
  );
}
