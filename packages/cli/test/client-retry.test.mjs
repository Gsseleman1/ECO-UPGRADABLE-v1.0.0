import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import { PopDeployClient, PopDeployError } from "../src/client.mjs";
import { isRetrySafe, parseRetryAfterMs, resolveTimeoutMs } from "../src/retry.mjs";

async function withServer(handler, fn) {
  const srv = http.createServer(handler);
  await new Promise((r) => srv.listen(0, "127.0.0.1", r));
  const url = "http://127.0.0.1:" + srv.address().port;
  try {
    return await fn(url);
  } finally {
    srv.closeAllConnections?.();
    await new Promise((r) => srv.close(r));
  }
}

function json(res, status, body, headers = {}) {
  res.writeHead(status, { "Content-Type": "application/json", ...headers });
  res.end(JSON.stringify(body));
}

test("timeout aborts a hung request and surfaces request_timeout", async () => {
  await withServer(
    () => {
      /* never respond */
    },
    async (url) => {
      const c = new PopDeployClient(url, "", { timeoutMs: 80, maxRetries: 0 });
      const started = Date.now();
      await assert.rejects(c.platformStatus(), (err) => {
        assert.ok(err instanceof PopDeployError);
        assert.equal(err.code, "request_timeout");
        return true;
      });
      assert.ok(Date.now() - started < 2000);
    }
  );
});

test("timeout is retried for GET within the retry budget", async () => {
  let hits = 0;
  await withServer(
    (req, res) => {
      hits++;
      if (hits === 1) return; // hang first attempt
      json(res, 200, { ok: true, hits });
    },
    async (url) => {
      const c = new PopDeployClient(url, "", { timeoutMs: 80, maxRetries: 2 });
      const out = await c.platformStatus();
      assert.equal(out.ok, true);
      assert.equal(hits, 2);
    }
  );
});

test("GET retries transient 503 and 429 and honours Retry-After", async () => {
  let hits = 0;
  await withServer(
    (req, res) => {
      hits++;
      if (hits === 1) return json(res, 503, { error: { code: "unavailable", message: "try later" } });
      if (hits === 2) return json(res, 429, { error: { code: "rate_limited", message: "slow down" } }, { "Retry-After": "0" });
      json(res, 200, { ok: true });
    },
    async (url) => {
      const c = new PopDeployClient(url, "", { maxRetries: 3 });
      const out = await c.platformStatus();
      assert.equal(out.ok, true);
      assert.equal(hits, 3);
    }
  );
});

test("GET gives up after maxRetries and returns the last transient error", async () => {
  let hits = 0;
  await withServer(
    (req, res) => {
      hits++;
      json(res, 502, { error: { code: "bad_gateway", message: "bad gateway" } });
    },
    async (url) => {
      const c = new PopDeployClient(url, "", { maxRetries: 2 });
      await assert.rejects(c.platformStatus(), (err) => err.status === 502);
      assert.equal(hits, 3);
    }
  );
});

test("non-idempotent POST is NOT retried on 503", async () => {
  let hits = 0;
  await withServer(
    (req, res) => {
      hits++;
      json(res, 503, { error: { code: "unavailable", message: "nope" } });
    },
    async (url) => {
      const c = new PopDeployClient(url, "tok", { maxRetries: 3 });
      await assert.rejects(c.createDeployment("prj_1", { image: "x" }), (err) => err.status === 503);
      assert.equal(hits, 1);
    }
  );
});

test("non-idempotent POST is NOT retried after a timeout", async () => {
  let hits = 0;
  await withServer(
    () => {
      hits++;
    },
    async (url) => {
      const c = new PopDeployClient(url, "tok", { timeoutMs: 60, maxRetries: 3 });
      await assert.rejects(c.rollbackRelease("prj_1", "rel_1"), (err) => err.code === "request_timeout");
      assert.equal(hits, 1);
    }
  );
});

test("POST with Idempotency-Key IS retried on transient 503", async () => {
  let hits = 0;
  let seenKey = "";
  await withServer(
    (req, res) => {
      hits++;
      seenKey = req.headers["idempotency-key"] || "";
      if (hits < 3) return json(res, 503, { error: { code: "unavailable", message: "later" } });
      json(res, 201, { id: "dep_1" });
    },
    async (url) => {
      const c = new PopDeployClient(url, "tok", { maxRetries: 3 });
      const out = await c.request("POST", "/api/v1/projects/prj_1/deployments", { image: "x" }, {
        headers: { "Idempotency-Key": "idem-123" },
      });
      assert.equal(out.id, "dep_1");
      assert.equal(hits, 3);
      assert.equal(seenKey, "idem-123");
    }
  );
});

test("non-transient 4xx is never retried", async () => {
  let hits = 0;
  await withServer(
    (req, res) => {
      hits++;
      json(res, 404, { error: { code: "not_found", message: "missing" } });
    },
    async (url) => {
      const c = new PopDeployClient(url, "", { maxRetries: 3 });
      await assert.rejects(c.platformStatus(), (err) => err.status === 404);
      assert.equal(hits, 1);
    }
  );
});

test("retry policy helpers", () => {
  assert.equal(isRetrySafe("GET"), true);
  assert.equal(isRetrySafe("HEAD"), true);
  assert.equal(isRetrySafe("POST"), false);
  assert.equal(isRetrySafe("PATCH"), false);
  assert.equal(isRetrySafe("POST", { "idempotency-key": "k" }), true);
  assert.equal(isRetrySafe("POST", { "Idempotency-Key": " " }), false);
  assert.equal(parseRetryAfterMs("2"), 2000);
  assert.equal(parseRetryAfterMs("9999"), 30000);
  assert.equal(parseRetryAfterMs("garbage"), null);
  assert.equal(resolveTimeoutMs(undefined, {}), 30000);
  assert.equal(resolveTimeoutMs(undefined, { POPDEPLOY_TIMEOUT_MS: "1500" }), 1500);
  assert.equal(resolveTimeoutMs(250, { POPDEPLOY_TIMEOUT_MS: "1500" }), 250);
});
