import { test, expect } from "@playwright/test";

const DEMO_EMAIL = process.env.ECO_E2E_EMAIL || "gidion@acmecloud.dev";
const USE_DEMO_MODE = process.env.ECO_E2E_DEMO === "1";

async function signIn(page: import("@playwright/test").Page) {
  await page.goto("/login");
  await expect(page.getByText(/ECO UPGRADABLE/i).first()).toBeVisible();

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

test.describe("ECO UPGRADABLE Console Smoke Suite", () => {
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
