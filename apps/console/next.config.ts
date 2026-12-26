import type { NextConfig } from "next";

// Upgrade 39: tightened Content-Security-Policy and standard security headers.
// 'unsafe-eval' is only needed by the Next.js dev server (React Refresh); production drops it.
const isDev = process.env.NODE_ENV !== "production";

// CI and local production builds (next start) talk to a local API; Railway production does not.
const apiUrl = (process.env.NEXT_PUBLIC_API_URL || process.env.NEXT_PUBLIC_API_BASE_URL || "").trim();
const allowLocalConnect = isDev || apiUrl === "" || /^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/i.test(apiUrl);

const contentSecurityPolicy = [
  "default-src 'self'",
  "script-src 'self' 'unsafe-inline'" + (isDev ? " 'unsafe-eval'" : "") + " https://challenges.cloudflare.com",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: blob: https:",
  "font-src 'self' data: https:",
  "connect-src 'self' https://api.popdeploy.dev https://*.popdeploy.dev wss://api.popdeploy.dev wss://*.popdeploy.dev https://challenges.cloudflare.com" + (allowLocalConnect ? " http://localhost:* ws://localhost:* http://127.0.0.1:* ws://127.0.0.1:*" : ""),
  "frame-src https://challenges.cloudflare.com",
  "worker-src 'self' blob:",
  "media-src 'self' blob: data:",
  "frame-ancestors 'none'",
  "base-uri 'self'",
  // OAuth sign-in navigates to the API, which 302-redirects to GitHub/Google.
  "form-action 'self' https://api.popdeploy.dev https://github.com https://accounts.google.com",
  "object-src 'none'",
].join("; ");

const securityHeaders = [
  { key: "Strict-Transport-Security", value: "max-age=63072000; includeSubDomains; preload" },
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "X-Frame-Options", value: "DENY" },
  { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
  { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()" },
  { key: "Cross-Origin-Opener-Policy", value: "same-origin-allow-popups" },
  { key: "X-DNS-Prefetch-Control", value: "off" },
  { key: "Content-Security-Policy", value: contentSecurityPolicy },
];

const nextConfig: NextConfig = {
  poweredByHeader: false,
  transpilePackages: ["@eco/shared-types"],
  async headers() {
    return [
      {
        source: "/(.*)",
        headers: securityHeaders,
      },
    ];
  },
  async redirects() {
    return [
      { source: "/docs", destination: "/guide", permanent: true },
      { source: "/console", destination: "/", permanent: true },
    ];
  },
  async rewrites() {
    return [
      {
        source: "/favicon.ico",
        destination: "/icon.svg",
      },
    ];
  },
};

export default nextConfig;
