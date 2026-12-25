"use client";

import React, { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import {
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Compass,
  Lightbulb,
  Sparkles,
  X,
} from "lucide-react";
import {
  TOUR_COMPLETED_STEPS_KEY,
  TOUR_FINISHED_KEY,
  TOUR_LAUNCH_STORAGE_KEY,
  TOUR_OPEN_EVENT,
  TUTORIAL_STEPS,
} from "@/lib/tutorial-steps";

function readCompletedSteps(): string[] {
  try {
    const raw = window.localStorage.getItem(TOUR_COMPLETED_STEPS_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function writeCompletedSteps(ids: string[]) {
  try {
    window.localStorage.setItem(TOUR_COMPLETED_STEPS_KEY, JSON.stringify(ids));
  } catch {
    // ignore storage failures
  }
}

export function GuidedTourModal() {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [stepIndex, setStepIndex] = useState(0);
  const [completedSteps, setCompletedSteps] = useState<string[]>([]);

  const markStepVisited = useCallback((stepId: string) => {
    setCompletedSteps((prev) => {
      if (prev.includes(stepId)) return prev;
      const next = [...prev, stepId];
      writeCompletedSteps(next);
      return next;
    });
  }, []);

  const openAtStep = useCallback(
    (idx = 0) => {
      const clamped = Math.max(0, Math.min(TUTORIAL_STEPS.length - 1, idx));
      setStepIndex(clamped);
      setOpen(true);
      markStepVisited(TUTORIAL_STEPS[clamped].id);
    },
    [markStepVisited]
  );

  useEffect(() => {
    setCompletedSteps(readCompletedSteps());

    // Auto-launch once right after a brand-new user signs up on /login
    try {
      if (window.sessionStorage.getItem(TOUR_LAUNCH_STORAGE_KEY) === "1") {
        window.sessionStorage.removeItem(TOUR_LAUNCH_STORAGE_KEY);
        openAtStep(0);
      }
    } catch {
      // ignore storage failures
    }

    const onOpen = () => openAtStep(0);
    window.addEventListener(TOUR_OPEN_EVENT, onOpen);
    return () => window.removeEventListener(TOUR_OPEN_EVENT, onOpen);
  }, [openAtStep]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open]);

  if (!open) return null;

  const step = TUTORIAL_STEPS[stepIndex];
  const isFirst = stepIndex === 0;
  const isLast = stepIndex === TUTORIAL_STEPS.length - 1;
  const progressPct = Math.round(((stepIndex + 1) / TUTORIAL_STEPS.length) * 100);

  const goToIndex = (idx: number) => {
    const clamped = Math.max(0, Math.min(TUTORIAL_STEPS.length - 1, idx));
    setStepIndex(clamped);
    markStepVisited(TUTORIAL_STEPS[clamped].id);
  };

  const handleFinish = () => {
    const allIds = TUTORIAL_STEPS.map((s) => s.id);
    setCompletedSteps(allIds);
    writeCompletedSteps(allIds);
    try {
      window.localStorage.setItem(TOUR_FINISHED_KEY, "1");
    } catch {
      // ignore
    }
    setOpen(false);
  };

  const handleTakeMeThere = () => {
    markStepVisited(step.id);
    setOpen(false);
    router.push(step.href);
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="guided-tour-title"
      data-testid="guided-tour-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
      onClick={(e) => {
        if (e.target === e.currentTarget) setOpen(false);
      }}
    >
      <div className="relative flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-white/15 bg-[#09090b] text-white shadow-2xl shadow-black/80">
        {/* Top Red Accent Bar */}
        <div className="h-1 w-full bg-white/10">
          <div
            className="h-full bg-red-600 transition-all duration-300"
            style={{ width: progressPct + "%" }}
          />
        </div>

        {/* Header */}
        <div className="flex items-start justify-between gap-4 border-b border-white/10 px-6 py-4">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-red-500/30 bg-red-500/10 text-red-400">
              <Compass className="h-5 w-5" />
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-red-400">
                  PopDeploy Guided Tour
                </span>
                <span
                  data-testid="guided-tour-step-counter"
                  className="rounded-full border border-white/10 bg-white/[0.04] px-2 py-0.5 text-[11px] font-medium text-zinc-300"
                >
                  Step {step.number} of {TUTORIAL_STEPS.length}
                </span>
                <span className="rounded-full border border-white/10 bg-white/[0.03] px-2 py-0.5 text-[11px] text-zinc-400">
                  {step.category}
                </span>
              </div>
              <h2 id="guided-tour-title" className="mt-1 text-lg font-bold tracking-tight text-white">
                {step.title}
              </h2>
            </div>
          </div>
          <button
            type="button"
            onClick={() => setOpen(false)}
            aria-label="Close guided tour"
            data-testid="guided-tour-close"
            className="rounded-lg border border-white/10 p-1.5 text-zinc-400 transition hover:border-white/20 hover:bg-white/[0.05] hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Clickable Step Pills */}
        <div className="flex gap-1.5 overflow-x-auto border-b border-white/10 bg-[#050507] px-6 py-2.5">
          {TUTORIAL_STEPS.map((s, idx) => {
            const isCurrent = idx === stepIndex;
            const visited = completedSteps.includes(s.id);
            return (
              <button
                key={s.id}
                type="button"
                data-testid={"guided-tour-pill-" + s.id}
                onClick={() => goToIndex(idx)}
                className={
                  "inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition " +
                  (isCurrent
                    ? "border-red-500/60 bg-red-600/20 text-white"
                    : visited
                      ? "border-white/15 bg-white/[0.05] text-zinc-200 hover:border-white/30"
                      : "border-white/10 bg-transparent text-zinc-400 hover:border-white/20 hover:text-white")
                }
              >
                {visited && !isCurrent ? (
                  <Check className="h-3 w-3 text-red-400" />
                ) : (
                  <span className="font-mono text-[10px] text-zinc-400">{s.number}</span>
                )}
                <span>{s.shortTitle}</span>
              </button>
            );
          })}
        </div>

        {/* Body */}
        <div className="flex-1 space-y-5 overflow-y-auto px-6 py-5">
          <p className="text-sm leading-relaxed text-zinc-300">{step.summary}</p>

          <div className="rounded-xl border border-white/10 bg-[#0d0d10] p-4">
            <div className="mb-3 flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-white">
              <Sparkles className="h-3.5 w-3.5 text-red-400" />
              How to do it
            </div>
            <ol className="space-y-2.5">
              {step.howTo.map((item, idx) => (
                <li key={idx} className="flex items-start gap-3 text-sm text-zinc-300">
                  <span className="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full border border-red-500/40 bg-red-500/15 font-mono text-[11px] font-semibold text-red-300">
                    {idx + 1}
                  </span>
                  <span className="leading-relaxed">{item}</span>
                </li>
              ))}
            </ol>
          </div>

          <div className="flex items-start gap-3 rounded-xl border border-red-500/20 bg-red-500/[0.06] p-3.5 text-xs leading-relaxed text-zinc-200">
            <Lightbulb className="mt-0.5 h-4 w-4 shrink-0 text-red-400" />
            <div>
              <span className="font-semibold text-white">Pro Tip: </span>
              {step.proTip}
            </div>
          </div>
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-white/10 bg-[#050507] px-6 py-4">
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => goToIndex(stepIndex - 1)}
              disabled={isFirst}
              data-testid="guided-tour-prev"
              className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-[#0d0d10] px-3 py-2 text-xs font-medium text-zinc-300 transition hover:border-white/25 hover:text-white disabled:cursor-not-allowed disabled:opacity-40"
            >
              <ChevronLeft className="h-3.5 w-3.5" /> Previous
            </button>
            <span className="hidden text-[11px] text-zinc-500 sm:inline">
              {completedSteps.length}/{TUTORIAL_STEPS.length} explored
            </span>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={handleTakeMeThere}
              data-testid="guided-tour-take-me-there"
              className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/40 bg-red-500/10 px-3.5 py-2 text-xs font-medium text-red-200 transition hover:bg-red-500/20"
            >
              Take me there <ArrowRight className="h-3.5 w-3.5" />
            </button>

            {isLast ? (
              <button
                type="button"
                onClick={handleFinish}
                data-testid="guided-tour-finish"
                className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500"
              >
                <CheckCircle2 className="h-3.5 w-3.5" /> Finish Tour
              </button>
            ) : (
              <button
                type="button"
                onClick={() => goToIndex(stepIndex + 1)}
                data-testid="guided-tour-next"
                className="inline-flex items-center gap-1 rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-red-500"
              >
                Next <ChevronRight className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
