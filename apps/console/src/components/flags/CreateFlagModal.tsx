"use client";

import { useState } from "react";
import { X } from "lucide-react";
import type { CreateFeatureFlagInput, FlagType } from "@/lib/flags-api";

interface Props {
  open: boolean;
  onClose: () => void;
  onCreate: (input: CreateFeatureFlagInput) => Promise<void>;
}

export function CreateFlagModal({ open, onClose, onCreate }: Props) {
  const [key, setKey] = useState("");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [flagType, setFlagType] = useState<FlagType>("experiment");
  const [rolloutPercent, setRolloutPercent] = useState(100);
  const [variantA, setVariantA] = useState("control");
  const [variantB, setVariantB] = useState("variant_b");
  const [ruleAttr, setRuleAttr] = useState<"none" | "country" | "user_id" | "email_domain" | "device">("country");
  const [ruleValues, setRuleValues] = useState("TZ, KE");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  if (!open) return null;

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    const cleanKey = key.trim().toLowerCase().replace(/[^a-z0-9_-]/g, "_");
    if (cleanKey.length < 2) {
      setError("Key must be at least 2 characters (lowercase letters, numbers, hyphens, underscores).");
      return;
    }
    setSubmitting(true);
    try {
      const variants =
        flagType === "boolean"
          ? [
              { name: "off", weight: 0 },
              { name: "on", weight: 100 },
            ]
          : [
              { name: variantA.trim() || "control", weight: 50 },
              { name: variantB.trim() || "variant_b", weight: 50 },
            ];
      const targetVariant = flagType === "boolean" ? "on" : variants[1].name;
      const values = ruleValues
        .split(",")
        .map((v) => v.trim())
        .filter(Boolean);
      const targeting_rules =
        ruleAttr !== "none" && values.length > 0
          ? [{ attribute: ruleAttr, operator: "in", values, variant: targetVariant }]
          : [];

      await onCreate({
        key: cleanKey,
        name: name.trim() || cleanKey,
        description: description.trim(),
        flag_type: flagType,
        enabled: true,
        rollout_percent: rolloutPercent,
        default_variant: flagType === "boolean" ? "off" : variants[0].name,
        variants,
        targeting_rules,
      });
      setKey("");
      setName("");
      setDescription("");
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create flag");
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm">
      <div
        data-testid="create-flag-modal"
        className="w-full max-w-lg rounded-2xl border border-white/15 bg-[#09090b] p-6 shadow-2xl"
      >
        <div className="flex items-center justify-between border-b border-white/10 pb-3">
          <h2 className="text-base font-bold text-white">Create Edge Feature Flag</h2>
          <button type="button" onClick={onClose} className="rounded p-1 text-zinc-400 hover:text-white">
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="mt-4 space-y-4">
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="block text-xs font-medium text-zinc-300">Flag Key</label>
              <input
                data-testid="create-flag-key-input"
                value={key}
                onChange={(e) => setKey(e.target.value)}
                placeholder="checkout_v2"
                required
                className="mt-1 w-full rounded-lg border border-white/15 bg-black px-3 py-2 font-mono text-xs text-white focus:border-red-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-zinc-300">Display Name</label>
              <input
                data-testid="create-flag-name-input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Checkout V2 Experiment"
                className="mt-1 w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="block text-xs font-medium text-zinc-300">Type</label>
              <select
                data-testid="create-flag-type-select"
                value={flagType}
                onChange={(e) => setFlagType(e.target.value as FlagType)}
                className="mt-1 w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-xs text-white focus:border-red-500 focus:outline-none"
              >
                <option value="experiment">A/B Experiment (50/50 + Lift)</option>
                <option value="boolean">Boolean Rollout (On / Off)</option>
                <option value="multivariate">Multivariate Variants</option>
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-zinc-300">Rollout % ({rolloutPercent}%)</label>
              <input
                type="range"
                min={0}
                max={100}
                step={5}
                value={rolloutPercent}
                onChange={(e) => setRolloutPercent(Number(e.target.value))}
                className="mt-3 w-full accent-red-600"
              />
            </div>
          </div>

          {flagType !== "boolean" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <label className="block text-xs font-medium text-zinc-300">Control Variant</label>
                <input
                  value={variantA}
                  onChange={(e) => setVariantA(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-white/15 bg-black px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-zinc-300">Treatment Variant</label>
                <input
                  value={variantB}
                  onChange={(e) => setVariantB(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-white/15 bg-black px-3 py-2 font-mono text-xs text-white"
                />
              </div>
            </div>
          )}

          <div className="rounded-lg border border-white/10 bg-white/[0.02] p-3">
            <p className="text-xs font-semibold text-zinc-200">Optional Edge Targeting Rule</p>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">
              <select
                value={ruleAttr}
                onChange={(e) => setRuleAttr(e.target.value as typeof ruleAttr)}
                className="rounded-lg border border-white/15 bg-black px-2.5 py-1.5 text-xs text-white"
              >
                <option value="none">No targeting rule</option>
                <option value="country">Country (CF-IPCountry)</option>
                <option value="user_id">User ID</option>
                <option value="email_domain">Email Domain</option>
                <option value="device">Device (mobile/desktop)</option>
              </select>
              <input
                value={ruleValues}
                onChange={(e) => setRuleValues(e.target.value)}
                disabled={ruleAttr === "none"}
                placeholder="TZ, KE"
                className="rounded-lg border border-white/15 bg-black px-2.5 py-1.5 font-mono text-xs text-white disabled:opacity-40"
              />
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-zinc-300">Description</label>
            <input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Optional notes on hypothesis or kill-switch criteria"
              className="mt-1 w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-xs text-white"
            />
          </div>

          {error && <p className="text-xs font-medium text-red-400">{error}</p>}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-white/15 px-4 py-2 text-xs font-medium text-zinc-300 hover:text-white"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              data-testid="submit-create-flag-btn"
              className="rounded-lg bg-red-600 px-4 py-2 text-xs font-bold text-white hover:bg-red-500 disabled:opacity-50"
            >
              {submitting ? "Creating..." : "Create Flag"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
