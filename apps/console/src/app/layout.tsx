import type { Metadata } from "next";
import "./globals.css";
import { ConsoleProvider } from "@/components/ConsoleProvider";
import { AppShell } from "@/components/AppShell";

export const metadata: Metadata = {
  title: "PopDeploy — Unified Cloud Platform",
  description: "PopDeploy — Unified cloud platform for edge deployments, managed Postgres, R2 storage, custom domains, and zero-downtime upgrades.",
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
