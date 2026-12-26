import { test, expect, type Page } from "@playwright/test";

const cors = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Headers": "*",
  "Access-Control-Allow-Methods": "GET,POST,PUT,PATCH,DELETE,OPTIONS",
};

type ConfirmReply = { status: number; body: unknown; raw?: string };

async function mockStorage(page: Page) {
  const now = "2026-12-27T00:00:00Z";
  const user = { id: "usr_u43", email: "storage@example.com", name: "Storage Tester", created_at: now };
  const org = { id: "org_u43", name: "Storage Org", slug: "storage-org", role: "owner", created_at: now };
  const project = { id: "prj_u43", org_id: org.id, name: "Storage Project", slug: "storage-project", region: "auto", created_at: now };
  const bucket = {
    id: "bkt_u43", project_id: project.id, name: "u43-bucket", jurisdiction: "auto",
    public_access: false, object_count: 5, total_size_bytes: 125, created_at: now,
  };
  const object = (key: string, contentType: string) => ({
    id: "obj_" + key, bucket_id: bucket.id, object_key: key, content_type: contentType,
    size_bytes: 25, etag: "etag-" + key, uploaded_by: user.id, uploaded_at: now,
  });
  const objects = [
    object("u43/live.txt", "text/plain"),
    object("u43/image.png", "image/png"),
    object("u43/data.json", "application/json"),
    object("u43/unknown.bin", ""),
  ];
  const state = {
    replies: [] as ConfirmReply[],
    confirms: 0,
  };

  await page.addInitScript((u) => {
    window.localStorage.setItem("eco_auth_token", "live_test_token_u43");
    window.localStorage.setItem("eco_auth_user", JSON.stringify(u));
    window.localStorage.setItem("eco_auth_demo", "0");
  }, user);

  await page.route("**/*", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname;
    if (!path.startsWith("/api/v1/") && path !== "/healthz") {
      await route.continue();
      return;
    }
    if (req.method() === "OPTIONS") {
      await route.fulfill({ status: 204, headers: cors });
      return;
    }
    const send = (status: number, body: unknown) =>
      route.fulfill({ status, contentType: "application/json", headers: cors, body: JSON.stringify(body) });

    if (path === "/healthz") return send(200, { status: "ok", backend: "postgres" });
    if (path === "/api/v1/auth/config") return send(200, { demo_login_enabled: false, signup_enabled: true });
    if (path === "/api/v1/auth/me") {
      return send(200, {
        token: "live_test_token_u43", user,
        memberships: [{ org_id: org.id, org_name: org.name, org_slug: org.slug, role: "owner", joined_at: now }],
      });
    }
    if (path === "/api/v1/orgs") return send(200, { organizations: [org] });
    if (path === "/api/v1/orgs/" + org.id + "/projects") return send(200, { projects: [project] });

    const storage = "/api/v1/projects/" + project.id + "/storage/buckets";
    if (path === storage) return send(200, { buckets: [bucket] });
    const b = storage + "/" + bucket.id;
    if (path === b + "/objects") return send(200, { bucket, objects });
    if (path === b + "/objects/presign") {
      const input = req.postDataJSON();
      return send(201, {
        upload_url: "https://r2.example.com/u43-bucket/" + input.object_key,
        method: "PUT", expires_at: now, object: object(input.object_key, input.content_type),
        recorded: false, confirm_required: true,
      });
    }
    if (path === b + "/objects/confirm") {
      state.confirms++;
      const reply = state.replies.shift() || { status: 201, body: { recorded: true } };
      if (reply.raw !== undefined) {
        return route.fulfill({ status: reply.status, contentType: "text/html", headers: cors, body: reply.raw });
      }
      if (reply.status === 201) {
        const input = req.postDataJSON();
        objects.push(object(input.object_key, "text/plain"));
      }
      return send(reply.status, reply.body);
    }
    if (path === b + "/usage") {
      return send(200, { bucket_id: bucket.id, r2_mode: "live", usage: { bucket_name: bucket.name, object_count: objects.length, payload_bytes: 100, metadata_bytes: 0, storage_class: "Standard", class_a_ops_estimate: 0, class_b_ops_estimate: 0, measured_at: now }, remote_missing: false });
    }
    if (path === b + "/cors") return send(200, { rules: [] });
    return send(404, { error: { code: "not_found", message: "Not mocked in storage test" } });
  });
  return state;
}

test.describe("Upgrade 43: Storage confirmation errors and content types", () => {
  test("55. /storage shows confirmation failures inside the modal, allows retry, and displays real content types", async ({ page }) => {
    const state = await mockStorage(page);
    await page.goto("/storage");

    const rowType = (key: string) =>
      page.locator("tr").filter({ has: page.getByRole("cell", { name: key, exact: true }) }).getByTestId("storage-object-content-type");
    await expect(rowType("u43/live.txt")).toHaveText("text/plain", { timeout: 15_000 });
    await expect(rowType("u43/image.png")).toHaveText("image/png");
    await expect(rowType("u43/data.json")).toHaveText("application/json");
    await expect(rowType("u43/unknown.bin")).toHaveText("application/octet-stream");

    await page.getByRole("button", { name: "Generate Presigned Upload URL" }).click();
    const modalTitle = page.getByRole("heading", { name: "Generate Presigned R2 Upload URL" });
    const form = page.locator("form").filter({ has: page.getByPlaceholder("uploads/2026/report.json") });
    await form.getByPlaceholder("uploads/2026/report.json").fill("u43/new.txt");
    await form.locator("input").nth(1).fill("text/plain");
    await form.getByRole("button", { name: "Generate URL" }).click();

    const confirm = page.getByTestId("confirm-upload-btn");
    const alert = page.getByTestId("confirm-upload-error");
    await expect(confirm).toBeVisible();

    state.replies.push(
      { status: 409, body: { error: { code: "upload_not_complete", message: "object bytes have not landed in R2 yet" } } },
      { status: 502, body: { error: { code: "r2_error", message: "Cloudflare R2 request failed: AccessDenied" } } },
      { status: 500, body: { error: "internal_error", message: "failed to record uploaded object" } },
      { status: 502, body: null, raw: "<html><body>Bad Gateway</body></html>" },
      { status: 201, body: { recorded: true } },
    );

    await confirm.click();
    await expect(alert).toBeVisible();
    await expect(alert).toHaveAttribute("role", "alert");
    await expect(alert).toContainText("hasn't finished uploading to Cloudflare R2");
    await expect(alert).toContainText("object bytes have not landed in R2 yet");
    await expect(modalTitle).toBeVisible();
    const toast = page.locator(".fixed.bottom-5").getByText("Upload is not complete yet", { exact: true });
    await expect(toast).toBeVisible();
    await expect.poll(() => toast.evaluate((el) => {
      const r = el.getBoundingClientRect();
      const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return !!top && (top === el || el.contains(top));
    })).toBe(true);

    await confirm.click();
    await expect(alert).toContainText("Cloudflare R2 request failed: AccessDenied");
    await expect(modalTitle).toBeVisible();

    await confirm.click();
    await expect(alert).toContainText("failed to record uploaded object");

    await confirm.click();
    await expect(alert).toContainText("Request failed with status 502");
    await expect(modalTitle).toBeVisible();
    await expect(rowType("u43/new.txt")).toHaveCount(0);

    await confirm.click();
    await expect(alert).toHaveCount(0);
    await expect(rowType("u43/new.txt")).toHaveText("text/plain");
    expect(state.confirms).toBe(5);
  });
});
