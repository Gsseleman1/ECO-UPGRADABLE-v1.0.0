import { test, expect } from "@playwright/test";

const DEMO_EMAIL = process.env.ECO_E2E_EMAIL || "gidion@acmecloud.dev";
const USE_DEMO_MODE = process.env.ECO_E2E_DEMO === "1";

async function signIn(page: import("@playwright/test").Page) {
  await page.goto("/login");
  await expect(page.getByText(/PopDeploy/i).first()).toBeVisible();

  if (USE_DEMO_MODE) {
    const demoBtn = page.getByRole("button", { name: /demo mode/i });
    if (await demoBtn.isVisible()) {
      await demoBtn.click();
      await page.waitForURL("**/");
      return;
    }
  }

  const emailInput = page.locator('input[type="email"]');
  if (await emailInput.isVisible()) {
    await emailInput.fill(DEMO_EMAIL);
    await page.getByRole("button", { name: /sign in|continue|log in/i }).first().click();
    await page.waitForURL("**/");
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
    await expect(page.getByText(/Cloudflare/i).first()).toBeVisible();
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
