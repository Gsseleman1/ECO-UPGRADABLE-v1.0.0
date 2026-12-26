// Upgrade 39 SDK transport tests. Run: npm test
import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import {
  PopDeployTimeoutError,
  createResilientFetch,
  isRetrySafe,
  parseRetryAfterMs,
} from "../src/transport.ts";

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

test("timeout aborts hung request with PopDeployTimeoutError", async () => {
  await withServer(() => {}, async (url) => {
    const f = createResilientFetch(fetch, { timeoutMs: 80, maxRetries: 0 });
    await assert.rejects(f(url + "/x"), (err) => err instanceof PopDeployTimeoutError && err.code === "request_timeout");
  });
});

test("GET timeout is retried and then succeeds", async () => {
  let hits = 0;
  await withServer((req, res) => {
    hits++;
    if (hits > 1) json(res, 200, { ok: true });
  }, async (url) => {
    const f = createResilientFetch(fetch, { timeoutMs: 80, maxRetries: 2 });
    const r = await f(url + "/x");
    assert.equal(r.status, 200);
    assert.equal(hits, 2);
  });
});

test("GET retries 503 then 429 honouring Retry-After", async () => {
  let hits = 0;
  await withServer((req, res) => {
    hits++;
    if (hits === 1) return json(res, 503, {});
    if (hits === 2) return json(res, 429, {}, { "Retry-After": "1" });
    json(res, 200, { ok: true });
  }, async (url) => {
    const f = createResilientFetch(fetch, { maxRetries: 3 });
    const started = Date.now();
    const r = await f(url + "/x", { method: "GET" });
    assert.equal(r.status, 200);
    assert.equal(hits, 3);
    assert.ok(Date.now() - started >= 950, "Retry-After: 1 should delay ~1s");
  });
});

test("GET returns final transient response after exhausting retries", async () => {
  let hits = 0;
  await withServer((req, res) => {
    hits++;
    json(res, 504, {});
  }, async (url) => {
    const f = createResilientFetch(fetch, { maxRetries: 2 });
    const r = await f(url + "/x");
    assert.equal(r.status, 504);
    assert.equal(hits, 3);
  });
});

test("POST without Idempotency-Key is not retried on 503", async () => {
  let hits = 0;
  await withServer((req, res) => {
    hits++;
    json(res, 503, {});
  }, async (url) => {
    const f = createResilientFetch(fetch, { maxRetries: 3 });
    const r = await f(url + "/x", { method: "POST", body: "{}" });
    assert.equal(r.status, 503);
    assert.equal(hits, 1);
  });
});

test("PATCH timeout is not retried without Idempotency-Key", async () => {
  let hits = 0;
  await withServer(() => {
    hits++;
  }, async (url) => {
    const f = createResilientFetch(fetch, { timeoutMs: 60, maxRetries: 3 });
    await assert.rejects(f(url + "/x", { method: "PATCH", body: "{}" }), (err) => err instanceof PopDeployTimeoutError);
    assert.equal(hits, 1);
  });
});

test("POST with Idempotency-Key is retried on 503", async () => {
  let hits = 0;
  await withServer((req, res) => {
    hits++;
    if (hits < 2) return json(res, 503, {});
    json(res, 201, { id: "row_1" });
  }, async (url) => {
    const f = createResilientFetch(fetch, { maxRetries: 3 });
    const r = await f(url + "/x", { method: "POST", body: "{}", headers: { "Idempotency-Key": "k-1" } });
    assert.equal(r.status, 201);
    assert.equal(hits, 2);
  });
});

test("PUT and DELETE are treated as idempotent", async () => {
  for (const method of ["PUT", "DELETE"]) {
    let hits = 0;
    await withServer((req, res) => {
      hits++;
      if (hits < 2) return json(res, 502, {});
      json(res, 200, {});
    }, async (url) => {
      const f = createResilientFetch(fetch, { maxRetries: 3 });
      const r = await f(url + "/x", { method });
      assert.equal(r.status, 200);
      assert.equal(hits, 2);
    });
  }
});

test("caller abort is not retried", async () => {
  let hits = 0;
  await withServer(() => {
    hits++;
  }, async (url) => {
    const f = createResilientFetch(fetch, { timeoutMs: 5000, maxRetries: 3 });
    const ctrl = new AbortController();
    setTimeout(() => ctrl.abort(), 50);
    await assert.rejects(f(url + "/x", { signal: ctrl.signal }));
    assert.equal(hits, 1);
  });
});

test("policy helpers", () => {
  assert.equal(isRetrySafe("GET", undefined), true);
  assert.equal(isRetrySafe("POST", undefined), false);
  assert.equal(isRetrySafe("PATCH", { "idempotency-key": "a" }), true);
  assert.equal(isRetrySafe("POST", new Headers({ "Idempotency-Key": "a" })), true);
  assert.equal(parseRetryAfterMs("0"), 0);
  assert.equal(parseRetryAfterMs(null), null);
});
