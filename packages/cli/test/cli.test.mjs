import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { Writable } from "node:stream";
import { runCli, CLI_VERSION } from "../src/cli.mjs";

function makeCapture() {
  let buf = "";
  const stream = new Writable({
    write(chunk, _enc, cb) {
      buf += chunk.toString();
      cb();
    },
  });
  return { stream, text: () => buf };
}

test("popdeploy CLI end-to-end against mock Control Plane API", async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "popdeploy-cli-test-"));
  const cfgDir = path.join(tmpDir, "config");
  const envOut = path.join(tmpDir, ".env.pulled");
  process.env.POPDEPLOY_CONFIG_DIR = cfgDir;

  const validToken = "popd_abcdef1234567890abcdef1234567890abcdef1234567890abcdef12345678";
  let deployBody = null;

  const srv = http.createServer((req, res) => {
    const auth = req.headers.authorization || "";
    if (auth !== "Bearer " + validToken) {
      res.writeHead(401, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: { code: "invalid_token", message: "personal access token is invalid" } }));
      return;
    }
    if (req.method === "GET" && req.url === "/api/v1/auth/me") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({
        user: { id: "usr_1", email: "gidion@popdeploy.dev", name: "Gidion Seleman" },
        memberships: [{ org_id: "org_1", role: "owner" }],
      }));
      return;
    }
    if (req.method === "GET" && req.url === "/api/v1/orgs") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ organizations: [{ id: "org_1", name: "PopDeploy HQ" }] }));
      return;
    }
    if (req.method === "GET" && req.url === "/api/v1/orgs/org_1/projects") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ projects: [{ id: "prj_1", name: "storefront", slug: "storefront", region: "global" }] }));
      return;
    }
    if (req.method === "GET" && req.url === "/api/v1/projects/prj_1/env-vars") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({
        env_vars: [
          { key: "NEXT_PUBLIC_APP_URL", environment: "production", is_secret: false, value: "https://store.popdeploy.dev" },
          { key: "DATABASE_URL", environment: "production", is_secret: true },
        ],
      }));
      return;
    }
    if (req.method === "POST" && req.url === "/api/v1/projects/prj_1/deployments") {
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        deployBody = JSON.parse(raw);
        res.writeHead(201, { "Content-Type": "application/json" });
        res.end(JSON.stringify({
          id: "dep_999",
          environment: deployBody.environment,
          status: "live",
          url: "https://storefront.popdeployhq.workers.dev",
        }));
      });
      return;
    }
    res.writeHead(404, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ error: { code: "not_found", message: "not found" } }));
  });

  await new Promise((resolve) => srv.listen(0, "127.0.0.1", resolve));
  const { port } = srv.address();
  const apiUrl = `http://127.0.0.1:${port}`;

  try {
    // 1. --version and --help
    {
      const out = makeCapture();
      const err = makeCapture();
      assert.equal(await runCli(["--version"], { stdout: out.stream, stderr: err.stream }), 0);
      assert.match(out.text(), new RegExp(CLI_VERSION));
    }
    {
      const out = makeCapture();
      const err = makeCapture();
      assert.equal(await runCli(["--help"], { stdout: out.stream, stderr: err.stream }), 0);
      assert.match(out.text(), /login \[--api/);
    }

    // 2. login rejects bad token
    {
      const out = makeCapture();
      const err = makeCapture();
      const code = await runCli(["login", "--api", apiUrl, "--token", "popd_bad"], { stdout: out.stream, stderr: err.stream });
      assert.equal(code, 1);
      assert.match(err.text(), /personal access token is invalid/);
    }

    // 3. login succeeds and saves 0600 config.json
    {
      const out = makeCapture();
      const err = makeCapture();
      const code = await runCli(["login", "--api", apiUrl, "--token", validToken], { stdout: out.stream, stderr: err.stream });
      assert.equal(code, 0, err.text());
      assert.match(out.text(), /Gidion Seleman/);
      const cfgPath = path.join(cfgDir, "config.json");
      const mode = fs.statSync(cfgPath).mode & 0o777;
      assert.equal(mode, 0o600);
    }

    // 4. whoami
    {
      const out = makeCapture();
      const err = makeCapture();
      assert.equal(await runCli(["whoami"], { stdout: out.stream, stderr: err.stream }), 0);
      assert.match(out.text(), /gidion@popdeploy.dev/);
    }

    // 5. projects
    {
      const out = makeCapture();
      const err = makeCapture();
      assert.equal(await runCli(["projects"], { stdout: out.stream, stderr: err.stream }), 0);
      assert.match(out.text(), /prj_1/);
      assert.match(out.text(), /storefront/);
    }

    // 6. env pull
    {
      const out = makeCapture();
      const err = makeCapture();
      assert.equal(await runCli(["env", "pull", "--project", "prj_1", "--out", envOut], { stdout: out.stream, stderr: err.stream }), 0);
      const written = fs.readFileSync(envOut, "utf8");
      assert.ok(written.includes("NEXT_PUBLIC_APP_URL=https://store.popdeploy.dev"));
      assert.match(written, /DATABASE_URL=/);
    }

    // 7. deploy
    {
      const out = makeCapture();
      const err = makeCapture();
      assert.equal(await runCli(["deploy", "--project", "prj_1", "--env", "production"], { stdout: out.stream, stderr: err.stream }), 0);
      assert.equal(deployBody.environment, "production");
      assert.match(out.text(), /dep_999/);
      assert.match(out.text(), /storefront.popdeployhq.workers.dev/);
    }
  } finally {
    srv.close();
    delete process.env.POPDEPLOY_CONFIG_DIR;
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
