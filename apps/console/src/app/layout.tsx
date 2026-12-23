import type { Metadata } from "next";
import "./globals.css";
import { ConsoleProvider } from "@/components/ConsoleProvider";
import { AppShell } from "@/components/AppShell";

export const metadata: Metadata = {
  title: "PopDeploy — Cloudflare-First Cloud Platform",
  description: "PopDeploy — Cloudflare-first unified cloud platform console for deployments, Postgres 17, R2 storage, upgrades, and RBAC.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className="dark">
      <body className="min-h-screen bg-[#09090b] text-zinc-100 antialiased">
        <ConsoleProvider>
          <AppShell>{children}</AppShell>
        </ConsoleProvider>
      </body>
    </html>
  );
}
