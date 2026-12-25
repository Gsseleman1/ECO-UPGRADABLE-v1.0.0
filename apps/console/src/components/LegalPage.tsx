import React from "react";
import Link from "next/link";
import { Zap } from "lucide-react";

// Upgrade 8: shared public layout for the /privacy and /terms legal pages.
// Rendered standalone by AppShell (no console sidebar/top bar), like /welcome.

export const LEGAL_EFFECTIVE_DATE = "December 25, 2026";
export const LEGAL_CONTACT_EMAIL = "popdeployhq@gmail.com";

export interface LegalSection {
  id: string;
  title: string;
  body: React.ReactNode;
}

function Logo() {
  return (
    <Link href="/welcome" className="flex items-center gap-2.5" aria-label="PopDeploy home">
      <Zap className="h-7 w-7 fill-red-500 text-red-500 drop-shadow-[0_0_10px_rgba(239,68,68,0.45)]" strokeWidth={1.5} />
      <span className="text-xl font-bold tracking-tight text-white">PopDeploy</span>
    </Link>
  );
}

export function LegalPage({
  kind,
  title,
  summary,
  sections,
}: {
  kind: "privacy" | "terms";
  title: string;
  summary: string;
  sections: LegalSection[];
}) {
  const other = kind === "privacy" ? { href: "/terms", label: "Terms of Service" } : { href: "/privacy", label: "Privacy Policy" };
  return (
    <div className="min-h-screen bg-[#050506] text-white" data-testid={kind + "-page"}>
      <header className="sticky top-0 z-20 border-b border-white/10 bg-[#050506]/85 backdrop-blur">
        <div className="mx-auto flex h-[72px] max-w-6xl items-center justify-between px-5 sm:px-8">
          <Logo />
          <nav aria-label="Legal navigation" className="flex items-center gap-4 text-sm text-zinc-400 sm:gap-6">
            <Link href="/welcome" className="hover:text-white">
              Home
            </Link>
            <Link href={other.href} className="hover:text-white">
              {other.label}
            </Link>
            <Link
              href="/login"
              className="rounded-lg border border-red-500/40 bg-red-600/10 px-3 py-1.5 font-medium text-red-200 transition hover:bg-red-600/20 hover:text-white"
            >
              Sign In
            </Link>
          </nav>
        </div>
      </header>

      <main className="mx-auto max-w-6xl px-5 py-12 sm:px-8 sm:py-16">
        <div className="grid gap-10 lg:grid-cols-[240px_1fr]">
          <aside className="hidden lg:block">
            <nav aria-label="On this page" className="sticky top-[96px] space-y-1 text-sm">
              <p className="mb-3 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">On this page</p>
              {sections.map((s, i) => (
                <a key={s.id} href={"#" + s.id} className="block rounded-md px-2 py-1.5 text-zinc-400 transition hover:bg-white/[0.04] hover:text-white">
                  <span className="mr-2 font-mono text-xs text-red-400">{String(i + 1).padStart(2, "0")}</span>
                  {s.title}
                </a>
              ))}
            </nav>
          </aside>

          <article className="min-w-0">
            <p className="inline-flex items-center gap-2 rounded-full border border-red-500/30 bg-red-500/10 px-3 py-1 text-xs font-medium text-red-300">
              Legal · PopDeploy
            </p>
            <h1 className="mt-4 text-4xl font-extrabold tracking-tight text-white sm:text-5xl">{title}</h1>
            <p className="mt-3 text-sm text-zinc-500">
              Effective date: <time dateTime="2026-12-25">{LEGAL_EFFECTIVE_DATE}</time>
            </p>
            <p className="mt-6 max-w-3xl text-base leading-relaxed text-zinc-300">{summary}</p>

            <div className="mt-10 space-y-6">
              {sections.map((s, i) => (
                <section
                  key={s.id}
                  id={s.id}
                  aria-labelledby={s.id + "-title"}
                  className="scroll-mt-24 rounded-2xl border border-white/10 bg-[#0d0d10] p-6 sm:p-8"
                >
                  <h2 id={s.id + "-title"} className="flex items-baseline gap-3 text-xl font-semibold text-white">
                    <span className="font-mono text-sm text-red-500">{String(i + 1).padStart(2, "0")}</span>
                    {s.title}
                  </h2>
                  <div className="legal-prose mt-4 space-y-3 text-[15px] leading-relaxed text-zinc-300 [&_a]:text-red-400 [&_a]:underline-offset-2 hover:[&_a]:text-red-300 [&_a:hover]:underline [&_code]:rounded [&_code]:bg-white/[0.06] [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[13px] [&_code]:text-zinc-100 [&_li]:pl-1 [&_strong]:font-semibold [&_strong]:text-white [&_ul]:list-disc [&_ul]:space-y-2 [&_ul]:pl-5 [&_ul]:marker:text-red-500">
                    {s.body}
                  </div>
                </section>
              ))}
            </div>
          </article>
        </div>
      </main>

      <footer className="border-t border-white/10 bg-[#050506]">
        <div className="mx-auto flex max-w-6xl flex-col items-center justify-between gap-4 px-5 py-8 text-xs text-zinc-500 sm:flex-row sm:px-8">
          <Logo />
          <div className="flex flex-wrap items-center justify-center gap-5">
            <Link href="/welcome" className="hover:text-white">
              Home
            </Link>
            <Link href="/privacy" className="hover:text-white">
              Privacy Policy
            </Link>
            <Link href="/terms" className="hover:text-white">
              Terms of Service
            </Link>
            <a href={"mailto:" + LEGAL_CONTACT_EMAIL} className="hover:text-white">
              {LEGAL_CONTACT_EMAIL}
            </a>
          </div>
          <p className="text-zinc-600">© 2026 PopDeploy · Dar es Salaam, Tanzania</p>
        </div>
      </footer>
    </div>
  );
}
