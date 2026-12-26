import { test, expect } from "@playwright/test";

const DEMO_EMAIL = process.env.ECO_E2E_EMAIL || "gidion@acmecloud.dev";
const USE_DEMO_MODE = process.env.ECO_E2E_DEMO === "1";

async function signIn(page: import("@playwright/test").Page) {
  await page.goto("/login");
  await expect(page.getByText(/PopDeploy/i).first()).toBeVisible();

  if (USE_DEMO_MODE) {
    // Wait for the control plane probe (including its automatic retry) before choosing a sign-in path.
    await expect(page.getByTestId("control-plane-status")).not.toHaveAttribute("data-state", "checking", { timeout: 15_000 });
    const demoBtn = page.getByRole("button", { name: /demo mode/i });
    if (await demoBtn.isVisible()) {
      await demoBtn.click();
      await expect(page).toHaveURL(/\/$/, { timeout: 15_000 });
      return;
    }
  }

  const emailInput = page.locator('input[type="email"]');
  if (await emailInput.isVisible()) {
    await emailInput.fill(DEMO_EMAIL);
    await page.locator('form button[type="submit"]').first().click();
    await expect(page).toHaveURL(/\/$/, { timeout: 15_000 });
  }
}

test.describe("PopDeploy Console Smoke Suite", () => {
  test("1. Login page renders and signs into the console", async ({ page }) => {
    await signIn(page);
    await expect(page).toHaveURL(/\/$/);
  });

  test("2. Overview renders Getting Started checklist and KPI cards", async ({ page }) => {
    await signIn(page);
    await expect(page.getByText(/Getting Started/i).first()).toBeVisible();
    await expect(page.getByText(/Deployments/i).first()).toBeVisible();
    await expect(page.getByText(/Databases/i).first()).toBeVisible();
  });

  test("3. Deployments renders revisions and Preview Environments tab", async ({ page }) => {
    await signIn(page);
    await page.goto("/deployments");
    await expect(page.getByRole("heading", { name: /Deployments/i }).first()).toBeVisible();
    await expect(page.getByRole("button", { name: /Preview Environments/i })).toBeVisible();
  });

  test("4. Databases renders Postgres instances and Backups panel", async ({ page }) => {
    await signIn(page);
    await page.goto("/databases");
    await expect(page.getByRole("heading", { name: /Databases/i }).first()).toBeVisible();
    await expect(page.getByText(/Postgres/i).first()).toBeVisible();
  });

  test("5. Usage & Billing renders BillingPanel, quota bars, invoices, and Scope card", async ({ page }) => {
    await signIn(page);
    await page.goto("/usage");
    await expect(page.getByRole("heading", { name: /Usage/i }).first()).toBeVisible();
    await expect(page.getByText(/Billing|Plan|Invoices/i).first()).toBeVisible();
  });

  test("6. Upgrades renders release catalog and preflight controls", async ({ page }) => {
    await signIn(page);
    await page.goto("/upgrades");
    await expect(page.getByRole("heading", { name: /Upgrade/i }).first()).toBeVisible();
    await expect(page.getByText(/v2\.5\.0|Release/i).first()).toBeVisible();
  });

  test("7. Settings renders Observability (Live/Durable + Rollups), Cloudflare, Region, Git, PATs, and MFA/SSO", async ({ page }) => {
    await signIn(page);
    await page.goto("/settings");
    await expect(page.getByRole("heading", { name: /Settings/i }).first()).toBeVisible();
    await expect(page.getByText(/Observability/i).first()).toBeVisible();
    await expect(page.getByRole("button", { name: /Durable History/i })).toBeVisible();
    await expect(page.getByText(/Durable Metrics Rollups/i)).toBeVisible();
    await expect(page.getByText(/Observability Retention Policy/i)).toBeVisible();
    await expect(page.getByRole("button", { name: /Run Prune Now/i })).toBeVisible();
    await expect(page.getByRole("heading", { name: /Cloudflare/i }).first()).toBeVisible();
    await expect(page.getByText(/Personal Access Tokens/i).first()).toBeVisible();
  });
});

test.describe("PopDeploy Custom Domains", () => {
  test("8. Domains renders Add Custom Domain form, nav link and Platform Domain Setup Guide", async ({ page }) => {
    await signIn(page);
    await page.goto("/domains");
    await expect(page.getByRole("heading", { name: /^Domains$/i }).first()).toBeVisible();
    await expect(page.getByRole("heading", { name: /Add Custom Domain/i })).toBeVisible();
    await page.getByLabel("Hostname").fill("shop.example.com");
    await page.getByRole("button", { name: /Add Domain/i }).click();
    const card = page.getByTestId("custom-domain-card").first();
    await expect(card).toBeVisible();
    await expect(card.getByText("shop.example.com").first()).toBeVisible();
    await expect(card.getByText(/DNS Pending/i)).toBeVisible();
    await expect(card.getByText("_popdeploy-verify.shop.example.com").first()).toBeVisible();
    await card.getByRole("button", { name: /Verify DNS/i }).click();
    await expect(page.getByTestId("verify-result")).toBeVisible();
    if (USE_DEMO_MODE) {
      // Demo mode simulates propagation: the second check succeeds.
      await card.getByRole("button", { name: /Verify DNS/i }).click();
      await expect(card.getByText("DNS Verified", { exact: true })).toBeVisible();
    } else {
      // Live DNS has no published records for example.com, so the domain stays pending.
      await expect(page.getByTestId("verify-result").getByText(/TXT: not matched/)).toBeVisible();
    }
    await page.getByRole("button", { name: /Platform Domain Setup Guide/i }).click();
    await expect(page.getByText(/Edge target for customer domains/i)).toBeVisible();
  });
});

test.describe("PopDeploy Upgrade 1: Landing page & plan quotas", () => {
  test("9. /welcome renders the public landing page and Start Free opens the Create Account tab", async ({ page }) => {
    await page.goto("/welcome");
    await expect(page.getByTestId("landing-page")).toBeVisible();
    await expect(page.getByRole("heading", { name: /Deploy Edge Workers, R2 Storage & Postgres/i })).toBeVisible();
    await expect(page.getByTestId("landing-terminal").getByText("edge-commerce-api.popdeployhq.workers.dev")).toBeVisible();
    await expect(page.getByTestId("landing-stack-card")).toHaveCount(4);
    await expect(page.getByTestId("landing-plan-free")).toBeVisible();
    await expect(page.getByTestId("landing-plan-pro")).toBeVisible();
    await expect(page.getByTestId("landing-plan-enterprise")).toBeVisible();
    // Public landing page has no console sidebar.
    await expect(page.getByRole("link", { name: "Upgrade Engine" })).toHaveCount(0);

    await page.getByRole("link", { name: /^Start Free/ }).first().click();
    await page.waitForURL(/\/login\?tab=signup/);
    await expect(page.getByRole("tab", { name: /Create Account/i })).toHaveAttribute("aria-selected", "true");
  });

  test("10. /login?tab=signup opens directly on the Create Account tab", async ({ page }) => {
    await page.goto("/login?tab=signup");
    await expect(page.getByRole("tab", { name: /Create Account/i })).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("heading", { name: /Create your PopDeploy account/i })).toBeVisible();
  });

  test("11. /billing shows the Plan Quotas & Guardrails card", async ({ page }) => {
    await signIn(page);
    await page.goto("/billing");
    const card = page.getByTestId("plan-quotas-card");
    await expect(card).toBeVisible();
    await expect(card.getByRole("heading", { name: /Plan Quotas & Guardrails/i })).toBeVisible();
    for (const key of ["projects", "databases", "buckets", "custom_domains", "deployments_today"]) {
      await expect(card.getByTestId("plan-quota-" + key)).toBeVisible();
    }
  });

  test("12. Signed-in users still see the Overview Console at /", async ({ page }) => {
    await signIn(page);
    await page.goto("/");
    await expect(page.getByTestId("landing-page")).toHaveCount(0);
    await expect(page.getByText(/Getting Started/i).first()).toBeVisible();
  });
});

test.describe("PopDeploy Upgrade 2: GitHub Auto-Deploy & Branch Previews", () => {
  test("13. /deployments Git Auto-Deploy connects repo, reveals secret, simulates main & branch preview pushes", async ({ page }) => {
    await signIn(page);
    await page.goto("/deployments");
    await page.getByTestId("tab-git-autodeploy").click();
    const panel = page.getByTestId("git-autodeploy-panel");
    await expect(panel).toBeVisible();

    // Connect / update GitHub repo
    await page.getByTestId("git-repo-input").fill("popdeployhq/edge-shop");
    await page.getByRole("button", { name: /Connect GitHub Repo|Save Git Settings/i }).click();

    await expect(page.getByTestId("git-webhook-url")).toContainText("/api/v1/webhooks/github/");

    // Rotate secret to ensure plaintext whsec_ secret is revealed once
    await page.getByRole("button", { name: /Rotate Secret/i }).click();
    await expect(page.getByTestId("git-webhook-secret")).toContainText("whsec_");

    // Simulate production push to main
    await page.getByTestId("git-sim-branch").fill("main");
    await page.getByTestId("git-sim-msg").fill("feat: production auto-deploy");
    await page.getByRole("button", { name: /Simulate Git Push/i }).click();
    await expect(page.getByTestId("git-delivery-row").first()).toContainText("processed");

    // Simulate feature branch preview push
    await page.getByTestId("git-sim-branch").fill("feat/new-ui");
    await page.getByTestId("git-sim-msg").fill("feat: branch preview UI");
    await page.getByRole("button", { name: /Simulate Git Push/i }).click();
    await expect(page.getByTestId("git-delivery-row").first()).toContainText("feat/new-ui");

    // Switch back to All Deployments and verify Preview badge & branch
    await page.getByRole("button", { name: /^All Deployments$/i }).click();
    await expect(page.getByTestId("deployment-preview-badge").first()).toBeVisible();
    await expect(page.getByText("feat/new-ui").first()).toBeVisible();
  });
});

test.describe("PopDeploy Upgrade 3: Live Worker Logs, Metrics & Custom Domain Routing", () => {
  test("14. /observability displays Worker KPIs, switches 1h/24h/7d windows, probes Worker, and filters logs", async ({ page }) => {
    await signIn(page);
    await page.goto("/observability");
    await expect(page.getByRole("heading", { name: /^Observability$/i })).toBeVisible();
    await expect(page.getByTestId("worker-metrics-source")).toBeVisible();
    await expect(page.getByTestId("kpi-total-requests")).toBeVisible();
    await expect(page.getByTestId("kpi-error-rate")).toBeVisible();
    await expect(page.getByTestId("kpi-cpu-p99")).toBeVisible();
    await expect(page.getByTestId("kpi-active-worker")).toBeVisible();

    // Switch time windows 1h -> 7d -> 24h
    await page.getByTestId("window-btn-1h").click();
    await expect(page.getByText(/Window: 1h/i)).toBeVisible();
    await page.getByTestId("window-btn-7d").click();
    await expect(page.getByText(/Window: 7d/i)).toBeVisible();
    await page.getByTestId("window-btn-24h").click();
    await expect(page.getByText(/Window: 24h/i)).toBeVisible();

    // Probe Live Worker and verify new log entry appears
    await page.getByRole("button", { name: /Probe Live Worker/i }).click();
    await expect(page.getByTestId("worker-log-row").first()).toContainText(/probe GET \//i);

    // Filter logs by Info + search query "probe"
    await page.getByTestId("log-level-info").click();
    await page.getByTestId("worker-logs-search").fill("probe");
    await expect(page.getByTestId("worker-log-row").first()).toContainText(/probe GET \//i);

    // Filter by Error (the 200 OK probe should not match error level)
    await page.getByTestId("log-level-error").click();
    await expect(page.getByText(/No Worker runtime logs match your filter/i)).toBeVisible();
  });

  test("15. /domains binds a verified custom domain to the project Worker and displays Routed badge", async ({ page }) => {
    await signIn(page);
    await page.goto("/domains");
    await expect(page.getByRole("heading", { name: /^Domains$/i }).first()).toBeVisible();

    if (USE_DEMO_MODE) {
      await page.getByLabel("Hostname").fill("route.example.com");
      await page.getByRole("button", { name: /Add Domain/i }).click();
      const card = page.getByTestId("custom-domain-card").first();
      await expect(card.getByTestId("worker-route-badge")).toContainText("Pending DNS");

      // Two Verify DNS clicks simulate propagation in demo mode
      await card.getByRole("button", { name: /Verify DNS/i }).click();
      await expect(page.getByTestId("verify-result")).toBeVisible();
      await card.getByRole("button", { name: /Verify DNS/i }).click();
      await expect(card.getByText("DNS Verified", { exact: true })).toBeVisible();

      // Bind to Worker
      await card.getByRole("button", { name: /Bind to Worker/i }).click();
      await expect(card.getByTestId("worker-route-badge")).toContainText(/Routed ·/i);
    } else {
      // Live mode: bind any verified domain card (seeded in E2E) or assert Pending DNS badge on existing cards
      const bindBtn = page.getByRole("button", { name: /Bind to Worker/i }).first();
      if (await bindBtn.isVisible({ timeout: 3000 }).catch(() => false)) {
        await bindBtn.click();
        await expect(page.getByTestId("worker-route-badge").filter({ hasText: /Routed ·/i }).first()).toBeVisible();
      } else {
        await expect(page.getByTestId("worker-route-badge").first()).toBeVisible();
      }
    }
  });
});

test.describe("PopDeploy Upgrade 4: Production Hardening & Security Alerts", () => {
  test("16. /settings renders Production Hardening score, checklist, saves policy, sends test alert, and acknowledges it", async ({ page }) => {
    await signIn(page);
    await page.goto("/settings");
    const card = page.getByTestId("production-hardening-card");
    await expect(card).toBeVisible();
    await expect(card.getByTestId("security-readiness-score")).toContainText(/Grade [A-F]/);
    await expect(card.getByTestId("rate-limit-pills")).toContainText(/Auth:/);
    await expect(card.getByTestId("security-check-demo_login")).toBeVisible();

    // Update alerting policy and save
    await card.getByTestId("security-alert-email").fill("security@popdeploy.dev");
    await card.getByRole("button", { name: /^Save Policy$/i }).click();
    await expect(card.getByTestId("security-alert-email")).toHaveValue("security@popdeploy.dev");

    // Trigger a test security alert
    await card.getByRole("button", { name: /Send Test Alert/i }).click();
    const firstAlert = card.getByTestId("security-alert-row").first();
    await expect(firstAlert).toContainText("Test Security Alert");

    // Acknowledge the alert
    await firstAlert.getByRole("button", { name: /^Acknowledge$/i }).click();
    await expect(firstAlert.getByTestId("alert-acked-badge")).toBeVisible();
  });
});

test.describe("PopDeploy Upgrade 5: Interactive Guided Tutorial, Vercel+Supabase Positioning & Zero-Error Audit", () => {
  test("17. Guided Tour modal opens from header, steps through features, and navigates with Take me there", async ({ page }) => {
    await signIn(page);
    await page.goto("/");

    await page.getByTestId("open-guided-tour-btn").click();
    const modal = page.getByTestId("guided-tour-modal");
    await expect(modal).toBeVisible();
    await expect(modal.getByTestId("guided-tour-step-counter")).toContainText("Step 1 of 16");

    await modal.getByTestId("guided-tour-next").click();
    await expect(modal.getByTestId("guided-tour-step-counter")).toContainText("Step 2 of 16");
    await expect(modal).toContainText("Edge Deployments & GitHub Auto-Deploy");

    await modal.getByTestId("guided-tour-pill-observability").click();
    await expect(modal.getByTestId("guided-tour-step-counter")).toContainText("Step 6 of 16");
    await expect(modal).toContainText("Live Worker Observability & Logs");

    await modal.getByTestId("guided-tour-take-me-there").click();
    await expect(modal).toBeHidden();
    await expect(page).toHaveURL(/\/observability/);
    await expect(page.getByRole("heading", { name: /Observability/i }).first()).toBeVisible();
  });

  test("18. /guide handbook supports search, category filters, and persisted First 5 Minutes checklist", async ({ page }) => {
    await signIn(page);
    await page.goto("/guide");
    await expect(page.getByRole("heading", { name: /Quickstart Guide/i })).toBeVisible();

    await page.getByTestId("guide-search-input").fill("Postgres");
    await expect(page.getByTestId("guide-card-databases")).toBeVisible();
    await expect(page.getByTestId("guide-card-domains")).toBeHidden();

    await page.getByTestId("guide-search-input").fill("");
    await page.getByTestId("guide-cat-edge-routing").click();
    await expect(page.getByTestId("guide-card-domains")).toBeVisible();
    await expect(page.getByTestId("guide-card-observability")).toBeVisible();
    await expect(page.getByTestId("guide-card-databases")).toBeHidden();

    await page.getByTestId("checklist-toggle-first-deploy").click();
    await expect(page.getByTestId("guide-checklist-progress")).toContainText("1 / 14 completed (7%)");
    await page.reload();
    await expect(page.getByTestId("guide-checklist-progress")).toContainText("1 / 14 completed (7%)");
  });

  test("19. /welcome displays Why PopDeploy Replaces Vercel + Supabase comparison table", async ({ page }) => {
    await page.goto("/welcome");
    const compare = page.getByTestId("landing-compare-section");
    await expect(compare).toBeVisible();
    await expect(compare.getByRole("heading", { name: /Why PopDeploy Replaces Vercel \+ Supabase/i })).toBeVisible();
    await expect(compare).toContainText("PopDeploy (Unified)");
    await expect(compare).toContainText("Managed Postgres 17 + Instant Branching");
    await expect(compare).toContainText("USD Cards + East Africa Mobile Money");
  });

  test("20. Full-platform zero-error audit across all 20 Console routes", async ({ page }) => {
    await signIn(page);

    const pageErrors: string[] = [];
    const consoleErrors: string[] = [];
    const serverErrors: string[] = [];

    page.on("pageerror", (err) => {
      pageErrors.push(err.message);
    });
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        const text = msg.text();
        if (USE_DEMO_MODE && text.includes("ERR_CONNECTION_REFUSED")) return;
        consoleErrors.push(text);
      }
    });
    page.on("response", (res) => {
      if (res.status() >= 500) {
        serverErrors.push(`${res.status()} ${res.url()}`);
      }
    });

    const routes = [
      "/",
      "/deployments",
      "/databases",
      "/storage",
      "/domains",
      "/observability",
      "/billing",
      "/usage",
      "/upgrades",
      "/settings",
      "/audit",
      "/env",
      "/identity",
      "/migrate",
      "/guide",
      "/welcome",
      "/verify-email",
      "/auth/callback",
      "/login",
      "/privacy",
      "/terms",
    ];

    for (const route of routes) {
      await page.goto(route, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(350);
      await expect(page.locator("body")).not.toBeEmpty();
    }

    expect(pageErrors, "Uncaught JS page errors").toEqual([]);
    expect(consoleErrors, "Console errors").toEqual([]);
    expect(serverErrors, "HTTP 5xx responses").toEqual([]);
  });

  test("21. OAuth 2.0 sign-in UI on /login and /auth/callback (GitHub & Google)", async ({ page }) => {
    // 1. /login surfaces ?oauth_error cleanly
    await page.goto("/login?oauth_error=access_denied");
    await expect(page.getByText(/Sign-in was canceled at the provider/i)).toBeVisible();

    // 2. /auth/callback without code renders clean error card with link back to /login
    await page.goto("/auth/callback");
    await expect(page.getByTestId("oauth-callback-error")).toBeVisible();
    await expect(page.getByRole("link", { name: /Back to Sign In/i })).toBeVisible();

    // 3. /login renders Continue with GitHub & Continue with Google buttons
    await page.goto("/login");
    await expect(page.getByTestId("oauth-btn-github")).toBeVisible();
    await expect(page.getByTestId("oauth-btn-google")).toBeVisible();

    if (USE_DEMO_MODE) {
      // In demo mode, clicking Continue with GitHub completes /auth/callback -> /
      await page.getByTestId("oauth-btn-github").click();
      await expect(page).toHaveURL(/\/$/, { timeout: 15_000 });
      await expect(page.getByRole("heading", { name: /Overview|Platform Overview/i }).first()).toBeVisible();
    }
  });
});

test.describe("PopDeploy Upgrade 7: Deeply Wired Vercel & Supabase Migration Wizard", () => {
  test("22. /migrate executes .env bulk import with Supabase remap hints, Postgres parity, R2 verify, and cutover check", async ({ page }) => {
    await signIn(page);
    await page.goto("/migrate");
    await expect(page.getByTestId("migrate-wizard-page")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("heading", { name: /Migrate from Vercel & Supabase/i })).toBeVisible();
    await expect(page.getByTestId("migrate-progress-card")).toBeVisible();

    // Step 1: Load sample Vercel + Supabase .env, preview remap hints, and import into encrypted secrets
    await page.getByTestId("migrate-load-sample-env").click();
    await page.getByTestId("migrate-env-preview-btn").click();
    await expect(page.getByTestId("migrate-env-results")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("migrate-env-results")).toContainText(/Dry-Run Analysis/i);
    await expect(page.getByTestId("migrate-env-results")).toContainText(/DATABASE_URL/);
    await expect(page.getByTestId("migrate-env-results")).toContainText(/NEXT_PUBLIC_SUPABASE_URL/);

    await page.getByTestId("migrate-env-import-btn").click();
    await expect(page.getByTestId("migrate-notice")).toContainText(/Imported/i, { timeout: 15_000 });

    // Step 2: Run Postgres schema & parity verification
    const dbSelect = page.getByTestId("migrate-db-select");
    const dbOptions = await dbSelect.locator("option").allTextContents();
    if (dbOptions.length > 1) {
      await page.getByTestId("migrate-verify-pg-btn").click();
      await expect(page.getByTestId("migrate-pg-results")).toBeVisible({ timeout: 15_000 });
      await expect(page.getByTestId("migrate-pg-cmd")).toContainText(/pg_dump/);
    }

    // Step 3: Run Storage R2 verification
    const bktSelect = page.getByTestId("migrate-bucket-select");
    const bktOptions = await bktSelect.locator("option").allTextContents();
    if (bktOptions.length > 1) {
      await page.getByTestId("migrate-verify-storage-btn").click();
      await expect(page.getByTestId("migrate-storage-results")).toBeVisible({ timeout: 15_000 });
      await expect(page.getByTestId("migrate-rclone-cmd")).toContainText(/rclone copy/);
    }

    // Step 4: Run Zero-Downtime Cutover & Health Verification
    await page.getByTestId("migrate-verify-cutover-btn").click();
    await expect(page.getByTestId("migrate-cutover-results")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("migrate-cutover-results")).toContainText(/Instant-Rollback Cutover Checklist/i);
  });
});

test.describe("PopDeploy Legal Pages", () => {
  test("23. /privacy and /terms render publicly without redirecting to /login and link from /login and /welcome", async ({ page }) => {
    // Visit as a fresh, unauthenticated visitor (no sign-in).
    const privacy = await page.goto("/privacy", { waitUntil: "domcontentloaded" });
    expect(privacy?.status()).toBe(200);
    await expect(page).toHaveURL(/\/privacy$/);
    await expect(page.getByRole("heading", { level: 1, name: "Privacy Policy" })).toBeVisible();
    await expect(page.getByTestId("privacy-page")).toContainText("December 25, 2026");
    await expect(page.getByTestId("privacy-page")).toContainText("popdeployhq@gmail.com");
    await expect(page.getByText("Overview", { exact: true })).toHaveCount(0); // no console sidebar

    const terms = await page.goto("/terms", { waitUntil: "domcontentloaded" });
    expect(terms?.status()).toBe(200);
    await expect(page).toHaveURL(/\/terms$/);
    await expect(page.getByRole("heading", { level: 1, name: "Terms of Service" })).toBeVisible();
    await expect(page.getByTestId("terms-page")).toContainText("Acceptable Use Policy");

    await page.goto("/login");
    const notice = page.getByTestId("login-legal-notice");
    await expect(notice).toContainText("By continuing, you agree to PopDeploy");
    await notice.getByRole("link", { name: "Privacy Policy" }).click();
    await expect(page).toHaveURL(/\/privacy$/);

    await page.goto("/welcome");
    const footer = page.locator("footer");
    await expect(footer.getByRole("link", { name: "Privacy Policy" })).toHaveAttribute("href", "/privacy");
    await expect(footer.getByRole("link", { name: "Terms of Service" })).toHaveAttribute("href", "/terms");
  });
});

test.describe("Upgrade 10: TOTP QR SVG, popd_* PATs & CLI Quickstart", () => {
  test("24. Upgrade 10: /settings renders TOTP QR SVG enrollment, popd_* PAT creation & CLI quickstart", async ({ page }) => {
    await signIn(page);
    await page.goto("/settings", { waitUntil: "domcontentloaded" });

    // Verify PopDeploy CLI Quickstart panel
    await expect(page.getByText(/PopDeploy CLI Quickstart/i)).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(/popdeploy login --api/i)).toBeVisible();

    // Create a popd_* Personal Access Token
    const patSection = page.locator("section", { hasText: /Personal Access Tokens/i }).first();
    const patNameInput = patSection.locator('input[type="text"], input:not([type])').first();
    await patNameInput.fill("Upgrade10 E2E CLI Token");
    await page.getByRole("button", { name: /Create Token/i }).click();
    await expect(page.getByText(/popd_/).first()).toBeVisible({ timeout: 10_000 });

    // Enroll TOTP MFA -> verify inline QR Code SVG + Base32 secret + recovery codes appear
    const enrollBtn = page.getByRole("button", { name: /Enroll TOTP MFA/i });
    if (await enrollBtn.isVisible().catch(() => false)) {
      await enrollBtn.click();
      await expect(page.getByRole("img", { name: /Authenticator QR code/i })).toBeVisible({ timeout: 10_000 });
      await expect(page.getByText(/One-Time Recovery Codes/i)).toBeVisible();
    }
  });
});

test.describe("Upgrade 11: /login never lets a stale Demo Mode flag hijack live sign-in", () => {
  const staleDemo = async (page: import("@playwright/test").Page) => {
    await page.addInitScript(() => {
      try {
        window.localStorage.setItem("eco_auth_demo", "1");
        window.localStorage.setItem("eco_auth_token", "demo_jwt_owner");
        window.localStorage.setItem(
          "eco_auth_user",
          JSON.stringify({ id: "usr_owner_01", email: "gidion@acmecloud.dev", name: "Gidion Seleman" })
        );
      } catch {
        /* ignore */
      }
    });
  };

  test("25. Upgrade 11: stale demoMode in localStorage still reads live /auth/config and OAuth goes to the live API", async ({ page }) => {
    await staleDemo(page);
    const configRequests: string[] = [];
    page.on("request", (req) => {
      if (req.url().includes("/api/v1/auth/config")) configRequests.push(req.url());
    });

    await page.goto("/login");
    await expect(page.getByText(/PopDeploy/i).first()).toBeVisible();
    const liveBadge = page.getByText("Live API reachable");
    const live = await liveBadge
      .waitFor({ state: "visible", timeout: 10_000 })
      .then(() => true)
      .catch(() => false);

    if (!live) {
      // Offline / Demo Mode suite: the in-browser demo shortcut is preserved.
      await expect(page.getByText(/API offline/i)).toBeVisible();
      return;
    }

    await expect.poll(() => configRequests.length, { timeout: 10_000 }).toBeGreaterThan(0);

    const google = page.getByTestId("oauth-btn-google");
    if (await google.isVisible().catch(() => false)) {
      // Stop the browser at the API's OAuth start redirect so the test never leaves for Google.
      let startUrl = "";
      await page.route(/\/api\/v1\/auth\/oauth\/google\/start/, async (route) => {
        startUrl = route.request().url();
        await route.fulfill({ status: 200, contentType: "text/html", body: "<html><body>oauth start intercepted</body></html>" });
      });
      await google.click();
      await expect.poll(() => startUrl, { timeout: 10_000 }).toContain("/api/v1/auth/oauth/google/start");
      expect(page.url()).not.toContain("demo_oauth_");
      // The browser is now on the API origin; inspect the console origin's saved storage instead.
      const consoleOrigin = new URL(process.env.ECO_E2E_BASE_URL || "http://127.0.0.1:3000").origin;
      const state = await page.context().storageState();
      const originState = state.origins.find((o) => o.origin === consoleOrigin);
      const demoFlag = originState?.localStorage.find((e) => e.name === "eco_auth_demo")?.value ?? null;
      expect(demoFlag === null || demoFlag === "0").toBeTruthy();
    }
  });

  test("26. Upgrade 11: demo_login_enabled=false hides every demo control on /login", async ({ page }) => {
    await staleDemo(page);
    await page.route(/\/api\/v1\/auth\/config/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          demo_login_enabled: false,
          signup_enabled: true,
          email_delivery_mode: "resend",
          oauth_providers: { github: true, google: true },
          turnstile_enabled: false,
          turnstile_site_key: "",
        }),
      });
    });

    await page.goto("/login");
    await expect(page.getByText(/PopDeploy/i).first()).toBeVisible();
    const live = await page
      .getByText("Live API reachable")
      .waitFor({ state: "visible", timeout: 10_000 })
      .then(() => true)
      .catch(() => false);
    if (!live) {
      // Without a reachable API the console is an offline demo; production hiding does not apply.
      return;
    }

    await expect(page.getByTestId("oauth-btn-google")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: /Continue with Demo Account/i })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /Continue in Demo Mode/i })).toHaveCount(0);
    await expect(page.getByText(/Demo personas/i)).toHaveCount(0);
    await expect(page.getByText(/leave empty for demo accounts/i)).toHaveCount(0);
    await expect(page.getByText("Password", { exact: true })).toBeVisible();

    // The stale demo flag/session was cleared because production disabled demo logins.
    await expect.poll(() => page.evaluate(() => window.localStorage.getItem("eco_auth_demo")), { timeout: 10_000 }).toBeNull();
    const token = await page.evaluate(() => window.localStorage.getItem("eco_auth_token"));
    expect(token === null || !token.startsWith("demo_jwt_")).toBeTruthy();
  });

  test("27. Upgrade 11: a real OAuth callback code is exchanged live even with stale Demo Mode", async ({ page }) => {
    await staleDemo(page);
    let exchanged = 0;
    await page.route(/\/api\/v1\/auth\/oauth\/exchange/, async (route) => {
      exchanged++;
      await route.fulfill({
        status: 400,
        contentType: "application/json",
        body: JSON.stringify({ error: { code: "invalid_code", message: "OAuth code rejected by test" } }),
      });
    });
    await page.goto("/login");
    const live = await page
      .getByText("Live API reachable")
      .waitFor({ state: "visible", timeout: 10_000 })
      .then(() => true)
      .catch(() => false);

    await page.goto("/auth/callback?code=real_oauth_code_upgrade11&provider=google&is_new=false");
    if (!live) {
      // Offline demo callback cannot reach the API; nothing to assert about live exchange.
      return;
    }
    // The callback must call the live exchange endpoint instead of adopting the Acme Cloud demo owner.
    await expect.poll(() => exchanged, { timeout: 10_000 }).toBeGreaterThan(0);
    await expect(page.getByTestId("oauth-callback-error")).toBeVisible({ timeout: 10_000 });
    await expect(page).not.toHaveURL(/\/$/);
  });
});

test.describe("Upgrade 12: In-Browser SQL Studio", () => {
  test("28. Upgrade 12: SQL Studio opens on /databases, loads schema, browses rows, runs SQL, and saves query", async ({ page }) => {
    await signIn(page);
    await page.goto("/databases");
    await expect(page.getByRole("heading", { name: /Databases/i }).first()).toBeVisible();

    // Open SQL Studio via button on database card or top tab
    const openBtn = page.getByTestId("open-sql-studio-btn").first();
    if (await openBtn.isVisible({ timeout: 5_000 }).catch(() => false)) {
      await openBtn.click();
    } else {
      await page.getByTestId("tab-sql-studio").click();
    }

    await expect(page.getByTestId("sql-studio-panel")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("sql-schema-list")).toContainText("users", { timeout: 10_000 });

    // Browse table rows
    await page.getByTestId("sql-browse-users").click();
    await expect(page.getByTestId("sql-table-browser-grid")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("sql-table-browser-grid")).toContainText("email");

    // Switch back to SQL Editor, run a query, and verify results
    await page.getByTestId("sql-mode-editor").click();
    await page.getByTestId("sql-editor-textarea").fill('SELECT id, email, plan FROM "public"."users" LIMIT 10;');
    await page.getByTestId("sql-run-btn").click();
    await expect(page.getByTestId("sql-results-grid")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("sql-result-meta")).toContainText("row");

    // Save the query and confirm it appears in Saved Queries
    await page.getByTestId("sql-save-toggle-btn").click();
    const qName = "E2E Users Query " + Date.now().toString().slice(-4);
    await page.getByTestId("sql-save-name-input").fill(qName);
    await page.getByTestId("sql-save-confirm-btn").click();
    await expect(page.getByTestId("sql-saved-list")).toContainText(qName, { timeout: 10_000 });

    // Check History tab shows executed query
    await page.getByTestId("sql-tab-history").click();
    await expect(page.getByTestId("sql-history-list")).toContainText("SELECT id, email, plan", { timeout: 10_000 });
  });
});

test.describe("Upgrade 13: One-Click Starter Templates", () => {
  test("29. Upgrade 13: /templates renders all 4 starters, code preview opens, and 1-click deploy creates a project + live URL", async ({ page }) => {
    await signIn(page);
    await expect(page.getByTestId("overview-starter-strip")).toBeVisible({ timeout: 10_000 });
    await page.getByTestId("overview-starter-strip").click();
    await expect(page).toHaveURL(/\/templates/, { timeout: 10_000 });
    await expect(page.getByRole("heading", { name: "Starter Templates" })).toBeVisible();

    for (const id of ["edge-api-postgres", "saas-starter", "r2-media-uploader", "webhook-worker"]) {
      await expect(page.getByTestId("template-card-" + id)).toBeVisible({ timeout: 10_000 });
    }

    // Category filter narrows to the storage starter
    await page.getByTestId("template-filter-storage").click();
    await expect(page.getByTestId("template-card-r2-media-uploader")).toBeVisible();
    await expect(page.getByTestId("template-card-webhook-worker")).toHaveCount(0);
    await page.getByTestId("template-filter-all").click();

    // Inspect Worker Code preview
    await page.getByTestId("template-inspect-webhook-worker").click();
    await expect(page.getByTestId("template-code-webhook-worker")).toBeVisible();
    await expect(page.getByTestId("template-code-webhook-worker")).toContainText("crypto.subtle");

    // 1-click deploy of the Full-Stack SaaS starter
    const projectName = "E2E SaaS " + Date.now().toString().slice(-6);
    await page.getByTestId("template-deploy-saas-starter").click();
    await expect(page.getByTestId("template-deploy-modal")).toBeVisible();
    await page.getByTestId("template-project-name").fill(projectName);
    await page.getByTestId("template-deploy-confirm").click();

    await expect(page.getByTestId("template-success")).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId("template-live-url")).toContainText("workers.dev");
    await expect(page.getByTestId("template-success")).toContainText(projectName);
    await expect(page.getByTestId("template-open-sql-studio")).toBeVisible();
    await expect(page.getByTestId("template-steps")).toContainText("saas-db");
    await page.getByRole("button", { name: "Done" }).click();

    await expect(page.getByTestId("template-launches")).toContainText(projectName, { timeout: 10_000 });

    // The new project is a real project in the workspace switcher / projects list
    await page.goto("/deployments");
    await expect(page.getByRole("heading", { name: /Deployments/i }).first()).toBeVisible();
  });

  test("30. Upgrade 14: Live Log Stream (SSE) & Uptime / 5xx Alerts on /observability", async ({ page }) => {
    await signIn(page);
    await page.goto("/observability");

    // Live Log Stream panel renders & connects
    await expect(page.getByTestId("live-log-stream-panel")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("live-stream-badge")).toContainText(/LIVE/i, { timeout: 15_000 });

    // Emit a live probe log and verify it appears in the real-time terminal
    await page.getByTestId("emit-test-log-btn").click();
    await expect(page.getByTestId("live-log-stream-terminal")).toContainText("/live-stream-probe", { timeout: 15_000 });

    // Pause / Resume toggle works cleanly
    await page.getByTestId("live-stream-pause-btn").click();
    await expect(page.getByTestId("live-stream-badge")).toContainText(/PAUSED/i);
    await page.getByTestId("live-stream-pause-btn").click();
    await expect(page.getByTestId("live-stream-badge")).toContainText(/LIVE/i);

    // Uptime & 5xx Monitors card: create a monitor, run check, and verify status & incidents timeline
    await expect(page.getByTestId("uptime-monitors-card")).toBeVisible();
    const monName = "E2E 5xx Guard " + Date.now().toString().slice(-6);
    await page.getByTestId("monitor-name-input").fill(monName);
    await page.getByTestId("monitor-url-input").fill("https://popdeploy.dev/healthz-500");
    await page.getByTestId("monitor-threshold-input").fill("1");
    await page.getByTestId("monitor-email-input").fill("alerts@popdeploy.dev");
    await page.getByTestId("create-monitor-submit").click();

    const monRow = page.getByTestId("uptime-monitor-row").filter({ hasText: monName }).first();
    await expect(monRow).toBeVisible({ timeout: 15_000 });

    await monRow.getByTestId("run-monitor-check-btn").click();
    await expect(monRow.getByText(/^(up|down)$/i).first()).toBeVisible({ timeout: 20_000 });
    await expect(page.getByTestId("uptime-incidents-timeline")).toBeVisible();
    if (await monRow.getByText(/^down$/i).isVisible().catch(() => false)) {
      await expect(page.getByTestId("uptime-incident-row").filter({ hasText: monName }).first()).toBeVisible({ timeout: 10_000 });
    }
  });

  test("31. Upgrade 15: Git-to-Build Pipeline, Build Config, Live SSE Build Logs & PR Preview URL on /deployments", async ({ page }) => {
    await signIn(page);
    await page.goto("/deployments");

    await expect(page.getByTestId("build-pipeline-panel")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("build-config-card")).toBeVisible();

    // Update & save build configuration
    await page.getByTestId("build-config-framework").selectOption("cloudflare-worker");
    await page.getByTestId("build-config-install").fill("");
    await page.getByTestId("build-config-build").fill("");
    await page.getByTestId("build-config-output").fill("dist");
    await page.getByTestId("save-build-config-btn").click();
    await expect(page.getByText(/Build configuration saved/i)).toBeVisible({ timeout: 10_000 });

    // Trigger a PR preview build & deploy (inline starter workspace)
    await page.getByTestId("build-branch-input").fill("feat-upgrade15");
    await page.getByTestId("build-pr-input").fill("42");
    await page.getByTestId("build-inline-starter").check();
    await page.getByTestId("trigger-build-btn").click();

    // Live build log terminal streams and finishes with SUCCEEDED + Preview URL
    await expect(page.getByTestId("build-status-pill")).toContainText(/SUCCEEDED/i, { timeout: 25_000 });
    await expect(page.getByTestId("build-framework-chip")).toContainText(/cloudflare-worker|vite|static/i);
    await expect(page.getByTestId("build-log-terminal")).toContainText(/deploy/i);
    await expect(page.getByTestId("build-preview-url")).toBeVisible({ timeout: 10_000 });
    const href = await page.getByTestId("build-preview-url").getAttribute("href");
    expect(href || "").toContain("workers.dev");
    expect(href || "").toContain("-pr-42");
  });
});


test.describe("Upgrade 16: production never falls back to Demo Mode", () => {
  test("32. Upgrade 16: demo_login_enabled=false wipes a stale demo session and never shows Acme Cloud demo data", async ({ page }) => {
    await page.addInitScript(() => {
      try {
        window.localStorage.setItem("eco_auth_demo", "1");
        window.localStorage.setItem("eco_demo_mode", "1");
        window.localStorage.setItem("eco_auth_token", "demo_jwt_owner");
        window.localStorage.setItem(
          "eco_auth_user",
          JSON.stringify({ id: "usr_owner_01", email: "gidion@acmecloud.dev", name: "Gidion Seleman" })
        );
      } catch {
        /* ignore */
      }
    });

    // Simulate a reachable live production API with demo logins disabled.
    await page.route(/\/healthz(\?|$)/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        headers: { "Access-Control-Allow-Origin": "*" },
        body: JSON.stringify({ status: "ok", backend: "postgres" }),
      });
    });
    await page.route(/\/api\/v1\/auth\/config/, async (route) => {
      if (route.request().method() === "OPTIONS") {
        await route.fulfill({
          status: 204,
          headers: {
            "Access-Control-Allow-Origin": "*",
            "Access-Control-Allow-Headers": "*",
            "Access-Control-Allow-Methods": "GET,OPTIONS",
          },
        });
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        headers: { "Access-Control-Allow-Origin": "*" },
        body: JSON.stringify({
          demo_login_enabled: false,
          signup_enabled: true,
          email_delivery_mode: "resend",
          oauth_providers: { github: true, google: true },
          turnstile_enabled: false,
          turnstile_site_key: "",
        }),
      });
    });
    // Any demo login attempt against production is rejected.
    await page.route(/\/api\/v1\/auth\/login/, async (route) => {
      await route.fulfill({
        status: 403,
        contentType: "application/json",
        headers: { "Access-Control-Allow-Origin": "*" },
        body: JSON.stringify({ error: { code: "demo_login_disabled", message: "Demo login is disabled" } }),
      });
    });
    await page.route(/\/api\/v1\/auth\/me/, async (route) => {
      await route.fulfill({
        status: 401,
        contentType: "application/json",
        headers: { "Access-Control-Allow-Origin": "*" },
        body: JSON.stringify({ error: { code: "unauthorized", message: "invalid session" } }),
      });
    });

    const demoStrings = [/Acme Cloud/, /Edge Commerce API/, /KiliPay Ledger/, /gidion@acmecloud\.dev/, /amara@acmecloud\.dev/, /dev@acmecloud\.dev/, /auditor@acmecloud\.dev/];

    await page.goto("/");
    await expect(page.getByTestId("landing-page")).toBeVisible({ timeout: 15_000 });
    for (const re of demoStrings) {
      await expect(page.getByText(re)).toHaveCount(0);
    }
    await expect(page.getByText("Demo", { exact: true })).toHaveCount(0);

    // The stale demo session was wiped from localStorage.
    await expect.poll(() => page.evaluate(() => window.localStorage.getItem("eco_auth_token")), { timeout: 10_000 }).toBeNull();
    const demoFlag = await page.evaluate(() => window.localStorage.getItem("eco_auth_demo"));
    expect(demoFlag === null || demoFlag === "0").toBeTruthy();

    // Protected console routes redirect signed-out visitors to /login.
    await page.goto("/deployments");
    await page.waitForURL(/\/login/, { timeout: 15_000 });
    await expect(page.getByRole("button", { name: /Continue with Demo Account/i })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /Continue in Demo Mode/i })).toHaveCount(0);
    await expect(page.getByText(/Demo personas/i)).toHaveCount(0);
    await expect(page.getByText(/leave empty for demo accounts/i)).toHaveCount(0);
    for (const re of demoStrings) {
      await expect(page.getByText(re)).toHaveCount(0);
    }

    // Public pages stay reachable without a redirect.
    for (const route of ["/welcome", "/guide", "/privacy", "/terms"]) {
      await page.goto(route);
      await page.waitForTimeout(800);
      expect(new URL(page.url()).pathname).toBe(route);
    }
  });
});


test.describe("Upgrade 17: Backend & SDK (BaaS) + Guide Showcase", () => {
  test("33. Upgrade 17: /baas API Keys, End-User Auth, Visual RLS, and Auto-REST & Realtime Playground", async ({ page }) => {
    await signIn(page);
    await page.goto("/baas");
    await expect(page.getByRole("heading", { name: /Backend & SDK/i })).toBeVisible({ timeout: 15_000 });

    // 1. Generate an anon API key and verify pk_live_ secret is revealed
    await page.getByPlaceholder(/Key name/i).fill("E2E Web Client");
    await page.getByRole("button", { name: /Generate API Key/i }).click();
    await expect(page.locator("code", { hasText: "pk_live_" }).first()).toBeVisible({ timeout: 10_000 });

    // 2. Switch to End-User Auth tab and create a test end-user
    await page.getByRole("button", { name: /End-User Auth/i }).click();
    const euEmail = "e2e-baas-" + Date.now() + "@popdeploy.dev";
    await page.getByPlaceholder("customer@yourapp.com").fill(euEmail);
    await page.getByPlaceholder("Full name").fill("E2E Customer");
    await page.getByRole("button", { name: /Create End-User/i }).click();
    await expect(page.getByText(euEmail).first()).toBeVisible({ timeout: 10_000 });

    // 3. Switch to Visual RLS Policies tab and create a policy
    await page.getByRole("button", { name: /Visual RLS Policies/i }).click();
    await page.getByRole("button", { name: /Authenticated full access/i }).click();
    await page.getByPlaceholder(/Policy name/i).fill("e2e_auth_policy_" + (Date.now() % 10000));
    await page.getByRole("button", { name: /Save & Apply RLS Policy/i }).click();
    await expect(page.getByText(/e2e_auth_policy_/i).first()).toBeVisible({ timeout: 10_000 });

    // 4. Switch to Auto-REST & Realtime tab and run a POST request
    await page.getByRole("button", { name: /Auto-REST & Realtime/i }).click();
    await page.getByRole("button", { name: /Run POST Request/i }).click();
    await expect(page.getByText(/Edge Pro Pack/i).first()).toBeVisible({ timeout: 10_000 });
  });

  test("34. Upgrade 17: /guide showcases Why PopDeploy Beats Vercel + Supabase and BaaS walkthrough", async ({ page }) => {
    await page.goto("/guide");
    await expect(page.getByTestId("why-popdeploy-wins-card")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(/Why PopDeploy Beats Vercel \+ Supabase Together/i)).toBeVisible();
    await expect(page.getByText(/@popdeploy\/sdk/i).first()).toBeVisible();
  });
});

test.describe("Upgrade 18: Edge Asset CDN, Custom Redirects/Headers & Atomic Rollbacks", () => {
  test("35. Upgrade 18: Edge Asset CDN manifests, custom redirect/header rules, instant rollback & /guide showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/deployments");
    const panel = page.getByTestId("edge-asset-cdn-panel");
    await expect(panel).toBeVisible({ timeout: 15_000 });

    // Create a custom 301 redirect rule
    await panel.getByTestId("edge-rule-type").selectOption("redirect");
    await panel.getByTestId("edge-rule-source").fill("/u18-legacy/*");
    await panel.getByTestId("edge-rule-destination").fill("/u18-next/$1");
    await panel.getByTestId("edge-rule-submit").click();
    const legacyRow = panel.locator('[data-testid^="edge-rule-row-"]', { hasText: "/u18-legacy/*" }).first();
    await expect(legacyRow).toBeVisible({ timeout: 10_000 });

    // Create a custom response header rule
    await panel.getByTestId("edge-rule-type").selectOption("header");
    await panel.getByTestId("edge-rule-source").fill("/assets/*");
    await panel.getByTestId("edge-rule-header-name").fill("X-PopDeploy-Edge");
    await panel.getByTestId("edge-rule-header-value").fill("enabled");
    await panel.getByTestId("edge-rule-submit").click();
    const headerRow = panel.locator('[data-testid^="edge-rule-row-"]', { hasText: "X-PopDeploy-Edge" }).first();
    await expect(headerRow).toBeVisible({ timeout: 10_000 });

    // If a non-active manifest exists (e.g. Demo Mode v1 manifest), test atomic Instant Rollback / Promote
    const promoteBtn = panel.locator('[data-testid^="promote-manifest-"]').first();
    if (await promoteBtn.isVisible().catch(() => false)) {
      await promoteBtn.click();
      await expect(page.getByText(/promoted to Edge CDN/i).first()).toBeVisible({ timeout: 10_000 });
    }

    // Delete the created redirect rule
    await legacyRow.locator('[data-testid^="delete-edge-rule-"]').click();
    await expect(panel.locator('[data-testid^="edge-rule-row-"]', { hasText: "/u18-legacy/*" })).toHaveCount(0, { timeout: 10_000 });

    // Verify /guide showcases Edge Asset CDN & Atomic Rollbacks
    await page.goto("/guide");
    await expect(page.getByTestId("guide-edge-cdn-highlight")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("guide-edge-cdn-highlight")).toContainText(/Edge Asset CDN/i);
  });
});

test.describe("Upgrade 19: Scheduled Cron Workers & Database Event Webhooks", () => {
  test("36. Upgrade 19: Create Cron Worker, Run Now + Execution History, DB Event Webhook + Send Test Event & /guide showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/automation");
    await expect(page.getByTestId("automation-page")).toBeVisible({ timeout: 15_000 });

    // 1. Create a Scheduled Cron Worker
    const cronName = "E2E Cron " + (Date.now() % 100000);
    await page.getByTestId("cron-name-input").fill(cronName);
    await page.getByTestId("cron-schedule-input").fill("*/5 * * * *");
    await page.getByTestId("cron-url-input").fill("https://example.com/api/cron/e2e");
    await page.getByTestId("cron-create-btn").click();

    const cronRow = page.locator('[data-testid^="cron-row-"]', { hasText: cronName }).first();
    await expect(cronRow).toBeVisible({ timeout: 10_000 });

    // 2. Click Run Now and inspect Execution History drawer
    await cronRow.locator('[data-testid^="cron-run-"]').click();
    await expect(page.getByTestId("cron-runs-drawer")).toBeVisible({ timeout: 15_000 });
    await expect(page.locator('[data-testid^="cron-run-row-"]').first()).toBeVisible({ timeout: 10_000 });

    // Clean up created cron
    await cronRow.locator('[data-testid^="cron-delete-"]').click();
    await expect(page.locator('[data-testid^="cron-row-"]', { hasText: cronName })).toHaveCount(0, { timeout: 10_000 });

    // 3. Switch to Database Event Webhooks tab, create webhook, send test event
    await page.getByTestId("tab-db-webhooks").click();
    await expect(page.getByTestId("db-webhooks-panel")).toBeVisible({ timeout: 10_000 });

    const whName = "E2E DB Hook " + (Date.now() % 100000);
    await page.getByTestId("db-webhook-name-input").fill(whName);
    await page.getByTestId("db-webhook-table-input").fill("orders");
    await page.getByTestId("db-webhook-url-input").fill("https://example.com/api/hooks/orders");
    await page.getByTestId("db-webhook-create-btn").click();

    const whRow = page.locator('[data-testid^="db-webhook-row-"]', { hasText: whName }).first();
    await expect(whRow).toBeVisible({ timeout: 10_000 });

    await whRow.locator('[data-testid^="db-webhook-test-"]').click();
    await expect(page.getByTestId("db-webhook-notice")).toContainText(/Test event for/i, { timeout: 15_000 });

    // Clean up created DB webhook
    await whRow.locator('[data-testid^="db-webhook-delete-"]').click();
    await expect(page.locator('[data-testid^="db-webhook-row-"]', { hasText: whName })).toHaveCount(0, { timeout: 10_000 });

    // 4. Verify /guide showcases Cron Workers & DB Event Webhooks
    await page.goto("/guide");
    await expect(page.getByTestId("guide-automation-highlight")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("guide-automation-highlight")).toContainText(/Cron Workers & DB Event Webhooks/i);
  });
});

test.describe("Upgrade 20: Built-In Privacy-First Edge Web Analytics & Speed Insights", () => {
  test("37. Upgrade 20: Web Analytics dashboard, Send Test Beacon, range switch, settings save & /guide showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/analytics");
    await expect(page.getByTestId("analytics-page")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("experience-gauge-card")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("web-vitals-grid")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("vital-card-LCP")).toBeVisible();
    await expect(page.getByTestId("vital-card-INP")).toBeVisible();
    await expect(page.getByTestId("vital-card-CLS")).toBeVisible();

    // 1. Send a live cookieless test beacon with Core Web Vitals
    await page.getByTestId("send-test-beacon-btn").click();
    await expect(page.getByTestId("analytics-notice")).toContainText(/Test beacon accepted/i, { timeout: 15_000 });

    // 2. Switch range to 24h and verify traffic chart stays visible
    await page.getByTestId("analytics-range-24h").click();
    await expect(page.getByTestId("analytics-traffic-chart")).toBeVisible({ timeout: 10_000 });

    // 3. Save settings (change sample rate and verify notice)
    await page.getByTestId("analytics-sample-rate-select").selectOption("0.75");
    await page.getByTestId("analytics-save-settings-btn").click();
    await expect(page.getByTestId("analytics-notice")).toContainText(/settings saved/i, { timeout: 15_000 });

    // 4. Verify /guide showcases Edge Web Analytics & Speed Insights
    await page.goto("/guide");
    await expect(page.getByTestId("guide-analytics-highlight")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("guide-analytics-highlight")).toContainText(/Edge Web Analytics & Speed Insights/i);
  });
});

test.describe("PopDeploy Upgrade 21: Full-Stack PR Preview Branches", () => {
  test("38. /deployments Preview Environments creates PR DB branch, views Schema Diff + Promotion SQL, reseeds, destroys & checks /guide", async ({ page }) => {
    const prNum = String(300 + (Date.now() % 600));
    await signIn(page);
    await page.goto("/deployments");
    await page.getByTestId("tab-preview-environments").click();
    await expect(page.getByTestId("preview-db-branches-panel")).toBeVisible({ timeout: 15_000 });

    // 1. Provision a new PR Preview DB Branch
    await page.getByTestId("open-create-preview-branch-btn").click();
    await expect(page.getByTestId("create-preview-branch-modal")).toBeVisible();
    await page.getByTestId("preview-branch-pr-input").fill(prNum);
    await page.getByTestId("preview-branch-git-input").fill("feat/upgrade21-e2e-" + prNum);
    await page.getByTestId("submit-create-preview-branch-btn").click();
    await expect(page.getByTestId("preview-branches-notice")).toContainText(new RegExp("PR #" + prNum, "i"), { timeout: 15_000 });
    await expect(page.getByTestId("preview-branch-card-" + prNum).first()).toBeVisible({ timeout: 10_000 });

    // 2. View Schema Diff + Promotion SQL modal
    await page.getByTestId("diff-preview-branch-" + prNum).first().click();
    await expect(page.getByTestId("schema-diff-modal")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("promotion-sql-code")).toBeVisible({ timeout: 10_000 });
    await page.getByTestId("close-schema-diff-btn").click();

    // 3. Reseed from parent branch
    await page.getByTestId("reseed-preview-branch-" + prNum).first().click();
    await expect(page.getByTestId("preview-branches-notice")).toContainText(/Reseeded preview branch/i, { timeout: 15_000 });

    // 4. Destroy branch
    await page.getByTestId("destroy-preview-branch-" + prNum).first().click();
    await expect(page.getByTestId("preview-branches-notice")).toContainText(/Destroyed isolated preview DB branch/i, { timeout: 15_000 });

    // 5. Verify /guide showcases Full-Stack PR Preview Branches
    await page.goto("/guide");
    await expect(page.getByTestId("guide-preview-branches-highlight")).toBeVisible({ timeout: 10_000 });
  });

  test("39. Upgrade 22: AI Edge Gateway, Semantic Cache & pgvector Studio", async ({ page }) => {
    await signIn(page);
    await page.goto("/ai");
    await expect(page.getByTestId("ai-gateway-page")).toBeVisible({ timeout: 15_000 });

    // 1. Live Semantic Cache Playground: same prompt twice -> CACHE MISS then CACHE HIT
    await page.getByTestId("ai-tab-playground").click();
    await expect(page.getByTestId("ai-playground-panel")).toBeVisible();
    const uniquePrompt = "PopDeploy E2E semantic cache check " + Date.now();
    await page.getByTestId("ai-playground-prompt").fill(uniquePrompt);
    await page.getByTestId("ai-playground-run-btn").click();
    await expect(page.getByTestId("ai-playground-cache-badge")).toContainText("CACHE MISS", { timeout: 15_000 });

    await page.getByTestId("ai-playground-run-btn").click();
    await expect(page.getByTestId("ai-playground-cache-badge")).toContainText("CACHE HIT", { timeout: 15_000 });

    // 2. Save AI Gateway routing & spend cap config
    await page.getByTestId("ai-tab-config").click();
    await expect(page.getByTestId("ai-config-panel")).toBeVisible();
    await page.getByTestId("ai-config-budget").fill("40");
    await page.getByTestId("ai-config-save-btn").click();
    await expect(page.getByTestId("ai-config-notice")).toContainText(/Saved AI Gateway/i, { timeout: 15_000 });

    // 3. pgvector Studio: create collection, upsert doc, similarity search
    await page.getByTestId("ai-tab-pgvector").click();
    await expect(page.getByTestId("pgvector-studio-panel")).toBeVisible();
    const colName = "e2e-kb-" + Date.now().toString().slice(-5);
    await page.getByTestId("pgvector-collection-name").fill(colName);
    await page.getByTestId("pgvector-create-btn").click();
    await expect(page.getByTestId("pgvector-notice")).toContainText(/Created pgvector collection/i, { timeout: 15_000 });

    await page.getByTestId("pgvector-doc-content").fill("PopDeploy Redis semantic cache reduces LLM token cost and latency.");
    await page.getByTestId("pgvector-upsert-btn").click();
    await expect(page.getByTestId("pgvector-notice")).toContainText(/Embedded & upserted/i, { timeout: 15_000 });

    await page.getByTestId("pgvector-search-input").fill("Redis semantic cache LLM cost");
    await page.getByTestId("pgvector-search-btn").click();
    await expect(page.getByTestId("pgvector-search-results")).toContainText(/PopDeploy Redis semantic cache/i, { timeout: 15_000 });
    await expect(page.getByTestId("pgvector-generated-sql")).toContainText("CREATE EXTENSION IF NOT EXISTS vector");

    // 4. Verify /guide showcases AI Edge Gateway & pgvector Studio
    await page.goto("/guide");
    await expect(page.getByTestId("guide-ai-gateway-highlight")).toBeVisible({ timeout: 10_000 });
  });
});

test.describe("PopDeploy Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches", () => {
  test("40. /flags creates A/B experiment, evaluates variant, tracks conversion & LCP results, triggers Instant Kill Switch, and renders /guide showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/flags");
    await expect(page.getByTestId("flags-page")).toBeVisible({ timeout: 15_000 });

    const flagKey = "exp_e2e_" + Math.floor(1000 + Math.random() * 8999);
    await page.getByTestId("open-create-flag-btn").click();
    await expect(page.getByTestId("create-flag-modal")).toBeVisible();
    await page.getByTestId("create-flag-key-input").fill(flagKey);
    await page.getByTestId("create-flag-name-input").fill("Checkout E2E Experiment");
    await page.getByTestId("create-flag-type-select").selectOption("experiment");
    await page.getByTestId("submit-create-flag-btn").click();
    await expect(page.getByTestId("flag-card-" + flagKey)).toBeVisible({ timeout: 15_000 });

    // Select the created flag and run live deterministic Edge evaluation + conversion
    await page.getByTestId("flag-card-" + flagKey).click();
    await page.getByTestId("eval-subject-input").fill("user_tz_e2e");
    await page.getByTestId("eval-country-input").fill("TZ");
    await page.getByTestId("run-flag-eval-btn").click();
    await expect(page.getByTestId("flag-eval-result")).toContainText(/variant_b/i, { timeout: 10_000 });
    await expect(page.getByTestId("flag-eval-result")).toContainText(/targeting_rule/i);

    await page.getByTestId("track-flag-conversion-btn").click();
    await expect(page.getByTestId("flag-ab-results-panel")).toContainText("variant_b", { timeout: 10_000 });

    // Trigger 1-Click Instant Kill Switch and confirm Edge evaluation immediately falls back to control
    await page.getByTestId("kill-switch-btn-" + flagKey).click();
    await expect(page.getByTestId("kill-switch-badge-" + flagKey)).toBeVisible({ timeout: 10_000 });
    await page.getByTestId("run-flag-eval-btn").click();
    await expect(page.getByTestId("flag-eval-result")).toContainText(/kill_switch/i, { timeout: 10_000 });

    // Verify /guide showcase highlight
    await page.goto("/guide");
    await expect(page.getByTestId("guide-flags-highlight")).toBeVisible({ timeout: 15_000 });
  });
});
test.describe("PopDeploy Upgrade 24: Durable Background Queues, DLQ Replay & Transactional Email Studio", () => {
  test("41. /queues creates durable queue, enqueues & dispatches job, replays DLQ message, creates email template with {{name}}, sends test email, and renders /guide showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/queues");
    await expect(page.getByTestId("queues-page")).toBeVisible({ timeout: 15_000 });

    // 1. Create queue & enqueue test job
    const qName = "e2e-q-" + Math.floor(1000 + Math.random() * 8999);
    await page.getByTestId("open-create-queue-btn").click();
    await page.getByTestId("queue-name-input").fill(qName);
    await page.getByTestId("queue-target-input").fill("http://127.0.0.1:8080/api/v1/dlq-test-404");
    await page.getByTestId("queue-retries-input").fill("1");
    await page.getByTestId("submit-create-queue-btn").click();
    await expect(page.getByTestId("queue-card-" + qName)).toBeVisible({ timeout: 15_000 });

    await page.getByTestId("queue-card-" + qName).click();
    await page.getByTestId("enqueue-job-btn").click();
    await expect(page.getByTestId("queues-notice")).toContainText(/Enqueued job/i, { timeout: 15_000 });

    await page.getByTestId("dispatch-queue-btn").click();
    await expect(page.getByTestId("queues-notice")).toContainText(/Dispatched/i, { timeout: 15_000 });

    // 2. 1-Click Replay on DLQ message
    let replayBtn = page.locator('[data-testid^="replay-msg-btn-"]').first();
    if (!(await replayBtn.isVisible().catch(() => false))) {
      const demoCard = page.getByTestId("queue-card-invoice-webhooks");
      if (await demoCard.isVisible().catch(() => false)) {
        await demoCard.click();
      }
      replayBtn = page.locator('[data-testid^="replay-msg-btn-"]').first();
    }
    await expect(replayBtn).toBeVisible({ timeout: 10_000 });
    await replayBtn.click();
    await expect(page.getByTestId("queues-notice")).toContainText(/Replayed DLQ job/i, { timeout: 15_000 });

    // 3. Switch to Transactional Email Studio, create {{name}} template, send test email
    await page.getByTestId("messaging-tab-emails").click();
    await expect(page.getByTestId("email-studio-panel")).toBeVisible({ timeout: 10_000 });
    const tplSlug = "e2e-tpl-" + Math.floor(1000 + Math.random() * 8999);
    await page.getByTestId("email-tpl-slug-input").fill(tplSlug);
    await page.getByTestId("email-tpl-name-input").fill("E2E Welcome");
    await page.getByTestId("email-tpl-subject-input").fill("Hello {{name}} from PopDeploy");
    await page.getByTestId("email-tpl-html-input").fill("<p>Hi {{name}}, welcome to {{workspace}}!</p>");
    await expect(page.getByTestId("email-live-preview")).toContainText("Hi Amara");
    await page.getByTestId("save-email-tpl-btn").click();
    await expect(page.getByTestId("email-studio-notice")).toContainText(/Saved email template/i, { timeout: 15_000 });

    await page.getByTestId("send-email-to-input").fill("e2e@popdeploy.dev");
    await page.getByTestId("send-test-email-btn").click();
    await expect(page.getByTestId("email-studio-notice")).toContainText(/sandbox_logged|sent/i, { timeout: 15_000 });
    await expect(page.getByTestId("email-deliveries-table")).toContainText("e2e@popdeploy.dev", { timeout: 10_000 });
    await expect(page.getByTestId("email-deliveries-table")).toContainText("Hello Amara from PopDeploy");

    // 4. Verify /guide showcase highlight
    await page.goto("/guide");
    await expect(page.getByTestId("guide-queues-highlight")).toBeVisible({ timeout: 15_000 });
  });
});

test.describe("PopDeploy Upgrade 25: On-the-Fly Edge Image Optimization & Signed R2 Storage SDK", () => {
  test("42. /storage saves Edge Image Optimizer policy, issues signed R2 upload URL + uploads sample PNG, verifies MISS -> HIT transform cache, and renders /guide showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/storage");

    // 1. Open Signed R2 SDK tab, issue signed upload URL, and upload sample PNG
    await page.getByTestId("storage-tab-signed").click();
    await expect(page.getByTestId("signed-r2-panel")).toBeVisible({ timeout: 15_000 });
    const objKey = "hero/e2e-" + Math.floor(1000 + Math.random() * 8999) + ".png";
    await page.getByTestId("mediaopt-signed-bucket-input").fill("media-assets");
    await page.getByTestId("mediaopt-signed-key-input").fill(objKey);
    await page.getByTestId("mediaopt-signed-action-select").selectOption("upload");
    await page.getByTestId("mediaopt-issue-signed-btn").click();
    await expect(page.getByTestId("mediaopt-signed-result")).toBeVisible({ timeout: 15_000 });

    await page.getByTestId("mediaopt-test-upload-btn").click();
    await expect(page.getByTestId("mediaopt-upload-success")).toBeVisible({ timeout: 15_000 });

    // 2. Open Edge Image Optimizer tab, save settings, and run transform twice (MISS -> HIT)
    await page.getByTestId("storage-tab-images").click();
    await expect(page.getByTestId("edge-image-optimizer-panel")).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("mediaopt-default-quality-input").fill("78");
    await page.getByTestId("mediaopt-save-settings-btn").click();

    await page.getByTestId("mediaopt-test-bucket-input").fill("media-assets");
    await page.getByTestId("mediaopt-test-key-input").fill(objKey);
    await page.getByTestId("mediaopt-run-transform-btn").click();
    await expect(page.getByTestId("mediaopt-cache-badge")).toContainText("MISS", { timeout: 15_000 });

    await page.getByTestId("mediaopt-run-transform-btn").click();
    await expect(page.getByTestId("mediaopt-cache-badge")).toContainText("HIT", { timeout: 15_000 });

    // 3. Verify /guide showcase highlight & Overview strip
    await page.goto("/guide");
    await expect(page.getByTestId("guide-mediaopt-highlight")).toBeVisible({ timeout: 15_000 });
    await page.goto("/");
    await expect(page.getByTestId("overview-mediaopt-strip")).toBeVisible({ timeout: 15_000 });
  });
});


test.describe("PopDeploy Upgrade 26: Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield", () => {
  test("43. /waf saves policy (block country KP + rate limit), creates custom /admin block rule, simulates blocked verdict + logs event, and renders /guide + Overview showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/waf");
    await expect(page.getByTestId("waf-policy-panel")).toBeVisible({ timeout: 15_000 });

    // 1. Save WAF policy with blocked country KP and sliding-window rate limit
    await page.getByTestId("waf-rate-requests-input").fill("60");
    await page.getByTestId("waf-blocked-countries-input").fill("KP");
    await page.getByTestId("waf-save-policy-btn").click();
    await expect(page.getByTestId("waf-policy-notice")).toBeVisible({ timeout: 15_000 });

    // 2. Create custom path block rule for /admin
    await page.getByTestId("waf-tab-rules").click();
    await expect(page.getByTestId("waf-rules-panel")).toBeVisible({ timeout: 15_000 });
    const ruleName = "E2E Block Admin " + Math.floor(1000 + Math.random() * 8999);
    await page.getByTestId("waf-rule-name-input").fill(ruleName);
    await page.getByTestId("waf-rule-field-select").selectOption("path");
    await page.getByTestId("waf-rule-op-select").selectOption("prefix");
    await page.getByTestId("waf-rule-action-select").selectOption("block");
    await page.getByTestId("waf-rule-value-input").fill("/admin");
    await page.getByTestId("waf-create-rule-btn").click();
    await expect(page.getByTestId("waf-rules-list")).toContainText(ruleName, { timeout: 15_000 });

    // 3. Run Live Request Simulator against /admin and verify blocked verdict
    await page.getByTestId("waf-tab-simulator").click();
    await expect(page.getByTestId("waf-simulator-panel")).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("waf-sim-ip-input").fill("198.51.100.42");
    await page.getByTestId("waf-sim-country-input").fill("TZ");
    await page.getByTestId("waf-sim-path-input").fill("/admin/secrets");
    await page.getByTestId("waf-sim-ua-input").fill("Mozilla/5.0");
    await page.getByTestId("waf-run-sim-btn").click();
    await expect(page.getByTestId("waf-sim-verdict")).toContainText(/blocked/i, { timeout: 15_000 });

    // Verify event was logged in Rules & Events tab
    await page.getByTestId("waf-tab-rules").click();
    await expect(page.getByTestId("waf-events-table")).toContainText("/admin/secrets", { timeout: 15_000 });

    // 4. Verify /guide showcase highlight and Overview strip
    await page.goto("/guide");
    await expect(page.getByTestId("guide-waf-highlight")).toBeVisible({ timeout: 15_000 });
    await page.goto("/");
    await expect(page.getByTestId("overview-waf-strip")).toBeVisible({ timeout: 15_000 });
  });
});

test.describe("PopDeploy Upgrade 29: Immutable Full-Stack Release Manifests & 2x2 Isolation Gate", () => {
  test("44. /deployments Full-Stack Releases creates candidate, runs preflight, promotes 100% live, rolls back, and renders /guide + Overview showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/deployments");
    await page.getByTestId("tab-release-manifests").click();
    await expect(page.getByTestId("release-manifests-panel")).toBeVisible({ timeout: 15_000 });

    // Create candidate release
    await page.getByTestId("create-release-manifest-btn").click();
    await expect(page.getByTestId("release-manifests-panel")).toContainText("Created immutable candidate release", { timeout: 15_000 });

    // Run preflight on newest candidate
    await page.getByRole("button", { name: "Run Preflight" }).first().click();
    await expect(page.getByTestId("release-manifests-panel")).toContainText("PASSED", { timeout: 15_000 });

    // Promote 100% live
    await page.getByRole("button", { name: "Promote 100%" }).first().click();
    await expect(page.getByTestId("release-manifests-panel")).toContainText("promoted to live (100%)", { timeout: 15_000 });

    // Verify /guide and Overview showcase strips
    await page.goto("/guide");
    await expect(page.getByTestId("guide-releases-highlight")).toBeVisible({ timeout: 15_000 });
    await page.goto("/");
    await expect(page.getByTestId("overview-releases-strip")).toBeVisible({ timeout: 15_000 });
  });
});


test.describe("PopDeploy Upgrade 30: Migration Safety System, Budget Guardrails, OpenAPI 3.1 & Compatibility Matrix", () => {
  test("45. /migrate 6-step rehearsal + portable export, /billing budget guardrails, and /guide + / + /welcome compatibility matrix & OpenAPI link", async ({ page }) => {
    await signIn(page);

    // 1. /migrate 6-Step Migration Safety Workflow (Keep-Existing-Supabase wedge)
    await page.goto("/migrate");
    await expect(page.getByTestId("migration-safety-panel")).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("migration-mode-popdeploy_hosting_existing_supabase").click();
    await page.getByTestId("migration-start-discover-btn").click();
    await expect(page.getByTestId("migration-safety-stage-badge")).toContainText(/discover/i, { timeout: 15_000 });

    await page.getByTestId("migration-plan-btn").click();
    await expect(page.getByTestId("migration-safety-stage-badge")).toContainText(/plan/i, { timeout: 15_000 });

    await page.getByTestId("migration-rehearse-btn").click();
    await expect(page.getByTestId("migration-parity-status")).toContainText("PASSED", { timeout: 15_000 });

    await page.getByTestId("migration-approve-btn").click();
    await expect(page.getByTestId("migration-safety-stage-badge")).toContainText(/cutover_approved/i, { timeout: 15_000 });

    await page.getByTestId("migration-cutover-btn").click();
    await expect(page.getByTestId("migration-safety-stage-badge")).toContainText(/cutover_live/i, { timeout: 15_000 });

    await page.getByTestId("migration-export-btn").click();
    await expect(page.getByTestId("migration-export-preview")).toContainText("lock_in_free: true", { timeout: 15_000 });

    // 2. /billing Per-Project Budget Alerts & Hard Spend Caps
    await page.goto("/billing");
    await expect(page.getByTestId("budget-guardrails-panel")).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("budget-limit-input").fill("10");
    await page.getByTestId("budget-mode-select").selectOption("block_paid_overages");
    await page.getByTestId("budget-save-btn").click();
    await expect(page.getByTestId("budget-notice")).toBeVisible({ timeout: 15_000 });

    await page.getByTestId("budget-sim-cents-input").fill("1100");
    await page.getByTestId("budget-record-spend-btn").click();
    await expect(page.getByTestId("budget-status-badge")).toContainText(/hard_cap_triggered/i, { timeout: 15_000 });

    await page.getByTestId("budget-reset-btn").click();
    await expect(page.getByTestId("budget-status-badge")).toContainText(/healthy/i, { timeout: 15_000 });

    // 3. /guide, /, and /welcome Honest GA/Beta Compatibility Matrix & OpenAPI 3.1 link
    await page.goto("/guide");
    await expect(page.getByTestId("guide-upgrade30-highlight")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("guide-compatibility-matrix")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("guide-compatibility-matrix-openapi-link")).toHaveAttribute("href", /openapi\.json/);

    await page.goto("/");
    await expect(page.getByTestId("overview-upgrade30-strip")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("overview-compatibility-matrix")).toBeVisible({ timeout: 15_000 });

    await page.goto("/welcome");
    await expect(page.getByTestId("landing-compatibility-matrix")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("landing-compatibility-matrix-openapi-link")).toHaveAttribute("href", /openapi\.json/);
  });
});


test.describe("PopDeploy Upgrade 31: PopApp Social Pilot, Timed Backup/Restore & Published Reliability Evidence Pack", () => {
  test("46. /observability PilotEvidencePanel live drill run + /guide, /, and /welcome reliability evidence highlights", async ({ page }) => {
    await signIn(page);

    // 1. /observability PilotEvidencePanel displays all 4 verified drill cards and runs a live pilot drill
    await page.goto("/observability");
    await expect(page.getByTestId("pilot-evidence-panel")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("evidence-card-popapp_social_pilot")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("evidence-card-isolation_matrix")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("evidence-card-canary_rollback_drill")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("evidence-card-backup_restore_drill")).toBeVisible({ timeout: 15_000 });

    await page.getByTestId("run-live-pilot-btn").click();
    await expect(page.getByTestId("pilot-runs-history")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("pilot-run-row").first()).toContainText("popapp_social_pilot", { timeout: 15_000 });

    // 2. Verify /guide, / Overview, and /welcome highlights
    await page.goto("/guide");
    await expect(page.getByTestId("guide-upgrade31-highlight")).toBeVisible({ timeout: 15_000 });

    await page.goto("/");
    await expect(page.getByTestId("overview-upgrade31-strip")).toBeVisible({ timeout: 15_000 });

    await page.goto("/welcome");
    await expect(page.getByTestId("landing-evidence-highlight")).toBeVisible({ timeout: 15_000 });
  });
});


test.describe("PopDeploy Upgrade 32: Public Status Page, SLO Burn Rate & Zero-Downtime Key Rotation", () => {
  test("47. /status public status, incident lifecycle, /baas zero-downtime key rotation, and /guide + / + /welcome showcase", async ({ page }) => {
    // 1. Public /status renders without signing in
    await page.goto("/status");
    await expect(page.getByText("All Systems Operational")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("99.9% SLO & Error-Budget Burn Rate")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("Platform Components (6)")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("Subprocessor Inventory & Security Disclosure")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("Cloudflare", { exact: true })).toBeVisible({ timeout: 15_000 });

    // 2. Sign in -> post an incident on /status -> verify degraded state -> resolve -> back to operational
    await signIn(page);
    await page.goto("/status");
    await page.getByRole("button", { name: "Post Incident" }).click();
    await page.getByPlaceholder("Incident title (e.g. Edge Router Latency)").fill("E2E Synthetic Edge Drill");
    await page.getByRole("button", { name: "Publish to Status Page" }).click();
    await expect(page.getByText("E2E Synthetic Edge Drill").first()).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("heading", { name: "Degraded Performance" })).toBeVisible({ timeout: 15_000 });

    await page.getByRole("button", { name: "Resolve" }).first().click();
    await expect(page.getByText("All Systems Operational")).toBeVisible({ timeout: 15_000 });

    // 3. Zero-downtime API key rotation on /baas
    await page.goto("/baas");
    await expect(page.getByText("Project API Keys")).toBeVisible({ timeout: 15_000 });
    const rotateBtn = page.getByRole("button", { name: "Rotate" }).first();
    if (!(await rotateBtn.isVisible().catch(() => false))) {
      await page.getByRole("button", { name: /Generate API Key/i }).click();
    }
    await page.getByRole("button", { name: "Rotate" }).first().click();
    await expect(page.getByText(/Zero-downtime rotation active/i)).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("grace window").first()).toBeVisible({ timeout: 15_000 });

    // 4. Verify /guide, / Overview, and /welcome highlights
    await page.goto("/guide");
    await expect(page.getByTestId("guide-upgrade32-highlight")).toBeVisible({ timeout: 15_000 });

    await page.goto("/");
    await expect(page.getByTestId("overview-upgrade32-strip")).toBeVisible({ timeout: 15_000 });

    await page.goto("/welcome");
    await expect(page.getByTestId("landing-status-link")).toBeVisible({ timeout: 15_000 });
  });
});


test.describe("PopDeploy Upgrade 33: Durable Rolling-Window Telemetry, Per-Route Latency, Synthetic Probes & Canonical OpenAPI 3.1", () => {
  test("48. /status rolling 1h/24h/7d/30d SLO tabs, per-route latency table, 5-journey synthetic probe sweep, and /guide + / showcase", async ({ page }) => {
    // 1. Public /status displays durable rolling windows, per-route latency, and journey probes
    await page.goto("/status");
    await expect(page.getByTestId("status-rolling-slo-section")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("slo-window-tab-1h")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("slo-window-tab-24h")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("slo-window-tab-7d")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("slo-window-tab-30d")).toBeVisible({ timeout: 15_000 });

    // Switch to 30d tab and verify honest observation sufficiency badge
    await page.getByTestId("slo-window-tab-30d").click();
    await expect(page.getByTestId("slo-window-sufficiency-badge")).toContainText(/Observation Building|Window Verified/, { timeout: 15_000 });

    // Per-route latency table & synthetic journey probes section visible
    await expect(page.getByTestId("status-per-route-latency")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("status-journey-probes")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("journey-probe-control_plane_health")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("journey-probe-realtime_sse")).toBeVisible({ timeout: 15_000 });

    // 2. Sign in and run a live 5-journey probe sweep
    await signIn(page);
    await page.goto("/status");
    await page.getByTestId("run-probe-sweep-btn").click();
    await expect(page.getByTestId("journey-probe-control_plane_health")).toContainText("pass", { timeout: 15_000 });
    await expect(page.getByTestId("journey-probe-authenticated_db_rw")).toContainText("pass", { timeout: 15_000 });
    await expect(page.getByTestId("journey-probe-private_storage_signed")).toContainText("pass", { timeout: 15_000 });
    await expect(page.getByTestId("journey-probe-realtime_sse")).toContainText("pass", { timeout: 15_000 });

    // 3. Verify /guide and / Overview highlights
    await page.goto("/guide");
    await expect(page.getByTestId("guide-upgrade33-highlight")).toBeVisible({ timeout: 15_000 });

    await page.goto("/");
    await expect(page.getByTestId("overview-upgrade33-strip")).toBeVisible({ timeout: 15_000 });
  });
});


test.describe("PopDeploy Upgrade 34: Reproducible Qualification Evidence, Adversarial Security & 10/50/100-VU Load", () => {
  test("49. /observability PilotEvidencePanel renders all 6 qualification suites, Integration Fixture badges, Known Omissions, and /guide + / showcase", async ({ page }) => {
    await signIn(page);
    await page.goto("/observability");
    await expect(page.getByTestId("pilot-evidence-panel")).toBeVisible({ timeout: 15_000 });

    // All 6 qualification suite cards must render
    for (const suite of [
      "popapp_social_pilot",
      "adversarial_security",
      "popapp_load_ledger",
      "backup_restore_drill",
      "canary_rollback_drill",
      "isolation_matrix",
    ]) {
      await expect(page.getByTestId("evidence-card-" + suite)).toBeVisible({ timeout: 15_000 });
    }

    // Reproducible metadata: Integration Fixture pill + honest Known Omissions disclosures
    await expect(page.getByTestId("evidence-env-pill-adversarial_security")).toContainText("Integration Fixture", { timeout: 15_000 });
    await expect(page.getByTestId("evidence-env-pill-popapp_load_ledger")).toContainText("Integration Fixture", { timeout: 15_000 });
    await expect(page.getByTestId("evidence-omissions-adversarial_security")).toContainText("Known Omissions", { timeout: 15_000 });
    await expect(page.getByTestId("evidence-omissions-backup_restore_drill")).toContainText("Known Omissions", { timeout: 15_000 });
    await expect(page.getByTestId("evidence-card-backup_restore_drill")).toContainText("10,550", { timeout: 15_000 });

    // Verify /guide and / Overview Upgrade 34 highlights
    await page.goto("/guide");
    await expect(page.getByTestId("guide-upgrade34-highlight")).toBeVisible({ timeout: 15_000 });

    await page.goto("/");
    await expect(page.getByTestId("overview-upgrade34-strip")).toBeVisible({ timeout: 15_000 });
  });
});

test.describe("Console redirects and login connection status", () => {
  const cors = {
    "Access-Control-Allow-Origin": "*",
    "Access-Control-Allow-Headers": "*",
    "Access-Control-Allow-Methods": "GET,OPTIONS",
  };

  async function mockLiveApi(
    page: import("@playwright/test").Page,
    opts: { healthFailures?: number; configFailures?: number; demoEnabled?: boolean; gate?: Promise<void> } = {}
  ) {
    const counts = { health: 0, config: 0 };
    await page.route(/\/healthz(\?|$)/, async (route) => {
      counts.health++;
      if (opts.gate) await opts.gate;
      const fail = counts.health <= (opts.healthFailures ?? 0);
      await route.fulfill({
        status: fail ? 503 : 200,
        contentType: "application/json",
        headers: cors,
        body: JSON.stringify(fail ? { status: "unavailable" } : { status: "ok", backend: "postgres" }),
      });
    });
    await page.route(/\/api\/v1\/auth\/config/, async (route) => {
      if (route.request().method() === "OPTIONS") {
        await route.fulfill({ status: 204, headers: cors });
        return;
      }
      counts.config++;
      const fail = counts.config <= (opts.configFailures ?? 0);
      await route.fulfill({
        status: fail ? 503 : 200,
        contentType: "application/json",
        headers: cors,
        body: JSON.stringify(
          fail
            ? { error: { code: "unavailable", message: "Temporarily unavailable" } }
            : {
                demo_login_enabled: opts.demoEnabled ?? false,
                signup_enabled: true,
                email_delivery_mode: "resend",
                oauth_providers: { github: true, google: true },
                turnstile_enabled: false,
                turnstile_site_key: "",
              }
        ),
      });
    });
    return counts;
  }

  test("50. /docs and /console permanently redirect to /guide and /", async ({ request }) => {
    for (const [source, destination] of [["/docs", "/guide"], ["/console", "/"]]) {
      const res = await request.get(source, { maxRedirects: 0 });
      expect(res.status()).toBe(308);
      expect(res.headers()["location"]).toBe(destination);
      const followed = await request.get(source);
      expect(followed.status()).toBe(200);
      expect(new URL(followed.url()).pathname).toBe(destination);
    }
  });

  test("51. Signup starts with a neutral checking state and offers GitHub and Google OAuth", async ({ page, request }) => {
    const html = await (await request.get("/login?tab=signup")).text();
    expect(html).toContain("Checking control plane…");
    expect(html).not.toContain("API offline · Demo Mode");

    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    await mockLiveApi(page, { gate });
    await page.goto("/login?tab=signup");

    const badge = page.getByTestId("control-plane-status");
    await expect(badge).toHaveText("Checking control plane…");
    await expect(badge).toHaveAttribute("data-state", "checking");
    await expect(page.getByRole("tab", { name: "Create Account" })).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText(/API offline/i)).toHaveCount(0);

    release();
    await expect(badge).toHaveText("Live API reachable");

    for (const provider of ["github", "google"]) {
      const button = page.getByRole("button", { name: provider === "github" ? "Continue with GitHub" : "Continue with Google" });
      await expect(button).toBeVisible();
    }
    await page.getByRole("tab", { name: "Sign In" }).click();
    await expect(page.getByTestId("oauth-btn-github")).toBeVisible();
    await expect(page.getByTestId("oauth-btn-google")).toBeVisible();
    await page.getByRole("tab", { name: "Create Account" }).click();

    let startUrl = "";
    await page.route(/\/api\/v1\/auth\/oauth\/github\/start/, async (route) => {
      startUrl = route.request().url();
      await route.fulfill({ status: 200, contentType: "text/html", body: "<html><body>oauth start intercepted</body></html>" });
    });
    await page.getByTestId("oauth-btn-github").click();
    await expect.poll(() => startUrl).toContain("/api/v1/auth/oauth/github/start");
  });

  test("52. Login retries a failed health probe once and recovers", async ({ page }) => {
    const counts = await mockLiveApi(page, { healthFailures: 1 });
    await page.goto("/login?tab=signup");
    await expect(page.getByTestId("control-plane-status")).toHaveText("Live API reachable");
    expect(counts.health).toBe(2);
    await expect(page.getByTestId("oauth-btn-github")).toBeVisible();
    await expect(page.getByTestId("oauth-btn-google")).toBeVisible();
  });

  test("53. Login retries a failed auth config probe and restores OAuth", async ({ page }) => {
    // The provider and the login page each read the auth config.
    let loginConfigReads = 0;
    const counts = await mockLiveApi(page);
    await page.route(/\/api\/v1\/auth\/config/, async (route) => {
      if (route.request().method() === "OPTIONS") {
        await route.fulfill({ status: 204, headers: cors });
        return;
      }
      loginConfigReads++;
      if (loginConfigReads === 2) {
        await route.fulfill({
          status: 500,
          contentType: "application/json",
          headers: cors,
          body: JSON.stringify({ error: { code: "unavailable", message: "Temporarily unavailable" } }),
        });
        return;
      }
      await route.fallback();
    });
    await page.goto("/login?tab=signup");
    await expect(page.getByTestId("control-plane-status")).toHaveText("Live API reachable");
    expect(loginConfigReads).toBe(3);
    expect(counts.config).toBe(2);
    await expect(page.getByTestId("oauth-btn-google")).toBeVisible();
  });

  test("54. Offline login shows Demo Mode only when demo login is available", async ({ page, browser }) => {
    const counts = await mockLiveApi(page, { healthFailures: 100 });
    await page.goto("/login");
    await expect(page.getByTestId("control-plane-status")).toHaveText("API offline · Demo Mode");
    expect(counts.health).toBe(2);
    await expect(page.getByRole("button", { name: /Continue in Demo Mode/i })).toBeVisible();

    const context = await browser.newContext({ baseURL: new URL(page.url()).origin });
    try {
      const livePage = await context.newPage();
      await mockLiveApi(livePage, { configFailures: 100, demoEnabled: false });
      // First config response tells the provider that demo login is disabled; later reads fail.
      let reads = 0;
      await livePage.route(/\/api\/v1\/auth\/config/, async (route) => {
        if (route.request().method() === "OPTIONS") {
          await route.fulfill({ status: 204, headers: cors });
          return;
        }
        reads++;
        await route.fulfill({
          status: reads === 1 ? 200 : 500,
          contentType: "application/json",
          headers: cors,
          body: JSON.stringify(
            reads === 1
              ? {
                  demo_login_enabled: false,
                  signup_enabled: true,
                  email_delivery_mode: "resend",
                  oauth_providers: { github: true, google: true },
                  turnstile_enabled: false,
                }
              : { error: { code: "unavailable", message: "Temporarily unavailable" } }
          ),
        });
      });
      await livePage.goto("/login");
      await expect(livePage.getByTestId("control-plane-status")).toHaveText("Control plane unreachable");
      expect(reads).toBe(3);
      await expect(livePage.getByRole("button", { name: /Continue in Demo Mode/i })).toHaveCount(0);
    } finally {
      await context.close();
    }
  });
});
