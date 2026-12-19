# ECO UPGRADABLE Console — Playwright E2E Smoke Suite

This directory holds the Playwright browser E2E smoke suite covering the 7 primary console views:

1. `/login` — Sign-in and Demo Mode entry
2. `/` — Overview KPI cards and Getting Started onboarding checklist
3. `/deployments` — Revisions and Preview Environments tab
4. `/databases` — Managed Postgres instances and Backups & PITR panel
5. `/usage` — Usage metering, Scope card, BillingPanel (plan, quota bars, invoices)
6. `/upgrades` — Upgrade Engine release catalog and preflight controls
7. `/settings` — Observability (Live Ring / Durable History + Rollups + Retention Policy & Run Prune Now), Cloudflare readiness, Region & Placement Advisor, Git integration, PATs, and MFA/SSO

## Prerequisites

`@playwright/test` is installed as a devDependency of `@eco/console`.

`playwright.config.ts` automatically detects a system Chrome/Chromium binary (`/usr/bin/google-chrome-stable`, `/usr/bin/google-chrome`, `/usr/bin/chromium`, `/usr/bin/chromium-browser`) or uses `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH` if set. If no system browser is installed, install Playwright's bundled Chromium once:

```bash
pnpm --filter @eco/console exec playwright install chromium
```

## Running in Demo Mode (No Backend Required)

Build and start the console, then run Playwright against it:

```bash
pnpm --filter @eco/console build
pnpm --filter @eco/console start -p 3100 &
CONSOLE_PID=$!
ECO_E2E_BASE_URL=http://127.0.0.1:3100 ECO_E2E_DEMO=1 pnpm --filter @eco/console test:e2e
kill $CONSOLE_PID
```

## Running Against a Live Control Plane

Start the Go control plane (`http://127.0.0.1:8080`) and Console (`http://127.0.0.1:3000`), then run:

```bash
ECO_E2E_BASE_URL=http://127.0.0.1:3000 pnpm --filter @eco/console test:e2e
```

## Running in CI (Headless)

```bash
CI=1 ECO_E2E_BASE_URL=http://127.0.0.1:3100 ECO_E2E_DEMO=1 pnpm --filter @eco/console test:e2e
```

## Listing Tests

```bash
pnpm --filter @eco/console test:e2e:list
```

## Environment Variables

- `ECO_E2E_BASE_URL` — Console base URL (default: `http://127.0.0.1:3000`; `ECO_CONSOLE_URL` also supported)
- `ECO_E2E_EMAIL` — Demo/seeded login email (default: `gidion@acmecloud.dev`)
- `ECO_E2E_DEMO=1` — Sign in via the Demo Mode button on `/login`
- `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH` — Explicit path to a Chromium/Chrome binary (optional)
